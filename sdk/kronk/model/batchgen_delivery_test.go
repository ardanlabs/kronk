package model

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dflash2"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dspark"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/mtp"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace"
)

// Use real controllers and slot lifecycles with scripted target rows.
type speculativeFinishHost struct {
	*batchEngine
	stopErr  error
	peerErr  error
	peerRead bool
}

func (*speculativeFinishHost) WithDFlash2Target(consume func(dflash2.SyncInput)) {
	consume(dflash2.SyncInput{})
}

func (*speculativeFinishHost) WithDSparkTarget(consume func(dspark.SyncInput)) {
	consume(dspark.SyncInput{})
}

func (h *speculativeFinishHost) ProcessOrdinary(id int, _ []byte) {
	h.finishSlot(h.slots[id], h.stopErr)
}

func (h *speculativeFinishHost) MatchVerifyInput(id int, _ []byte) mtp.VerifyInput {
	s := h.slots[id]
	return mtp.VerifyInput{
		Candidates: s.specDraftTokens,
		Sample:     func(int) llama.Token { return 42 },
		Accept: func(int, llama.Token) bool {
			err := h.stopErr
			if id == 1 {
				first := h.slots[0]
				h.peerRead = !first.active && !h.slotAvailable(first) && first.job != nil && len(first.mtp.PendingHidden) == 1
				err = h.peerErr
			}
			s.processingSpecToken = true
			h.finishSlot(s, err)
			return s.active
		},
	}
}

func TestSpeculativeFinishWaitsForPeerVerification(t *testing.T) {
	for _, method := range []string{"mtp", "dspark", "dflash2"} {
		modes := []string{"error", "cancel"}
		if method != "dflash2" {
			modes = append(modes, "ordinary", "accepted-stop")
		}
		for _, mode := range modes {
			t.Run(method+"/"+mode, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				e := batchEngine{model: &Model{log: applog.DiscardLogger}}
				h := speculativeFinishHost{batchEngine: &e}
				for i := range 2 {
					s := &slot{id: i, seqID: llama.SeqId(i), active: true, specDraftTokens: []llama.Token{42}}
					s.job = &chatJob{ctx: t.Context(), ch: make(chan ChatResponse, 4)}
					s.span = trace.SpanFromContext(t.Context())
					s.mtp.PendingHidden = []float32{11}
					e.slots = append(e.slots, s)
				}
				switch method {
				case "mtp":
					e.speculation = mtp.New(&h)
				case "dspark":
					e.speculation = dspark.New(&h)
				case "dflash2":
					// Successful stops require native prefix finalization. Fail
					// the peer after its read to exercise only the error path.
					e.speculation = dflash2.New(&h)
					h.peerErr = errors.New("peer logprob extraction failed")
				}
				first := e.slots[0]
				switch mode {
				case "ordinary":
					first.specDraftTokens = nil
				case "error":
					h.stopErr = errors.New("output failed")
				case "cancel":
					first.job.ctx = ctx
					cancel()
					h.stopErr = ctx.Err()
				}
				e.model.activeStreams.Store(2)
				e.consumeTargetOutputs(t.Context(), nil)
				if !h.peerRead || !e.slotAvailable(first) || first.job != nil || e.model.activeStreams.Load() != 0 {
					t.Fatal("expected peer verification before release of both slots")
				}
				first.active = true
				first.job = &chatJob{ctx: t.Context(), ch: make(chan ChatResponse, 4)}
				first.span = trace.SpanFromContext(t.Context())
				if first.finishErr != nil || first.specDraftTokens != nil || len(first.mtp.PendingHidden) != 0 {
					t.Fatal("next request inherited terminal or draft state")
				}
				e.model.activeStreams.Store(1)
				h.stopErr = nil
				e.consumeTargetOutputs(t.Context(), nil)
				if !e.slotAvailable(first) || e.model.activeStreams.Load() != 0 {
					t.Fatal("next request did not finish")
				}
			})
		}
	}
}

type mtpCaptureHost struct {
	*batchEngine
	finalized bool
}

func (h *mtpCaptureHost) MatchVerifyInput(id int, _ []byte) mtp.VerifyInput {
	return mtp.VerifyInput{
		Candidates: h.slots[id].specDraftTokens,
		Sample:     func(int) llama.Token { return 42 },
		Accept:     func(int, llama.Token) bool { return true },
	}
}

func (h *mtpCaptureHost) CompleteSpeculativeFinalize(_ int, _ []byte, plan mtp.FinalizePlan, _ bool) {
	h.finalized = plan.Accepted == 1
}

func TestMTPVerifyCaptureFallback(t *testing.T) {
	fields := make(map[string]any)
	m := Model{draft: &sharedMTPDrafter{mtpAdapter{r: &mtp.Resources{}}}}
	m.log = func(_ context.Context, _ string, args ...any) {
		for i := 0; i < len(args); i += 2 {
			fields[args[i].(string)] = args[i+1]
		}
	}
	s := &slot{active: true, seqID: 7, job: &chatJob{ctx: t.Context()}, specDraftTokens: []llama.Token{42}, draftNPast: 4}
	s.mtp.TrackTargetRange(speculation.TargetRange{Start: 3, Count: 2})
	s.mtp.PendingHidden = []float32{1}
	e := batchEngine{model: &m, slots: []*slot{s}}
	h := mtpCaptureHost{batchEngine: &e}
	mtp.New(&h).AfterTargetDecode(nil)
	if !h.finalized || s.mtp.DisableReason != "verify-prenorm-capture" || s.draftNPast != 0 || len(s.mtp.PendingHidden) != 0 {
		t.Fatalf("expected target verification with disabled draft, got %+v", s.mtp)
	}
	cause, ok := fields["err"].(error)
	if !ok || !strings.Contains(cause.Error(), "[3..5)") || fields["accepted"] != 1 || fields["phase"] != "verify" || fields["slot"] != 0 || fields["seq"] != s.seqID {
		t.Errorf("missing capture diagnostics: %v", fields)
	}
}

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

func TestCanceledToolDeliverySlotReuse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parser := selectDefaultParser(Fingerprint{Architecture: "qwen3"})
		sm := parser.NewStateMachine()
		s := &slot{stateMachine: sm}
		e := batchEngine{model: &Model{parser: parser, log: applog.DiscardLogger}, slots: []*slot{s}, wakeCh: make(chan struct{}, 1)}
		e.speculation = speculation.NewDisabled(&e)
		start := func(ctx context.Context, capacity int) chan ChatResponse {
			ch := make(chan ChatResponse, capacity)
			s.active = true
			s.job = &chatJob{ctx: ctx, ch: ch, params: Params{Stream: true}, object: ObjectChatText}
			s.span = trace.SpanFromContext(ctx)
			e.model.activeStreams.Add(1)
			return ch
		}
		process := func(content string) {
			t.Helper()
			if got := e.processDecodedPiece(s, stopPiece{content: content}, -1, false); got.err != nil || got.parserEOG {
				t.Fatalf("processing %q: got %+v, want no error or EOG", content, got)
			}
		}
		readDelta := func(ch <-chan ChatResponse) ResponseToolCallDelta {
			t.Helper()
			resp := <-ch
			if len(resp.Choices) != 1 || resp.Choices[0].Delta == nil || len(resp.Choices[0].Delta.ToolCallDeltas) != 1 {
				t.Fatalf("response: got %+v, want one tool delta", resp)
			}
			return resp.Choices[0].Delta.ToolCallDeltas[0]
		}

		// The first start fills the channel. Park the second start while its
		// argument is still incomplete in the parser.
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ch := start(ctx, 1)
		process(`<tool_call>{"name":"first","arguments":{}}</tool_call>`)
		process(`<tool_call>{"name":"pending","arguments":{"old":"unfinished`)
		started := sm.(ToolCallDeltaStreamer).StartedToolCalls()
		if len(started) != 2 || started[0].ID == "" || started[1].ID == "" || started[1].Index != 1 || started[1].Function.Name != "pending" {
			t.Fatalf("starts: got %+v, want first and pending", started)
		}
		first, pending := started[0], started[1]
		e.releaseCanceledSlots()
		synctest.Wait()
		if s.delivery == nil || e.slotAvailable(s) || e.model.activeStreams.Load() != 1 {
			t.Fatal("blocked tool delivery did not retain the slot and stream")
		}
		cancel()
		<-e.wakeCh
		e.releaseCanceledSlots()
		if s.job != nil || !e.slotAvailable(s) || e.model.activeStreams.Load() != 0 || s.stateMachine != sm {
			t.Fatal("cancellation did not release the slot and stream with the same parser")
		}
		if got := readDelta(ch); got != first {
			t.Fatalf("buffered start: got %+v, want %+v", got, first)
		}
		if resp, ok := <-ch; ok {
			t.Fatalf("after cancellation: got %+v, want EOF", resp)
		}

		ch = start(t.Context(), 4)
		process(`<tool_call>{"name":"fresh","arguments":{"key":"new"}}</tool_call>`)
		e.finishSlot(s, nil)
		fresh := readDelta(ch)
		if fresh.Index != 0 || fresh.ID == "" || fresh.ID == first.ID || fresh.ID == pending.ID || fresh.Function.Name != "fresh" || fresh.Function.Arguments != "" {
			t.Fatalf("reused slot: got %+v, want fresh start at index 0 with a new ID", fresh)
		}
		if got := readDelta(ch); got.Index != 0 || got.Function.Arguments != `{"key":"new"}` {
			t.Fatalf("arguments: got %+v, want only new arguments at index 0", got)
		}
		final := <-ch
		if len(final.Choices) != 1 || final.Choices[0].Message == nil || len(final.Choices[0].Message.ToolCalls) != 1 {
			t.Fatalf("final response: got %+v, want one completed call", final)
		}
		if got := final.Choices[0].Message.ToolCalls[0]; got.Index != 0 || got.ID != fresh.ID || got.Function.Name != "fresh" {
			t.Errorf("completed call: got %+v, want identity %+v", got, fresh)
		}
		if _, ok := <-ch; ok || !e.slotAvailable(s) || e.model.activeStreams.Load() != 0 {
			t.Fatal("expected EOF and released slot and stream after reuse")
		}
	})
}

func TestTerminalDeliveryLifetime(t *testing.T) {
	for _, mode := range []string{"drain", "cancel", "shutdown", "mtp-drain"} {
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
				if mode == "mtp-drain" {
					e.speculation = mtp.New(&speculativeFinishHost{batchEngine: &e})
					e.consumeTargetOutputs(ctx, nil)
				} else {
					e.finishSlot(s, nil)
				}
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
				case "drain", "mtp-drain":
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
				if mode == "cancel" || mode == "shutdown" {
					<-ch // Already buffered final response.
				}
				if _, ok := <-ch; ok {
					t.Fatal("expected EOF")
				}
			})
		})
	}
}
