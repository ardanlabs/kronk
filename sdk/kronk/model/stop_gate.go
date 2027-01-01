package model

type stopPiece struct {
	content           string
	special           bool
	cutSpecial        string // Original special token when a stop kept only its prefix.
	logprob           *ContentLogprob
	utf8Logprobs      []*ContentLogprob
	provisionalReason bool
	speculative       bool
}

type stopGate struct {
	stops     []stopMatch
	queued    int // Bytes in pending, including the safe part of a held piece.
	pending   []stopPiece
	discarded []stopPiece
}

// stopMatch tracks the longest suffix that could still complete a stop.
// On a mismatch the KMP prefix table lets us keep any overlapping prefix
// without rebuilding or scanning the text in pending.
type stopMatch struct {
	text    string
	prefix  []int
	matched int
}

func (m *stopMatch) advance(n int, b byte) int {
	for n > 0 && m.text[n] != b {
		n = m.prefix[n-1]
	}
	if m.text[n] == b {
		n++
	}
	return n
}

func newStopGate(stops []string) *stopGate {
	if len(stops) == 0 {
		return nil
	}

	g := stopGate{stops: make([]stopMatch, len(stops))}
	for i, text := range stops {
		m := &g.stops[i]
		m.text = text
		m.prefix = make([]int, len(text))
		for j := 1; j < len(text); j++ {
			m.prefix[j] = m.advance(m.prefix[j-1], text[j])
		}
	}
	return &g
}

func (g *stopGate) feed(piece stopPiece) ([]stopPiece, bool) {
	g.pending = append(g.pending, piece)

	// Byte order selects the earliest completion, then request order breaks ties.
	for i := range len(piece.content) {
		g.queued++
		for j := range g.stops {
			m := &g.stops[j]
			m.matched = m.advance(m.matched, piece.content[i])
			if m.matched == len(m.text) {
				emitted := g.takeBefore(g.queued-m.matched, true)
				g.discarded = g.flush()
				return emitted, true
			}
		}
	}
	ambiguous := 0
	for _, m := range g.stops {
		ambiguous = max(ambiguous, m.matched)
	}
	return g.takeBefore(g.queued-ambiguous, false), false
}

func (g *stopGate) flush() []stopPiece {
	pending := g.pending
	g.pending = nil
	g.queued = 0
	for i := range g.stops {
		g.stops[i].matched = 0
	}
	return pending
}

func (g *stopGate) takeDiscarded() []stopPiece {
	discarded := g.discarded
	g.discarded = nil
	return discarded
}

func (g *stopGate) takeBefore(offset int, truncate bool) []stopPiece {
	consumed := 0
	keepAt := 0
	for i, piece := range g.pending {
		end := consumed + len(piece.content)
		switch {
		case end <= offset:
			keepAt = i + 1
		case consumed < offset && truncate:
			if piece.special {
				piece.cutSpecial = piece.content
			}
			piece.content = piece.content[:offset-consumed]
			piece.special = false
			piece.logprob = nil
			g.pending[i] = piece
			keepAt = i + 1
		}
		if end > offset {
			break
		}
		consumed = end
	}
	emitted := g.pending[:keepAt:keepAt]
	g.pending = g.pending[keepAt:]
	g.queued -= consumed
	return emitted
}
