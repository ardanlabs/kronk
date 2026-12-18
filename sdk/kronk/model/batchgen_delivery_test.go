package model

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace"
)

func TestSlowReaderYieldsToPeerAndResumesInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ch := make(chan ChatResponse, 1)
		s := &slot{active: true, job: &chatJob{ctx: t.Context(), ch: ch}, prefillDone: true}
		peer := &slot{id: 1, active: true, job: &chatJob{ctx: t.Context()}, prefillTokens: []llama.Token{4, 5}, seqIDs: []llama.SeqId{1}}
		e := batchEngine{model: &Model{cfg: Config{nBatch: 2}}, batch: &extendedBatch{capacity: 2}, slots: []*slot{s, peer}, wakeCh: make(chan struct{}, 1)}
		e.speculation = speculation.NewDisabled(&e)
		e.publishDiagnostics(true)
		for _, id := range []string{"first", "second", "third"} {
			if err := s.job.send(ChatResponse{ID: id}); err != nil {
				t.Fatal(err)
			}
		}
		e.releaseCanceledSlots()
		e.publishDiagnostics(false)
		if got := e.diagnostics.Load().Slots[0].Phase; got != "delivery" {
			t.Fatalf("parked phase: got %q, want delivery", got)
		}
		if s.active || s.delivery == nil || !e.hasRunnableSlots() {
			t.Fatal("blocked slot should leave its peer runnable")
		}
		chunk, ok := e.addPrefillChunk(peer, 1)
		if !ok || chunk.nextPast != 1 {
			t.Fatal("peer could not stage prefill")
		}
		peer.active = false
		if e.hasRunnableSlots() || !e.hasActiveSlots() {
			t.Fatal("engine should sleep while the only occupied slot waits for a reader")
		}
		for _, want := range []string{"first", "second", "third"} {
			if got := (<-ch).ID; got != want {
				t.Fatalf("response: got %q, want %q", got, want)
			}
		}
		<-e.wakeCh
		e.releaseCanceledSlots()
		if !s.active || s.delivery != nil || !s.prefillDone {
			t.Fatal("generation did not resume after delivery")
		}
	})
}

func TestTerminalDeliveryLifetime(t *testing.T) {
	for _, mode := range []string{"drain", "cancel", "shutdown"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ch := make(chan ChatResponse, 1)
				job := &chatJob{ctx: ctx, ch: ch, params: Params{Stream: true, IncludeUsage: true}}
				s := &slot{active: true, job: job, span: trace.SpanFromContext(ctx), completionTokens: 1}
				s.finalContent.WriteString("answer")
				e := batchEngine{model: &Model{log: applog.DiscardLogger}, slots: []*slot{s}, wakeCh: make(chan struct{}, 1), shutdownCh: make(chan struct{})}
				e.speculation = speculation.NewDisabled(&e)
				e.model.activeStreams.Store(1)
				e.finishSlot(s, nil)
				if s.delivery == nil || e.hasRunnableSlots() || e.model.activeStreams.Load() != 1 {
					t.Fatal("slot must remain occupied while usage is blocked behind the final response")
				}
				switch mode {
				case "shutdown":
					e.stopped.Store(true)
					close(e.shutdownCh)
					e.drainSlots()
				case "cancel":
					cancel()
					<-e.wakeCh
					e.releaseCanceledSlots()
				case "drain":
					if got := (<-ch).Choices[0].Message.Content; got != "answer" {
						t.Fatalf("content: got %q, want answer", got)
					}
					<-e.wakeCh
					e.releaseCanceledSlots()
					if got := (<-ch).Usage; got == nil || got.CompletionTokens != 1 {
						t.Fatalf("usage: got %+v, want one completion token", got)
					}
				}
				if s.job != nil || e.hasActiveSlots() || e.model.activeStreams.Load() != 0 {
					t.Fatal("terminal delivery leaked a slot or stream")
				}
				if mode != "drain" {
					<-ch // Already buffered final response.
				}
				if _, ok := <-ch; ok {
					t.Fatal("expected EOF")
				}
			})
		})
	}
}
