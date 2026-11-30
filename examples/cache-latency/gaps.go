package main

import (
	"fmt"
	"time"
)

type chunk struct {
	at                 time.Time
	n                  int
	content, reasoning bool
}

type gap struct {
	before, after chunk
}

// boundaryGap returns actual adjacent nonempty chunks bracketing a boundary.
// It never clips a gap to the boundary or invents a chunk at request admission.
// A partial pair is returned when A started late or terminated early.
func boundaryGap(chunks []chunk, boundary time.Time) (gap, bool) {
	if boundary.IsZero() {
		return gap{}, false
	}
	var g gap
	for _, c := range chunks {
		if c.at.After(boundary) {
			g.after = c
			break
		}
		g.before = c
	}
	return g, g.before.n != 0 && g.after.n != 0
}

// longestGap returns the largest full adjacent interval overlapping the window,
// not just the intervals containing its boundaries. Coverage is reported
// separately because an early stream end can leave only a partial observation.
func longestGap(chunks []chunk, start, end time.Time) (gap, bool) {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return gap{}, false
	}
	var longest gap
	for i := 1; i < len(chunks); i++ {
		before, after := chunks[i-1], chunks[i]
		if !after.at.After(start) || before.at.After(end) {
			continue
		}
		if longest.after.n == 0 || after.at.Sub(before.at) > longest.after.at.Sub(longest.before.at) {
			longest = gap{before, after}
		}
	}
	return longest, longest.after.n != 0
}

func reportGaps(a, b result) {
	fmt.Printf("A_id=%s B_id=%s B_request=%s A_end=%s\n", a.id, b.id, b.label, timestamp(a.end))
	admit, admitOK := boundaryGap(a.chunks, b.start)
	content, contentOK := boundaryGap(a.chunks, b.firstContent)
	if longest, ok := longestGap(a.chunks, b.start, b.firstContent); ok {
		fmt.Printf("A_max_gap_during_B=%s last_before=%s chunk=%d first_after=%s chunk=%d coverage_complete=%t\n",
			longest.after.at.Sub(longest.before.at), timestamp(longest.before.at), longest.before.n,
			timestamp(longest.after.at), longest.after.n, admitOK && contentOK)
	} else {
		fmt.Println("A_max_gap_during_B=unavailable; no observed adjacent interval")
	}
	for _, boundary := range []struct {
		name string
		g    gap
		ok   bool
	}{{"admission_begin", admit, admitOK}, {"first_content", content, contentOK}} {
		duration := "unavailable"
		if boundary.ok {
			duration = boundary.g.after.at.Sub(boundary.g.before.at).String()
		}
		fmt.Printf("A_boundary=%s last_before=%s chunk=%d content=%t reasoning=%t first_after=%s chunk=%d content=%t reasoning=%t full_gap=%s\n",
			boundary.name, timestamp(boundary.g.before.at), boundary.g.before.n, boundary.g.before.content, boundary.g.before.reasoning,
			timestamp(boundary.g.after.at), boundary.g.after.n, boundary.g.after.content, boundary.g.after.reasoning, duration)
		if !boundary.ok {
			fmt.Printf("A_boundary=%s incomplete (missing before/after chunk; A may have ended early)\n", boundary.name)
		}
	}
	switch {
	case !admitOK || !contentOK:
		fmt.Println("A_full_spanning_gap=unavailable; incomplete overlap coverage")
	case admit.before.n == content.before.n && admit.after.n == content.after.n:
		fmt.Printf("A_full_spanning_gap=%s\n", admit.after.at.Sub(admit.before.at))
	default:
		fmt.Println("A_full_spanning_gap=none; A emitted nonempty chunks during B admission-to-first-content (see both full boundary gaps)")
	}
}
