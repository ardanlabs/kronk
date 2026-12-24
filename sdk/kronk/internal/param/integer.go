// Package param parses request values shared by Chat and Responses.
package param

import (
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// WholeNumber reports whether a request value represents an exact int64.
func WholeNumber(val any) (int64, bool) {
	switch v := val.(type) {
	case int:
		return int64(v), true
	case int8:
		return int64(v), true
	case int16:
		return int64(v), true
	case int32:
		return int64(v), true
	case int64:
		return v, true
	case uint:
		return WholeNumber(uint64(v))
	case uint8:
		return int64(v), true
	case uint16:
		return int64(v), true
	case uint32:
		return int64(v), true
	case uint64:
		if v > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case float32:
		return WholeNumber(float64(v))
	case float64:
		// The upper bound is exclusive: float64(math.MaxInt64) rounds to 2^63.
		if v < math.MinInt64 || v >= 1<<63 || math.Trunc(v) != v {
			return 0, false
		}
		return int64(v), true
	case json.Number:
		return wholeDecimal(v.String())
	case string:
		if !strings.ContainsAny(v, "pP_") {
			return wholeDecimal(v)
		}

		// SDK float strings also accept digit separators and hexadecimal
		// literals. Check their syntax, never the rounded float64 value.
		if !strings.ContainsAny(v, ".eEpP") {
			return 0, false
		}
		if _, err := strconv.ParseFloat(v, 64); err != nil {
			return 0, false
		}
		if !strings.ContainsAny(v, "pP") {
			return wholeDecimal(strings.ReplaceAll(v, "_", ""))
		}

		// Only hexadecimal floats reach here. Every int64 fits exactly in
		// 64 binary digits, so reject any loss at either conversion.
		f, _, err := big.ParseFloat(v, 0, 64, big.ToZero)
		if err != nil || f.Acc() != big.Exact {
			return 0, false
		}
		n, acc := f.Int64()
		return n, acc == big.Exact
	default:
		return 0, false
	}
}

// wholeDecimal checks the exact decimal scale before converting at most 19
// digits. Rounding through float64 can turn a fraction into an integer.
func wholeDecimal(s string) (int64, bool) {
	const maxDigits = 19
	if len(s) <= maxDigits+1 && !strings.ContainsAny(s, ".eE") {
		n, err := strconv.ParseInt(s, 10, 64)
		return n, err == nil
	}

	sign, s := decimalSign(s)
	var exp int64
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		expSign, digits := decimalSign(s[i+1:])
		if digits == "" {
			return 0, false
		}
		digits = strings.TrimLeft(digits, "0")
		if len(digits) > maxDigits {
			return 0, false
		}
		n, err := strconv.ParseInt(expSign+"0"+digits, 10, 64)
		if err != nil {
			return 0, false
		}
		exp = n
		s = s[:i]
	}

	whole, fraction, _ := strings.Cut(s, ".")
	if whole == "" && fraction == "" {
		return 0, false
	}

	// Remove only outer zeros. The remaining digits must all land to the
	// left of the shifted decimal point, including the last nonzero digit.
	fracLen := int64(len(fraction))
	whole = strings.TrimLeft(whole, "0")
	fraction = strings.TrimRight(fraction, "0")
	if whole == "" && fraction == "" {
		return 0, true
	}

	// Preserve the previous nonzero decimal scale limit before cancellation.
	if exp < fracLen-1_000_000 {
		return 0, false
	}

	scale := int64(len(fraction))
	switch {
	case whole == "":
		fraction = strings.TrimLeft(fraction, "0")
	case fraction == "":
		trimmed := strings.TrimRight(whole, "0")
		scale = int64(len(trimmed) - len(whole))
		whole = trimmed
	}

	width := len(whole) + len(fraction)
	if width > maxDigits || exp < scale || exp > scale+int64(maxDigits-width) {
		return 0, false
	}
	n, err := strconv.ParseInt(sign+whole+fraction+strings.Repeat("0", int(exp-scale)), 10, 64)
	return n, err == nil
}

func decimalSign(s string) (string, string) {
	if len(s) > 0 && (s[0] == '-' || s[0] == '+') {
		return s[:1], s[1:]
	}
	return "+", s
}
