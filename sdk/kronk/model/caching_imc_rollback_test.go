package model

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace/noop"
)

// The tests in this file follow a rollback point through whole preparations:
// the real planner, the real staging and publication, and the real batch-loop
// exits. Only the native state transfers are replaced, by bytes that name the
// token prefix they were computed from.

// rollbackTestDrafts are the speculative setups a rollback point supports.
var rollbackTestDrafts = map[string]func() drafter{
	"target-only":  func() drafter { return nil },
	"mtp":          func() drafter { return &mtpDrafter{} },
	"separate-mtp": func() drafter { return &separateMTPDrafter{} },
	"shared-mtp":   func() drafter { return &sharedMTPDrafter{} },
}

// rollbackTestEngine returns an engine with two empty sessions. Writers in
// these tests build and extend the first; the second absorbs the rebuild a
// fork plans when no rollback point serves it.
func rollbackTestEngine(draft drafter) (*batchEngine, *imcSession) {
	sessions := make([]*imcSession, 2)
	for i := range sessions {
		sessions[i] = &imcSession{id: i, cache: &imcPrefix{}, kvState: &imcCheckpoint{}, seqID: imcSeqIDUnbound}
		if _, ok := draft.(draftKVExternalizer); ok {
			sessions[i].draftKVState = &imcCheckpoint{}
		}
	}
	session := sessions[0]
	m := Model{
		cfg: Config{PtrCacheMinTokens: new(100)}, log: applog.DiscardLogger, draft: draft,
		modelInfo:   ModelInfo{profile: modelprofile.Profile{Architecture: "qwen35"}},
		imcSessions: sessions,
	}
	e := batchEngine{model: &m}
	e.speculation = speculation.NewDisabled(&e)
	return &e, session
}

// rollbackTestTokens returns n distinct tokens starting at first.
func rollbackTestTokens(first, n int) []llama.Token {
	tokens := make([]llama.Token, n)
	for i := range tokens {
		tokens[i] = llama.Token(first + i)
	}
	return tokens
}

// rollbackTestState stands in for native state bytes. It encodes the token
// prefix the state was computed from, so a test can tell which content a
// checkpoint describes.
func rollbackTestState(prefix []llama.Token) []byte {
	return fmt.Appendf(nil, "%v", prefix)
}

func writeRollbackTestState(t *testing.T, store *imcCheckpoint, prefix []llama.Token) {
	t.Helper()

	state := rollbackTestState(prefix)
	copy(prepareTestStore(t, store, len(state)), state)
	commitTestStore(t, store, len(state))
}

// rollbackTestWriter plans a writable request for target with the real token
// planner and binds it to a slot the way chat admission and startSlot do for
// a queued text preparation.
func rollbackTestWriter(t *testing.T, ctx context.Context, m *Model, target []llama.Token) *slot {
	t.Helper()

	d := D{"messages": []D{{"role": "user", "content": fmt.Sprintf("request of %d tokens", len(target))}}}
	actual := append(slices.Clone(target), -1)
	plan := m.processIMCTokenPlan(ctx, d, actual, target, nil, time.Now())
	if plan.err != nil || plan.imcSession == nil || len(plan.imcNewCacheTokens) == 0 {
		t.Fatalf("writer plan for %d tokens: got %+v, want a writable session with an extension", len(target), plan)
	}

	_, span := noop.NewTracerProvider().Tracer("test").Start(ctx, "rollback")
	job := chatJob{
		id: "rollback", ctx: ctx, ch: make(chan ChatResponse, 2), d: d, object: ObjectChatText,
		samplerPromptTokens: plan.imcSamplerPromptTokens, tailTokens: plan.imcTailTokens,
		imcTokenPlan: plan.imcTokenPlan, imcMatchKind: plan.imcMatchKind,
		imcSession: plan.imcSession, imcSessionID: plan.imcSessionID, imcCacheHit: true,
		imcRestorePosition: plan.cacheIdx, imcReservationHeld: true,
		imcNewCacheTokens: plan.imcNewCacheTokens, imcNewTotalCached: plan.imcNewTotalCached,
		imcNewCachedMsgCount: plan.imcNewCachedMsgCount, imcNewMsgsHash: plan.imcNewMsgsHash,
		imcNewCachedTokens: plan.imcNewCachedTokens, imcExpectedRenderHash: plan.imcExpectedRenderHash,
	}

	return &slot{
		active: true, job: &job, span: span,
		imcPrep: &imcPreparation{
			cacheIdx: plan.cacheIdx, tokens: job.imcNewCachedTokens[plan.cacheIdx:], position: int(plan.cacheIdx),
		},
	}
}

// captureTestRollback advances a preparation to its rollback boundary and
// captures the point there. It stands in for snapshotIMCRollback, which needs
// a native context for the state bytes, and stages the point with the same
// calls. It returns the boundary, or 0 when the preparation captures none.
func captureTestRollback(t *testing.T, m *Model, s *slot) int {
	t.Helper()

	boundary := m.imcRollbackBoundary(s)
	if boundary == 0 {
		return 0
	}
	job := s.job
	session := job.imcSession
	prefix := job.imcNewCachedTokens[:boundary]

	m.imcStageRollback(job, 0, nil)
	writeRollbackTestState(t, &session.rollbackState, prefix)
	var hidden []float32
	if m.draft != nil {
		hidden = []float32{float32(boundary)}
	}
	if _, ok := m.draft.(draftKVExternalizer); ok {
		writeRollbackTestState(t, &session.rollbackDraftState, prefix)
	}
	m.imcStageRollback(job, boundary, hidden)

	s.imcPrep.nextToken = boundary - int(s.imcPrep.cacheIdx)
	s.imcPrep.position = boundary
	return boundary
}

// commitTestRollbackWriter runs the real commit and stores a full snapshot,
// and the independent draft snapshot, for the committed prefix. They stand in
// for the native snapshots finishStartSlot takes before it publishes.
func commitTestRollbackWriter(t *testing.T, m *Model, s *slot) {
	t.Helper()

	job := s.job
	session := job.imcSession
	m.imcCommitSession(job.ctx, session, job.imcNewMsgsHash, job.imcNewTotalCached,
		job.imcNewCachedMsgCount, job.imcNewCachedTokens, false, nil, job.imcExpectedRenderHash)
	writeRollbackTestState(t, session.kvState, job.imcNewCachedTokens)
	if session.draftKVState != nil {
		writeRollbackTestState(t, session.draftKVState, job.imcNewCachedTokens)
		m.cacheMu.Lock()
		session.pendingH = append(session.pendingH[:0], float32(job.imcNewTotalCached))
		m.cacheMu.Unlock()
	}
}

// publishTestRollbackWriter completes a writer's preparation the way
// finishStartSlot does after a successful snapshot.
func publishTestRollbackWriter(t *testing.T, m *Model, s *slot) {
	t.Helper()

	commitTestRollbackWriter(t, m, s)
	job := s.job
	job.imcReservationHeld = m.imcPublishSession(job.imcSession, job.imcRollbackPosition)
	s.active = false
	s.imcPrep = nil
}

// rollbackTestFork returns a request that keeps content up to boundary and
// then asks something else.
func rollbackTestFork(content []llama.Token, boundary int) []llama.Token {
	return append(slices.Clone(content[:boundary]), rollbackTestTokens(20000, 50)...)
}

// requireTestRollbackPoint fails unless a fork of content at boundary borrows
// a rollback point whose target and MTP companion state describe exactly
// content[:boundary].
func requireTestRollbackPoint(t *testing.T, m *Model, content []llama.Token, boundary int) {
	t.Helper()

	source, position := m.borrowIMCRollbackCheckpoint(rollbackTestFork(content, boundary))
	if source == nil || position != boundary {
		t.Fatalf("rollback point: got source %v at %d, want one at %d", source != nil, position, boundary)
	}
	defer m.releaseIMCTextCheckpoint(source)

	want := rollbackTestState(content[:boundary])
	if got := bytesTestStore(t, &source.rollbackState); !bytes.Equal(got, want) {
		t.Fatalf("rollback point at %d: target state was not captured from the published content", boundary)
	}
	if m.draft != nil && !slices.Equal(source.rollbackPendingH, []float32{float32(boundary)}) {
		t.Fatalf("rollback point at %d: got hidden state %v, want the one captured at the boundary", boundary, source.rollbackPendingH)
	}
	if _, ok := m.draft.(draftKVExternalizer); ok {
		if got := bytesTestStore(t, &source.rollbackDraftState); !bytes.Equal(got, want) {
			t.Fatalf("rollback point at %d: draft state was not captured from the published content", boundary)
		}
	}
	if got, want := source.snapshotBytes, imcSnapshotBytes(source.kvState, source.draftKVState, source.pendingH)+source.rollbackBytes(); got != want {
		t.Fatalf("rollback point at %d: got %d reported snapshot bytes, want %d including the partial state", boundary, got, want)
	}
}

// requireNoTestRollbackPoint fails if a fork of content at boundary is planned
// against, or can borrow, any rollback point.
func requireNoTestRollbackPoint(t *testing.T, m *Model, content []llama.Token, boundary int) {
	t.Helper()

	fork := rollbackTestFork(content, boundary)
	d := D{"messages": []D{{"role": "user", "content": "changed question"}}}
	plan := m.processIMCTokenPlan(t.Context(), d, append(slices.Clone(fork), -1), fork, nil, time.Now())
	if plan.err != nil {
		t.Fatalf("fork plan: %v", plan.err)
	}
	if plan.imcSession != nil {
		if plan.cacheIdx != 0 {
			t.Fatalf("fork plan at %d: got a writable match at %d, want a rebuild or a rollback", boundary, plan.cacheIdx)
		}
		m.imcReleaseReservation(plan.imcSession.id)
	}
	if plan.imcMatchKind == "rollback" {
		t.Errorf("fork plan at %d: got match kind %q, want no rollback point", boundary, plan.imcMatchKind)
	}
	if source, position := m.borrowIMCRollbackCheckpoint(fork); source != nil {
		m.releaseIMCTextCheckpoint(source)
		t.Errorf("fork at %d: session %d offers a rollback point at %d of %d published tokens",
			boundary, source.id, position, len(source.cache.cachedTokens))
	}
}

// TestIMCRollbackAbandonedAppendDropsPoint covers an append that captures a
// rollback point and never publishes. A later, shorter append then publishes
// different content past that boundary and captures no point of its own; the
// abandoned append's state must not become a rollback point for it.
func TestIMCRollbackAbandonedAppendDropsPoint(t *testing.T) {
	const (
		baseLen   = 1000
		firstAdd  = 600
		secondAdd = 500
	)
	base := rollbackTestTokens(1, baseLen)
	first := append(slices.Clone(base), rollbackTestTokens(5000, firstAdd)...)
	second := append(slices.Clone(base), rollbackTestTokens(9000, secondAdd)...)

	abandons := map[string]func(*batchEngine, *slot, context.CancelFunc){
		// The request is cancelled while chunks remain; the batch loop notices
		// on its next preparation turn.
		"cancelled": func(e *batchEngine, s *slot, cancel context.CancelFunc) {
			cancel()
			e.advanceIMCPreparation(nil)
		},
		// A later chunk fails to decode, or the engine drains the slot.
		"failed": func(e *batchEngine, s *slot, _ context.CancelFunc) {
			e.finishSlot(s, errors.New("start-slot: imc decode: test failure"))
		},
		// Every exit ends in this release. Finishing a slot with a drafter
		// needs its native context, so the MTP setups stop here.
		"released": func(e *batchEngine, s *slot, _ context.CancelFunc) {
			s.job.releaseIMCReservation(e.model)
			s.active = false
		},
	}

	for draftName, newDraft := range rollbackTestDrafts {
		for abandonName, abandon := range abandons {
			if draftName != "target-only" && abandonName != "released" {
				continue
			}
			t.Run(draftName+"/"+abandonName, func(t *testing.T) {
				e, session := rollbackTestEngine(newDraft())
				m := e.model

				// The session is published with the base conversation and
				// its own rollback point.
				builder := rollbackTestWriter(t, t.Context(), m, base)
				built := captureTestRollback(t, m, builder)
				publishTestRollbackWriter(t, m, builder)
				requireTestRollbackPoint(t, m, base, built)

				// An append reaches its rollback boundary, which lies beyond
				// the published prefix, and replaces the session's partial
				// state there.
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				w1 := rollbackTestWriter(t, ctx, m, first)
				if w1.job.imcSession != session || w1.imcPrep.cacheIdx != baseLen {
					t.Fatalf("first append: got session %p at %d, want the published session at %d", w1.job.imcSession, w1.imcPrep.cacheIdx, baseLen)
				}
				stale := captureTestRollback(t, m, w1)
				if stale != baseLen+firstAdd-512 {
					t.Fatalf("first append rollback boundary: got %d, want %d", stale, baseLen+firstAdd-512)
				}

				// The append ends before its last chunk. The batch loop
				// finishes the slot and releases the reservation.
				e.slots = []*slot{w1}
				abandon(e, w1, cancel)
				if w1.active || session.reserved {
					t.Fatalf("abandoned append: slot active=%t session reserved=%t, want both false", w1.active, session.reserved)
				}
				if !slices.Equal(session.cache.cachedTokens, base) || session.prefixLen != baseLen {
					t.Fatalf("abandoned append changed the published prefix: %d tokens, prefixLen %d", len(session.cache.cachedTokens), session.prefixLen)
				}
				// The partial state was overwritten, so the base point is gone
				// too, and the published checkpoint remains appendable.
				requireNoTestRollbackPoint(t, m, base, built)

				// A shorter append publishes different content past the old
				// boundary, and is too short to capture a point of its own.
				w2 := rollbackTestWriter(t, t.Context(), m, second)
				if w2.job.imcSession != session || w2.imcPrep.cacheIdx != baseLen {
					t.Fatalf("second append: got session %p at %d, want the published session at %d", w2.job.imcSession, w2.imcPrep.cacheIdx, baseLen)
				}
				if got := captureTestRollback(t, m, w2); got != 0 {
					t.Fatalf("second append rollback boundary: got %d, want 0", got)
				}
				publishTestRollbackWriter(t, m, w2)
				if !slices.Equal(session.cache.cachedTokens, second) || session.prefixLen != len(second) || session.reserved {
					t.Fatalf("second append was not published: %d tokens, prefixLen %d, reserved %t", len(session.cache.cachedTokens), session.prefixLen, session.reserved)
				}

				// A request that keeps the published content up to the old
				// boundary and then changes must not be offered the abandoned
				// append's state.
				requireNoTestRollbackPoint(t, m, second, stale)

				// The next append long enough to capture a point publishes it.
				third := append(slices.Clone(second), rollbackTestTokens(13000, 700)...)
				w3 := rollbackTestWriter(t, t.Context(), m, third)
				captured := captureTestRollback(t, m, w3)
				publishTestRollbackWriter(t, m, w3)
				requireTestRollbackPoint(t, m, third, captured)
			})
		}
	}
}

// TestIMCRollbackPublishedAppendKeepsPoint covers the appends that do publish:
// a captured point is offered only from publication, and a later append too
// short to capture one keeps the older point, which still describes a prefix
// of the published content.
func TestIMCRollbackPublishedAppendKeepsPoint(t *testing.T) {
	base := rollbackTestTokens(1, 1000)
	first := append(slices.Clone(base), rollbackTestTokens(5000, 600)...)
	second := append(slices.Clone(first), rollbackTestTokens(9000, 100)...)

	for draftName, newDraft := range rollbackTestDrafts {
		t.Run(draftName, func(t *testing.T) {
			e, session := rollbackTestEngine(newDraft())
			m := e.model

			builder := rollbackTestWriter(t, t.Context(), m, base)
			built := captureTestRollback(t, m, builder)
			publishTestRollbackWriter(t, m, builder)
			requireTestRollbackPoint(t, m, base, built)

			// Between capture and publication the session still advertises
			// the base checkpoint, which the new partial state does not match.
			w1 := rollbackTestWriter(t, t.Context(), m, first)
			captured := captureTestRollback(t, m, w1)
			if captured <= len(base) {
				t.Fatalf("first append rollback boundary: got %d, want one beyond the %d published tokens", captured, len(base))
			}
			if source, position := m.borrowIMCRollbackCheckpoint(rollbackTestFork(base, built)); source != nil {
				t.Fatalf("unpublished append: session offers a rollback point at %d over overwritten state", position)
			}
			commitTestRollbackWriter(t, m, w1)
			if source, position := m.borrowIMCRollbackCheckpoint(rollbackTestFork(first, captured)); source != nil {
				t.Fatalf("committed, unpublished append: session offers a rollback point at %d", position)
			}
			w1.job.imcReservationHeld = m.imcPublishSession(session, w1.job.imcRollbackPosition)
			requireTestRollbackPoint(t, m, first, captured)

			w2 := rollbackTestWriter(t, t.Context(), m, second)
			if got := captureTestRollback(t, m, w2); got != 0 {
				t.Fatalf("short append rollback boundary: got %d, want 0", got)
			}
			publishTestRollbackWriter(t, m, w2)
			requireTestRollbackPoint(t, m, second, captured)
		})
	}
}

// TestIMCRollbackInvalidatedAppendDropsPoint covers a failure after the
// commit: invalidating the working checkpoint takes the staged point, its MTP
// companion state and their committed bytes with it.
func TestIMCRollbackInvalidatedAppendDropsPoint(t *testing.T) {
	base := rollbackTestTokens(1, 1000)
	first := append(slices.Clone(base), rollbackTestTokens(5000, 600)...)

	for draftName, newDraft := range rollbackTestDrafts {
		t.Run(draftName, func(t *testing.T) {
			e, session := rollbackTestEngine(newDraft())
			m := e.model

			builder := rollbackTestWriter(t, t.Context(), m, base)
			captureTestRollback(t, m, builder)
			publishTestRollbackWriter(t, m, builder)

			w1 := rollbackTestWriter(t, t.Context(), m, first)
			captured := captureTestRollback(t, m, w1)
			commitTestRollbackWriter(t, m, w1)

			// The full snapshot fails: finishStartSlot invalidates the
			// committed session, and finishing the slot releases it.
			if err := m.imcInvalidateReservedSession(t.Context(), session); err != nil {
				t.Fatal(err)
			}
			w1.job.releaseIMCReservation(m)

			if session.reserved || session.rollbackPosition != 0 || len(session.rollbackPendingH) != 0 ||
				session.rollbackState.Len() != 0 || session.rollbackDraftState.Len() != 0 {
				t.Fatalf("invalidated append: reserved=%t position=%d hidden=%d state=%d draft=%d, want an empty unreserved session",
					session.reserved, session.rollbackPosition, len(session.rollbackPendingH),
					session.rollbackState.Len(), session.rollbackDraftState.Len())
			}
			if got, want := session.snapshotBytes, imcSnapshotBytes(session.kvState, session.draftKVState, session.pendingH)+session.rollbackBytes(); got != want {
				t.Fatalf("invalidated append: got %d reported snapshot bytes, want the retained %d", got, want)
			}
			requireNoTestRollbackPoint(t, m, first, captured)
		})
	}
}
