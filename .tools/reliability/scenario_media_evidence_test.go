package main

import "testing"

func TestCachedImageSuffixEvidence(t *testing.T) {
	if !highValueEvent(map[string]any{"msg": "start-slot", "status": "tokenized-mrope-suffix"}) {
		t.Fatal("cached suffix event filtered out")
	}
	var summary runSummary
	summary.ServerEvidence.Available = true
	summary.ServerEvidence.ImageExecutions = []imageExecutionEvidence{
		{TraceID: "first", Tokens: 40, Execution: "mrope-suffix"},
		{TraceID: "second", Tokens: 800, Execution: "imc"},
	}
	summary.Scenarios = []scenarioResult{{
		Cell: "MoE/Hyb/1slot/IMC+/MTP+/img+", ExpectedModes: map[string]string{"imc": "on"},
		Details: map[string]any{"correctness_cycles": []mediaCorrectnessResult{
			{AppendedImage: completionResult{TraceID: "first"}},
			{AppendedImage: completionResult{TraceID: "second"}},
		}},
	}}
	annotateMediaExecutionEvidence(&summary)
	got := summary.Scenarios[0].Coverage
	if len(got) != 2 || got[0].Status != "exercised" || got[1].Status != "not exercised" {
		t.Fatalf("got %+v, want suffix evidence only for first append", got)
	}
}
