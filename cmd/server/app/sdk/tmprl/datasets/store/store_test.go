package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	datasets "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
)

func TestInitialVersionCompletion(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		t.Run(map[bool]string{false: "id-directory", true: "grouped-directory"}[grouped], func(t *testing.T) {
			ctx := t.Context()
			cfg := datasets.Config{Root: t.TempDir(), GroupedDirectories: grouped}
			s, err := datasets.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			d, err := s.CreateOperation(ctx, "dataset-new", "New dataset", "create-initial/new", strings.Repeat("a", 64))
			if err != nil || d.Version != 1 || !d.InitialVersion {
				t.Fatalf("initial: %+v %v", d, err)
			}
			before, err := s.Inspect(ctx, d.ID, 1)
			if err != nil {
				t.Fatal(err)
			}
			first := documentAddition("first", "a", "When does the first harbor open?")
			if _, err := s.AddAt(ctx, d.ID, 1, first, 2); !errors.Is(err, datasets.ErrDatasetConflict) {
				t.Fatalf("wrong allocation accepted: %v", err)
			}
			saved, err := s.AddAt(ctx, d.ID, 1, first, 1)
			if err != nil || saved.Version != 1 || saved.InitialVersion || saved.RecordCount != 1 || !reflect.DeepEqual(saved.Versions, []int{1}) {
				t.Fatalf("completion: %+v %v", saved, err)
			}
			completed, err := s.Inspect(ctx, d.ID, 1)
			if err != nil || completed.ReplacesSHA256 != before.SHA256 || completed.SHA256 == before.SHA256 {
				t.Fatalf("receipt: %+v %v", completed, err)
			}
			second := documentAddition("second", "b", "Where is the second harbor?")
			if got, err := s.Add(ctx, d.ID, 1, second); err != nil || got.Version != 2 || got.RecordCount != 2 {
				t.Fatalf("next version: %+v %v", got, err)
			}
			s, err = datasets.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if replayed, err := s.Add(ctx, d.ID, 1, first); err != nil || replayed.Version != 1 {
				t.Fatalf("replay: %+v %v", replayed, err)
			}
			if replayed, err := s.CreateOperation(ctx, d.ID, "New dataset", "create-initial/new", strings.Repeat("a", 64)); err != nil || replayed.Version != 1 || replayed.InitialVersion {
				t.Fatalf("creation replay: %+v %v", replayed, err)
			}
			after, err := s.Inspect(ctx, d.ID, 1)
			if err != nil || after.SHA256 != completed.SHA256 {
				t.Fatalf("completed version changed: %+v %v", after, err)
			}
			latest, err := s.Inspect(ctx, d.ID, 2)
			if err != nil || latest.ReplacesSHA256 != "" || latest.Dataset.InitialVersion {
				t.Fatalf("initial receipt leaked to later version: %+v %v", latest, err)
			}
			first.Records[0].Target = "Midnight."
			if _, err := s.Add(ctx, d.ID, 1, first); !errors.Is(err, datasets.ErrDatasetConflict) {
				t.Fatalf("changed retry accepted: %v", err)
			}
		})
	}
}

func TestDeleteVersionsPreservesOtherSnapshots(t *testing.T) {
	ctx := t.Context()
	s, err := datasets.New(datasets.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, "Shared")
	if err != nil {
		t.Fatal(err)
	}
	a := documentAddition("first", "a", "When does the first harbor open?")
	b := documentAddition("second", "b", "When does the second harbor open?", "When is second opening time?")
	if _, err := s.Add(ctx, d.ID, 1, a); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(ctx, d.ID, 2, b); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(s.Path(), d.ID, "3.json"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.DeleteVersions(ctx, d.ID, []int{1, 2}); err != nil {
			t.Fatal(err)
		}
		records, err := s.Records(ctx, d.ID, 3)
		if err != nil || len(records) != 3 || records[0].SourceDocument != "first" || records[1].SourceDocument != "second" {
			t.Fatalf("survivors: %+v %v", records, err)
		}
		for _, version := range []string{"1.json", "2.json"} {
			if _, err := os.Stat(filepath.Join(s.Path(), d.ID, version)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("deleted snapshot %s remains: %v", version, err)
			}
		}
		body, err := os.ReadFile(filepath.Join(s.Path(), d.ID, "3.json"))
		if err != nil || string(body) != string(before) {
			t.Fatalf("other version rewritten: %s %v", body, err)
		}
	}
	if err := s.DeleteVersions(ctx, d.ID, []int{3}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, d.ID, 0); !errors.Is(err, datasets.ErrDatasetNotFound) {
		t.Fatalf("empty dataset remains available: %v", err)
	}
	c := documentAddition("third", "c", "When does the third harbor open?")
	continued, err := s.AddAt(ctx, d.ID, 2, c, 4)
	if err != nil || continued.Version != 4 || continued.RecordCount != 1 || len(continued.Documents) != 1 || continued.Documents[0].ID != c.PublicationID {
		t.Fatalf("continuing preparation restored old records or reused a version: %+v %v", continued, err)
	}
}

func documentAddition(id, hash string, prompts ...string) datasets.Addition {
	addition := datasets.Addition{PublicationID: "run-" + id, Source: uploads.File{ID: id, Name: id + ".txt", SHA256: strings.Repeat(hash, 64)}}
	for _, prompt := range prompts {
		addition.Records = append(addition.Records, training.Record{Prompt: prompt, Target: "dawn", Evidence: "The harbor opens at dawn.", SourceDocument: id})
	}
	return addition
}

func TestExtendGroupedDocument(t *testing.T) {
	ctx := t.Context()
	s, err := datasets.New(datasets.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateOperation(ctx, "dataset-group", "Harbors", "create-initial/group", strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	first := documentAddition("one", "a", "When does the harbor open?")
	second := documentAddition("two", "b", "When does the ferry leave?")
	first.AdditionalSources = []datasets.DocumentSource{{Source: second.Source}}
	if _, err := s.Add(ctx, d.ID, 1, first); !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("incomplete group: %v", err)
	}
	first.Records = append(first.Records, second.Records...)
	group, err := s.Add(ctx, d.ID, 1, first)
	if err != nil || group.Version != 1 || len(group.Documents) != 2 {
		t.Fatalf("group: %+v %v", group, err)
	}
	more := documentAddition("two", "b", "What time does the ferry arrive?")
	more.PublicationID = "more"
	more.ExtendDocumentID = group.Documents[0].ID
	if _, err := s.Add(ctx, d.ID, 1, more); !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("wrong document: %v", err)
	}
	more.ExtendDocumentID = group.Documents[1].ID
	for range 2 {
		got, err := s.Add(ctx, d.ID, 1, more)
		if err != nil || got.Version != 2 || len(got.Documents) != 2 || got.Documents[1].ID != more.ExtendDocumentID || got.Documents[1].RecordCount != 2 || got.RecordCount != 3 {
			t.Fatalf("extension: %+v %v", got, err)
		}
	}
	more.PublicationID = "retry"
	if _, err := s.Add(ctx, d.ID, 1, more); !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("stale base: %v", err)
	}
	if _, err := s.Add(ctx, d.ID, 2, more); !errors.Is(err, datasets.ErrQuestionsExist) {
		t.Fatalf("duplicate question: %v", err)
	}
	if old, err := s.Records(ctx, d.ID, 1); err != nil || !reflect.DeepEqual(old, first.Records) {
		t.Fatalf("original records changed: %+v %v", old, err)
	}
	removed, err := s.Remove(ctx, d.ID, 2, more.ExtendDocumentID)
	if err != nil || removed.Version != 3 || len(removed.Documents) != 1 || removed.Documents[0].ID != group.Documents[0].ID {
		t.Fatalf("remove extended document: %+v %v", removed, err)
	}
	late := documentAddition("two", "b", "Where does the ferry dock?")
	late.PublicationID, late.ExtendDocumentID = "late", more.ExtendDocumentID
	if _, err := s.Add(ctx, d.ID, 2, late); !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("extension after removal: %v", err)
	}
	if got, err := s.Records(ctx, d.ID, 3); err != nil || !reflect.DeepEqual(got, first.Records[:1]) {
		t.Fatalf("records after removal: %+v %v", got, err)
	}
	if old, err := s.Records(ctx, d.ID, 2); err != nil || len(old) != 3 {
		t.Fatalf("extended version changed: %+v %v", old, err)
	}
}

func TestDatasetVersionsAndDocumentRemoval(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir()
	store, err := datasets.New(datasets.Config{Root: path})
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := store.Create(ctx, "Harbor notes")
	if err != nil {
		t.Fatal(err)
	}
	first := documentAddition("source-a", "a", "When does the harbor open?", "What is the opening time?")
	second := documentAddition("source-b", "b", "At what time does the ferry leave?")
	invalid := first
	invalid.Source.SHA256 = "not-a-source-hash"
	if _, err := store.Add(ctx, dataset.ID, 1, invalid); !errors.Is(err, tmprl.ErrInvalidArgument) {
		t.Fatalf("invalid source hash: %v", err)
	}
	invalid = first
	invalid.PageEnd = 2
	if _, err := store.Add(ctx, dataset.ID, 1, invalid); !errors.Is(err, tmprl.ErrInvalidArgument) {
		t.Fatalf("unpaired page range: %v", err)
	}
	added, err := store.Add(ctx, dataset.ID, 1, first)
	if err != nil || added.Version != 2 || added.RecordCount != 2 {
		t.Fatalf("first addition: %+v, %v", added, err)
	}
	added, err = store.Add(ctx, dataset.ID, 2, second)
	if err != nil || added.Version != 3 || added.RecordCount != 3 {
		t.Fatalf("second addition: %+v, %v", added, err)
	}
	if _, err := store.Remove(ctx, dataset.ID, 2, first.PublicationID); !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("stale removal: %v", err)
	}
	removed, err := store.Remove(ctx, dataset.ID, 3, first.PublicationID)
	if err != nil || removed.Version != 4 || removed.RecordCount != 1 || len(removed.Documents) != 1 || removed.Documents[0].Name != "source-b.txt" {
		t.Fatalf("remove: %+v, %v", removed, err)
	}
	// Reopening the store proves persistence rather than an in-memory cache.
	store, err = datasets.New(datasets.Config{Root: path})
	if err != nil {
		t.Fatal(err)
	}
	current, err := store.Records(ctx, dataset.ID, 0)
	if err != nil || !reflect.DeepEqual(current, second.Records) {
		t.Fatalf("remaining records: %+v, %v", current, err)
	}
	previous, err := store.Records(ctx, dataset.ID, 3)
	if err != nil || !reflect.DeepEqual(previous, append(first.Records, second.Records...)) {
		t.Fatalf("historical records changed: %+v, %v", previous, err)
	}
	// Repeated publication after removal must acknowledge the old version, not resurrect the document.
	replayed, err := store.Add(ctx, dataset.ID, 1, first)
	if err != nil || replayed.Version != 2 {
		t.Fatalf("publication replay: %+v, %v", replayed, err)
	}
	latest, err := store.Get(ctx, dataset.ID, 0)
	if err != nil || latest.Version != 4 || latest.RecordCount != 1 || !reflect.DeepEqual(latest.Versions, []int{1, 2, 3, 4}) {
		t.Fatalf("latest: %+v, %v", latest, err)
	}
	first.Records[0].Prompt = "A conflicting change to accepted input?"
	if _, err := store.Add(ctx, dataset.ID, 1, first); !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("changed idempotency payload accepted: %v", err)
	}
	info, err := store.Inspect(ctx, dataset.ID, 4)
	if err != nil || !info.HasDocument(second.Source.SHA256, 0, 0) || info.HasDocument(second.Source.SHA256, 1, 2) || info.HasDocument(first.Source.SHA256, 0, 0) {
		t.Fatalf("HasDocument must match only a present source and exact page range: %+v, %v", info.Documents, err)
	}
	duplicate := documentAddition("duplicate", "b", "Another question about the ferry?")
	if _, err := store.Add(ctx, dataset.ID, 4, duplicate); !errors.Is(err, datasets.ErrDocumentExists) || !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("duplicate document accepted: %v", err)
	}
	duplicate.Source.SHA256 = strings.Repeat("c", 64)
	duplicate.Records[0].Prompt = second.Records[0].Prompt
	if _, err := store.Add(ctx, dataset.ID, 4, duplicate); !errors.Is(err, datasets.ErrQuestionsExist) || !errors.Is(err, datasets.ErrDatasetConflict) {
		t.Fatalf("all-repeated document accepted: %v", err)
	}
	// Repeats are compared case- and space-insensitively and skipped; new questions are saved.
	partial := documentAddition("partial", "d", "  at WHAT time does the ferry leave? ", "Where is the fuel dock?")
	saved, err := store.Add(ctx, dataset.ID, 4, partial)
	if err != nil || saved.Version != 5 || saved.RecordCount != 2 || saved.Documents[1].ID != partial.PublicationID || saved.Documents[1].RecordCount != 1 {
		t.Fatalf("partial repeat: %+v, %v", saved, err)
	}
	current, err = store.Records(ctx, dataset.ID, 5)
	if err != nil || len(current) != 2 || current[1].Prompt != "Where is the fuel dock?" {
		t.Fatalf("saved records after skipping a repeat: %+v, %v", current, err)
	}
	if replayed, err := store.Add(ctx, dataset.ID, 4, partial); err != nil || replayed.Version != 5 {
		t.Fatalf("replay of a partially skipped publication: %+v, %v", replayed, err)
	}
	listed, err := store.List(ctx)
	if err != nil || len(listed) != 1 || listed[0].RecordCount != 2 {
		t.Fatalf("list: %+v, %v", listed, err)
	}
}

// Distinct evaluation questions can share another document's training fact;
// questions leave when no supporting training record remains.
func TestDatasetEvaluationQuestionsFollowTheirRecords(t *testing.T) {
	ctx := t.Context()
	store, err := datasets.New(datasets.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := store.Create(ctx, "Harbor notes")
	if err != nil {
		t.Fatal(err)
	}
	fact := func(source, prompt, evidence string) training.Record {
		return training.Record{Prompt: prompt, Target: evidence, Evidence: evidence, FactID: training.FactID(evidence, evidence), SourceDocument: source}
	}
	first := documentAddition("source-a", "a")
	first.Records = []training.Record{fact("source-a", "When does the harbor open?", "The harbor opens at dawn.")}
	second := documentAddition("source-b", "b")
	question := fact("source-b", "At what hour does the harbor open?", "The harbor opens at dawn.")
	question.ValidationPrompt = true
	repeat := question
	repeat.Prompt = "What time is the harbor opened?"
	second.Records = []training.Record{fact("source-b", "When does the ferry leave?", "The ferry leaves at noon."), question, repeat}
	if _, err := store.Add(ctx, dataset.ID, 1, first); err != nil {
		t.Fatal(err)
	}
	added, err := store.Add(ctx, dataset.ID, 2, second)
	if err != nil || added.RecordCount != 4 {
		t.Fatalf("second document: %+v, %v", added, err)
	}
	if records, err := store.Records(ctx, dataset.ID, 3); err != nil || len(records) != 4 || records[2] != question || records[3] != repeat {
		t.Fatalf("distinct validation questions were discarded: %+v, %v", records, err)
	}
	removed, err := store.Remove(ctx, dataset.ID, 3, first.PublicationID)
	if err != nil || removed.RecordCount != 1 {
		t.Fatalf("removing the reworded record: %+v, %v", removed, err)
	}
	if records, err := store.Records(ctx, dataset.ID, 4); err != nil || len(records) != 1 || records[0].ValidationPrompt {
		t.Fatalf("question outlived its record: %+v, %v", records, err)
	}
	if _, err := store.Inspect(ctx, dataset.ID, 4); err != nil {
		t.Fatalf("filtered version failed its index check: %v", err)
	}
}

func TestDatasetConcurrentPublishers(t *testing.T) {
	path := t.TempDir()
	first, err := datasets.New(datasets.Config{Root: path})
	if err != nil {
		t.Fatal(err)
	}
	second, err := datasets.New(datasets.Config{Root: path})
	if err != nil {
		t.Fatal(err)
	}
	dataset, err := first.Create(t.Context(), "Concurrent notes")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	failures := make(chan error, 2)
	var group sync.WaitGroup
	for i, store := range []*datasets.Store{first, second} {
		group.Go(func() {
			<-start
			addition := documentAddition("source-a", "a", "When does the harbor open?")
			if i == 1 {
				addition = documentAddition("source-b", "b", "When does the ferry depart?")
			}
			_, err := store.Add(t.Context(), dataset.ID, 1, addition)
			failures <- err
		})
	}
	close(start)
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	latest, err := first.Get(t.Context(), dataset.ID, 0)
	if err != nil || latest.Version != 3 || latest.RecordCount != 2 || len(latest.Documents) != 2 {
		t.Fatalf("lost update: %+v, %v", latest, err)
	}
	if _, err := first.Get(t.Context(), "../outside", 0); !errors.Is(err, tmprl.ErrInvalidArgument) {
		t.Fatalf("unconfined identity accepted: %v", err)
	}
	if _, err := first.Get(t.Context(), dataset.ID, 42); !errors.Is(err, datasets.ErrDatasetNotFound) {
		t.Fatalf("missing version: %v", err)
	}
}

func TestGroupedDirectoriesPreserveLegacyAndRecover(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	legacy, err := datasets.New(datasets.Config{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	old, err := legacy.Create(ctx, "Old")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(root, old.ID, "1.json"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := datasets.New(datasets.Config{Root: root, GroupedDirectories: true})
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.CreateOperation(ctx, "dataset-grouped", "Harbor guide", "create/grouped", "digest")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first.StorageDirectory, "Harbor-guide-") || !strings.Contains(first.StorageDirectory, ":") || !filepath.IsLocal(first.StorageDirectory) || filepath.Base(first.StorageDirectory) != first.StorageDirectory {
		t.Fatalf("unsafe or unexpected directory: %q", first.StorageDirectory)
	}
	second, err := s.Create(ctx, "Harbor guide")
	if err != nil || second.StorageDirectory == first.StorageDirectory {
		t.Fatalf("collision: %+v %v", second, err)
	}
	unsafe, err := s.Create(ctx, "../../outside\\name")
	if err != nil || strings.ContainsAny(unsafe.StorageDirectory, "/\\") {
		t.Fatalf("unsafe name: %+v %v", unsafe, err)
	}
	info, err := s.Inspect(ctx, first.ID, 1)
	if err != nil || info.Path != filepath.ToSlash(filepath.Join(first.StorageDirectory, "1.json")) {
		t.Fatalf("inventory: %+v %v", info, err)
	}
	// Simulate the publication gap using only temporary data. Recovery must
	// reuse the allocated folder instead of giving one ID two directories.
	if err := os.Remove(filepath.Join(root, info.Path)); err != nil {
		t.Fatal(err)
	}
	recovered, err := s.CreateOperation(ctx, first.ID, first.Name, "create/grouped", "digest")
	if err != nil || recovered.StorageDirectory != first.StorageDirectory {
		t.Fatalf("recovery: %+v %v", recovered, err)
	}
	if err := s.DeleteVersions(ctx, first.ID, []int{1}); err != nil {
		t.Fatal(err)
	}
	continued, err := s.AddAt(ctx, first.ID, 1, documentAddition("new", "a", "When does the harbor open?"), 2)
	if err != nil || continued.StorageDirectory != first.StorageDirectory || continued.Version != 2 {
		t.Fatalf("continuation: %+v %v", continued, err)
	}
	list, err := s.List(ctx)
	if err != nil || len(list) != 4 {
		t.Fatalf("mixed inventory: %+v %v", list, err)
	}
	after, err := os.ReadFile(filepath.Join(root, old.ID, "1.json"))
	if err != nil || string(before) != string(after) {
		t.Fatalf("legacy snapshot changed: %v", err)
	}
	if directory, err := s.StorageDirectory(ctx, old.ID); err != nil || directory != "" {
		t.Fatalf("legacy mapping: %q %v", directory, err)
	}
	if _, err := s.StorageDirectory(ctx, "../outside"); !errors.Is(err, tmprl.ErrInvalidArgument) {
		t.Fatalf("traversal: %v", err)
	}
}
