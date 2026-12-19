package mtp

import (
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestVerifyCopyRange(t *testing.T) {
	batched := SlotState{BatchedBase: true}
	if _, count := batched.verifyCopyRange(7, 0, false, true); count != 0 {
		t.Errorf("batched rejection: copied %d rows, want device replay", count)
	}
	var single SlotState
	for _, tt := range []struct {
		name           string
		accepted       int
		shared, device bool
		start, count   int
	}{
		{"first rejection", 0, false, false, 7, 1},
		{"device first rejection", 0, false, true, 7, 1},
		{"last rejection", 2, false, false, 7, 3},
		{"full acceptance", 3, false, false, 7, 4},
		{"shared base", 0, true, false, 7, 1},
		{"shared partial", 2, true, false, 9, 1},
		{"shared full", 3, true, false, 10, 1},
		{"device replay", 2, false, true, 7, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			start, count := single.verifyCopyRange(7, tt.accepted, tt.shared, tt.device)
			if start != tt.start || count != tt.count {
				t.Errorf("copy start/count: got %d/%d, want %d/%d", start, count, tt.start, tt.count)
			}
		})
	}
}

func TestVerify(t *testing.T) {
	tests := []struct {
		name         string
		target       []llama.Token
		wantAccepted int
		wantBonus    llama.Token
	}{
		{"partial acceptance", []llama.Token{1, 9}, 1, 9},
		{"full acceptance", []llama.Token{1, 2, 7}, 2, 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Verify(VerifyInput{
				Candidates: []llama.Token{1, 2},
				Sample:     func(index int) llama.Token { return tt.target[index] },
				Accept:     func(int, llama.Token) bool { return true },
			})
			if result.Accepted != tt.wantAccepted {
				t.Errorf("Accepted = %d, want %d", result.Accepted, tt.wantAccepted)
			}
			if result.Bonus != tt.wantBonus {
				t.Errorf("Bonus = %d, want %d", result.Bonus, tt.wantBonus)
			}
			if !result.Complete {
				t.Error("Complete = false, want true")
			}
		})
	}
}
