package main

import (
	"fmt"
	"strings"
)

// Only implemented cells belong here. Adding a workload also adds its explicit
// NOT_RUN entry to reports made with a subset of the matrix selected.
var matrixCells = []struct {
	id         string
	images     bool
	targetOnly bool
	noCache    bool
	twoSlots   bool
}{
	{"MoE/1s/IMC+/MTP+/img-", false, false, false, false},
	{"MoE/1s/IMC+/MTP+/img+", true, false, false, false},
	{"MoE/1s/IMC+/MTP-/img-", false, true, false, false},
	{"MoE/1s/IMC+/MTP-/img+", true, true, false, false},
	{"MoE/1s/IMC-/MTP+/img-", false, false, true, false},
	{"MoE/1s/IMC-/MTP+/img+", true, false, true, false},
	{"MoE/1s/IMC-/MTP-/img-", false, true, true, false},
	{"MoE/1s/IMC-/MTP-/img+", true, true, true, false},
	{"MoE/2s/IMC+/MTP+/img-", false, false, false, true},
	{"MoE/2s/IMC+/MTP+/img+", true, false, false, true},
	{"MoE/2s/IMC+/MTP-/img-", false, true, false, true},
	{"MoE/2s/IMC+/MTP-/img+", true, true, false, true},
	{"MoE/2s/IMC-/MTP+/img-", false, false, true, true},
	{"MoE/2s/IMC-/MTP+/img+", true, false, true, true},
	{"MoE/2s/IMC-/MTP-/img-", false, true, true, true},
	{"MoE/2s/IMC-/MTP-/img+", true, true, true, true},
	{"Dense/1s/IMC+/MTP+/img-", false, false, false, false},
	{"Dense/1s/IMC+/MTP+/img+", true, false, false, false},
	{"Dense/1s/IMC+/MTP-/img-", false, true, false, false},
	{"Dense/1s/IMC+/MTP-/img+", true, true, false, false},
	{"Dense/1s/IMC-/MTP+/img-", false, false, true, false},
	{"Dense/1s/IMC-/MTP+/img+", true, false, true, false},
	{"Dense/1s/IMC-/MTP-/img-", false, true, true, false},
	{"Dense/1s/IMC-/MTP-/img+", true, true, true, false},
	{"Dense/2s/IMC+/MTP+/img-", false, false, false, true},
	{"Dense/2s/IMC+/MTP+/img+", true, false, false, true},
	{"Dense/2s/IMC+/MTP-/img-", false, true, false, true},
	{"Dense/2s/IMC+/MTP-/img+", true, true, false, true},
	{"Dense/2s/IMC-/MTP+/img-", false, false, true, true},
	{"Dense/2s/IMC-/MTP+/img+", true, false, true, true},
	{"Dense/2s/IMC-/MTP-/img-", false, true, true, true},
	{"Dense/2s/IMC-/MTP-/img+", true, true, true, true},
	{"Inkling-UD/1s/IMC+/DFlash2+/img-", false, false, false, false},
	{"Inkling-UD/1s/IMC+/DSpark+/img-", false, false, false, false},
	{"Inkling-UD/1s/IMC+/Draft-/img-", false, true, false, false},
	{"Inkling-UD/1s/IMC-/DFlash2+/img-", false, false, true, false},
	{"Inkling-UD/1s/IMC-/DSpark+/img-", false, false, true, false},
	{"Inkling-UD/1s/IMC-/Draft-/img-", false, true, true, false},
	{"Inkling-UD/2s/IMC+/DFlash2+/img-", false, false, false, true},
	{"Inkling-UD/2s/IMC+/DSpark+/img-", false, false, false, true},
	{"Inkling-UD/2s/IMC+/Draft-/img-", false, true, false, true},
	{"Inkling-UD/2s/IMC-/DFlash2+/img-", false, false, true, true},
	{"Inkling-UD/2s/IMC-/DSpark+/img-", false, false, true, true},
	{"Inkling-UD/2s/IMC-/Draft-/img-", false, true, true, true},
	{"Qwen4/1s/IMC+/MTP+/img-", false, false, false, false},
	{"Qwen4/1s/IMC+/MTP+/img+", true, false, false, false},
	{"Qwen4/1s/IMC+/MTP-/img-", false, true, false, false},
	{"Qwen4/1s/IMC+/MTP-/img+", true, true, false, false},
	{"Qwen4/1s/IMC-/MTP+/img-", false, false, true, false},
	{"Qwen4/1s/IMC-/MTP+/img+", true, false, true, false},
	{"Qwen4/1s/IMC-/MTP-/img-", false, true, true, false},
	{"Qwen4/1s/IMC-/MTP-/img+", true, true, true, false},
	{"Qwen4/2s/IMC+/MTP+/img-", false, false, false, true},
	{"Qwen4/2s/IMC+/MTP+/img+", true, false, false, true},
	{"Qwen4/2s/IMC+/MTP-/img-", false, true, false, true},
	{"Qwen4/2s/IMC+/MTP-/img+", true, true, false, true},
	{"Qwen4/2s/IMC-/MTP+/img-", false, false, true, true},
	{"Qwen4/2s/IMC-/MTP+/img+", true, false, true, true},
	{"Qwen4/2s/IMC-/MTP-/img-", false, true, true, true},
	{"Qwen4/2s/IMC-/MTP-/img+", true, true, true, true},
}

func (r report) isQwen4() bool {
	return strings.HasPrefix(r.ID, "Qwen4/")
}

func (r report) isDense() bool {
	return strings.HasPrefix(r.ID, "Dense/")
}

func (r report) isInkling() bool {
	return strings.HasPrefix(r.ID, "Inkling/") || strings.HasPrefix(r.ID, "Inkling-UD/")
}

func (r report) draftMethod() string {
	if r.isInkling() {
		// Saved DSpark captures keep their original identity and interpretation.
		if strings.Contains(r.ID, "/DFlash2") {
			return "DFlash2"
		}
		if strings.Contains(r.ID, "/Draft-") {
			return "Draft"
		}
		return "DSpark"
	}
	return "MTP"
}

// outputBudget leaves room for Inkling's reasoning even at minimum effort.
// Existing MTP workload limits stay unchanged.
func (r report) outputBudget(defaultBudget int) int {
	if r.isInkling() {
		return 2048
	}
	return defaultBudget
}

func selectedCells(selection []string) (map[string]bool, error) {
	selected := make(map[string]bool)
	for _, cell := range matrixCells {
		if len(selection) == 0 {
			selected[cell.id] = true
		}
	}
	for _, id := range selection {
		found := false
		for _, cell := range matrixCells {
			if cell.id == id {
				selected[id], found = true, true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown cell %q; repeat -cell with an implemented ID, such as %s; omit -cell to run all implemented cells", id, matrixCells[0].id)
		}
	}
	return selected, nil
}

func (r report) phases() []string {
	if r.TwoSlots {
		return []string{"cold", "replay", "fresh-session", "append", "peer-append", "survivor", "cancel", "recovery"}
	}
	return []string{"cold", "replay", "append", "fresh-session", "cancel", "recovery"}
}

type matrixReport struct {
	Status           string   `json:"status"`
	ServerRevision   string   `json:"server_revision"`
	ServerCommitTime string   `json:"server_commit_time"`
	ReleaseTag       string   `json:"release_tag,omitempty"`
	TestStartedAt    string   `json:"test_started_at"`
	Findings         []string `json:"findings"`
	Cells            []report `json:"cells"`
}

type matrixSummary struct {
	BenchmarkIdentity string         `json:"benchmark_identity,omitempty"`
	Machine           map[string]any `json:"machine"`
	ServerVersion     string         `json:"server_version"`
	ServerRevision    string         `json:"server_revision"`
	ServerCommitTime  string         `json:"server_commit_time"`
	ReleaseTag        string         `json:"release_tag,omitempty"`
	TestStartedAt     string         `json:"test_started_at"`
	InstalledLibrary  any            `json:"installed_library"`
	Status            string         `json:"status"`
	Findings          []string       `json:"findings"`
	Cells             []runSummary   `json:"cells"`
}

func (r matrixReport) serverVersion() string {
	return (report{ServerRevision: r.ServerRevision}).serverVersion()
}

func (r matrixReport) summary() matrixSummary {
	s := matrixSummary{
		ServerVersion: r.serverVersion(), ServerRevision: r.ServerRevision,
		ServerCommitTime: r.ServerCommitTime, ReleaseTag: r.ReleaseTag,
		TestStartedAt: r.TestStartedAt, Status: r.Status,
		Findings: append([]string{}, r.Findings...), Cells: []runSummary{},
	}
	for _, cell := range r.Cells {
		cs := cell.summary()
		if s.Machine == nil && cell.Status != "NOT_RUN" {
			s.Machine, s.InstalledLibrary = cs.Machine, cs.InstalledLibrary
			s.BenchmarkIdentity = cs.BenchmarkIdentity
		}
		s.Cells = append(s.Cells, cs)
	}
	return s
}

func (r matrixReport) logSummary() string {
	version := r.serverVersion()
	if version != "unknown" {
		version = version[:7]
	}
	if r.ReleaseTag != "" {
		version += " (release " + r.ReleaseTag + ")"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Quick-check: %s\nTested commit: %s from %s\nTest started: %s\n", r.Status, version, r.ServerCommitTime, r.TestStartedAt)
	for _, cell := range r.Cells {
		if cell.Status == "NOT_RUN" {
			fmt.Fprintf(&b, "Cell: %s | NOT_RUN\n", cell.ID)
			continue
		}
		b.WriteString(cell.logSummary())
	}
	if len(r.Findings) > 0 {
		fmt.Fprintln(&b, "Details: summary.json (run findings)")
	}
	return b.String()
}
