package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (r report) serverVersion() string {
	if len(r.ServerRevision) != 40 && len(r.ServerRevision) != 64 {
		return "unknown"
	}
	if _, err := hex.DecodeString(r.ServerRevision); err != nil {
		return "unknown"
	}
	return r.ServerRevision
}

type storedRun struct {
	path     string
	report   matrixReport
	started  time.Time
	promoted string
}

// Recognize finalized managed runs only; archives, symlinks and partial outputs
// are never eviction candidates. Timestamp names identify runs awaiting retention.
func savedRuns(parent string) ([]storedRun, error) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		return nil, err
	}
	var runs []storedRun
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		stamp, suffix, staged := strings.Cut(name, "-")
		_, stampErr := time.Parse("20060102T150405Z", stamp)
		_, suffixErr := strconv.ParseUint(suffix, 10, 64)
		if !(staged && stampErr == nil && suffixErr == nil) && !strings.HasPrefix(name, "new-") && !strings.HasPrefix(name, "release-") {
			continue
		}
		path := filepath.Join(parent, name)
		if info, err := os.Lstat(filepath.Join(path, "comparison-snapshot.json")); err == nil && info.Mode().IsRegular() {
			s, err := readSnapshot(path)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			started, err := time.Parse(time.RFC3339Nano, s.Summary.TestStartedAt)
			if err != nil {
				return nil, err
			}
			promoted, err := promotedRelease(path, s.Summary.ServerRevision)
			if err != nil {
				return nil, err
			}
			runs = append(runs, storedRun{path: path, report: matrixReport{Status: s.Summary.Status, ServerRevision: s.Summary.ServerRevision, TestStartedAt: s.Summary.TestStartedAt}, started: started, promoted: promoted})
			continue
		}
		complete := true
		for _, artifact := range []string{"summary.json", "events.ndjson", "tool.log"} {
			info, err := os.Lstat(filepath.Join(path, artifact))
			if err != nil || !info.Mode().IsRegular() {
				complete = false
				break
			}
		}
		if !complete {
			continue
		}
		data, err := os.ReadFile(filepath.Join(path, "summary.json"))
		if err != nil {
			return nil, err
		}
		var r matrixReport
		if json.Unmarshal(data, &r) != nil || (r.Status != "PASS" && r.Status != "FAIL" && r.Status != "INTERRUPTED") {
			continue
		}
		if len(r.Cells) == 0 {
			return nil, fmt.Errorf("%s: missing matrix cells; archive older artifacts and rerun quick-check", path)
		}
		started, err := time.Parse(time.RFC3339Nano, r.TestStartedAt)
		if err != nil {
			return nil, fmt.Errorf("%s: missing or invalid test timestamp: %w", path, err)
		}
		promoted, err := promotedRelease(path, r.ServerRevision)
		if err != nil {
			return nil, err
		}
		runs = append(runs, storedRun{path: path, report: r, started: started, promoted: promoted})
	}
	slices.SortFunc(runs, func(a, b storedRun) int {
		if order := b.started.Compare(a.started); order != 0 {
			return order
		}
		return strings.Compare(b.path, a.path)
	})
	return runs, nil
}

func releaseHistoryPath(parent, history string) string {
	if history != "" {
		return history
	}
	return filepath.Join(filepath.Dir(parent), "release-history-macos-metal.log")
}

func releaseHistoryMachine(s matrixSummary) string {
	host, _ := s.Machine["host"].(string)
	if s.BenchmarkIdentity != "" {
		host = s.BenchmarkIdentity
	}
	systemOS, _ := s.Machine["os"].(string)
	ram, vram := eventInt(s.Machine, "system_ram_bytes"), eventInt(s.Machine, "gpu_total_bytes")
	unified, knownUnified := s.Machine["unified_memory"].(bool)
	if host == "" || systemOS == "" || ram <= 0 || vram <= 0 || !knownUnified {
		return ""
	}
	text := strings.NewReplacer("\r", " ", "\n", " ").Replace
	gib := func(bytes int) string {
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(bytes)/(1<<30)), "0"), ".") + "GiB"
	}
	return fmt.Sprintf("machine: %s; os: %s; RAM: %s; VRAM: %s; unified memory: %t", text(host), text(systemOS), gib(ram), gib(vram), unified)
}

func releaseReferenceID(input matrixInput) (string, error) {
	references := make(map[string]normalizationReference)
	for id, cell := range input.cells {
		if cell.summary.Status != "NOT_RUN" {
			references[id] = cell.summary.ReferenceTokens
		}
	}
	// JSON sorts map keys; arrival order and repetitions cannot change this ID.
	data, err := json.Marshal(references)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])[:16], nil
}

func recordReleaseComparison(path, baselineTag, candidateTag string, a, b matrixInput, c matrixComparison) error {
	// The compact history has no diagnostics or room for two machine descriptions.
	// Keep mismatched/unknown machines in comparison.log only. Failed runs retain
	// their recorded verdicts and unavailable metrics rather than being certified.
	aMachine, bMachine := a.summary.Machine, b.summary.Machine
	if a.summary.BenchmarkIdentity != "" || b.summary.BenchmarkIdentity != "" {
		if a.summary.BenchmarkIdentity == "" || a.summary.BenchmarkIdentity != b.summary.BenchmarkIdentity {
			return nil
		}
		aMachine, bMachine = maps.Clone(aMachine), maps.Clone(bMachine)
		delete(aMachine, "host")
		delete(bMachine, "host")
	}
	machine := releaseHistoryMachine(b.summary)
	if !reflect.DeepEqual(aMachine, bMachine) || machine == "" {
		return nil
	}
	const title = "Release comparison: "
	const referenceIDLabel = "; reference ID: "
	var sections []string
	data, err := os.ReadFile(path)
	if err == nil {
		if !strings.HasPrefix(string(data), title) {
			return fmt.Errorf("release history: missing release comparison title")
		}
		sections = strings.Split(strings.TrimSpace(strings.TrimPrefix(string(data), title)), "\n\n"+title)
		for _, section := range sections {
			lines := strings.Split(section, "\n")
			if len(lines) < 6 || !strings.HasPrefix(lines[1], "machine: ") || !strings.HasPrefix(lines[2], "References updated: ") || !strings.Contains(lines[2], referenceIDLabel) || !strings.Contains(lines[4], "Baseline median [SD]") {
				return fmt.Errorf("release history: invalid comparison entry")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	text := strings.NewReplacer("\r", " ", "\n", " ").Replace
	referenceID, err := releaseReferenceID(b)
	if err != nil {
		return err
	}
	previousID := "unknown"
	for _, section := range sections {
		lines := strings.Split(section, "\n")
		if lines[1] == machine {
			_, previousID, _ = strings.Cut(lines[2], referenceIDLabel)
			break
		}
	}
	updated := "unknown"
	if previousID != "unknown" && previousID != referenceID {
		updated = "yes"
	} else if previousID == referenceID {
		updated = "no"
	}
	label := fmt.Sprintf("%s → %s", text(baselineTag), text(candidateTag))
	if baselineTag == "" {
		label = fmt.Sprintf("%s (starting baseline; tested commit %s)", text(candidateTag), text(b.summary.ServerRevision))
	}
	key := fmt.Sprintf("%s\n%s\n", label, machine)
	var entry strings.Builder
	entry.WriteString(key)
	fmt.Fprintf(&entry, "References updated: %s%s%s\n", updated, referenceIDLabel, referenceID)
	if err := c.writeTable(&entry); err != nil {
		return err
	}
	if c.Status != "PASS" {
		fmt.Fprintf(&entry, "\nSaved-run checks: baseline %s / candidate %s\n", a.summary.Status, b.summary.Status)
	}
	// One complete table per ordered release pair and machine. Move updated
	// entries to the top so the next comparison sees the latest reference ID.
	sections = slices.DeleteFunc(sections, func(section string) bool { return strings.HasPrefix(section, key) })
	sections = slices.Insert(sections, 0, strings.TrimSpace(entry.String()))
	data = []byte(title + strings.Join(sections, "\n\n"+title))
	f, err := os.CreateTemp(filepath.Dir(path), ".release-history-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(append(data, '\n'))
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func recordReleaseStart(path, release string, input matrixInput) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	c := compareMatrices("", "", input, input)
	for i := range c.Cells {
		for j := range c.Cells[i].Metrics {
			m := &c.Cells[i].Metrics[j]
			m.Baseline, m.Delta, m.Percent = nil, nil, nil
		}
	}
	return recordReleaseComparison(path, "", release, input, input, c)
}

// Keep only the latest finalized attempt and the explicitly promoted release.
// Neither PASS nor a Git tag implicitly rotates the release baseline.
func retainRuns(ctx context.Context, parent, current string) (string, error) {
	runs, err := savedRuns(parent)
	if err != nil {
		return current, err
	}
	var candidate, release storedRun
	for _, run := range runs {
		if run.path == current {
			candidate = run
		} else if strings.HasPrefix(filepath.Base(run.path), "release-") {
			if run.promoted == "" || release.path != "" {
				return current, fmt.Errorf("expected one explicitly promoted release baseline")
			}
			release = run
		}
	}
	if candidate.path == "" {
		return current, fmt.Errorf("current run is not finalized: %s", current)
	}
	label := candidate.report.serverVersion()
	if label != "unknown" {
		label = label[:7]
	}
	selected := []storedRun{candidate}
	names := []string{"new-" + label}
	if release.path != "" {
		selected = append(selected, release)
		names = append(names, "release-"+release.promoted)
	}
	for _, name := range names {
		path := filepath.Join(parent, name)
		if _, err := os.Lstat(path); err == nil && !slices.ContainsFunc(runs, func(run storedRun) bool { return run.path == path }) {
			return current, fmt.Errorf("refusing to replace unmanaged output %s", path)
		} else if err != nil && !os.IsNotExist(err) {
			return current, err
		}
	}
	// Stage retained directories before changing roles, so role swaps cannot
	// overwrite another retained run. On I/O errors leave staged evidence intact.
	// Once this short filesystem commit starts, finish it even on interruption.
	if err := ctx.Err(); err != nil {
		return current, err
	}
	staged, err := os.MkdirTemp(parent, ".retain-*")
	if err != nil {
		return current, err
	}
	for i, run := range selected {
		if err := os.Rename(run.path, filepath.Join(staged, names[i])); err != nil {
			return current, fmt.Errorf("retention failed; retained evidence under %s: %w", staged, err)
		}
	}
	for _, run := range runs {
		if !slices.ContainsFunc(selected, func(kept storedRun) bool { return kept.path == run.path }) {
			if err := os.RemoveAll(run.path); err != nil {
				return current, fmt.Errorf("retention failed; retained evidence under %s: %w", staged, err)
			}
		}
	}
	for _, name := range names {
		if err := os.Rename(filepath.Join(staged, name), filepath.Join(parent, name)); err != nil {
			return current, fmt.Errorf("retention failed; retained evidence under %s: %w", staged, err)
		}
	}
	return filepath.Join(parent, names[0]), os.Remove(staged)
}
