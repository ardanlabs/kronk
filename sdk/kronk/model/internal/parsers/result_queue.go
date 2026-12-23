package parsers

import "slices"

// ResultQueue holds a slot's classified results when a piece crosses channels.
// Its zero value is ready for use. Reset the queue with the state machine.
type ResultQueue struct {
	items []Result
	head  int
}

// Push preserves a distinct result, including empty channel transitions.
func (q *ResultQueue) Push(r Result) {
	// A burst can leave a backlog until Flush. Reuse consumed slots without
	// shifting the entire backlog on every token.
	if q.head > 0 && len(q.items) == cap(q.items) && q.head*2 >= len(q.items) {
		q.items = slices.Delete(q.items, 0, q.head)
		q.head = 0
	}
	q.items = append(q.items, r)
}

// Append merges adjacent fragments of the same channel and rendering mode.
func (q *ResultQueue) Append(r Result) {
	if n := len(q.items); n > 0 {
		last := &q.items[n-1]
		if last.Channel == r.Channel && last.LiteralSet == r.LiteralSet {
			last.Content += r.Content
			last.Literal += r.Literal
			return
		}
	}
	q.Push(r)
}

// Pop returns the oldest result, or the zero result when empty.
func (q *ResultQueue) Pop() Result {
	if len(q.items) == 0 {
		return Result{}
	}
	r := q.items[q.head]
	q.items[q.head] = Result{}
	q.head++
	if q.head == len(q.items) {
		q.items = q.items[:0]
		q.head = 0
	}
	return r
}
