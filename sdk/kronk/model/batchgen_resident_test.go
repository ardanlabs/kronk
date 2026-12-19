package model

import (
	"context"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestResidentSidecarBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name       string
		draft      drafter
		checkpoint bool
	}{
		{name: "dspark", draft: &dsparkDrafter{}, checkpoint: true},
		{name: "dflash2", draft: &dflash2Drafter{}, checkpoint: true},
		{name: "mtp", draft: &mtpDrafter{}, checkpoint: true},
		{name: "separate-mtp", draft: &separateMTPDrafter{}, checkpoint: true},
		{name: "shared-mtp", draft: &sharedMTPDrafter{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := batchEngine{model: &Model{draft: tt.draft}}
			if _, ok := tt.draft.(draftKVExternalizer); ok != tt.checkpoint {
				t.Errorf("independent checkpoint capability: got %t, want %t", ok, tt.checkpoint)
			}
			for _, boundary := range []struct {
				name       string
				tokens     []llama.Token
				checkpoint llama.Pos
				readOnly   bool
				want       int
				reason     string
			}{
				{name: "continuation", tokens: []llama.Token{11, 22, 33, 44}, checkpoint: 2, want: 3, reason: "prefix-match"},
				{name: "divergent prefix", tokens: []llama.Token{11, 22, 99, 44}, checkpoint: 2, reason: "unsupported-rewind"},
				{name: "shorter prefix", tokens: []llama.Token{11, 22, 44}, checkpoint: 2, reason: "unsupported-rewind"},
				{name: "better checkpoint", tokens: []llama.Token{11, 22, 33, 44}, checkpoint: 4, reason: "checkpoint-covers-more"},
				{name: "read-only", tokens: []llama.Token{11, 22, 33, 44}, checkpoint: 2, readOnly: true, reason: "ineligible"},
			} {
				t.Run(boundary.name, func(t *testing.T) {
					s := slot{resident: &residentSequence{tokens: []llama.Token{11, 22, 33}}}
					job := chatJob{
						object: ObjectChatText, imcTokenPlan: true, imcCacheHit: true,
						imcNewCachedTokens: boundary.tokens, samplerPromptTokens: boundary.tokens,
						imcRestorePosition: boundary.checkpoint, params: Params{IMCReadOnly: boundary.readOnly},
					}
					match := e.matchResident(&s, &job)
					if match.position != boundary.want || match.reason != boundary.reason {
						t.Errorf("resident boundary: got %d/%q, want %d/%q", match.position, match.reason, boundary.want, boundary.reason)
					}
				})
			}
		})
	}
}

func TestResidentRecoveryBeforeForcedClose(t *testing.T) {
	for _, tt := range []struct {
		name      string
		draft     drafter
		remaining int
	}{
		{"ordinary", nil, 2},
		{"three drafts", &mtpDrafter{mtpAdapter{c: &draftCore{nDraft: 3}}}, 5},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := batchEngine{model: &Model{draft: tt.draft}}
			s := slot{reasoning: &reasoningBudget{marker: "</think>"}}
			for left := 10; left >= 0; left-- {
				s.reasoning.remaining = left
				if got := e.nearReasoningEnd(&s, "word"); got != (left == tt.remaining) {
					t.Errorf("capture hint with %d remaining: got %t, want %t", left, got, left == tt.remaining)
				}
			}
			s.reasoning = nil
			if !e.nearReasoningEnd(&s, "</think>") || e.nearReasoningEnd(&s, "word") {
				t.Error("without a budget only the natural closer should request capture")
			}
		})
	}
}

func TestResidentRecoveryBoundaries(t *testing.T) {
	e := batchEngine{model: &Model{draft: &mtpDrafter{}}}
	s := slot{resident: &residentSequence{
		tokens:   []llama.Token{1, 2, 3, 4, 5, 6},
		recovery: &residentRecovery{position: 4},
	}}
	for _, tt := range []struct {
		name                   string
		prompt                 []llama.Token
		stable, fallback, want int
	}{
		{"exact append wins", []llama.Token{1, 2, 3, 4, 5, 6, 7}, 6, 2, 6},
		{"rewrite at boundary", []llama.Token{1, 2, 3, 4, 9, 7}, 5, 2, 4},
		{"truncate after boundary", []llama.Token{1, 2, 3, 4, 5}, 4, 2, 4},
		{"round crossed divergence", []llama.Token{1, 2, 3, 9, 5}, 4, 2, 0},
		{"omitted reasoning", []llama.Token{1, 2, 9, 4, 5}, 4, 2, 0},
		{"unrelated session", []llama.Token{9, 2, 3, 4, 5}, 4, 0, 0},
		{"unstable suffix", []llama.Token{1, 2, 3, 4, 5}, 3, 2, 0},
		{"logits token required", []llama.Token{1, 2, 3, 4}, 4, 2, 0},
		{"session equally useful", []llama.Token{1, 2, 3, 4, 5, 9}, 5, 4, 0},
		{"session covers more", []llama.Token{1, 2, 3, 4, 5, 9}, 5, 5, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			job := chatJob{object: ObjectChatText, imcTokenPlan: true, imcCacheHit: true,
				imcNewCachedTokens: tt.prompt[:tt.stable], samplerPromptTokens: tt.prompt,
				imcRestorePosition: llama.Pos(tt.fallback)}
			if got := e.matchResident(&s, &job); got.position != tt.want {
				t.Errorf("resident position: got %d (%s), want %d", got.position, got.reason, tt.want)
			}
		})
	}
}

func TestResidentMissDiagnostics(t *testing.T) {
	for _, tt := range []struct {
		name                                            string
		prompt                                          []llama.Token
		stable, fallback, common, rewind, extra, decode int
	}{
		{"late divergence", []llama.Token{1, 2, 3, 4, 9, 6}, 5, 1, 4, 1, 3, 5},
		{"stable boundary", []llama.Token{1, 2, 3, 4, 5, 6}, 3, 2, 5, 2, 1, 4},
		{"checkpoint ahead", []llama.Token{1, 9, 3, 4}, 3, 3, 1, 4, 0, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fields := make(map[string]any)
			log := func(_ context.Context, _ string, args ...any) {
				for i := 0; i < len(args); i += 2 {
					fields[args[i].(string)] = args[i+1]
				}
			}
			e := batchEngine{model: &Model{draft: &mtpDrafter{}, log: log}}
			s := slot{resident: &residentSequence{tokens: []llama.Token{1, 2, 3, 4, 5}},
				job: &chatJob{ctx: t.Context(), object: ObjectChatText, imcTokenPlan: true, imcCacheHit: true,
					imcNewCachedTokens: tt.prompt[:tt.stable], samplerPromptTokens: tt.prompt, imcRestorePosition: llama.Pos(tt.fallback)}}
			match := e.matchResident(&s, s.job)
			s.resident = nil
			e.logResidentMiss(&s, match, match.reason, "checkpoint")
			for key, want := range map[string]any{
				"resident_tokens": 5, "common_prefix_tokens": tt.common, "required_rewind_tokens": tt.rewind,
				"fallback_position": llama.Pos(tt.fallback), "additional_prefill_tokens": tt.extra, "input_tokens_to_decode": tt.decode,
			} {
				if got := fields[key]; got != want {
					t.Errorf("%s: got %v, want %v", key, got, want)
				}
			}
		})
	}
}
