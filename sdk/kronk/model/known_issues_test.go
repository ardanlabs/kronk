package model

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
	"go.opentelemetry.io/otel/trace/noop"
)

// The tests in this file reproduce IMC defects that the TLA+ model in
// .tla/imc predicts. Each asserts the correct behavior, so each fails against
// the current code and is skipped unless KRONK_KNOWN_ISSUES=1.
//
//	KRONK_KNOWN_ISSUES=1 go test ./sdk/kronk/model/ -run TestKnownIssue -count=1

// skipKnownIssue skips a reproduction of a known IMC defect unless the
// developer opted in with KRONK_KNOWN_ISSUES=1.
func skipKnownIssue(t *testing.T, issue, invariant string) {
	t.Helper()

	if os.Getenv("KRONK_KNOWN_ISSUES") == "1" {
		return
	}

	t.Skipf("known issue: %s; see .tla/imc/IMCPublicationKnown.cfg (%s)", issue, invariant)
}

// knownIssueTokens returns n distinct tokens starting at first.
func knownIssueTokens(first, n int) []llama.Token {
	tokens := make([]llama.Token, n)
	for i := range tokens {
		tokens[i] = llama.Token(first + i)
	}
	return tokens
}

// knownIssueState stands in for native state bytes. It encodes the token
// prefix the state was computed from, so a test can tell which content a
// checkpoint describes.
func knownIssueState(prefix []llama.Token) []byte {
	return fmt.Appendf(nil, "%v", prefix)
}

// knownIssueWriter plans a writable request for target with the real token
// planner and binds it to a slot the way chat admission and startSlot do for
// a queued text preparation.
func knownIssueWriter(t *testing.T, ctx context.Context, m *Model, target []llama.Token) *slot {
	t.Helper()

	d := D{"messages": []D{{"role": "user", "content": fmt.Sprintf("request of %d tokens", len(target))}}}
	actual := append(slices.Clone(target), -1)
	plan := m.processIMCTokenPlan(ctx, d, actual, target, nil, time.Now())
	if plan.err != nil || plan.imcSession == nil || len(plan.imcNewCacheTokens) == 0 {
		t.Fatalf("writer plan for %d tokens: got %+v, want a writable session with an extension", len(target), plan)
	}

	_, span := noop.NewTracerProvider().Tracer("test").Start(ctx, "known-issue")
	job := chatJob{
		id: "known-issue", ctx: ctx, ch: make(chan ChatResponse, 2), d: d, object: ObjectChatText,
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

// knownIssuePublish completes a writer's preparation: the real commit, a
// full snapshot for the committed prefix, and the real publication.
func knownIssuePublish(t *testing.T, m *Model, s *slot) {
	t.Helper()

	job := s.job
	session := job.imcSession
	m.imcCommitSession(job.ctx, session, job.imcNewMsgsHash, job.imcNewTotalCached,
		job.imcNewCachedMsgCount, job.imcNewCachedTokens, false, nil, job.imcExpectedRenderHash)

	// Stands in for the native full snapshot finishStartSlot takes before it
	// publishes.
	state := knownIssueState(job.imcNewCachedTokens)
	copy(prepareTestStore(t, session.kvState, len(state)), state)
	commitTestStore(t, session.kvState, len(state))

	m.imcPublishSession(session)
	job.imcReservationHeld = false
	s.active = false
	s.imcPrep = nil
}

// TestKnownIssueCancelledAppendLeavesStaleRollbackPoint reproduces a rollback
// point that outlives the append that captured it. A cancelled append leaves
// its RAM-only partial state on the session; a later, shorter append then
// publishes different content past that boundary, and the planner offers the
// old state as a rollback point for the new content.
func TestKnownIssueCancelledAppendLeavesStaleRollbackPoint(t *testing.T) {
	skipKnownIssue(t, "a cancelled append leaves its rollback point on the session and a later shorter append makes it usable for different content", "RollbackPaired")

	const (
		baseLen   = 1000
		firstAdd  = 600
		secondAdd = 500
	)
	base := knownIssueTokens(1, baseLen)
	first := append(slices.Clone(base), knownIssueTokens(5000, firstAdd)...)
	second := append(slices.Clone(base), knownIssueTokens(9000, secondAdd)...)

	session := &imcSession{cache: &imcPrefix{}, kvState: &imcCheckpoint{}, seqID: imcSeqIDUnbound}
	m := Model{
		cfg: Config{PtrCacheMinTokens: new(100)}, log: applog.DiscardLogger,
		modelInfo:   ModelInfo{profile: modelprofile.Profile{Architecture: "qwen35"}},
		imcSessions: []*imcSession{session},
	}
	e := batchEngine{model: &m}
	e.speculation = speculation.NewDisabled(&e)

	// Step 1: the session is published with the base conversation.
	builder := knownIssueWriter(t, t.Context(), &m, base)
	knownIssuePublish(t, &m, builder)

	// Step 2: a writer appends to the session and reaches its rollback
	// boundary, which lies beyond the published prefix.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w1 := knownIssueWriter(t, ctx, &m, first)
	if w1.job.imcSession != session || w1.imcPrep.cacheIdx != baseLen {
		t.Fatalf("first append: got session %p at %d, want the published session at %d", w1.job.imcSession, w1.imcPrep.cacheIdx, baseLen)
	}
	boundary := m.imcRollbackBoundary(w1)
	if boundary != baseLen+firstAdd-512 {
		t.Fatalf("first append rollback boundary: got %d, want %d", boundary, baseLen+firstAdd-512)
	}

	// Stands in for snapshotIMCRollback, which needs a native context to
	// extract the partial state: it stores the bytes in rollbackState and
	// records the boundary in rollbackPosition, and nothing else.
	state := knownIssueState(first[:boundary])
	copy(prepareTestStore(t, &session.rollbackState, len(state)), state)
	commitTestStore(t, &session.rollbackState, len(state))
	m.cacheMu.Lock()
	session.rollbackPosition = boundary
	m.cacheMu.Unlock()
	w1.imcPrep.nextToken = boundary - baseLen
	w1.imcPrep.position = boundary

	// Step 3: the writer is cancelled before its last chunk. The batch loop
	// finishes the slot and releases the reservation.
	cancel()
	e.slots = []*slot{w1}
	e.advanceIMCPreparation(nil)
	if w1.active || session.reserved {
		t.Fatalf("cancelled append: slot active=%t session reserved=%t, want both false", w1.active, session.reserved)
	}
	if !slices.Equal(session.cache.cachedTokens, base) || session.prefixLen != baseLen {
		t.Fatalf("cancelled append changed the published prefix: %d tokens, prefixLen %d", len(session.cache.cachedTokens), session.prefixLen)
	}

	// Step 4: a shorter append publishes different content past the old
	// boundary, and is too short to capture a rollback point of its own.
	w2 := knownIssueWriter(t, t.Context(), &m, second)
	if w2.job.imcSession != session || w2.imcPrep.cacheIdx != baseLen {
		t.Fatalf("second append: got session %p at %d, want the published session at %d", w2.job.imcSession, w2.imcPrep.cacheIdx, baseLen)
	}
	if got := m.imcRollbackBoundary(w2); got != 0 {
		t.Fatalf("second append rollback boundary: got %d, want 0", got)
	}
	knownIssuePublish(t, &m, w2)
	if !slices.Equal(session.cache.cachedTokens, second) || session.prefixLen != len(second) || session.reserved {
		t.Fatalf("second append was not published: %d tokens, prefixLen %d, reserved %t", len(session.cache.cachedTokens), session.prefixLen, session.reserved)
	}

	// Step 5: a request that keeps the published content up to the old
	// boundary and then changes must not be offered the cancelled append's
	// state.
	fork := append(slices.Clone(second[:boundary]), knownIssueTokens(20000, 50)...)
	d := D{"messages": []D{{"role": "user", "content": "changed question"}}}
	plan := m.processIMCTokenPlan(t.Context(), d, append(slices.Clone(fork), -1), fork, nil, time.Now())
	if plan.err != nil {
		t.Fatalf("fork plan: %v", plan.err)
	}

	source, position := m.borrowIMCRollbackCheckpoint(fork)
	if source == nil {
		if plan.imcMatchKind == "rollback" {
			t.Errorf("fork plan: got match kind %q with no rollback point to borrow", plan.imcMatchKind)
		}
		return
	}
	defer m.releaseIMCTextCheckpoint(source)

	got := bytesTestStore(t, &source.rollbackState)
	want := knownIssueState(source.cache.cachedTokens[:position])
	if !bytes.Equal(got, want) {
		t.Errorf("fork plan match kind %q: session %d offers a rollback point at %d of %d published tokens, "+
			"but its state was captured from the cancelled append (first differing token at %d)",
			plan.imcMatchKind, source.id, position, len(source.cache.cachedTokens),
			commonTokenPrefixLen(first, source.cache.cachedTokens))
	}
}
