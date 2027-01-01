package model

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"testing"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestReleaseCanceledPrefillSlots(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	tracer := noop.NewTracerProvider().Tracer("test")
	_, textSpan := tracer.Start(ctx, "text")
	_, imcSpan := tracer.Start(ctx, "imc")
	owner := slot{active: true, job: &chatJob{ctx: t.Context()}, prefillTokens: []llama.Token{1, 2}}
	text := slot{id: 1, active: true, job: &chatJob{ctx: ctx, ch: make(chan ChatResponse, 1)}, span: textSpan, prefillTokens: []llama.Token{3}}
	imc := slot{id: 2, active: true, job: &chatJob{ctx: ctx, ch: make(chan ChatResponse, 1)}, span: imcSpan, imcPrep: &imcPreparation{}}
	worker := slot{id: 3, active: true, job: &chatJob{ctx: ctx}, mediaSetup: &mediaSetup{done: make(chan struct{})}}
	e := batchEngine{model: &Model{log: applog.DiscardLogger}, slots: []*slot{&owner, &text, &imc, &worker}}
	e.speculation = speculation.NewDisabled(&e)
	e.model.activeStreams.Store(4)

	e.releaseCanceledSlots()

	if text.active || imc.active || text.job != nil || imc.job != nil {
		t.Fatal("cancelled prefill slots still hold requests")
	}
	if !owner.active || !worker.active || e.model.activeStreams.Load() != 2 {
		t.Fatal("expected only the live owner and outstanding media worker to remain active")
	}
}

func TestBatchFailureIsolation(t *testing.T) {
	tracer := noop.NewTracerProvider().Tracer("test")
	e := batchEngine{model: &Model{log: applog.DiscardLogger}, batch: &extendedBatch{
		entries:   []extendedBatchEntry{{sequenceID: 1, extraSequenceIDs: []llama.SeqId{3}}},
		mediaRows: 2,
	}}
	e.speculation = speculation.NewDisabled(&e)
	var streams [4]chan ChatResponse
	for i := range streams {
		streams[i] = make(chan ChatResponse, 1)
		_, span := tracer.Start(t.Context(), "request")
		e.slots = append(e.slots, &slot{id: i, seqID: llama.SeqId(i), active: true, span: span,
			job: &chatJob{ctx: t.Context(), ch: streams[i]}})
	}
	e.model.activeStreams.Store(4)

	e.failBatch(&stagedMediaContribution{slot: e.slots[2]}, true, decodeError(-1, nil))
	if !e.slots[0].active || len(streams[0]) != 0 || e.model.activeStreams.Load() != 1 {
		t.Fatal("batch rejection disturbed the waiting request")
	}
	for i, ch := range streams[1:] {
		if len(ch) != 1 || (<-ch).Choices[0].FinishReason() != FinishReasonError {
			t.Errorf("slot %d: expected a terminal error for a batch participant", i+1)
		}
	}

	e.failBatch(nil, false, decodeError(-2, nil))
	if len(streams[0]) != 1 || (<-streams[0]).Choices[0].FinishReason() != FinishReasonError {
		t.Error("fatal decode failure did not terminate the waiting request")
	}
}

func TestFillSlotsClearsPendingTail(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	waiting := &chatJob{ctx: t.Context()}
	jobs := []*chatJob{{ctx: ctx, ch: make(chan ChatResponse, 1)}, waiting, {ctx: ctx, ch: make(chan ChatResponse, 1)}}
	e := batchEngine{model: &Model{log: applog.DiscardLogger}, pendingJobs: jobs, slots: []*slot{{active: true}}}
	e.model.activeStreams.Store(4)
	e.fillSlots(nil)
	if len(e.pendingJobs) != 1 || e.pendingJobs[0] != waiting || jobs[1] != nil || jobs[2] != nil {
		t.Fatalf("pending jobs: got %v, want only the waiting job and a cleared tail", jobs)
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
