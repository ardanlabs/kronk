package param

import (
	"encoding/json"
	"math"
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
		got, ok := WholeNumber(tc.input)
		if ok != tc.ok || ok && got != tc.want {
			t.Errorf("WholeNumber(%q): got %d, %t, want %d, %t", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}
