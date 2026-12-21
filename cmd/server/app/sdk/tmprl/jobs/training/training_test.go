package training_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets"
	datasetstore "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	job "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/extract"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/generate"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/preview"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/verify"
	optimization "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/moxiedb"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
	"github.com/stretchr/testify/mock"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/mocks"
	"go.temporal.io/sdk/temporal"
)

func TestEmptyDocumentFailure(t *testing.T) {
	const code = "preparation-empty-document"
	for _, test := range []struct {
		pages preparation.PreparationRequest
		want  string
	}{
		{preparation.PreparationRequest{}, "No readable content was found in this document. Upload a document containing readable text."},
		{preparation.PreparationRequest{PageStart: 2, PageEnd: 2}, "No readable content was found in the selected pages. Choose a different page range or select the entire document."},
	} {
		state := job.Describe(tmprl.Run[job.Request, job.Artifacts]{
			Status: tmprl.StatusFailed, Step: "extract", FailureTypes: []string{code},
			Request: job.Request{Prepare: &test.pages},
		})
		if state.FailureReason != code || len(state.FailureLog) != 1 || state.FailureLog[0].Message != test.want {
			t.Fatalf("got %q, %+v, want %q", state.FailureReason, state.FailureLog, test.want)
		}
	}
}

func TestFailureLog(t *testing.T) {
	stamp := time.Date(2026, 11, 18, 15, 26, 3, 0, time.UTC)
	for _, test := range []struct {
		kind string
		want string
	}{
		{"SyntaxError", "The structured response could not be read as valid JSON."},
		{"UnmarshalTypeError", "The structured response contained a value of the wrong type."},
		{"timeout:HEARTBEAT", "The worker stopped reporting progress before the heartbeat deadline."},
		{"timeout:START_TO_CLOSE", "The step exceeded its execution time limit."},
		{"preparation-extractor-unavailable", "The document conversion service (Docling) was unavailable."},
		{"preparation-verification-limit", "The preparation model could not finish checking one example within its response limit. Try another preparation model."},
		{"duplicateQuestion", "Generated record repeats an existing prompt."},
		{"training-records-insufficient", "The dataset has too few training records."},
		{"private-unknown-type", "An internal error stopped this step. Its recorded error has no public diagnostic category."},
	} {
		t.Run(test.kind, func(t *testing.T) {
			run := tmprl.Run[job.Request, job.Artifacts]{Status: tmprl.StatusFailed,
				Error: "private token /private/model.gguf SyntaxError timeout:HEARTBEAT", FailureTypes: []string{"wrapError", test.kind},
				Stages: []tmprl.StageState{{Name: "preparation", Steps: []tmprl.StepState{
					{Name: "extract", Status: tmprl.StatusCompleted, Attempt: 1, ClosedAt: stamp},
					{Name: "preview", Status: tmprl.StatusFailed, Attempt: 3, StartedAt: stamp.Add(time.Second), ClosedAt: stamp.Add(9 * time.Second)},
					{Name: "generate", Status: tmprl.StatusQueued},
				}}}}
			state := job.Describe(run)
			log := state.FailureLog
			if state.FailureDetails != run.Error {
				t.Fatalf("full error was not preserved: %q", state.FailureDetails)
			}
			if (test.kind == "preparation-verification-limit" || test.kind == "duplicateQuestion") && job.Describe(run).FailureReason != test.kind {
				t.Fatal("known failure was not exposed as a recognized failure reason")
			}
			if len(log) != 3 || log[0].Code != "step-completed" || log[0].Message != "Document extraction completed." || !log[0].Time.Equal(stamp) || log[1].Code != "step-started" || log[2].Step != "preview" || log[2].Attempt != 3 || !log[2].Time.Equal(stamp.Add(9*time.Second)) || log[2].Message != test.want {
				t.Fatalf("incorrect public failure log: %+v", log)
			}
			data, err := json.Marshal(log)
			if err != nil || strings.Contains(string(data), "private") || strings.Contains(string(data), "token") {
				t.Fatalf("unsafe log %s: %v", data, err)
			}
			for _, status := range []tmprl.Status{tmprl.StatusRunning, tmprl.StatusCompleted, tmprl.StatusStopped, optimization.StatusNeedsImprovement} {
				run.Status = status
				if details := job.Describe(run).FailureDetails; details != "" {
					t.Fatalf("%s exposed a terminal error: %q", status, details)
				}
				if log := job.Describe(run).FailureLog; len(log) != 0 {
					t.Fatalf("%s is not an execution failure: %+v", status, log)
				}
			}
		})
	}
	legacy := job.Describe(tmprl.Run[job.Request, job.Artifacts]{Status: tmprl.StatusFailed}).FailureLog
	if len(legacy) != 1 || legacy[0].Code != "unclassified-failure" || !legacy[0].Time.IsZero() || legacy[0].Attempt != 0 || legacy[0].Message != "The saved run does not contain a recoverable failure cause." {
		t.Fatalf("legacy evidence must not be invented: %+v", legacy)
	}
	fallback := job.Describe(tmprl.Run[job.Request, job.Artifacts]{Status: tmprl.StatusFailed,
		Stages: []tmprl.StageState{{Steps: []tmprl.StepState{{Name: "train", Status: tmprl.StatusFailed, LastError: "saved step error"}}}},
	})
	if fallback.FailureDetails != "saved step error" {
		t.Fatalf("missing step error fallback: %q", fallback.FailureDetails)
	}
}

type trainer struct {
	mode     string
	attempts atomic.Int32
}

func (t *trainer) Validate(ctx context.Context, _ optimization.TrainingJob) error {
	return ctx.Err()
}

func (t *trainer) Train(ctx context.Context, input optimization.TrainingJob, publish func(tmprl.Progress)) (optimization.TrainingCandidate, error) {
	if len(input.Dataset.Train) != 20 || len(input.Dataset.Validation) < optimization.MinimumValidationQuestions || len(input.Dataset.Test) != 0 {
		return optimization.TrainingCandidate{}, errors.New("incorrect optimization splits or protected test leakage")
	}
	if t.attempts.Add(1) == 1 && t.mode == "retry" {
		return optimization.TrainingCandidate{}, errors.New("temporary optimizer failure")
	}
	if t.mode == "fail" {
		return optimization.TrainingCandidate{}, temporal.NewNonRetryableApplicationError("invalid optimizer output", "invalid-step-output", nil)
	}
	path := filepath.Join(input.Workdir, "adapter.gguf")
	if err := os.WriteFile(path, []byte("controlled adapter"), 0o600); err != nil {
		return optimization.TrainingCandidate{}, err
	}
	publish(tmprl.Progress{Completed: 1, Total: 1})
	return optimization.TrainingCandidate{Path: path, BestEpoch: 1, TrainingLoss: 0.7, ValidationLoss: 0.8}, ctx.Err()
}

func (t *trainer) Predict(ctx context.Context, _ optimization.TrainingJob, adapter string, records []optimization.Record, _ func(int)) ([]string, error) {
	if len(records) < optimization.MinimumTestQuestions {
		return nil, errors.New("incorrect protected evaluation split")
	}
	// The base model answers half; an accepted adapter answers 75%, and a rejected
	// one does no better than the base model.
	correct := len(records) / 2
	if adapter != "" {
		data, err := os.ReadFile(adapter)
		if err != nil || string(data) != "controlled adapter" {
			return nil, fmt.Errorf("candidate content changed: %v", err)
		}
		if t.mode != "reject" {
			correct = (len(records)*3 + 3) / 4
		}
	}
	answers := make([]string, len(records))
	for i, record := range records {
		if !record.IndependentPrompt || record.ValidationPrompt {
			return nil, errors.New("evaluation used unprotected records")
		}
		answers[i] = "wrong"
		if i < correct {
			answers[i] = record.Target
		}
	}
	return answers, ctx.Err()
}

type completer struct {
	generationCalls *atomic.Int32
	excludedTarget  string
}

func (c completer) Complete(_ context.Context, r providers.CompletionRequest) (providers.Completion, error) {
	prompt := r.Messages[1].Content
	var output any
	switch {
	case strings.Contains(prompt, "[RECORD 1]"):
		outcomes := make(map[string]string)
		for i := range strings.Count(prompt, "[RECORD ") {
			outcomes[fmt.Sprintf("record_%d", i+1)] = "pass"
		}
		output = outcomes
	case strings.Contains(prompt, "Locked target:"):
		_, target, _ := strings.Cut(prompt, "Locked target: ")
		var index int
		if _, err := fmt.Sscanf(target, "Device %d", &index); err != nil {
			return providers.Completion{}, err
		}
		question := fmt.Sprintf("Which calibration code belongs to device %02d?", index)
		if strings.Contains(prompt, "Do not repeat: "+question) {
			question = fmt.Sprintf("For device %02d, what is its calibration code?", index)
		}
		output = map[string]string{"record_1": question}
	default:
		// Preview and one full batch succeed before a transient generation failure.
		if c.generationCalls != nil && c.generationCalls.Add(1) == 3 {
			return providers.Completion{}, errors.New("controlled generation interruption")
		}
		_, source, _ := strings.Cut(prompt, "SOURCE:\n")
		var rows []map[string]any
		for i, section := range strings.Split(source, "[EVIDENCE ")[1:] {
			_, target, ok := strings.Cut(section, "ANSWER SOURCES:\nTARGET 1: ")
			if !ok {
				return providers.Completion{}, errors.New("missing selectable focal target")
			}
			if strings.Contains(section, "[SAVED EXAMPLE]") {
				rows = append(rows, map[string]any{"reason": "none", "examples": []any{}, "evidence_id": i + 1})
				continue
			}
			if strings.TrimSpace(target) == c.excludedTarget {
				rows = append(rows, map[string]any{"reason": "no_supported_example", "examples": []any{}, "evidence_id": i + 1})
				continue
			}
			var index int
			if _, err := fmt.Sscanf(target, "Device %d", &index); err != nil {
				return providers.Completion{}, err
			}
			rows = append(rows, map[string]any{"reason": "none", "evidence_id": i + 1, "examples": []map[string]any{{"prompt": fmt.Sprintf("What calibration code applies to device %02d?", index), "answer_quote": strings.TrimSpace(target), "target_id": 0}}})
		}
		output = map[string]any{"decisions": rows}
	}
	data, err := json.Marshal(output)
	return providers.Completion{Content: string(data)}, err
}

// Exercise real preparation steps without a Temporal server, models or training.
func TestPreparationSourceContract(t *testing.T) {
	store, err := uploads.New(uploads.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	name, content := source(t, true)
	unsupported := "What happens next without a supplied answer?"
	file, err := store.Put(t.Context(), uploads.Input{Name: name}, strings.NewReader(content+"## Unsupported\n\n"+unsupported))
	if err != nil {
		t.Fatal(err)
	}
	workspace, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { workspace.Close() })
	completion := completer{excludedTarget: unsupported}
	input := preparation.StepContext{Workspace: workspace, Preparation: &preparation.PreparationContext{
		Input: preparation.PreparationInput{Kind: preparation.PreparationFull, Request: preparation.PreparationRequest{
			DatasetID: file.ID, Model: "controlled", Goal: preparation.GoalQuestionAnswer, PreviewRecords: 3,
		}},
		Source: file, OpenSource: func(ctx context.Context) (io.ReadCloser, error) { return store.Open(ctx, file.ID) }, Completer: completion,
	}}
	if _, err := (extract.Step{}).Execute(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	sample, err := (preview.Step{}).Execute(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	input.Artifacts = sample.Artifacts
	if sample.Artifacts.Preview == nil || len(sample.Artifacts.Preview.Preview) != 3 || sample.Artifacts.Preview.TrainingReady {
		t.Fatalf("incorrect isolated Preview: %+v", sample.Artifacts)
	}
	review := preparation.Review{Records: slices.Clone(sample.Artifacts.Preview.Preview)}
	review.Records[0].Target = "Device 00 uses calibration code C00."
	payload, err := json.Marshal(review)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := preview.ValidateReview(input.Preparation.Input.Request, sample.Artifacts.Preview, payload)
	if err != nil {
		t.Fatal(err)
	}
	input.Review, input.ReviewID = &accepted, "approved-review"
	generated, err := (generate.Step{}).Execute(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	if generated.Artifacts.Preparation != nil {
		t.Fatal("Generate published a dataset before Verify")
	}
	for _, path := range []string{"dataset.jsonl", "result.json"} {
		if _, err := workspace.ReadFile(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("premature publication of %s: %v", path, err)
		}
	}
	// A rejected batch must still block full publication under the unchanged policy.
	input.Preparation.Completer = preparationCompleter(func(context.Context, providers.CompletionRequest) (providers.Completion, error) {
		return providers.Completion{Content: `{"record_1":"grounding","record_2":"pass","record_3":"pass"}`}, nil
	})
	if _, err := (verify.Step{}).Execute(t.Context(), input); err == nil || !strings.Contains(err.Error(), "grounding") {
		t.Fatalf("full Preparation must reject the failed reviewed example: %v", err)
	}
	if _, err := workspace.ReadFile("dataset.jsonl"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed Verify published records: %v", err)
	}
	input.Preparation.Completer = completion
	verified, err := (verify.Step{}).Execute(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	result := verified.Artifacts.Preparation
	if result == nil || result.RecordCount != 44 || !result.TrainingReady || len(result.Exclusions) != 1 || result.Exclusions[0] != (preparation.SourceExclusion{Reference: "markdown:line:83", Reason: "model abstained: no_supported_example"}) {
		t.Fatalf("incorrect result/exclusion accounting: %+v", result)
	}
	recordFile, err := workspace.Open("dataset.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	records, readErr := optimization.ReadRecords(t.Context(), recordFile)
	if err := errors.Join(readErr, recordFile.Close()); err != nil {
		t.Fatal(err)
	}
	if len(records) != 44 || !slices.Equal(records[:3], accepted.Records) || records[0].Evidence != sample.Artifacts.Preview.Preview[0].Evidence {
		t.Fatal("reviewed records, local evidence or dataset count changed")
	}
	data, err := workspace.ReadFile("dataset-report.json")
	var report struct {
		Result preparation.PreparationResult `json:"result"`
	}
	if err != nil || json.Unmarshal(data, &report) != nil || !reflect.DeepEqual(report.Result.Exclusions, result.Exclusions) {
		t.Fatalf("exclusions did not reach the saved report: %s, %v", data, err)
	}
}

type preparationCompleter func(context.Context, providers.CompletionRequest) (providers.Completion, error)

func (f preparationCompleter) Complete(ctx context.Context, request providers.CompletionRequest) (providers.Completion, error) {
	return f(ctx, request)
}

func source(t *testing.T, document bool) (string, string) {
	t.Helper()
	var data strings.Builder
	for i := range 20 {
		if document {
			fmt.Fprintf(&data, "## Device %02d\n\nDevice %02d has calibration code C%02d.\n\n", i, i, i)
			continue
		}
		for variant := range 3 {
			r := optimization.Record{Prompt: fmt.Sprintf("Device %02d question variant %d?", i, variant), Target: fmt.Sprintf("Code-%02d", i), Evidence: fmt.Sprintf("Device %02d has Code-%02d.", i, i), FactID: fmt.Sprintf("fact-%02d", i), ValidationPrompt: variant == 1, IndependentPrompt: variant == 2}
			if err := json.NewEncoder(&data).Encode(r); err != nil {
				t.Fatal(err)
			}
		}
	}
	if document {
		return "source.md", data.String()
	}
	return "source.jsonl", data.String()
}

func TestPreparationCompletesInitialVersion(t *testing.T) {
	for _, mode := range []string{"file-only", "database"} {
		t.Run(mode, func(t *testing.T) {
			var db *moxiedb.DB
			if mode == "database" {
				db, _ = newCatalogDatabase(t)
			}
			env := newTestEnvironment(t)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			files, err := uploads.New(uploads.Config{Root: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			name, text := source(t, true)
			upload, err := files.Put(ctx, uploads.Input{Name: name}, strings.NewReader(text))
			if err != nil {
				t.Fatal(err)
			}
			j, err := job.New(env.Client, job.Config{TaskQueue: env.TaskQueue, Uploads: files, MoxieDB: db, StorageRoot: t.TempDir(), Trainer: &trainer{}, Completer: completer{}})
			if err != nil {
				t.Fatal(err)
			}
			service := datasets.New(datasets.Config{Files: j.Datasets(), Job: j, DB: db})
			if err := service.Initialize(ctx); err != nil {
				t.Fatal(err)
			}
			d, err := service.Create(ctx, "First preparation")
			if err != nil {
				t.Fatal(err)
			}
			worker := j.Jobs().NewWorker()
			if err := worker.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(worker.Stop)
			run, err := service.StartRun(ctx, job.Request{PreparationOnly: true, Prepare: &preparation.PreparationRequest{DatasetID: upload.ID, Model: "generator", Goal: preparation.GoalQuestionAnswer, MaxQuestions: 5, TargetDatasetID: d.ID, BaseVersion: 1}})
			if err != nil {
				t.Fatal(err)
			}
			waiting := waitForCheckpoint(t, ctx, j, run.Execution, "preview-review")
			for i, action := range []string{"pause", "resume", "pause", "resume"} {
				if _, err := service.PreparationControl(ctx, run.Execution, tmprl.ControlRequest{RequestID: fmt.Sprintf("initial-%d", i), Action: action, ExpectedRevision: int64(i)}); err != nil {
					t.Fatalf("%s: %v", action, err)
				}
			}
			if head, err := service.Get(ctx, d.ID, 1); err != nil || !head.InitialVersion || head.RecordCount != 0 {
				t.Fatalf("preview/control published records: %+v %v", head, err)
			}
			payload, err := json.Marshal(preparation.Review{Records: waiting.Artifacts.Preview.Preview})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := service.ContinuePreview(ctx, run.Execution, tmprl.Decision{CheckpointID: waiting.Checkpoint.ID, SubmissionID: "accept-initial", Payload: payload}); err != nil {
				t.Fatal(err)
			}
			completed, err := j.Jobs().Wait(ctx, run.Execution)
			if err != nil {
				t.Fatal(err)
			}
			prepared := completed.Artifacts.Preparation
			if completed.Status != tmprl.StatusCompleted || prepared == nil || prepared.SavedVersion != 1 || prepared.SavedRecordCount != 5 {
				t.Fatalf("first result: %+v", completed)
			}
			head, err := service.Get(ctx, d.ID, 0)
			if err != nil || head.Version != 1 || head.InitialVersion || len(head.Versions) != 1 || head.RecordCount != 5 {
				t.Fatalf("first saved dataset: %+v %v", head, err)
			}
		})
	}
}

func TestPreparationOnlySavedDataset(t *testing.T) {
	testPreparationOnlySavedDataset(t, nil)
}

// The caller supplies a freshly initialized, isolated SQL schema. This test
// never creates/migrates an application database or uses the local live stack.
func TestPreparationOnlySavedDatasetSQL(t *testing.T) {
	connection := os.Getenv("MOXIEDB_JOB_TEST_URL")
	if connection == "" {
		t.Skip("set MOXIEDB_JOB_TEST_URL to a fresh isolated catalog")
	}
	db, err := moxiedb.Open(t.Context(), connection, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.CheckSchema(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.ListDatasets(t.Context()); err != nil || len(rows) != 0 {
		t.Fatal("SQL preparation test requires an empty isolated catalog")
	}
	// Fail the first catalog commit after the verified preparation file exists.
	// Sequences survive rollback, so the activity's real retry can recover it.
	setup, err := sql.Open("pgx", connection)
	if err != nil {
		t.Fatal(err)
	}
	defer setup.Close()
	_, err = setup.ExecContext(t.Context(), `
CREATE SEQUENCE preparation_receipt_fault;
CREATE FUNCTION preparation_receipt_fault() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF nextval('preparation_receipt_fault') = 1 THEN RAISE EXCEPTION 'injected catalog receipt failure'; END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER preparation_receipt_fault BEFORE INSERT ON dataset_versions
FOR EACH ROW WHEN (NEW.version = 2) EXECUTE FUNCTION preparation_receipt_fault();`)
	if err != nil {
		t.Fatal(err)
	}
	testPreparationOnlySavedDataset(t, db)
}

func testPreparationOnlySavedDataset(t *testing.T, db *moxiedb.DB) {
	t.Helper()
	env := newTestEnvironment(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	storage, err := uploads.New(uploads.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	name, content := source(t, true)
	upload, err := storage.Put(ctx, uploads.Input{Name: name}, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	compute := &trainer{}
	j, err := job.New(env.Client, job.Config{TaskQueue: env.TaskQueue, Uploads: storage, MoxieDB: db, StorageRoot: t.TempDir(), Trainer: compute, Completer: completer{}, Log: env.Log})
	if err != nil {
		t.Fatal(err)
	}
	service := datasets.New(datasets.Config{Files: j.Datasets(), Job: j, DB: db})
	if err := service.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	destination, err := service.Create(ctx, "Device manual")
	if err != nil {
		t.Fatal(err)
	}
	// Preserve an unrelated existing contribution throughout preparation.
	original := optimization.Record{Prompt: "When does the harbor open?", Target: "Dawn.", Evidence: "The harbor opens at dawn.", SourceDocument: "old-upload", FactID: "harbor-opening"}
	destination, err = service.Add(ctx, destination.ID, destination.Version, datasetstore.Addition{
		PublicationID: "old-run", Source: uploads.File{ID: "old-upload", Name: "harbor.txt", SHA256: strings.Repeat("a", 64)}, Records: []optimization.Record{original},
	})
	if err != nil {
		t.Fatal(err)
	}
	worker := j.Jobs().NewWorker()
	if err := worker.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Stop)
	run, err := service.StartRun(ctx, job.Request{PreparationOnly: true, Prepare: &preparation.PreparationRequest{
		DatasetID: upload.ID, Model: "generator", Goal: preparation.GoalQuestionAnswer, MaxQuestions: 5,
		TargetDatasetID: destination.ID, BaseVersion: destination.Version,
	}})
	if err != nil {
		t.Fatal(err)
	}
	waiting := waitForCheckpoint(t, ctx, j, run.Execution, "preview-review")
	payload, err := json.Marshal(preparation.Review{Records: waiting.Artifacts.Preview.Preview})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ContinuePreview(ctx, run.Execution, tmprl.Decision{CheckpointID: waiting.Checkpoint.ID, SubmissionID: "review", Payload: payload}); err != nil {
		t.Fatal(err)
	}
	result, err := j.Jobs().Wait(ctx, run.Execution)
	if err != nil {
		t.Fatal(err)
	}
	prepared := result.Artifacts.Preparation
	if result.Status != tmprl.StatusCompleted || len(result.Stages) != 1 || compute.attempts.Load() != 0 || prepared == nil || prepared.RecordCount != 5 || prepared.SavedRecordCount != 6 || prepared.SavedVersion != 2 {
		t.Fatalf("preparation-only did not complete/save independently: %+v", result)
	}
	state, err := service.GetRun(ctx, run.Execution)
	if err != nil || !state.DatasetAvailable || state.DatasetRecordCount != 6 || state.PreparedDatasetID != destination.ID || state.PreparedDatasetVersion != 2 || state.TrainingReady || state.AdapterAvailable || state.EvaluationAvailable {
		t.Fatalf("saved dataset state must describe the combined version, not just five new records: %+v, %v", state, err)
	}
	file, err := service.OpenPreparedDataset(ctx, run.Execution)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	records, err := optimization.ReadRecords(ctx, file)
	if err != nil || len(records) != 6 || records[0] != original {
		t.Fatalf("combined download lost original records or cap: %+v, %v", records, err)
	}
	if db != nil {
		if _, err := service.Remove(ctx, destination.ID, 2, "old-run"); err != nil {
			t.Fatal(err)
		}
		file, err := service.OpenPreparedDataset(ctx, run.Execution)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := optimization.ReadRecords(ctx, file)
		file.Close()
		if err != nil || len(rows) != 6 || rows[0] != original {
			t.Fatalf("job download selected newer head instead of exact output: %+v %v", rows, err)
		}
		path := filepath.Join(j.Datasets().Path(), destination.ID, "2.json")
		if err := os.Rename(path, path+".missing"); err != nil {
			t.Fatal(err)
		}
		if file, err := service.OpenPreparedDataset(ctx, run.Execution); err == nil {
			file.Close()
			t.Fatal("missing exact output silently fell back to another file")
		}
		if err := os.Rename(path+".missing", path); err != nil {
			t.Fatal(err)
		}
		versions, err := db.ListVersions(ctx, destination.ID)
		if err != nil || len(versions) != 3 {
			t.Fatalf("activity retry duplicated publication or history disappeared: %+v %v", versions, err)
		}
	}
	assertSteps(t, env, run.Execution, []string{"preparation/extract", "preparation/preview", "preparation/generate", "preparation/verify"})

	// Each overlap scenario gets its own dataset with the original six records.
	// A successful replacement must not change another scenario's starting point.
	prepare := func(t *testing.T, destination datasetstore.Dataset, content string, limit int) (tmprl.Run[job.Request, job.Artifacts], datasets.State) {
		t.Helper()
		head, err := j.Datasets().Get(ctx, destination.ID, 0)
		if err != nil {
			t.Fatal(err)
		}
		file, err := storage.Put(ctx, uploads.Input{Name: name}, strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		started, err := service.StartRun(ctx, job.Request{PreparationOnly: true, Prepare: &preparation.PreparationRequest{
			DatasetID: file.ID, Model: "generator", Goal: preparation.GoalQuestionAnswer, MaxQuestions: limit,
			TargetDatasetID: destination.ID, BaseVersion: head.Version,
		}})
		if err != nil {
			t.Fatal(err)
		}
		waiting := waitForCheckpoint(t, ctx, j, started.Execution, "preview-review")
		payload, err := json.Marshal(preparation.Review{Records: waiting.Artifacts.Preview.Preview})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ContinuePreview(ctx, started.Execution, tmprl.Decision{CheckpointID: waiting.Checkpoint.ID, SubmissionID: "review", Payload: payload}); err != nil {
			t.Fatal(err)
		}
		// Wait reports a failed run as an error; read its closed state instead.
		if _, err := j.Jobs().Wait(ctx, started.Execution); err != nil {
			t.Log(err)
		}
		closed, err := j.Jobs().Get(ctx, started.Execution)
		if err != nil {
			t.Fatal(err)
		}
		state, err := service.GetRun(ctx, started.Execution)
		if err != nil {
			t.Fatal(err)
		}
		return closed, state
	}
	head, err := j.Datasets().Get(ctx, destination.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.StartRun(ctx, job.Request{PreparationOnly: true, Prepare: &preparation.PreparationRequest{
		DatasetID: upload.ID, Model: "generator", Goal: preparation.GoalQuestionAnswer, MaxQuestions: 5,
		TargetDatasetID: destination.ID, BaseVersion: head.Version,
	}}); !errors.Is(err, datasetstore.ErrDocumentExists) {
		t.Fatalf("a document already in the dataset must be rejected at start: %v", err)
	}
	var exhausted strings.Builder
	for _, record := range records[1:] {
		fmt.Fprintf(&exhausted, "## Covered device\n\n%s\n\n", record.Target)
	}
	for _, tc := range []struct {
		name    string
		content string
		limit   int
		added   int
		skipped int
	}{
		{"replace all initial duplicates", content + "\n", 5, 5, 5},
		// With five slots after preview, the midpoints differ from the
		// original two (devices 05 and 15). Only the three previews overlap.
		{"replace partial overlap", content + "\n\n", 8, 8, 3},
		{"no unused facts", exhausted.String(), 5, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			destination, err := service.Create(ctx, tc.name)
			if err != nil {
				t.Fatal(err)
			}
			destination, err = service.Add(ctx, destination.ID, destination.Version, datasetstore.Addition{
				PublicationID: destination.ID + "/old", Source: uploads.File{ID: "old-upload", Name: "harbor.txt", SHA256: strings.Repeat("a", 64)}, Records: records[:1],
			})
			if err != nil {
				t.Fatal(err)
			}
			destination, err = service.Add(ctx, destination.ID, destination.Version, datasetstore.Addition{
				PublicationID: destination.ID + "/first", Source: upload, Records: records[1:],
			})
			if err != nil {
				t.Fatal(err)
			}
			repeated, state := prepare(t, destination, tc.content, tc.limit)
			head, err := service.Get(ctx, destination.ID, 0)
			if err != nil {
				t.Fatal(err)
			}
			saved, err := j.Datasets().Records(ctx, destination.ID, head.Version)
			if err != nil || len(saved) != 6+tc.added || !slices.Equal(saved[:6], records) {
				t.Fatalf("overlap changed original records or saved the wrong contribution: %+v %v", saved, err)
			}
			if tc.added == 0 {
				if repeated.Status != tmprl.StatusFailed || state.FailureReason != "dataset-questions-exist" || head.Version != destination.Version {
					t.Fatalf("exhausted duplicates must fail without publishing: status %s reason %q version %d", repeated.Status, state.FailureReason, head.Version)
				}
				if db != nil {
					// Keep coverage of the sanitized, persisted all-duplicate failure.
					rows, _, err := service.ListRuns(ctx, datasets.RunFilter{PageSize: 50, Mode: "preparation"})
					if err != nil {
						t.Fatal(err)
					}
					i := slices.IndexFunc(rows, func(r datasets.State) bool { return r.Execution == repeated.Execution })
					if i < 0 || rows[i].FailureReason != "dataset-questions-exist" || rows[i].Error != "" || rows[i].FailureTypes != nil {
						t.Fatalf("catalog failure: %+v", rows)
					}
					log := rows[i].FailureLog
					if len(log) == 0 || log[len(log)-1].Code != "dataset-questions-exist" || log[len(log)-1].Message != "Every generated question already exists in the dataset." {
						t.Fatalf("catalog lost the failure log: %+v", log)
					}
				}
				return
			}
			prepared := repeated.Artifacts.Preparation
			if repeated.Status != tmprl.StatusCompleted || prepared == nil || prepared.SavedRecordCount != 6+tc.added || prepared.SavedVersion != destination.Version+1 || head.Version != prepared.SavedVersion || state.FailureReason != "" || state.DatasetRecordCount != len(saved) {
				t.Fatalf("overlap did not replace the missing contribution: %+v state %+v", prepared, state)
			}
			if prepared.SavedSkippedRecords != tc.skipped || state.SkippedRecordCount != tc.skipped || optimization.ValidateRecords(saved) != nil {
				t.Fatalf("duplicates were not excluded and counted: %+v, %+v", prepared, saved)
			}
			for _, record := range saved[6:] {
				if record.SourceDocument != repeated.Request.Prepare.DatasetID || !strings.Contains(tc.content, record.Target) || !strings.Contains(record.Evidence, record.Target) || record.ValidationPrompt || record.IndependentPrompt {
					t.Fatalf("replacement changed provenance, evidence or record kind: %+v", record)
				}
			}
			file, err := service.OpenPreparedDataset(ctx, repeated.Execution)
			if err != nil {
				t.Fatal(err)
			}
			download, err := optimization.ReadRecords(ctx, file)
			file.Close()
			if err != nil || !slices.Equal(download, saved) {
				t.Fatalf("download differs from the saved version: %+v %v", download, err)
			}
		})
	}
}

func waitForCheckpoint(t *testing.T, ctx context.Context, j *job.Job, e tmprl.Execution, name string) tmprl.Run[job.Request, job.Artifacts] {
	t.Helper()
	for {
		run, err := j.Jobs().Get(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		if run.Checkpoint != nil && run.Checkpoint.Name == name {
			return run
		}
		if run.Status.Terminal() {
			t.Fatalf("closed before %s: %+v", name, run)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", name, ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// This exercises production submission, runner, and concrete steps on Temporal.
// Only model computation is substituted; no model is loaded or trained.
func TestTrainingJob(t *testing.T) {
	for _, test := range []struct {
		name     string
		document bool
		saved    bool
		mode     string
		status   tmprl.Status
	}{
		{name: "document-to-published-adapter", document: true, status: tmprl.StatusCompleted},
		{name: "saved-dataset-version", saved: true, status: tmprl.StatusCompleted},
		{name: "document-with-generation-retry", document: true, mode: "generation-retry", status: tmprl.StatusCompleted},
		{name: "prepared-input-with-retry", mode: "retry", status: tmprl.StatusCompleted},
		{name: "evaluation-rejected", mode: "reject", status: optimization.StatusNeedsImprovement},
		{name: "permanent-training-failure", mode: "fail", status: tmprl.StatusFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := newTestEnvironment(t)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			name, data := source(t, test.document)
			// Generated datasets can exceed the upload limit and live in a separate root.
			uploadRoot := t.TempDir()
			storage, err := uploads.New(uploads.Config{Root: uploadRoot, MaximumBytes: int64(len(data))})
			if err != nil {
				t.Fatal(err)
			}
			dataset, err := storage.Put(ctx, uploads.Input{Name: name}, strings.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			model := filepath.Join(t.TempDir(), "model.gguf")
			if err := os.WriteFile(model, []byte("controlled model"), 0o600); err != nil {
				t.Fatal(err)
			}
			compute := &trainer{mode: test.mode}
			completion := completer{}
			if test.mode == "generation-retry" {
				completion.generationCalls = new(atomic.Int32)
			}
			trainingJob, err := job.New(env.Client, job.Config{TaskQueue: env.TaskQueue, Uploads: storage, StorageRoot: t.TempDir(), Models: map[string]string{"gemma": model}, Trainer: compute, Completer: completion, Log: env.Log})
			if err != nil {
				t.Fatal(err)
			}
			service := datasets.New(datasets.Config{Files: trainingJob.Datasets(), Job: trainingJob})
			request := job.Request{Model: "gemma", DatasetID: dataset.ID}
			if test.document {
				request.DatasetID = ""
				request.Prepare = &preparation.PreparationRequest{DatasetID: dataset.ID, Model: "generator", Goal: preparation.GoalQuestionAnswer}
			}
			var saved datasetstore.Dataset
			if test.saved {
				records, err := optimization.ReadRecords(ctx, strings.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				for i := range records {
					records[i].SourceDocument = dataset.ID
				}
				saved, err = service.Create(ctx, "Device records")
				if err != nil {
					t.Fatal(err)
				}
				request = job.Request{Model: "gemma", SavedDataset: &job.SavedDataset{ID: saved.ID, Version: saved.Version}}
				if _, err := trainingJob.Start(ctx, request); !errors.Is(err, tmprl.ErrInvalidArgument) {
					t.Fatalf("version not ready for training: got %v, want invalid argument", err)
				}
				saved, err = service.Add(ctx, saved.ID, saved.Version, datasetstore.Addition{PublicationID: "import", Source: dataset, Records: records})
				if err != nil {
					t.Fatal(err)
				}
				if saved.Version != 1 {
					t.Fatalf("first import: got version %d, want 1", saved.Version)
				}
				// Training reads the saved version, never the upload it came from.
				if err := os.Remove(filepath.Join(uploadRoot, "uploads", dataset.ID, "source"+dataset.Format)); err != nil {
					t.Fatal(err)
				}
				missing := job.Request{Model: "gemma", SavedDataset: &job.SavedDataset{ID: saved.ID, Version: saved.Version + 1}}
				if _, err := trainingJob.Start(ctx, missing); !errors.Is(err, datasetstore.ErrDatasetNotFound) {
					t.Fatalf("missing dataset version: got %v, want not found", err)
				}
			}
			run, err := trainingJob.Start(ctx, request)
			if err != nil {
				t.Fatal(err)
			}
			wantTraining := optimization.Training{MaximumEpochs: 10, BatchSize: 2, LearningRate: 0.0002, Seed: 3407, LoRARank: 8, LoRAAlpha: 8}
			if run.Request.Training != wantTraining {
				t.Fatalf("default training parameters: got %+v, want %+v", run.Request.Training, wantTraining)
			}
			if _, err := trainingJob.Evaluation(ctx, run.Execution); !errors.Is(err, tmprl.ErrInvalidArgument) {
				t.Fatalf("queued evaluation: got %v, want artifact unavailable", err)
			}
			if adapter, err := trainingJob.OpenAdapter(ctx, run.Execution); adapter != nil || !errors.Is(err, tmprl.ErrInvalidArgument) {
				t.Fatalf("queued adapter: got %v, %v, want artifact unavailable", adapter, err)
			}
			request.ID = run.WorkflowID
			if _, err := trainingJob.Start(ctx, request); err == nil {
				t.Fatal("duplicate submission: got success, want already started")
			} else if _, ok := errors.AsType[*serviceerror.WorkflowExecutionAlreadyStarted](err); !ok || !errors.Is(err, job.ErrAlreadyExists) {
				t.Fatalf("duplicate submission: got %v, want application conflict with original cause", err)
			}
			// Mutating the returned snapshot cannot change durable execution input.
			run.Definition.Stages[0].Name = "mutated"
			workers := trainingJob.Workers()
			for _, w := range workers {
				if err := w.Start(); err != nil {
					t.Fatal(err)
				}
			}
			stopWorker := sync.OnceFunc(func() {
				for _, w := range workers {
					w.Stop()
				}
			})
			t.Cleanup(stopWorker)
			var reviewDecision, trainingDecision tmprl.Decision
			if test.document {
				waiting := waitForCheckpoint(t, ctx, trainingJob, run.Execution, "preview-review")
				if waiting.Stage != "preparation" || waiting.Step != "preview" || waiting.Status != tmprl.StatusWaiting || waiting.Artifacts.Preview == nil || len(waiting.Artifacts.Preview.Preview) != 3 || waiting.Artifacts.Preview.TrainingReady || waiting.Artifacts.Preparation != nil || compute.attempts.Load() != 0 {
					t.Fatalf("preview boundary: %+v", waiting)
				}
				assertSteps(t, env, run.Execution, []string{"preparation/extract", "preparation/preview"})
				review := preparation.Review{Records: slices.Clone(waiting.Artifacts.Preview.Preview)}
				review.Records[0].Prompt = "Which calibration code is assigned to device 00?"
				review.Records[0].Target = "Device 00 uses corrected calibration code C00."
				payload, err := json.Marshal(review)
				if err != nil {
					t.Fatal(err)
				}
				decision := tmprl.Decision{CheckpointID: waiting.Checkpoint.ID, SubmissionID: "review-1", Payload: payload}
				reviewDecision = decision
				trainingDecision = tmprl.Decision{CheckpointID: run.RunID + "/preparation//start-training", SubmissionID: "train-1"}
				if _, err := trainingJob.StartTraining(ctx, run.Execution, trainingDecision); !errors.Is(err, tmprl.ErrInvalidArgument) {
					t.Fatalf("premature Training: %v", err)
				}
				for _, invalid := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`{"records":[]}`), json.RawMessage(`{"records":[],"unexpected":true}`), json.RawMessage(`{} {}`)} {
					bad := decision
					bad.Payload = invalid
					if _, err := trainingJob.ContinuePreview(ctx, run.Execution, bad); !errors.Is(err, tmprl.ErrInvalidArgument) {
						t.Fatalf("invalid review accepted: %s, %v", invalid, err)
					}
				}
				bad := decision
				bad.CheckpointID += "-stale"
				if _, err := trainingJob.ContinuePreview(ctx, run.Execution, bad); !errors.Is(err, tmprl.ErrInvalidArgument) {
					t.Fatalf("stale review: %v", err)
				}
				if err := trainingJob.Jobs().Pause(ctx, run.Execution); err != nil {
					t.Fatal(err)
				}
				var live tmprl.Run[job.Request, job.Artifacts]
				if err := tmprl.Query(ctx, env.Client, run.Execution, "training-state", &live); err != nil {
					t.Fatal(err)
				}
				receipt, err := trainingJob.ContinuePreview(ctx, run.Execution, decision)
				if err != nil {
					t.Fatal(err)
				}
				retry, err := trainingJob.ContinuePreview(ctx, run.Execution, decision)
				if err != nil || !reflect.DeepEqual(receipt, retry) {
					t.Fatalf("review retry: %+v, %v", retry, err)
				}
				bad = decision
				bad.SubmissionID = "conflicting-review"
				if _, err := trainingJob.ContinuePreview(ctx, run.Execution, bad); !errors.Is(err, tmprl.ErrInvalidArgument) {
					t.Fatalf("review conflict: %v", err)
				}
				live = tmprl.Run[job.Request, job.Artifacts]{}
				if err := tmprl.Query(ctx, env.Client, run.Execution, "training-state", &live); err != nil {
					t.Fatal(err)
				}
				if live.Status != tmprl.StatusPaused || live.Checkpoint != nil || len(live.Decisions) != 1 || live.Request.Prepare.PreviewRecords != 0 || len(live.Request.Prepare.ReviewedRecords) != 0 {
					t.Fatalf("accepted review changed request or bypassed pause: %+v", live)
				}
				if err := trainingJob.Jobs().Resume(ctx, run.Execution); err != nil {
					t.Fatal(err)
				}
				prepared := waitForCheckpoint(t, ctx, trainingJob, run.Execution, "start-training")
				if prepared.Artifacts.Preparation == nil || !prepared.Artifacts.Preparation.TrainingReady || prepared.Artifacts.Preparation.RecordCount != 44 || prepared.Stages[0].Status != tmprl.StatusCompleted || !prepared.Stages[1].StartedAt.IsZero() || compute.attempts.Load() != 0 {
					t.Fatalf("preparation did not finish independently: %+v", prepared)
				}
				file, err := os.Open(prepared.Artifacts.Preparation.RecordsPath)
				if err != nil {
					t.Fatal(err)
				}
				records, readErr := optimization.ReadRecords(ctx, file)
				if err := errors.Join(readErr, file.Close()); err != nil {
					t.Fatal(err)
				}
				var accepted preparation.Review
				if err := json.Unmarshal(receipt.Payload, &accepted); err != nil {
					t.Fatal(err)
				}
				if len(records) != 44 || !slices.Equal(records[:3], accepted.Records) {
					t.Fatalf("review edits lost or duplicated: %+v", records)
				}
				assertSteps(t, env, run.Execution, []string{"preparation/extract", "preparation/preview", "preparation/generate", "preparation/verify"})
				if _, err := trainingJob.ContinuePreview(ctx, run.Execution, decision); err != nil {
					t.Fatal(err)
				}
				still := waitForCheckpoint(t, ctx, trainingJob, run.Execution, "start-training")
				if still.Checkpoint.ID != prepared.Checkpoint.ID {
					t.Fatal("review retry released Training")
				}
				badStart := trainingDecision
				badStart.Payload = json.RawMessage(`{}`)
				if _, err := trainingJob.StartTraining(ctx, run.Execution, badStart); !errors.Is(err, tmprl.ErrInvalidArgument) {
					t.Fatalf("unexpected Training payload: %v", err)
				}
				if _, err := trainingJob.StartTraining(ctx, run.Execution, trainingDecision); err != nil {
					t.Fatal(err)
				}
				if _, err := trainingJob.StartTraining(ctx, run.Execution, trainingDecision); err != nil {
					t.Fatal(err)
				}
			}
			result, err := trainingJob.Jobs().Wait(ctx, run.Execution)
			if (err != nil) != (test.mode == "fail") {
				t.Fatalf("Wait: got %v, want failure=%v", err, test.mode == "fail")
			}
			if err != nil {
				result, err = trainingJob.Jobs().Get(ctx, run.Execution)
				if err != nil {
					t.Fatal(err)
				}
			}
			if result.Status != test.status || result.Artifacts.Training.Dataset == "" || result.SessionAttempt != 1 || result.Definition.Stages[0].Name == "mutated" {
				t.Fatalf("result: got %+v, want status=%s with locked dataset and one reservation", result, test.status)
			}
			if test.mode == "generation-retry" && result.Stages[0].Steps[2].Attempt != 2 {
				t.Fatalf("Generate did not recover from the interrupted batch: %+v", result.Stages[0])
			}
			wantAttempts := int32(1)
			if test.mode == "retry" {
				wantAttempts = 2
			}
			if got := compute.attempts.Load(); got != wantAttempts {
				t.Fatalf("training attempts: got %d, want %d", got, wantAttempts)
			}
			// Endpoint reads must still work when no worker is available.
			stopWorker()
			polled, err := service.GetRun(ctx, run.Execution)
			if err != nil || polled.Status != test.status || !reflect.DeepEqual(polled.Artifacts, result.Artifacts) {
				t.Fatalf("workerless polling: got %+v, %v, want terminal result artifacts", polled, err)
			}
			if polled.EvaluationAvailable != (test.mode != "fail") || polled.AdapterAvailable != (test.mode != "fail") || polled.DatasetAvailable != test.document || polled.TrainingReady != test.document {
				t.Fatalf("application output readiness: %+v", polled)
			}
			if test.mode != "fail" {
				report, err := trainingJob.Evaluation(ctx, run.Execution)
				if err != nil || report.Total < optimization.MinimumTestQuestions || report.Accepted != (test.status == tmprl.StatusCompleted) {
					t.Fatalf("evaluation: got %+v, %v", report, err)
				}
			}
			adapter, err := trainingJob.OpenAdapter(ctx, run.Execution)
			if test.mode != "fail" {
				if err != nil {
					t.Fatal(err)
				}
				data, readErr := io.ReadAll(adapter)
				if err := errors.Join(readErr, adapter.Close()); err != nil || string(data) != "controlled adapter" {
					t.Fatalf("adapter: got %q, %v", data, err)
				}
			} else if !errors.Is(err, tmprl.ErrInvalidArgument) {
				t.Fatalf("unpublished adapter: got %v, want invalid argument", err)
			}
			wantSteps := []string{"training/split", "training/train"}
			if test.mode != "fail" {
				wantSteps = append(wantSteps, "training/evaluate")
			}
			if test.mode != "fail" {
				wantSteps = append(wantSteps, "training/publish")
			}
			if test.document {
				wantSteps = append([]string{"preparation/extract", "preparation/preview", "preparation/generate", "preparation/verify"}, wantSteps...)
				if result.Artifacts.Preparation == nil || result.Artifacts.Preparation.RecordCount != 44 {
					t.Fatalf("preparation: got %+v, want 50 records", result.Artifacts.Preparation)
				}
				if len(result.Decisions) != 2 {
					t.Fatalf("lost receipts: %+v", result.Decisions)
				}
				if _, err := trainingJob.ContinuePreview(ctx, run.Execution, reviewDecision); err != nil {
					t.Fatal(err)
				}
				if _, err := trainingJob.StartTraining(ctx, run.Execution, trainingDecision); err != nil {
					t.Fatal(err)
				}
				trainingDecision.SubmissionID = "another-start"
				if _, err := trainingJob.StartTraining(ctx, run.Execution, trainingDecision); !errors.Is(err, tmprl.ErrInvalidArgument) {
					t.Fatalf("conflicting Training authorization: %v", err)
				}
			}
			assertSteps(t, env, run.Execution, wantSteps)
			// Visibility is eventually consistent. Follow every opaque page token,
			// including empty filtered pages, rather than assuming an empty page ends it.
			ticker := time.NewTicker(50 * time.Millisecond)
			defer ticker.Stop()
			found := false
			for !found {
				var next []byte
				for {
					page, token, err := service.ListRuns(ctx, datasets.RunFilter{PageSize: 100, NextPageToken: next, Statuses: []tmprl.Status{test.status}})
					if err != nil {
						t.Fatal(err)
					}
					for _, listed := range page {
						if listed.Status != test.status {
							t.Fatalf("filtered list: got %s, want %s", listed.Status, test.status)
						}
						if listed.Execution == run.Execution {
							found = true
							if listed.EvaluationAvailable != (test.mode != "fail") || listed.AdapterAvailable != (test.mode != "fail") || listed.DatasetAvailable != test.document || listed.TrainingReady != test.document {
								t.Fatalf("listed application output readiness: %+v", listed)
							}
							if listed.ClosedAt.IsZero() || !reflect.DeepEqual(listed.Artifacts, result.Artifacts) {
								t.Fatalf("listed run: got %+v, want closed run with result artifacts", listed)
							}
							if test.saved && (listed.Mode != "training" || listed.TargetDatasetID != saved.ID) {
								t.Fatalf("saved-dataset run must list as training for its dataset: mode %q target %q", listed.Mode, listed.TargetDatasetID)
							}
						}
					}
					if len(token) == 0 || found {
						break
					}
					next = token
				}
				if !found {
					select {
					case <-ctx.Done():
						t.Fatalf("listing completed run: %v", ctx.Err())
					case <-ticker.C:
					}
				}
			}
		})
	}
}

func assertSteps(t *testing.T, env *Environment, execution tmprl.Execution, want []string) {
	t.Helper()
	it := env.Client.GetWorkflowHistory(t.Context(), execution.WorkflowID, execution.RunID, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
	var got []string
	queue := ""
	for it.HasNext() {
		event, err := it.Next()
		if err != nil {
			t.Fatal(err)
		}
		scheduled := event.GetActivityTaskScheduledEventAttributes()
		if scheduled.GetActivityType().GetName() != "moxie.training.Step" {
			continue
		}
		var request tmprl.StepRequest[job.Request, job.Artifacts]
		if err := converter.GetDefaultDataConverter().FromPayloads(scheduled.GetInput(), &request); err != nil {
			t.Fatal(err)
		}
		got = append(got, request.Stage+"/"+request.Step)
		if queue != "" && scheduled.GetTaskQueue().GetName() != queue {
			t.Fatal("steps were not assigned to the same worker session")
		}
		queue = scheduled.GetTaskQueue().GetName()
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("steps: got %v, want %v", got, want)
	}
}

func TestRejectInvalidRequests(t *testing.T) {
	storage, err := uploads.New(uploads.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// No client expectations: invalid submissions must not contact Temporal.
	trainingJob, err := job.New(mocks.NewClient(t), job.Config{Uploads: storage, StorageRoot: t.TempDir(), Models: map[string]string{"gemma": "model.gguf"}, Trainer: &trainer{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		input job.Request
	}{
		{name: "missing-source", input: job.Request{Model: "gemma"}},
		{name: "two-sources", input: job.Request{Model: "gemma", DatasetID: "dataset", Prepare: &preparation.PreparationRequest{}}},
		{name: "unapproved-model", input: job.Request{Model: "other", DatasetID: "dataset"}},
		{name: "oversized-id", input: job.Request{ID: strings.Repeat("x", 201), Model: "gemma", DatasetID: "dataset"}},
		{name: "nonfinite-rate", input: job.Request{Model: "gemma", DatasetID: "dataset", Training: optimization.Training{MaximumEpochs: 2, BatchSize: 3, LearningRate: math.NaN()}}},
		{name: "negative-seed", input: job.Request{Model: "gemma", DatasetID: "dataset", Training: optimization.Training{MaximumEpochs: 2, BatchSize: 3, LearningRate: 0.001, Seed: -1}}},
		{name: "missing-completer", input: job.Request{Model: "gemma", Prepare: &preparation.PreparationRequest{}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := trainingJob.Start(t.Context(), test.input); !errors.Is(err, tmprl.ErrInvalidArgument) {
				t.Fatalf("Start: got %v, want invalid argument", err)
			}
		})
	}
}

func TestPreparedJSONLDataset(t *testing.T) {
	var source strings.Builder
	for i := range 60 {
		row := optimization.Record{Prompt: fmt.Sprintf("Question %03d?", i), Target: fmt.Sprintf("Answer %03d.", i), Evidence: fmt.Sprintf("Source passage %03d supports this answer and preserves its provenance.", i)}
		if err := json.NewEncoder(&source).Encode(row); err != nil {
			t.Fatal(err)
		}
	}
	for _, test := range []struct {
		name, data string
		accepted   bool
	}{
		{name: "prepared.jsonl", data: source.String(), accepted: true},
		{name: "unsupported.txt", data: source.String()},
		{name: "invalid.jsonl", data: "not JSON"},
		{name: "missing.jsonl", data: `{"prompt":"Question?","target":"Answer."}` + "\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertPreparedDataset(t, test.name, test.data, test.accepted)
		})
	}
}

func TestDatasetReadinessBoundaries(t *testing.T) {
	for _, test := range []struct {
		name                                         string
		facts, variants                              int
		approvedVariants                             int
		sharedEvidence, approved, factMode, accepted bool
	}{
		// Datasets that cannot hold back evaluation records still train on 20 or
		// more training records, without comparing the adapter with the base model.
		{name: "distinct-evidence", facts: 50, variants: 1, accepted: true},
		{name: "normalized-shared-evidence", facts: 50, variants: 1, sharedEvidence: true, accepted: true},
		{name: "all-approved-training-only", facts: 50, variants: 1, approved: true, accepted: true},
		{name: "training-boundary", facts: 20, variants: 1, approved: true, accepted: true},
		{name: "too-few-training-records", facts: 19, variants: 1, approved: true},
		{name: "fact-boundary", facts: 30, variants: 5, factMode: true, accepted: true},
		{name: "fact-too-few-facts", facts: 29, variants: 5, factMode: true, accepted: true},
		{name: "fact-too-few-variants", facts: 30, variants: 4, factMode: true, accepted: true},
		{name: "fact-all-approved", facts: 30, variants: 5, factMode: true, approved: true, accepted: true},
		{name: "fact-mixed-approved", facts: 30, variants: 5, factMode: true, approvedVariants: 3, accepted: true},
		{name: "fact-insufficient-unapproved", facts: 30, variants: 5, factMode: true, approvedVariants: 4, accepted: true},
		{name: "fact-too-few-records", facts: 3, variants: 6, factMode: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var source strings.Builder
			for fact := range test.facts {
				for variant := range test.variants {
					r := optimization.Record{Prompt: fmt.Sprintf("Question %d variant %d?", fact, variant), Target: "yes", Evidence: fmt.Sprintf("Evidence %d says yes.", fact), UserApproved: test.approved || variant < test.approvedVariants}
					if test.sharedEvidence {
						r.Evidence = "Shared evidence says yes."
						if fact%2 == 0 {
							r.Evidence = " SHARED  evidence\n says yes. "
						}
					}
					if test.factMode {
						r.FactID = fmt.Sprintf("fact-%d", fact)
					}
					if err := json.NewEncoder(&source).Encode(r); err != nil {
						t.Fatal(err)
					}
				}
			}
			assertPreparedDataset(t, "records.jsonl", source.String(), test.accepted)
		})
	}
}

func TestDatasetFactContractValidation(t *testing.T) {
	var records []optimization.Record
	for i := range 20 {
		r := optimization.Record{Prompt: fmt.Sprintf("Training question %02d?", i), Target: fmt.Sprintf("Answer %02d.", i), Evidence: fmt.Sprintf("Evidence for fact %02d.", i), FactID: fmt.Sprintf("fact-%02d", i)}
		records = append(records, r)
	}
	for i := range 8 {
		r := records[i]
		r.Prompt = fmt.Sprintf("Validation question %02d?", i)
		r.ValidationPrompt = true
		records = append(records, r)
	}
	for i := range 16 {
		r := records[i]
		r.Prompt = fmt.Sprintf("Independent question %02d?", i)
		r.IndependentPrompt = true
		records = append(records, r)
	}
	encode := func(rows []optimization.Record) string {
		var data strings.Builder
		for _, r := range rows {
			if err := json.NewEncoder(&data).Encode(r); err != nil {
				t.Fatal(err)
			}
		}
		return data.String()
	}
	valid := encode(records)
	t.Run("valid", func(t *testing.T) {
		assertPreparedDataset(t, "facts.jsonl", valid, true)
	})
	allowed := slices.Clone(records)
	allowed[20].Evidence = "  " + strings.ToUpper(allowed[0].Evidence) + "\n"
	allowed[20].Target = "  " + strings.ToUpper(allowed[0].Target) + "\n"
	for i := range allowed {
		if allowed[i].FactID == "fact-01" {
			allowed[i].Evidence = allowed[0].Evidence // Same evidence, different target is different knowledge.
		}
	}
	// Incomplete evaluation does not block training; available questions remain separate.
	t.Run("missing-validation", func(t *testing.T) {
		assertPreparedDataset(t, "missing-validation.jsonl", encode(append(slices.Clone(records[:20]), records[21:]...)), true)
	})
	t.Run("missing-test", func(t *testing.T) {
		assertPreparedDataset(t, "missing-test.jsonl", encode(records[:len(records)-1]), true)
	})
	t.Run("normalized-facts", func(t *testing.T) {
		assertPreparedDataset(t, "normalized-facts.jsonl", encode(allowed), true)
	})
	for name, change := range map[string]func([]optimization.Record) []optimization.Record{
		"duplicate-prompt": func(rows []optimization.Record) []optimization.Record { rows[20].Prompt = rows[0].Prompt; return rows },
		"conflicting-fact": func(rows []optimization.Record) []optimization.Record {
			rows[20].Target = "Different answer."
			return rows
		},
		"duplicate-knowledge": func(rows []optimization.Record) []optimization.Record {
			for i := range rows {
				if rows[i].FactID == "fact-01" {
					rows[i].Evidence = "  " + strings.ToUpper(rows[0].Evidence) + "\n"
					rows[i].Target = "  " + strings.ToUpper(rows[0].Target) + "\n"
				}
			}
			return rows
		},
		"approved-evaluation": func(rows []optimization.Record) []optimization.Record { rows[20].UserApproved = true; return rows },
		"mixed-fact-mode":     func(rows []optimization.Record) []optimization.Record { rows[0].FactID = ""; return rows },
		"too-few-training":    func(rows []optimization.Record) []optimization.Record { return rows[1:] },
	} {
		t.Run(name, func(t *testing.T) {
			assertPreparedDataset(t, name+".jsonl", encode(change(slices.Clone(records))), false)
		})
	}
	first, rest, _ := strings.Cut(valid, "\n")
	for name, invalid := range map[string]string{
		"blank-line":     valid + "\n",
		"trailing-value": first + " {}\n" + rest,
		"unknown-field":  strings.Replace(valid, `"prompt":`, `"unknown":true,"prompt":`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			assertPreparedDataset(t, "invalid.jsonl", invalid, false)
		})
	}
}

// assertPreparedDataset tests training policy after a content-agnostic upload.
// Accepted datasets reach submission, but never execute a workflow or trainer.
func assertPreparedDataset(t *testing.T, name, data string, accepted bool) {
	t.Helper()
	store, err := uploads.New(uploads.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	file, err := store.Put(t.Context(), uploads.Input{Name: name}, strings.NewReader(data))
	if err != nil {
		t.Fatalf("Put: got %v, want successful upload", err)
	}
	c := mocks.NewClient(t)
	compute := &trainer{}
	trainingJob, err := job.New(c, job.Config{Uploads: store, StorageRoot: t.TempDir(), Models: map[string]string{"gemma": "model.gguf"}, Trainer: compute})
	if err != nil {
		t.Fatal(err)
	}
	wantErr := tmprl.ErrInvalidArgument
	if accepted {
		wantErr = errors.New("submission reached Temporal")
		c.On("ExecuteWorkflow", mock.Anything, mock.Anything, "moxie.training.Job", mock.Anything).Return(nil, wantErr).Once()
	}
	_, err = trainingJob.Start(t.Context(), job.Request{Model: "gemma", DatasetID: file.ID})
	if !errors.Is(err, wantErr) {
		t.Errorf("Start: got %v, want %v", err, wantErr)
	}
	if !accepted {
		c.AssertNotCalled(t, "ExecuteWorkflow", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	}
	if got := compute.attempts.Load(); got != 0 {
		t.Errorf("training attempts: got %d, want 0", got)
	}
}

// A preparation holds its worker for its whole run, including review. Training
// has its own worker, so it runs beside the preparation instead of waiting.
func TestTrainingBesidePreparation(t *testing.T) {
	env := newTestEnvironment(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	storage, err := uploads.New(uploads.Config{Root: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(model, []byte("controlled model"), 0o600); err != nil {
		t.Fatal(err)
	}
	j, err := job.New(env.Client, job.Config{TaskQueue: env.TaskQueue, Uploads: storage, StorageRoot: t.TempDir(), Models: map[string]string{"gemma": model}, Trainer: &trainer{}, Completer: completer{}, Log: env.Log})
	if err != nil {
		t.Fatal(err)
	}
	service := datasets.New(datasets.Config{Files: j.Datasets(), Job: j})
	name, data := source(t, false)
	file, err := storage.Put(ctx, uploads.Input{Name: name}, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	records, err := optimization.ReadRecords(ctx, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for i := range records {
		records[i].SourceDocument = file.ID
	}
	saved, err := service.Create(ctx, "Device records")
	if err != nil {
		t.Fatal(err)
	}
	saved, err = service.Add(ctx, saved.ID, saved.Version, datasetstore.Addition{PublicationID: "import", Source: file, Records: records})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range j.Workers() {
		if err := w.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(w.Stop)
	}
	name, content := source(t, true)
	document, err := storage.Put(ctx, uploads.Input{Name: name}, strings.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	preparing, err := j.Start(ctx, job.Request{PreparationOnly: true, Prepare: &preparation.PreparationRequest{DatasetID: document.ID, Model: "generator", Goal: preparation.GoalQuestionAnswer, MaxQuestions: 5}})
	if err != nil {
		t.Fatal(err)
	}
	waitForCheckpoint(t, ctx, j, preparing.Execution, "preview-review")
	training, err := j.Start(ctx, job.Request{Model: "gemma", SavedDataset: &job.SavedDataset{ID: saved.ID, Version: saved.Version}})
	if err != nil {
		t.Fatal(err)
	}
	result, err := j.Jobs().Wait(ctx, training.Execution)
	if err != nil || result.Status != tmprl.StatusCompleted {
		t.Fatalf("training beside a waiting preparation: %v, %+v", err, result)
	}
}
