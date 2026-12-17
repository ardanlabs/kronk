package model

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestParseParamsIntValidation(t *testing.T) {
	m := &Model{
		cfg: Config{PtrContextWindow: new(2048)},
		log: noopLog,
	}

	intFields := []string{
		"max_tokens",
		"max_completion_tokens",
		"top_logprobs",
	}

	int32Fields := []string{
		"top_k",
		"repeat_last_n",
		"dry_penalty_last_n",
		"dry_allowed_length",
	}

	invalidCommon := []struct {
		name  string
		value any
	}{
		{name: "nan float", value: math.NaN()},
		{name: "nan string", value: "NaN"},
		{name: "pos inf float", value: math.Inf(1)},
		{name: "neg inf float", value: math.Inf(-1)},
		{name: "inf string", value: "Inf"},
		{name: "fractional float64", value: 1.9},
		{name: "fractional float32", value: float32(1.5)},
		{name: "fractional string", value: "1.9"},
		{name: "fractional json number", value: json.Number("1.5")},
		{name: "malformed string", value: "abc"},
		{name: "boolean", value: true},
		{name: "nil", value: nil},
	}

	for _, field := range append(append([]string{}, intFields...), int32Fields...) {
		for _, tc := range invalidCommon {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				_, err := m.parseParams(t.Context(), D{field: tc.value})
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("parseParams(%s=%v): got %v, want ErrInvalidRequest", field, tc.value, err)
				}
				if !strings.Contains(err.Error(), field) {
					t.Errorf("parseParams(%s=%v): error %q does not name field %q", field, tc.value, err.Error(), field)
				}
			})
		}
	}

	// Out-of-range int32 values (e.g. 4294967297 used to wrap to 1).
	for _, field := range int32Fields {
		outOfRange := []struct {
			name  string
			value any
		}{
			{name: "gt max int32 string", value: "4294967297"},
			{name: "gt max int32 json", value: json.Number("4294967297")},
			{name: "gt max int32 int64", value: int64(math.MaxInt32) + 1},
			{name: "lt min int32 int64", value: int64(math.MinInt32) - 1},
		}
		for _, tc := range outOfRange {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				_, err := m.parseParams(t.Context(), D{field: tc.value})
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("parseParams(%s=%v): got %v, want ErrInvalidRequest", field, tc.value, err)
				}
				if !strings.Contains(err.Error(), field) {
					t.Errorf("parseParams(%s=%v): error %q does not name field %q", field, tc.value, err.Error(), field)
				}
			})
		}
	}

	// Out-of-range int values.
	for _, field := range intFields {
		outOfRange := []struct {
			name  string
			value any
		}{
			{name: "overflow string", value: "99999999999999999999999"},
			{name: "overflow uint64", value: uint64(math.MaxUint64)},
			{name: "overflow float64 maxInt64", value: float64(math.MaxInt64)},
		}
		for _, tc := range outOfRange {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				_, err := m.parseParams(t.Context(), D{field: tc.value})
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("parseParams(%s=%v): got %v, want ErrInvalidRequest", field, tc.value, err)
				}
				if !strings.Contains(err.Error(), field) {
					t.Errorf("parseParams(%s=%v): error %q does not name field %q", field, tc.value, err.Error(), field)
				}
			})
		}
	}

	// Out-of-range uint32 values for xtc_min_keep.
	xtcInvalid := append(append([]struct {
		name  string
		value any
	}{}, invalidCommon...),
		struct {
			name  string
			value any
		}{name: "negative int", value: -1},
		struct {
			name  string
			value any
		}{name: "negative string", value: "-1"},
		struct {
			name  string
			value any
		}{name: "gt max uint32", value: uint64(math.MaxUint32) + 1},
		struct {
			name  string
			value any
		}{name: "gt max uint32 json", value: json.Number("4294967296")},
	)
	for _, tc := range xtcInvalid {
		t.Run("xtc_min_keep/"+tc.name, func(t *testing.T) {
			_, err := m.parseParams(t.Context(), D{"xtc_min_keep": tc.value})
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("parseParams(xtc_min_keep=%v): got %v, want ErrInvalidRequest", tc.value, err)
			}
			if !strings.Contains(err.Error(), "xtc_min_keep") {
				t.Errorf("parseParams(xtc_min_keep=%v): error %q does not name field", tc.value, err.Error())
			}
		})
	}
}

func TestParseParamsWholeNumberFormats(t *testing.T) {
	m := &Model{
		cfg: Config{PtrContextWindow: new(2048)},
		log: noopLog,
	}

	p, err := m.parseParams(t.Context(), D{
		"max_tokens":   "1.0",
		"top_k":        json.Number("1e3"),
		"xtc_min_keep": "2.0",
	})
	if err != nil {
		t.Fatalf("parseParams valid whole numbers: %v", err)
	}
	if p.MaxTokens != 1 {
		t.Errorf("MaxTokens: got %d, want 1", p.MaxTokens)
	}
	if p.TopK != 1000 {
		t.Errorf("TopK: got %d, want 1000", p.TopK)
	}
	if p.XtcMinKeep != 2 {
		t.Errorf("XtcMinKeep: got %d, want 2", p.XtcMinKeep)
	}
}

func TestParseParamsHistoryWindowCap(t *testing.T) {
	m := &Model{
		cfg: Config{PtrContextWindow: new(2048)},
		log: noopLog,
	}

	p, err := m.parseParams(t.Context(), D{
		"repeat_last_n":      268435456,
		"dry_penalty_last_n": 268435456,
	})
	if err != nil {
		t.Fatalf("parseParams large history windows: %v", err)
	}
	if p.RepeatLastN != 2048 {
		t.Errorf("RepeatLastN: got %d, want 2048", p.RepeatLastN)
	}
	if p.DryPenaltyLast != 2048 {
		t.Errorf("DryPenaltyLast: got %d, want 2048", p.DryPenaltyLast)
	}

	// Negative -1 (full context) and values within context window remain unchanged.
	p2, err := m.parseParams(t.Context(), D{
		"repeat_last_n":      -1,
		"dry_penalty_last_n": 64,
	})
	if err != nil {
		t.Fatalf("parseParams normal history windows: %v", err)
	}
	if p2.RepeatLastN != -1 {
		t.Errorf("RepeatLastN: got %d, want -1", p2.RepeatLastN)
	}
	if p2.DryPenaltyLast != 64 {
		t.Errorf("DryPenaltyLast: got %d, want 64", p2.DryPenaltyLast)
	}
}
