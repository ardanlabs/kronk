package model

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace/noop"
)

func TestIMCMediaSetup(t *testing.T) {
	workerErr := errors.New("tokenization failed")
	for _, tt := range []struct {
		name     string
		kind     string
		physical int
		wantErr  error
	}{
		{"cancel", "rebuild", 0, context.Canceled},
		{"worker error", "media-append", 0, workerErr},
		{"build full", "rebuild", 4094, ErrInvalidRequest},
		{"append full", "media-append", 4094, ErrInvalidRequest},
		{"exact full", "exact", 4094, ErrInvalidRequest},
		{"build fits", "rebuild", 4093, nil},
		{"append fits", "media-append", 4093, nil},
		{"exact fits", "exact", 4093, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tracer := noop.NewTracerProvider().Tracer("test")
			_, span := tracer.Start(ctx, "request")
			m := Model{cfg: Config{PtrContextWindow: new(4096)}, log: applog.DiscardLogger}
			session := &imcSession{seqID: imcSeqIDUnbound, cache: &imcPrefix{}, kvState: &imcCheckpoint{}}
			m.imcSessions = []*imcSession{session}
			d := D{"messages": []D{{"role": "user", "content": "test"}}}
			image := promptUnit{isMedia: true}
			stable := mediaPlan(promptUnit{token: 1}, image)
			if tt.kind != "rebuild" {
				cells := tt.physical
				if tt.kind == "media-append" {
					cells = 128
					stable = mediaPlan(promptUnit{token: 1}, image, image)
				}
				session.kvState = populatedTestSessionStore(t)
				session.cache = &imcPrefix{
					hasMedia: true, useMRoPE: true, nextLogicalPos: 17, totalTokensCached: cells,
					promptPlan: mediaPlan(promptUnit{token: 1}, image), samplerPromptTokens: []llama.Token{1},
					mediaKVCounts: []int{cells - 1}, mediaNativeChunks: []imcMediaChunk{{kind: imcMediaChunkImage, nTokens: cells - 1, nPos: 16}},
				}
				session.cache.cachedRenderInputHash, _ = m.imcRenderFingerprint(d, dMessages(d))
				publishTestIMCPrefixes(&m)
			}
			actual := mediaPlan(append(stable.units, promptUnit{token: 2}, promptUnit{token: 3})...)
			plan := m.processIMCMediaPlans(ctx, d, actual, stable, []llama.Token{2, 3}, nil, time.Now())
			if plan.err != nil || plan.imcMatchKind != tt.kind || !session.reserved {
				t.Fatalf("plan: got %q, reserved %v, error %v, want reserved %q", plan.imcMatchKind, session.reserved, plan.err, tt.kind)
			}
			store, size, cells, hash := session.kvState, session.kvState.Len(), session.cache.totalTokensCached, session.prefixHash
			ch := make(chan ChatResponse, 1)
			job := chatJob{
				ctx: ctx, ch: ch, params: Params{MaxTokens: 32},
				imcSession: session, imcCacheHit: true, imcReservationHeld: true, imcTokenPlan: true,
				imcExpectation: plan.imcExpectation, imcRestorePosition: plan.cacheIdx, imcPhysicalCached: plan.imcExpectedTokens,
				imcSessionUseMRoPE: session.cache.useMRoPE, imcNewTotalCached: plan.imcNewTotalCached, tailTokens: plan.imcTailTokens,
				imcMediaBuild: plan.imcMediaBuild, imcMediaAppend: plan.imcMediaAppend, imcMediaAnchorAdvance: plan.imcMediaAnchorAdvance,
			}
			neighbor := chatJob{ctx: t.Context()}
			live := slot{active: true, job: &neighbor}
			s := slot{id: 1, seqID: 1, active: true, job: &job, span: span}
			e := batchEngine{model: &m, slots: []*slot{&live, &s}}
			e.speculation = speculation.NewDisabled(&e)
			m.activeStreams.Store(2)

			cleanups := 0
			if job.imcMediaBuild || job.imcMediaAppend {
				p := mediaSetup{done: make(chan struct{}), cancel: func() { cleanups++ }}
				s.mediaSetup = &p
				if errors.Is(tt.wantErr, context.Canceled) {
					cancel()
				}
				e.releaseCanceledSlots()
				e.resumeMediaSetup(nil)
				if !s.active || s.job != &job || s.mediaSetup != &p || p.ready || cleanups != 0 || !session.reserved || m.activeStreams.Load() != 2 {
					t.Fatal("worker lost ownership before completion")
				}
				if tt.physical == 0 {
					p.err = workerErr
				} else {
					_, mediaSpan := tracer.Start(ctx, "media")
					p.media = &imcMediaPreparation{span: mediaSpan, totalPhysicalTokens: tt.physical}
				}
				close(p.done)
			}

			// Stop accepted requests at the budget gate, before native restore.
			if tt.wantErr == nil {
				if !e.applyIMCPromptBudget(&s) || s.nPrompt != 4095 || job.params.MaxTokens != 1 {
					t.Fatalf("budget: got prompt %d, output %d, want 4095, 1", s.nPrompt, job.params.MaxTokens)
				}
				e.finishSlot(&s, context.Canceled)
				return
			}
			if tt.kind == "exact" {
				e.startSlot(&s, &job, nil)
			} else {
				e.resumeMediaSetup(nil)
				e.resumeMediaSetup(nil)
				if cleanups != 1 {
					t.Errorf("cleanups: got %d, want 1", cleanups)
				}
			}
			if s.active || s.job != nil || s.mediaSetup != nil || session.reserved || job.imcReservationHeld {
				t.Fatal("failed request retained its slot or reservation")
			}
			if !live.active || live.job != &neighbor || m.activeStreams.Load() != 1 {
				t.Fatal("expected only the neighboring request to remain active")
			}
			if session.kvState != store || store.Len() != size || session.cache.totalTokensCached != cells || session.prefixHash != hash {
				t.Fatal("failed request changed the published checkpoint")
			}
			select {
			case resp := <-ch:
				if !errors.Is(resp.internal.cause, tt.wantErr) {
					t.Errorf("response: got %v, want %v", resp.internal.cause, tt.wantErr)
				}
			default:
				t.Fatal("missing error response")
			}
			select {
			case _, ok := <-ch:
				if ok {
					t.Fatal("extra response")
				}
			default:
				t.Fatal("output channel still open")
			}
		})
	}
}
