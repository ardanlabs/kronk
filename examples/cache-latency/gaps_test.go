package main

import (
	"testing"
	"time"
)

func TestBoundaryGap(t *testing.T) {
	base := time.Unix(100, 0)
	chunks := []chunk{
		{at: base, n: 1, content: true},
		{at: base.Add(10 * time.Second), n: 2, reasoning: true},
		{at: base.Add(12 * time.Second), n: 3, content: true},
	}
	for _, tt := range []struct {
		name                  string
		boundary              time.Time
		wantBefore, wantAfter int
		wantOK                bool
		wantDuration          time.Duration
	}{
		{"before first", base.Add(-time.Second), 0, 1, false, 0},
		{"admission", base.Add(time.Second), 1, 2, true, 10 * time.Second},
		{"first content in same gap", base.Add(9 * time.Second), 1, 2, true, 10 * time.Second},
		{"exact chunk", base.Add(10 * time.Second), 2, 3, true, 2 * time.Second},
		{"A progressed during B", base.Add(11 * time.Second), 2, 3, true, 2 * time.Second},
		{"early termination", base.Add(13 * time.Second), 3, 0, false, 0},
		{"missing boundary", time.Time{}, 0, 0, false, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, ok := boundaryGap(chunks, tt.boundary)
			if ok != tt.wantOK || g.before.n != tt.wantBefore || g.after.n != tt.wantAfter {
				t.Fatalf("got (%d, %d, %t), want (%d, %d, %t)", g.before.n, g.after.n, ok, tt.wantBefore, tt.wantAfter, tt.wantOK)
			}
			if ok && g.after.at.Sub(g.before.at) != tt.wantDuration {
				t.Error("gap was clipped instead of preserving both chunk timestamps")
			}
		})
	}
	if _, ok := boundaryGap(nil, base); ok {
		t.Error("empty stream: got a gap, want none")
	}
}

func TestLongestGap(t *testing.T) {
	base := time.Unix(100, 0)
	chunks := []chunk{
		{at: base, n: 1},
		{at: base.Add(2 * time.Second), n: 2},
		{at: base.Add(11 * time.Second), n: 3},
		{at: base.Add(14 * time.Second), n: 4},
		{at: base.Add(40 * time.Second), n: 5},
	}
	for _, tt := range []struct {
		name                  string
		start, end            time.Time
		wantBefore, wantAfter int
	}{
		{"internal gap beats boundaries", base.Add(time.Second), base.Add(12 * time.Second), 2, 3},
		{"full interval not clipped", base.Add(3 * time.Second), base.Add(4 * time.Second), 2, 3},
		{"after stream", base.Add(41 * time.Second), base.Add(42 * time.Second), 0, 0},
		{"missing endpoint", base, time.Time{}, 0, 0},
		{"inverted window", base.Add(time.Second), base, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, ok := longestGap(chunks, tt.start, tt.end)
			if ok != (tt.wantAfter != 0) || g.before.n != tt.wantBefore || g.after.n != tt.wantAfter {
				t.Fatalf("got (%d, %d, %t), want (%d, %d)", g.before.n, g.after.n, ok, tt.wantBefore, tt.wantAfter)
			}
			if ok && g.after.at.Sub(g.before.at) != 9*time.Second {
				t.Error("longest interval: want full nine-second gap")
			}
		})
	}
}
