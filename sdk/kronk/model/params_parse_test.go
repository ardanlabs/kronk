package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSequenceCountLongDecimal(t *testing.T) {
	zeros := strings.Repeat("0", 100_000)
	limit := "1." + strings.Repeat("0", 1_000_000)
	for _, tc := range []struct {
		name    string
		input   string
		want    int
		wantErr bool
	}{
		{"long fraction", "1." + strings.Repeat("1", 100_000), 0, true},
		{"last digit fractional", "1." + zeros + "1", 0, true},
		{"scale limit", limit, 1, false},
		{"over scale limit", limit + "0", 0, true},
		{"shift right", "0." + zeros + "12e100002", 12, false},
		{"shift left", "12" + zeros + "e-100000", 12, false},
		{"padded exponent", "1e+" + zeros + "2", 100, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := sequenceCount(D{"top_n": json.Number(tc.input)}, "top_n")
			if got != tc.want || errors.Is(err, ErrInvalidRequest) != tc.wantErr {
				t.Errorf("got %d, %v, want %d, invalid request %t", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func BenchmarkSequenceCountFraction(b *testing.B) {
	for _, digits := range []int{1_000, 10_000, 100_000} {
		b.Run(fmt.Sprint(digits), func(b *testing.B) {
			n := json.Number("1." + strings.Repeat("1", digits))
			d := D{"dimensions": n}
			b.SetBytes(int64(len(n)))
			for b.Loop() {
				if _, err := sequenceCount(d, "dimensions"); !errors.Is(err, ErrInvalidRequest) {
					b.Fatalf("got %v, want invalid request", err)
				}
			}
		})
	}
}
