package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestWholeNumberExact(t *testing.T) {
	for _, tc := range []struct {
		input any
		want  int64
		ok    bool
	}{
		{json.Number("1.00000000000000001"), 0, false},
		{json.Number("0.99999999999999999"), 0, false},
		{json.Number("9007199254740993.0"), 9007199254740993, true},
		{json.Number("9.223372036854775807E+18"), math.MaxInt64, true},
		{json.Number("9.223372036854775808e18"), 0, false},
		{json.Number("-92233720368547758080e-1"), math.MinInt64, true},
		{json.Number("-92233720368547758090e-1"), 0, false},
		{json.Number("1e19"), 0, false},
		{json.Number("1e-9999"), 0, false},
		{json.Number("1.21e1"), 0, false},
		{json.Number("1.20e1"), 12, true},
		{json.Number("-0.0e9223372036854775807"), 0, true},
		{json.Number("0e9223372036854775808"), 0, false},
		{json.Number("1.0e-9223372036854775808"), 0, false},
		{json.Number("1e+"), 0, false},
		{"+0012.", 12, true},
		{"-.5e1", -5, true},
		{"1_0.0e0_1", 100, true},
		{"0x1.8p+2", 6, true},
		{"0x7fff_ffff_ffff_ffffp0", math.MaxInt64, true},
		{"0x1p63", 0, false},
		{"0x1p-1", 0, false},
		{"0x1.0000000000000001p0", 0, false},
		{"1_0", 0, false},
		{"1_.0", 0, false},
		{"2/1", 0, false},
		{".", 0, false},
		{"1..0", 0, false},
	} {
		got, ok := wholeNumber(tc.input)
		if ok != tc.ok || ok && got != tc.want {
			t.Errorf("wholeNumber(%q): got %d, %t, want %d, %t", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}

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
