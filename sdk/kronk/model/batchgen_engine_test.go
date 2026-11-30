package model

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestSelectIdleSlot(t *testing.T) {
	for _, tt := range []struct {
		name     string
		tokens   []llama.Token
		boundary int
		slots    []*slot
		released []bool
		want     int
	}{
		{name: "continuation beats empty", tokens: []llama.Token{1, 2, 3, 4},
			slots: []*slot{{}, {residentTokens: []llama.Token{1, 2, 3}}}, want: 1},
		{name: "empty beats shared template", tokens: []llama.Token{1, 2, 8, 9},
			slots: []*slot{{residentTokens: []llama.Token{1, 2, 3, 4}}, {}}, want: 1},
		{name: "longest complete prefix", tokens: []llama.Token{1, 2, 3, 4, 5},
			slots: []*slot{{residentTokens: []llama.Token{1, 2}}, {residentTokens: []llama.Token{1, 2, 3, 4}}}, want: 1},
		{name: "shorter repeat beats empty", tokens: []llama.Token{1, 2, 3},
			slots: []*slot{{}, {residentTokens: []llama.Token{1, 2, 3, 4}}}, want: 1},
		{name: "rank after fresh logits cap", tokens: []llama.Token{1, 2, 3},
			slots: []*slot{{residentTokens: []llama.Token{1, 2}, lastUsed: 1}, {residentTokens: []llama.Token{1, 2, 3}, lastUsed: 2}}, want: 0},
		{name: "longest partial without empty", tokens: []llama.Token{1, 2, 3, 8},
			slots: []*slot{{residentTokens: []llama.Token{1, 9}}, {residentTokens: []llama.Token{1, 2, 3, 7}}}, want: 1},
		{name: "complete beats longer partial", tokens: []llama.Token{1, 2, 3, 4, 5},
			slots: []*slot{{residentTokens: []llama.Token{1, 2, 3, 9}}, {residentTokens: []llama.Token{1, 2}}}, want: 1},
		{name: "unmatched LRU", tokens: []llama.Token{8, 9},
			slots: []*slot{{residentTokens: []llama.Token{1, 2}, lastUsed: 4}, {residentTokens: []llama.Token{3, 4}, lastUsed: 2}}, want: 1},
		{name: "equal match LRU", tokens: []llama.Token{1, 2, 3},
			slots: []*slot{{residentTokens: []llama.Token{1, 2}, lastUsed: 4}, {residentTokens: []llama.Token{1, 2}, lastUsed: 2}}, want: 1},
		{name: "stable tie", tokens: []llama.Token{1, 2, 3},
			slots: []*slot{{residentTokens: []llama.Token{1, 2}}, {residentTokens: []llama.Token{1, 2}}}, want: 0},
		{name: "busy match never waits", tokens: []llama.Token{1, 2, 3},
			slots: []*slot{{active: true, residentTokens: []llama.Token{1, 2, 3}}, {}}, want: 1},
		{name: "released match is quarantined", tokens: []llama.Token{1, 2, 3}, released: []bool{true, false},
			slots: []*slot{{residentTokens: []llama.Token{1, 2, 3}}, {}}, want: 1},
		{name: "one token cannot hit", tokens: []llama.Token{1},
			slots: []*slot{{residentTokens: []llama.Token{1, 2}}, {}}, want: 1},
		{name: "bypass keeps first available", slots: []*slot{{active: true}, {lastUsed: 9}, {}}, want: 1},
		{name: "all unavailable", tokens: []llama.Token{1, 2}, released: []bool{false, true},
			slots: []*slot{{active: true}, {}}, want: -1},
		{name: "IMC boundary match beats empty despite later divergence", tokens: []llama.Token{1, 2, 3, 8}, boundary: 3,
			slots: []*slot{{}, {residentTokens: []llama.Token{1, 2, 3, 9}}}, want: 1},
		{name: "IMC partial boundary cannot beat empty", tokens: []llama.Token{1, 2, 3, 8}, boundary: 3,
			slots: []*slot{{residentTokens: []llama.Token{1, 2}}, {}}, want: 1},
		{name: "IMC ignores partial lengths for replacement", tokens: []llama.Token{1, 2, 3, 8}, boundary: 3,
			slots: []*slot{{residentTokens: []llama.Token{1, 2}, lastUsed: 3}, {residentTokens: []llama.Token{9}, lastUsed: 1}}, want: 1},
		{name: "IMC does not wait for busy boundary", tokens: []llama.Token{1, 2, 3, 8}, boundary: 3,
			slots: []*slot{{active: true, residentTokens: []llama.Token{1, 2, 3}}, {}}, want: 1},
		{name: "IMC ranks only planned boundary", tokens: []llama.Token{1, 2, 3, 8}, boundary: 2,
			slots: []*slot{{residentTokens: []llama.Token{1, 2}, lastUsed: 1}, {residentTokens: []llama.Token{1, 2, 3}, lastUsed: 2}}, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := batchEngine{slots: tt.slots, batchReleased: make([]bool, len(tt.slots))}
			copy(e.batchReleased, tt.released)
			for i, s := range e.slots {
				s.id = i
			}
			got := -1
			if s := e.selectIdleSlot(tt.tokens, tt.boundary); s != nil {
				got = s.id
			}
			if got != tt.want {
				t.Errorf("selected slot: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestBatchEngineStopRejectsBlockedSubmissionsAndDrainsAcceptedJobs(t *testing.T) {
	const queueSize = 4

	e := batchEngine{
		model:       &Model{log: applog.DiscardLogger},
		requestQ:    make(chan *chatJob, queueSize),
		wakeCh:      make(chan struct{}, 1),
		admissionCh: make(chan struct{}),
		shutdownCh:  make(chan struct{}),
		loopDone:    make(chan struct{}),
	}

	accepted := make(map[*chatJob]bool)
	for range queueSize {
		job := &chatJob{ctx: t.Context()}
		if err := e.submit(job); err != nil {
			t.Fatalf("submit initial job: %v", err)
		}
		accepted[job] = true
	}

	const blockedSubmissions = 64
	results := make(chan error, blockedSubmissions)
	var submitters sync.WaitGroup
	submitters.Add(blockedSubmissions)
	for range blockedSubmissions {
		go func() {
			defer submitters.Done()
			results <- e.submit(&chatJob{ctx: t.Context()})
		}()
	}
	runtime.Gosched()

	drained := make(chan *chatJob, queueSize)
	go func() {
		<-e.shutdownCh
		for {
			select {
			case job := <-e.requestQ:
				drained <- job
			default:
				close(drained)
				close(e.loopDone)
				return
			}
		}
	}()

	if err := e.stop(t.Context()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	submitters.Wait()
	close(results)

	for err := range results {
		if err == nil {
			t.Error("blocked submit error = nil, want shutdown error")
		}
	}
	for job := range drained {
		if !accepted[job] {
			t.Errorf("drained job %p was not accepted before shutdown", job)
		}
		delete(accepted, job)
	}
	if len(accepted) != 0 {
		t.Errorf("%d accepted jobs were not drained", len(accepted))
	}
	if err := e.submit(&chatJob{ctx: t.Context()}); err == nil {
		t.Error("submit after stop succeeded")
	}
}

func TestBatchEngineStopCanResumeWaitingAfterTimeout(t *testing.T) {
	e := batchEngine{
		model:       &Model{log: applog.DiscardLogger},
		requestQ:    make(chan *chatJob),
		admissionCh: make(chan struct{}),
		shutdownCh:  make(chan struct{}),
		loopDone:    make(chan struct{}),
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := e.stop(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("first stop error = %v, want %v", err, context.Canceled)
	}

	close(e.loopDone)
	if err := e.stop(t.Context()); err != nil {
		t.Fatalf("second stop: %v", err)
	}
}
