package model

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func rollbackTestProfile(architecture string) modelprofile.Profile {
	return arch.Resolve(map[string]string{"general.architecture": architecture})
}

func TestIMCRollbackForkPreservesParent(t *testing.T) {
	for _, architecture := range []string{"qwen35", "qwen35moe", "qwen4exp", "gemma4", "nemotron_h_moe", "nemochonk"} {
		drafts := []drafter{nil, &mtpDrafter{}, &separateMTPDrafter{}, &sharedMTPDrafter{}}
		if architecture == "nemochonk" {
			drafts = []drafter{nil, &separateMTPDrafter{}}
		}
		for _, draft := range drafts {
			name := "target-only"
			if draft != nil {
				name = draft.kind().String()
			}
			t.Run(architecture+"/"+name, func(t *testing.T) {
				parent := &imcSession{
					cache:   &imcPrefix{cachedTokens: []llama.Token{1, 2, 3, 4, 5}, totalTokensCached: 5},
					kvState: populatedTestSessionStore(t), rollbackState: *populatedTestSessionStore(t), rollbackPosition: 3,
					draftKVState: populatedTestSessionStore(t), rollbackDraftState: *populatedTestSessionStore(t),
					pendingH: []float32{11, 13}, rollbackPendingH: []float32{3, 7},
				}
				m := Model{cfg: Config{PtrCacheMinTokens: new(1)}, log: applog.DiscardLogger, draft: draft,
					modelInfo: ModelInfo{profile: rollbackTestProfile(architecture)}, imcSessions: []*imcSession{parent}}
				publishTestIMCPrefixes(&m)
				d := D{"messages": []D{{"role": "user", "content": "forked question"}}}
				plan := m.processIMCTokenPlan(t.Context(), d, []llama.Token{1, 2, 3, 8, 9, 10}, []llama.Token{1, 2, 3, 8, 9}, nil, time.Now())
				if plan.err != nil || plan.imcReadTarget != 5 || plan.imcSession != nil || parent.reserved {
					t.Fatalf("fork plan took writable ownership: %+v", plan)
				}
				if !slices.Equal(plan.imcTailTokens, []llama.Token{1, 2, 3, 8, 9, 10}) {
					t.Fatal("fork miss did not retain the complete prompt for cold prefill")
				}
				for range 2 {
					source, position := m.borrowIMCRollbackCheckpoint([]llama.Token{1, 2, 3, 8, 9})
					if source != parent || position != 3 {
						t.Fatalf("read-only source/position = %p/%d, want parent/3", source, position)
					}
					m.cacheMu.Lock()
					victim := m.imcRebuildSession()
					m.cacheMu.Unlock()
					if victim != nil {
						t.Fatal("replacement selected a borrowed parent")
					}
					m.releaseIMCTextCheckpoint(source)
				}
				if source, _ := m.borrowIMCRollbackCheckpoint([]llama.Token{1, 2, 9, 4, 5}); source != nil {
					t.Fatal("fork reused a checkpoint after divergence before its boundary")
				}
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				e := batchEngine{model: &m}
				job := chatJob{ctx: ctx, samplerPromptTokens: []llama.Token{1, 2, 3, 8, 9, 10}, imcReadTarget: 5}
				if _, err := e.restoreReadOnlyIMC(nil, &job); !errors.Is(err, context.Canceled) || parent.restoring || parent.rollbackState.Len() == 0 {
					t.Fatalf("canceled fork changed parent or leaked its borrow: %v", err)
				}
				appendPlan := m.processIMCTokenPlan(t.Context(), d, []llama.Token{1, 2, 3, 4, 5, 6, 7}, []llama.Token{1, 2, 3, 4, 5, 6}, nil, time.Now())
				if appendPlan.err != nil || appendPlan.imcSession != parent || appendPlan.cacheIdx != 5 || appendPlan.imcReadTarget != 0 {
					t.Fatalf("parent continuation lost its writable prefix: %+v", appendPlan)
				}
				m.imcCommitSession(t.Context(), parent, "next", 6, 2, []llama.Token{1, 2, 3, 4, 5, 6}, false, nil, "next-render")
				if source, _ := m.borrowIMCRollbackCheckpoint([]llama.Token{1, 2, 3, 8, 9}); source != nil {
					t.Fatal("fork accepted unpublished metadata over the previous full snapshot")
				}
				m.imcReleaseReservation(parent.id)
				if err := resetSessionStores(t.Context(), parent); err != nil {
					t.Fatal(err)
				}
				resetSessionMetadata(parent)
				if len(parent.rollbackPendingH) != 0 || parent.rollbackDraftState.Len() != 0 {
					t.Fatal("reset retained a usable MTP rollback checkpoint")
				}
				if source, _ := m.borrowIMCRollbackCheckpoint([]llama.Token{1, 2, 3, 8, 9}); source != nil {
					t.Fatal("reset left a reusable rollback checkpoint")
				}
			})
		}
	}
}

func TestIMCRollbackUnsupportedPaths(t *testing.T) {
	for _, draft := range []drafter{&mtpDrafter{}, &sharedMTPDrafter{}} {
		nemo := Model{modelInfo: ModelInfo{profile: rollbackTestProfile("nemochonk")}, draft: draft}
		if nemo.imcRollbackEligible() {
			t.Errorf("NemoChonk rollback accepted %T", draft)
		}
	}

	qwen := rollbackTestProfile("qwen35")
	noCache := qwen
	noCache.NoPersistentCache = true
	gemma := rollbackTestProfile("gemma4")

	for _, tt := range []struct {
		name    string
		profile modelprofile.Profile
		draft   drafter
		media   bool
	}{
		{name: "unvalidated architecture", profile: rollbackTestProfile("gemma3")},
		{name: "no persistent cache", profile: noCache},
		{name: "classic draft", profile: qwen, draft: &classicDrafter{}},
		{name: "missing MTP pair", profile: qwen, draft: &mtpDrafter{}},
		{name: "media", profile: qwen, media: true},
		{name: "missing Gemma hidden state", profile: gemma, draft: &sharedMTPDrafter{}},
		{name: "gemma media", profile: gemma, media: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &imcSession{cache: &imcPrefix{cachedTokens: []llama.Token{1, 2, 3}, totalTokensCached: 3, hasMedia: tt.media},
				kvState: populatedTestSessionStore(t), rollbackState: *populatedTestSessionStore(t), rollbackPosition: 2}
			m := Model{cfg: Config{PtrCacheMinTokens: new(1)}, draft: tt.draft,
				modelInfo: ModelInfo{profile: tt.profile}, imcSessions: []*imcSession{s}}
			publishTestIMCPrefixes(&m)
			if source, _ := m.borrowIMCRollbackCheckpoint([]llama.Token{1, 2, 8}); source != nil {
				t.Fatal("unsupported request reused rollback state")
			}
		})
	}
}

func TestIMCReadOnlyCheckpointOwnership(t *testing.T) {
	for _, writerFirst := range []bool{false, true} {
		name := "reader-first"
		if writerFirst {
			name = "writer-first"
		}
		t.Run(name, func(t *testing.T) {
			prefix := []llama.Token{1, 2}
			s := &imcSession{cache: &imcPrefix{cachedTokens: prefix, totalTokensCached: 2}, kvState: populatedTestSessionStore(t)}
			m := Model{cfg: Config{PtrCacheMinTokens: new(1)}, log: applog.DiscardLogger, imcSessions: []*imcSession{s}}
			publishTestIMCPrefixes(&m)
			write := func() {
				d := D{"messages": []D{{"role": "user", "content": "main"}}}
				p := m.processIMCTokenPlan(t.Context(), d, []llama.Token{1, 2, 8, 9}, []llama.Token{1, 2, 8}, nil, time.Now())
				if p.err != nil || p.imcSession != s || p.cacheIdx != 2 {
					t.Errorf("writer did not reuse the original checkpoint: %+v", p)
				}
			}
			if writerFirst {
				write()
			}
			for i := range 4 {
				if got := m.borrowIMCTextCheckpoint([]llama.Token{1, 2, llama.Token(i + 10)}, ""); got != s {
					t.Fatal("reader did not reuse the original checkpoint")
				}
				if i == 0 && !writerFirst {
					done := make(chan struct{})
					go func() {
						defer close(done)
						m.cacheMu.Lock()
						victim := m.imcRebuildSession()
						m.cacheMu.Unlock()
						if victim != nil {
							t.Error("replacement could take a borrowed checkpoint")
						}
						write()
					}()
					<-done
				}
				m.releaseIMCTextCheckpoint(s)
			}
			m.imcCommitSession(t.Context(), s, "next", 3, 2, []llama.Token{1, 2, 8}, false, nil, "writer")
			if got := m.borrowIMCTextCheckpoint([]llama.Token{1, 2, 8, 9}, ""); got != nil {
				t.Fatal("unpublished metadata was accepted over the previous bytes")
			}
			m.imcPublishSession(s, 0)
			if got := m.borrowIMCTextCheckpoint([]llama.Token{1, 2, 10}, ""); got != nil {
				t.Fatal("late sibling hit after the writer advanced the checkpoint")
			}
		})
	}
}

func TestIMCReservedSnapshotRead(t *testing.T) {
	s := &imcSession{cache: &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2}, kvState: populatedTestSessionStore(t), reserved: true}
	m := Model{imcSessions: []*imcSession{s}}
	publishTestIMCPrefixes(&m)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.readIMCSnapshot(ctx, s, s.kvState, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled read: got %v, want cancellation", err)
	}
	data, err := m.readIMCSnapshot(t.Context(), s, s.kvState, 1)
	if err != nil || !slices.Equal(data, []byte{1}) || s.prefixLen != 2 || !s.reserved {
		t.Fatalf("checkpoint after cancellation: got %v, %v, want intact checkpoint", data, err)
	}
	if _, err := m.readIMCSnapshot(t.Context(), s, s.kvState, 2); err == nil || s.prefixLen != 0 || s.kvState.Len() != 0 || !s.reserved {
		t.Error("short read must invalidate the checkpoint and retain the reservation")
	}
}

func TestIMCReadOnlyCanceledRestorePreservesCheckpoint(t *testing.T) {
	s := &imcSession{cache: &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2}, kvState: populatedTestSessionStore(t)}
	m := Model{cfg: Config{PtrCacheMinTokens: new(1)}, log: applog.DiscardLogger, imcSessions: []*imcSession{s}}
	publishTestIMCPrefixes(&m)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	e := batchEngine{model: &m}
	job := chatJob{ctx: ctx, samplerPromptTokens: []llama.Token{1, 2, 3, 4}, imcReadTarget: 3}
	if _, err := e.restoreReadOnlyIMC(nil, &job); !errors.Is(err, context.Canceled) {
		t.Fatalf("restore error = %v, want canceled", err)
	}
	m.cacheMu.Lock()
	victim := m.imcRebuildSession()
	m.cacheMu.Unlock()
	if victim != s {
		t.Fatal("canceled reader left a restore guard")
	}
	if got := m.borrowIMCTextCheckpoint([]llama.Token{1, 2, 5}, ""); got != s {
		t.Fatal("canceled restore invalidated the healthy checkpoint")
	}
	m.releaseIMCTextCheckpoint(s)
}

func TestTokensHavePrefix(t *testing.T) {
	tests := []struct {
		name   string
		tokens []llama.Token
		prefix []llama.Token
		want   bool
	}{
		{name: "exact", tokens: []llama.Token{1, 2}, prefix: []llama.Token{1, 2}, want: true},
		{name: "append", tokens: []llama.Token{1, 2, 3}, prefix: []llama.Token{1, 2}, want: true},
		{name: "divergence", tokens: []llama.Token{1, 9, 3}, prefix: []llama.Token{1, 2}, want: false},
		{name: "longer prefix", tokens: []llama.Token{1}, prefix: []llama.Token{1, 2}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tokensHavePrefix(tt.tokens, tt.prefix); got != tt.want {
				t.Errorf("tokensHavePrefix() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCommonTokenPrefixLen(t *testing.T) {
	tests := []struct {
		name string
		a    []llama.Token
		b    []llama.Token
		want int
	}{
		{name: "empty", a: nil, b: []llama.Token{1}, want: 0},
		{name: "diverges immediately", a: []llama.Token{1}, b: []llama.Token{2}, want: 0},
		{name: "divergent prefix", a: []llama.Token{1, 2, 3, 9}, b: []llama.Token{1, 2, 3, 4}, want: 3},
		{name: "shorter complete", a: []llama.Token{1, 2}, b: []llama.Token{1, 2, 3}, want: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commonTokenPrefixLen(tt.a, tt.b); got != tt.want {
				t.Errorf("commonTokenPrefixLen() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestProcessIMCTokenPlanPublishesVerifiedSystemBoundary(t *testing.T) {
	session := &imcSession{id: 0, kvState: &imcCheckpoint{}}
	m := Model{
		cfg:         Config{PtrCacheMinTokens: new(2)},
		log:         applog.DiscardLogger,
		imcSessions: []*imcSession{session},
	}
	publishTestIMCPrefixes(&m)
	target := []llama.Token{1, 2, 3, 4, 5, 6}
	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "system", "content": "rules"}, {"role": "user", "content": "hello"}}}, append(slices.Clone(target), 9), target, target[:2], time.Now())

	if result.cacheIdx != 0 || result.imcSystemBoundaryTokens != 2 {
		t.Errorf("plan restored/system tokens = %d/%d, want 0/2", result.cacheIdx, result.imcSystemBoundaryTokens)
	}
}

func TestProcessIMCTokenPlanRejectsUnverifiedSystemBoundary(t *testing.T) {
	m := Model{
		cfg:         Config{PtrCacheMinTokens: new(2)},
		log:         applog.DiscardLogger,
		imcSessions: []*imcSession{{id: 0, kvState: &imcCheckpoint{}}},
	}
	publishTestIMCPrefixes(&m)
	target := []llama.Token{1, 2, 3, 4, 5}
	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "system", "content": "rules"}}}, append(slices.Clone(target), 9), target, []llama.Token{1, 9}, time.Now())

	if result.imcSystemBoundaryTokens != 0 {
		t.Errorf("imcSystemBoundaryTokens = %d, want 0", result.imcSystemBoundaryTokens)
	}
}

func TestProcessIMCTokenPlanSelectsLongestCompletePrefix(t *testing.T) {
	m := Model{
		cfg: Config{PtrCacheMinTokens: new(1)},
		log: applog.DiscardLogger,
		imcSessions: []*imcSession{
			{id: 0, cache: &imcPrefix{cachedTokens: []llama.Token{1}, totalTokensCached: 1}, kvState: populatedTestSessionStore(t)},
			{id: 1, cache: &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2}, kvState: populatedTestSessionStore(t)},
			{id: 2, cache: &imcPrefix{cachedTokens: []llama.Token{1, 9}, totalTokensCached: 2}, kvState: populatedTestSessionStore(t)},
		},
	}
	publishTestIMCPrefixes(&m)

	actual := []llama.Token{1, 2, 3, 4}
	stable := []llama.Token{1, 2, 3}
	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "user", "content": "x"}}}, actual, stable, nil, time.Now())

	if result.imcSessionID != 1 {
		t.Errorf("imcSessionID = %d, want 1", result.imcSessionID)
	}
	if result.imcMatchKind != "append" {
		t.Errorf("imcMatchKind = %q, want %q", result.imcMatchKind, "append")
	}
	if len(result.imcNewCacheTokens) != 1 || result.imcNewCacheTokens[0] != 3 {
		t.Errorf("imcNewCacheTokens = %v, want [3]", result.imcNewCacheTokens)
	}
	if len(result.imcTailTokens) != 1 || result.imcTailTokens[0] != 4 {
		t.Errorf("imcTailTokens = %v, want [4]", result.imcTailTokens)
	}
}

func TestProcessIMCTokenPlanRejectsNonPrefixRender(t *testing.T) {
	tests := []struct {
		name   string
		actual []llama.Token
		stable []llama.Token
	}{
		{name: "empty input"},
		{name: "divergent render", actual: []llama.Token{1, 2}, stable: []llama.Token{1, 9}},
		{name: "longer stable render", actual: []llama.Token{1, 2}, stable: []llama.Token{1, 2, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{cfg: Config{PtrCacheMinTokens: new(1)}}
			result := m.processIMCTokenPlan(t.Context(), nil, tt.actual, tt.stable, nil, time.Now())
			if result.imcTokenPlan {
				t.Fatal("imcTokenPlan = true, want false")
			}
		})
	}
}

func TestProcessIMCTokenPlanUsesSystemCacheAfterCurrentDiverges(t *testing.T) {
	current := []llama.Token{1, 2, 8}
	system := []llama.Token{1, 2}
	session := &imcSession{
		id:      0,
		cache:   &imcPrefix{cachedTokens: current, totalTokensCached: len(current)},
		kvState: populatedTestSessionStore(t),
	}
	cache := &imcSystemCache{id: 0, cachedTokens: system, kvState: populatedTestSessionStore(t)}
	m := Model{cfg: Config{PtrCacheMinTokens: new(1)}, log: applog.DiscardLogger, imcSessions: []*imcSession{session}, imcSystemCaches: []*imcSystemCache{cache}}
	publishTestIMCPrefixes(&m)
	stable := []llama.Token{1, 2, 3, 4}
	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "system", "content": "rules"}}}, append(slices.Clone(stable), 9), stable, system, time.Now())

	if result.imcMatchKind != "append" {
		t.Errorf("imcMatchKind = %q, want append", result.imcMatchKind)
	}
	if result.cacheIdx != llama.Pos(len(system)) || result.imcSystemCache != cache {
		t.Errorf("cacheIdx/system cache = %d/%p, want %d/%p", result.cacheIdx, result.imcSystemCache, len(system), cache)
	}
	if cache.activeRestores != 1 || cache.restoreCount != 0 {
		t.Errorf("system cache active/completed restores = %d/%d, want 1/0", cache.activeRestores, cache.restoreCount)
	}
	m.releaseIMCReservationIfHeld(result)
	if session.reserved || cache.activeRestores != 0 || cache.restoreCount != 0 || !cache.lastUsed.IsZero() {
		t.Error("abandoned plan leaked a reservation or recorded a System restore")
	}
}

func TestProcessIMCTokenPlanSkipsSystemCacheBeingRebuilt(t *testing.T) {
	session := &imcSession{id: 0, kvState: &imcCheckpoint{}}
	cache := &imcSystemCache{
		id:           0,
		cachedTokens: []llama.Token{1, 2},
		kvState:      populatedTestSessionStore(t),
		building:     true,
	}
	m := Model{
		cfg:             Config{PtrCacheMinTokens: new(1)},
		log:             applog.DiscardLogger,
		imcSessions:     []*imcSession{session},
		imcSystemCaches: []*imcSystemCache{cache},
	}
	publishTestIMCPrefixes(&m)
	stable := []llama.Token{1, 2, 3, 4}

	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "system", "content": "rules"}}}, append(slices.Clone(stable), 9), stable, []llama.Token{1, 2}, time.Now())

	if result.imcSystemCache != nil || cache.activeRestores != 0 {
		t.Error("System cache was restored while its allocation was being rebuilt")
	}
	m.imcReleaseReservation(session.id)
}

func TestProcessIMCTokenPlanChecksAllCurrentCachesBeforeSystem(t *testing.T) {
	current := &imcSession{
		id:      0,
		cache:   &imcPrefix{cachedTokens: []llama.Token{1}, totalTokensCached: 1},
		kvState: populatedTestSessionStore(t),
	}
	destination := &imcSession{id: 1, cache: &imcPrefix{cachedTokens: []llama.Token{8}, totalTokensCached: 1}, kvState: populatedTestSessionStore(t)}
	checkpoint := &imcSystemCache{id: 0, cachedTokens: []llama.Token{1, 2, 3}, kvState: populatedTestSessionStore(t)}
	m := Model{
		cfg:             Config{PtrCacheMinTokens: new(1)},
		log:             applog.DiscardLogger,
		imcSessions:     []*imcSession{current, destination},
		imcSystemCaches: []*imcSystemCache{checkpoint},
	}
	publishTestIMCPrefixes(&m)

	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "user", "content": "x"}}}, []llama.Token{1, 2, 3, 4, 5}, []llama.Token{1, 2, 3, 4}, nil, time.Now())

	if result.imcSessionID != current.id || result.cacheIdx != 1 {
		t.Errorf("selected session/cacheIdx = %d/%d, want %d/1", result.imcSessionID, result.cacheIdx, current.id)
	}
	if result.imcSystemCache != nil || checkpoint.activeRestores != 0 {
		t.Error("System cache selected while a Current cache matched")
	}
}

func TestProcessIMCTokenPlanPrefersLongerCurrentSnapshotOverCheckpoint(t *testing.T) {
	session := &imcSession{
		id:      0,
		cache:   &imcPrefix{cachedTokens: []llama.Token{1, 2, 3}, totalTokensCached: 3},
		kvState: populatedTestSessionStore(t),
	}
	m := Model{
		cfg:             Config{PtrCacheMinTokens: new(1)},
		log:             applog.DiscardLogger,
		imcSessions:     []*imcSession{session},
		imcSystemCaches: []*imcSystemCache{{id: 0, cachedTokens: []llama.Token{1, 2}, kvState: populatedTestSessionStore(t)}},
	}
	publishTestIMCPrefixes(&m)

	result := m.processIMCTokenPlan(context.Background(), D{"messages": []D{{"role": "user", "content": "x"}}}, []llama.Token{1, 2, 3, 4, 5}, []llama.Token{1, 2, 3, 4}, []llama.Token{1, 2}, time.Now())

	if result.cacheIdx != 3 {
		t.Errorf("cacheIdx = %d, want longer current prefix 3", result.cacheIdx)
	}
	if !slices.Equal(session.cache.cachedTokens, []llama.Token{1, 2, 3}) {
		t.Error("planner swapped in shorter checkpoint instead of retaining current state")
	}
	if result.imcSystemBoundaryTokens != 0 {
		t.Errorf("imcSystemBoundaryTokens = %d, want immutable existing System cache", result.imcSystemBoundaryTokens)
	}
}

func TestProcessIMCTokenPlanReservesExactMatch(t *testing.T) {
	d := D{"messages": []D{{"role": "user", "content": "x"}}}
	session := &imcSession{
		id:      0,
		cache:   &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2, cachedMsgCount: 1},
		kvState: populatedTestSessionStore(t),
	}
	m := Model{
		cfg:         Config{PtrCacheMinTokens: new(1)},
		log:         applog.DiscardLogger,
		imcSessions: []*imcSession{session},
	}
	publishTestIMCPrefixes(&m)
	session.cache.cachedRenderInputHash, _ = m.imcRenderFingerprint(d, dMessages(d))

	result := m.processIMCTokenPlan(context.Background(), d, []llama.Token{1, 2, 3}, []llama.Token{1, 2}, nil, time.Now())

	if result.imcMatchKind != "exact" {
		t.Errorf("imcMatchKind = %q, want exact", result.imcMatchKind)
	}
	if !result.imcReadOnlyReservation || !result.imcExpectation.matches(session, true) {
		t.Error("exact hit did not capture the reserved checkpoint")
	}
	if !session.reserved {
		t.Error("session.reserved = false, want true")
	}
}

func TestProcessIMCTokenPlanPreservesCompletePrompt(t *testing.T) {
	tests := []struct {
		name      string
		cacheMin  int
		cached    []llama.Token
		stable    []llama.Token
		actual    []llama.Token
		wantMatch string
	}{
		{name: "exact", cacheMin: 1, cached: []llama.Token{1, 2}, stable: []llama.Token{1, 2}, actual: []llama.Token{1, 2, 9}, wantMatch: "exact"},
		{name: "append", cacheMin: 1, cached: []llama.Token{1}, stable: []llama.Token{1, 2}, actual: []llama.Token{1, 2, 9}, wantMatch: "append"},
		{name: "rebuild after divergence", cacheMin: 1, cached: []llama.Token{7}, stable: []llama.Token{1, 2}, actual: []llama.Token{1, 2, 9}, wantMatch: "rebuild"},
		{name: "below minimum", cacheMin: 10, cached: nil, stable: []llama.Token{1, 2}, actual: []llama.Token{1, 2, 9}, wantMatch: ""},
		{name: "multi-token suffix", cacheMin: 1, cached: []llama.Token{1, 2}, stable: []llama.Token{1, 2}, actual: []llama.Token{1, 2, 9, 8}, wantMatch: "exact"},
		{name: "suffix-free exact", cacheMin: 1, cached: []llama.Token{1, 2}, stable: []llama.Token{1, 2, 9}, actual: []llama.Token{1, 2, 9}, wantMatch: "exact"},
		{name: "suffix-free append", cacheMin: 1, cached: []llama.Token{1}, stable: []llama.Token{1, 2, 9}, actual: []llama.Token{1, 2, 9}, wantMatch: "append"},
		{name: "suffix-free rebuild", cacheMin: 1, cached: []llama.Token{7}, stable: []llama.Token{1, 2, 9}, actual: []llama.Token{1, 2, 9}, wantMatch: "rebuild"},
		{name: "suffix-free below minimum", cacheMin: 3, cached: nil, stable: []llama.Token{1, 2, 9}, actual: []llama.Token{1, 2, 9}, wantMatch: ""},
		{name: "suffix-free single token", cacheMin: 1, cached: nil, stable: []llama.Token{9}, actual: []llama.Token{9}, wantMatch: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{"messages": []D{{"role": "user", "content": "x"}}}
			sessions := []*imcSession{
				{id: 0, cache: &imcPrefix{cachedTokens: slices.Clone(tt.cached), totalTokensCached: len(tt.cached)}, kvState: populatedTestSessionStore(t)},
				{id: 1, kvState: &imcCheckpoint{}},
			}
			m := Model{
				cfg:         Config{PtrCacheMinTokens: &tt.cacheMin},
				log:         applog.DiscardLogger,
				imcSessions: sessions,
			}
			publishTestIMCPrefixes(&m)
			sessions[0].cache.cachedRenderInputHash, _ = m.imcRenderFingerprint(d, dMessages(d))

			result := m.processIMCTokenPlan(t.Context(), d, slices.Clone(tt.actual), tt.stable, nil, time.Now())
			if result.imcMatchKind != tt.wantMatch {
				t.Errorf("imcMatchKind = %q, want %q", result.imcMatchKind, tt.wantMatch)
			}
			// Extending either view must leave the sampler's generation tail intact.
			for _, view := range [][]llama.Token{result.imcNewCachedTokens, result.imcNewCacheTokens} {
				extended := append(view, -1)
				if !slices.Equal(result.imcSamplerPromptTokens, tt.actual) {
					t.Fatalf("extending to %v changed prompt to %v", extended, result.imcSamplerPromptTokens)
				}
			}
			if len(result.imcTailTokens) == 0 || result.imcTailTokens[len(result.imcTailTokens)-1] != tt.actual[len(tt.actual)-1] {
				t.Errorf("inference tail = %v, want non-empty tail ending in final prompt token", result.imcTailTokens)
			}

			got := slices.Clone(tt.actual[:result.cacheIdx])
			got = append(got, result.imcNewCacheTokens...)
			got = append(got, result.imcTailTokens...)
			if !slices.Equal(got, tt.actual) {
				t.Errorf("restored prefix + extension + tail = %v, want %v", got, tt.actual)
			}
		})
	}
}

func TestProcessIMCTokenPlanRebuildsExactTokensWhenRenderFingerprintChanges(t *testing.T) {
	priorD := D{
		"messages":             []D{{"role": "user", "content": "x"}},
		"chat_template_kwargs": D{"custom_mode": "a"},
	}
	currentD := priorD.Clone()
	currentD["chat_template_kwargs"] = D{"custom_mode": "b"}

	m := Model{
		cfg: Config{PtrCacheMinTokens: new(1)},
		log: applog.DiscardLogger,
		imcSessions: []*imcSession{
			{id: 0, cache: &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2}, kvState: populatedTestSessionStore(t)},
		},
	}
	publishTestIMCPrefixes(&m)
	m.imcSessions[0].cache.cachedRenderInputHash, _ = m.imcRenderFingerprint(priorD, dMessages(priorD))

	result := m.processIMCTokenPlan(context.Background(), currentD, []llama.Token{1, 2, 3}, []llama.Token{1, 2}, nil, time.Now())
	if result.imcMatchKind != "rebuild" {
		t.Errorf("imcMatchKind: got %q, want %q", result.imcMatchKind, "rebuild")
	}
	if result.err != nil {
		t.Errorf("err: got %v, want nil", result.err)
	}
}

func TestIMCTextOverflowPreservesSession(t *testing.T) {
	session := &imcSession{
		cache:   &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2},
		kvState: populatedTestSessionStore(t),
	}
	m := Model{cfg: Config{PtrCacheMinTokens: new(1), PtrContextWindow: new(4)},
		log: applog.DiscardLogger, imcSessions: []*imcSession{session}}
	publishTestIMCPrefixes(&m)
	d := D{"messages": []D{{"role": "user", "content": "unrelated"}}}
	for _, actual := range [][]llama.Token{{5, 6, 7, 8}, {5, 6, 7, 8, 9}} {
		plan := m.processIMCTokenPlan(t.Context(), d, actual, actual[:3], nil, time.Now())
		prepared := preparedChat{object: ObjectChatText, cache: plan}
		if err := m.prepareTextBudget(t.Context(), &prepared); !errors.Is(err, ErrInvalidRequest) {
			t.Fatalf("prompt length %d: got %v, want invalid request", len(actual), err)
		}
		if session.reserved || session.prefixLen != 2 || session.kvState.Len() != 1 {
			t.Fatalf("prompt length %d evicted or reserved the working session", len(actual))
		}
	}
}

func TestProcessIMCTokenPlanRebuildResetsSession(t *testing.T) {
	for _, empty := range []bool{false, true} {
		name := "LRU"
		if empty {
			name = "empty before LRU"
		}
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			m := Model{
				cfg: Config{PtrCacheMinTokens: new(1)},
				log: applog.DiscardLogger,
				imcSessions: []*imcSession{
					{id: 0, cache: &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2, cachedMsgsHash: "busy"}, kvState: populatedTestSessionStore(t), reserved: true, lastUsed: now.Add(-3 * time.Hour)},
					{id: 1, cache: &imcPrefix{cachedTokens: []llama.Token{8}, totalTokensCached: 1, cachedMsgsHash: "retain"}, kvState: populatedTestSessionStore(t), lastUsed: now.Add(-time.Hour)},
					{id: 2, cache: &imcPrefix{
						cachedTokens: []llama.Token{7}, totalTokensCached: 1,
						cachedMsgsHash: "discard", cachedMsgCount: 4, nextLogicalPos: 9,
						hasMedia: true, useMRoPE: true, useNonCausal: true,
						mediaKVCounts: []int{5}, mediaNativeChunks: []imcMediaChunk{{kind: imcMediaChunkImage, nTokens: 5, nPos: 2}},
						promptPlan: mediaPlan(promptUnit{isMedia: true}), samplerPromptTokens: []llama.Token{7}, cachedRenderInputHash: "old-render",
					}, kvState: populatedTestSessionStore(t), draftKVState: populatedTestSessionStore(t), pendingH: []float32{1, 2}, lastUsed: now.Add(-2 * time.Hour)},
				},
			}
			publishTestIMCPrefixes(&m)
			busy, retained, victim := m.imcSessions[0], m.imcSessions[1], m.imcSessions[2]
			if empty {
				victim.cache.totalTokensCached = 0
				victim.updatePrefixHash()
				victim.lastUsed = now
			}
			cache := victim.cache
			retainedMetadata, busyMetadata := *retained.cache, *busy.cache
			retainedPrefixLen, retainedPrefixHash := retained.prefixLen, retained.prefixHash
			busyPrefixLen, busyPrefixHash := busy.prefixLen, busy.prefixHash
			d := D{"messages": []D{{"role": "user", "content": "x"}}}
			stable := []llama.Token{1, 2, 3}

			result := m.processIMCTokenPlan(context.Background(), d, []llama.Token{1, 2, 3, 9}, stable, nil, now)

			if result.err != nil {
				t.Fatalf("planner error: got %v, want nil", result.err)
			}
			if result.imcSession != victim || result.imcSessionID != victim.id || result.imcMatchKind != "rebuild" || result.cacheIdx != 0 || !result.imcClearSeq {
				t.Fatalf("rebuild: got session %p/%d kind %q prefix %d clear %t, want %p/%d rebuild/0/true", result.imcSession, result.imcSessionID, result.imcMatchKind, result.cacheIdx, result.imcClearSeq, victim, victim.id)
			}
			wantCache := imcPrefix{}
			if victim.cache != cache || victim.id != 2 || victim.prefixLen != 0 || victim.prefixHash != ([32]byte{}) || !reflect.DeepEqual(*cache, wantCache) {
				t.Errorf("reset cache: got %+v, want %+v with original resident identity", *cache, wantCache)
			}
			if retained.prefixLen != retainedPrefixLen || retained.prefixHash != retainedPrefixHash || busy.prefixLen != busyPrefixLen || busy.prefixHash != busyPrefixHash {
				t.Error("rebuild changed unrelated resident prefix hashes")
			}
			if !reflect.DeepEqual(*retained.cache, retainedMetadata) || !reflect.DeepEqual(*busy.cache, busyMetadata) || retained.kvState.Len() != 1 || busy.kvState.Len() != 1 {
				t.Error("rebuild changed unrelated cache metadata or resident snapshots")
			}
			if victim.kvState.Len() != 0 || victim.draftKVState.Len() != 0 || len(victim.pendingH) != 0 || !victim.reserved || retained.reserved || !busy.reserved {
				t.Error("rebuild did not reset only the selected resident while preserving reservations")
			}
			if result.imcExpectedHash != "" || result.imcExpectedTokens != 0 || result.imcExpectedCachedMsgs != 0 || result.imcExpectedPosition != 0 {
				t.Error("rebuild retained invalidated expected metadata")
			}
			if !slices.Equal(result.imcNewCacheTokens, stable) || !slices.Equal(result.imcNewCachedTokens, stable) || !slices.Equal(result.imcTailTokens, []llama.Token{9}) {
				t.Errorf("rebuild tokens: got extension %v cached %v tail %v, want %v/%v/[9]", result.imcNewCacheTokens, result.imcNewCachedTokens, result.imcTailTokens, stable, stable)
			}
		})
	}
}

func populatedTestSessionStore(t testing.TB) *imcCheckpoint {
	t.Helper()
	store := &imcCheckpoint{}
	buf := prepareTestStore(t, store, 1)
	buf[0] = 1
	commitTestStore(t, store, 1)
	return store
}

func TestIMCPlannerSessionSelection(t *testing.T) {
	for _, media := range []bool{false, true} {
		name := "text"
		if media {
			name = "media"
		}
		t.Run(name, func(t *testing.T) {
			for _, scenario := range []string{"matching", "empty", "lru-eviction", "busy", "reset-failed"} {
				t.Run(scenario, func(t *testing.T) {
					m := Model{cfg: Config{PtrCacheMinTokens: new(1)}, log: applog.DiscardLogger}
					d := D{"messages": []D{{"role": "user", "content": "private message"}}}
					stableTokens := []llama.Token{1, 2, 3}
					actualTokens := []llama.Token{1, 2, 3, 9}
					base := mediaPlan(promptUnit{token: 1}, promptUnit{isMedia: true}, promptUnit{token: 2})
					stable := mediaPlan(append(slices.Clone(base.units), promptUnit{token: 3})...)
					actual := mediaPlan(append(slices.Clone(stable.units), promptUnit{token: 9})...)
					fingerprint, _ := m.imcRenderFingerprint(d, dMessages(d))
					add := func() *imcSession {
						id := len(m.imcSessions)
						cache := &imcPrefix{cachedTokens: []llama.Token{1, 2}, totalTokensCached: 2}
						if media {
							cache.hasMedia = true
							cache.totalTokensCached = 12
							cache.nextLogicalPos = 5
							cache.useMRoPE = true
							cache.promptPlan = base
							cache.mediaKVCounts = []int{8}
							cache.samplerPromptTokens = []llama.Token{100, 1, 2}
						}
						session := &imcSession{id: id, cache: cache, kvState: populatedTestSessionStore(t), lastUsed: time.Now()}
						m.imcSessions = append(m.imcSessions, session)
						session.updatePrefixHash()
						return session
					}
					// Reserved sessions cannot be selected, even when empty.
					busy := add()
					busy.reserved, busy.cache.totalTokensCached, busy.kvState = true, 0, nil
					var selected *imcSession
					if scenario != "busy" {
						missing := add()
						missing.kvState = nil
						missing.cache.cachedTokens = []llama.Token{8}
						invalid := add()
						if media {
							invalid.cache.mediaKVCounts = nil
						} else {
							invalid.cache.hasMedia = true
						}
						divergent := add()
						divergent.cache.cachedTokens = []llama.Token{8}
						divergent.cache.promptPlan = mediaPlan(promptUnit{token: 8}, promptUnit{isMedia: true})
						changed := add()
						changed.cache.cachedTokens = slices.Clone(stableTokens)
						changed.cache.promptPlan = stable
						changed.cache.cachedRenderInputHash = fingerprint + "changed"
						selected = add()
						selected.lastUsed = time.Now().Add(-time.Hour)
						switch scenario {
						case "matching":
							add() // Equal-length matches retain the first eligible session.
						case "empty":
							selected.cache.totalTokensCached = 0
							selected.kvState = nil
						default:
							selected.cache.cachedTokens = []llama.Token{8, 9}
							selected.cache.promptPlan = divergent.cache.promptPlan
						}
					}
					for _, session := range m.imcSessions {
						session.updatePrefixHash()
					}
					ctx := context.Background()
					if scenario == "reset-failed" {
						var cancel context.CancelFunc
						ctx, cancel = context.WithCancel(ctx)
						cancel()
					}
					var result cacheResult
					if media {
						result = m.processIMCMediaPlans(ctx, d, actual, stable, []llama.Token{9}, nil, time.Now())
					} else {
						result = m.processIMCTokenPlan(ctx, d, actualTokens, stableTokens, nil, time.Now())
					}
					if scenario == "busy" {
						if result.err == nil {
							t.Error("busy error: got nil, want non-nil")
						}
						return
					}
					if scenario == "reset-failed" {
						if !errors.Is(result.err, context.Canceled) || selected.reserved {
							t.Errorf("reset failure: got result %v reserved %t, want canceled/false", result.err, selected.reserved)
						}
						return
					}
					if result.err != nil || result.imcSession != selected || !selected.reserved {
						t.Fatalf("plan: got error %v resident %p reserved %t, want nil/%p/true", result.err, result.imcSession, selected.reserved, selected)
					}
					wantKind, wantPrefix := "rebuild", llama.Pos(0)
					if scenario == "matching" {
						wantKind, wantPrefix = "append", 2
						if media {
							wantKind, wantPrefix = "anchor", 5
						}
					}
					if result.imcMatchKind != wantKind || result.cacheIdx != wantPrefix || !slices.Equal(result.imcTailTokens, []llama.Token{9}) {
						t.Errorf("matching semantics: got %s/%d/%v, want %s/%d/[9]", result.imcMatchKind, result.cacheIdx, result.imcTailTokens, wantKind, wantPrefix)
					}
				})
			}
		})
	}
}
