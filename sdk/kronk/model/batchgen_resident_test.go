package model

import (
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
					position, reason := e.residentResumePosition(&s, &job)
					if position != boundary.want || reason != boundary.reason {
						t.Errorf("resident boundary: got %d/%q, want %d/%q", position, reason, boundary.want, boundary.reason)
					}
				})
			}
		})
	}
}
