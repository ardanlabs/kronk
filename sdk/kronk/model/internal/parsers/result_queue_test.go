package parsers

import "testing"

func TestResultQueueBacklog(t *testing.T) {
	var q ResultQueue
	for i := range 1024 {
		q.Push(Result{Channel: ChannelAnswer, Content: string(rune(i))})
		if i >= 3 {
			if got := q.Pop(); got.Content != string(rune(i-3)) {
				t.Fatalf("pop %d: got %q, want %q", i, got.Content, string(rune(i-3)))
			}
		}
	}
	if cap(q.items) > 16 {
		t.Errorf("three pending results grew to capacity %d", cap(q.items))
	}
	for range 3 {
		q.Pop()
	}
	for _, r := range q.items[:cap(q.items)] {
		if r != (Result{}) {
			t.Fatalf("drained queue retained %+v", r)
		}
	}
}
