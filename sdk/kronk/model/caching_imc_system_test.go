package model

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestIMCReserveSystemCacheDeduplicates(t *testing.T) {
	cache := &imcSystemCache{id: 0, cachedTokens: []llama.Token{1, 2}, kvState: populatedTestSessionStore(t)}
	m := Model{imcSystemCaches: []*imcSystemCache{cache}}

	if got := m.imcReserveSystemCache([]llama.Token{1, 2}); got != nil {
		t.Fatalf("reserve = %p, want nil for an existing System cache", got)
	}
	if cache.restoreCount != 0 || !slices.Equal(cache.cachedTokens, []llama.Token{1, 2}) {
		t.Error("duplicate reservation changed the existing entry")
	}
}

func TestIMCReserveSystemCacheReusesLeastRecentlyUsedAllocation(t *testing.T) {
	now := time.Now()
	oldActive := populatedTestSessionStore(t)
	oldAvailable := &imcCheckpoint{}
	prepareTestStore(t, oldAvailable, 8)
	commitTestStore(t, oldAvailable, 1)
	newerAvailable := populatedTestSessionStore(t)
	caches := []*imcSystemCache{
		{id: 0, cachedTokens: []llama.Token{1}, kvState: oldActive, activeRestores: 1, lastUsed: now.Add(-3 * time.Minute)},
		{id: 1, cachedTokens: []llama.Token{2}, kvState: oldAvailable, lastUsed: now.Add(-2 * time.Minute)},
		{id: 2, cachedTokens: []llama.Token{3}, kvState: newerAvailable, lastUsed: now.Add(-time.Minute)},
	}
	m := Model{log: applog.DiscardLogger, imcSystemCaches: caches}

	selected := m.imcReserveSystemCache([]llama.Token{9})
	if selected != caches[1] || !selected.building {
		t.Fatalf("reserve = %p, want building LRU entry %p", selected, caches[1])
	}
	store := m.imcSystemCacheStore(selected, false)
	resetTestStore(t, store)
	prepareTestStore(t, store, 1)[0] = 9
	commitTestStore(t, store, 1)
	if !m.imcPublishSystemCache(context.Background(), selected, nil) {
		t.Fatal("publish = false, want reserved entry publication")
	}
	if selected.kvState != oldAvailable || selected.kvState.Cap() != 8 {
		t.Error("System cache did not retain and reuse its backing allocation")
	}
	if !slices.Equal(selected.cachedTokens, []llama.Token{9}) || selected.building {
		t.Error("published entry does not contain the reserved System prompt")
	}
}

// Cancel after the target commits, just before the draft is saved or discarded.
type cancelSystemDraft struct {
	draftKVExternalizer
	lctx   llama.Context
	cancel context.CancelFunc
	ready  bool
}

func (d cancelSystemDraft) draftKVCtx() llama.Context { return d.lctx }

func (d cancelSystemDraft) draftCheckpointState(*slot, llama.Pos) ([]float32, bool) {
	d.cancel()
	return nil, d.ready
}

func TestIMCSystemCacheCanceledReplacement(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	target := newSequenceTestModel(t, installedTestModel(t, "KRONK_TEST_MODEL", "Qwen3-0.6B-Q8_0.gguf"))
	params := llama.ContextDefaultParams()
	params.NCtx = 512
	draft, err := llama.InitFromModel(target.model, params)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := llama.Free(draft); err != nil {
			t.Error(err)
		}
	})

	tokens := []llama.Token{42}
	for _, lctx := range []llama.Context{target.lctx, draft} {
		if code, err := llama.Decode(lctx, llama.BatchGetOne(tokens)); err != nil || code != 0 {
			t.Fatalf("decode: got (%d, %v), want (0, nil)", code, err)
		}
	}
	if err := llama.Synchronize(draft); err != nil {
		t.Fatal(err)
	}
	want := make([]byte, llama.StateSeqGetSize(draft, 0))
	if n := llama.StateSeqGetData(draft, want, 0); n == 0 || n != uint64(len(want)) {
		t.Fatalf("draft snapshot: got %d bytes, want a nonzero %d", n, len(want))
	}

	for _, tt := range []struct {
		name  string
		ready bool
		want  []byte
	}{
		{"paired", true, want},
		{"target only", false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			// The old prompt has the same token count, so checking the draft's
			// position alone cannot distinguish it from the replacement.
			cache := &imcSystemCache{
				cachedTokens: []llama.Token{1},
				kvState:      populatedTestSessionStore(t),
				draftKVState: populatedTestSessionStore(t),
			}
			m := Model{
				lctx:            target.lctx,
				log:             applog.DiscardLogger,
				imcSystemCaches: []*imcSystemCache{cache},
				draft:           cancelSystemDraft{lctx: draft, cancel: cancel, ready: tt.ready},
			}
			e := batchEngine{model: &m}
			job := chatJob{ctx: ctx, imcNewCachedTokens: tokens}
			if !e.snapshotSystemCache(ctx, &slot{}, &job, len(tokens)) {
				t.Fatal("replacement was not published")
			}
			if !errors.Is(ctx.Err(), context.Canceled) {
				t.Fatalf("request error: got %v, want cancellation", ctx.Err())
			}

			m.cacheMu.Lock()
			hit := m.imcFindSystemCache(tokens)
			m.cacheMu.Unlock()
			if hit != cache {
				t.Fatal("replacement prefix did not hit the System cache")
			}
			defer m.imcReleaseSystemCache(hit)
			if got, want := hit.kvState.Len(), int(llama.StateSeqGetSize(target.lctx, 0)); got != want {
				t.Errorf("replacement target: got %d bytes, want %d", got, want)
			}
			if got := bytesTestStore(t, hit.draftKVState); !slices.Equal(got, tt.want) {
				t.Errorf("draft differs from expected checkpoint: got %d bytes, want %d", len(got), len(tt.want))
			}
		})
	}
}

func TestIMCReserveSystemCacheDoesNotEvictActiveEntries(t *testing.T) {
	cache := &imcSystemCache{
		id:           0,
		cachedTokens: []llama.Token{1},
		kvState:      populatedTestSessionStore(t),
	}
	m := Model{imcSystemCaches: []*imcSystemCache{cache}}

	m.cacheMu.Lock()
	first := chatJob{imcSystemCache: m.imcFindSystemCache([]llama.Token{1})}
	second := chatJob{imcSystemCache: m.imcFindSystemCache([]llama.Token{1})}
	m.cacheMu.Unlock()
	if first.imcSystemCache != cache || second.imcSystemCache != cache || cache.activeRestores != 2 {
		t.Fatal("expected two readers of the same System entry")
	}

	// A canceled job can reach cleanup twice. It must not release the other reader.
	first.releaseIMCSystemCache(&m)
	first.releaseIMCSystemCache(&m)
	if got := m.imcReserveSystemCache([]llama.Token{2}); got != nil {
		t.Fatalf("reserve = %p, want nil while every entry is active", got)
	}
	if !slices.Equal(cache.cachedTokens, []llama.Token{1}) {
		t.Error("active entry was changed")
	}
	second.releaseIMCSystemCache(&m)
	if got := m.imcReserveSystemCache([]llama.Token{2}); got != cache {
		t.Fatal("entry not available after the final reader released it")
	}
}

func TestIMCSystemCacheCanceledBeforeReservation(t *testing.T) {
	cache := &imcSystemCache{cachedTokens: []llama.Token{1}, kvState: populatedTestSessionStore(t)}
	m := Model{log: applog.DiscardLogger, imcSystemCaches: []*imcSystemCache{cache}}
	e := batchEngine{model: &m}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	job := chatJob{ctx: ctx, imcNewCachedTokens: []llama.Token{2}}
	if e.snapshotSystemCache(ctx, &slot{}, &job, 1) {
		t.Fatal("canceled request published a System cache")
	}
	if cache.building || !slices.Equal(cache.cachedTokens, []llama.Token{1}) || cache.kvState.Len() == 0 {
		t.Error("canceled request evicted a warm System cache")
	}
}

func TestIMCAbortSystemCacheRetainsAllocations(t *testing.T) {
	target := &imcCheckpoint{}
	prepareTestStore(t, target, 8)
	commitTestStore(t, target, 4)
	draft := &imcCheckpoint{}
	prepareTestStore(t, draft, 6)
	commitTestStore(t, draft, 3)
	cache := &imcSystemCache{id: 0, cachedTokens: []llama.Token{1}, kvState: target, draftKVState: draft}
	m := Model{imcSystemCaches: []*imcSystemCache{cache}}

	if got := m.imcReserveSystemCache([]llama.Token{2}); got != cache {
		t.Fatalf("reserve = %p, want %p", got, cache)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := m.imcAbortSystemCache(ctx, cache); err != nil {
		t.Fatalf("imcAbortSystemCache() error = %v, want nil", err)
	}

	if cache.building || len(cache.buildingTokens) != 0 || len(cache.cachedTokens) != 0 || target.Len() != 0 || draft.Len() != 0 {
		t.Error("abort did not empty the reserved System cache")
	}
	if target.Cap() != 8 || draft.Cap() != 6 {
		t.Error("abort released a retained System cache allocation")
	}
	if got := m.IMCSystemCaches()[0].SnapshotBytes; got != 14 {
		t.Errorf("SnapshotBytes after abort = %d, want retained capacity 14", got)
	}
}

func TestIMCSystemCacheDetailsAndRelease(t *testing.T) {
	lastUsed := time.Now()
	cache := &imcSystemCache{
		id:               3,
		cachedTokens:     []llama.Token{1, 2},
		kvState:          populatedTestSessionStore(t),
		allocatedContext: 4,
		restoreCount:     7,
		activeRestores:   1,
		lastUsed:         lastUsed,
	}
	m := Model{imcSystemCaches: []*imcSystemCache{cache, {id: 4}}}

	details := m.IMCSystemCaches()
	if len(details) != 2 {
		t.Fatalf("details length = %d, want pool capacity 2", len(details))
	}
	if got := details[0]; got.ID != 3 || got.Tokens != 2 || got.Allocated != 4 || got.SnapshotBytes != 1 || got.RestoreCount != 7 || got.ActiveRestores != 1 || !got.LastUsed.Equal(lastUsed) {
		t.Errorf("details = %+v, want populated cache values", got)
	}
	if got := details[1]; got.ID != 4 || got.Tokens != 0 || got.SnapshotBytes != 0 {
		t.Errorf("empty details = %+v, want empty pool entry", got)
	}

	m.imcReleaseSystemCache(cache)
	m.imcReleaseSystemCache(cache)
	if cache.activeRestores != 0 {
		t.Errorf("activeRestores = %d, want 0", cache.activeRestores)
	}
}

func TestReleaseIMCReservationIfHeldReleasesSystemCache(t *testing.T) {
	session := &imcSession{id: 0, reserved: true}
	systemCache := &imcSystemCache{activeRestores: 1}
	m := Model{imcSessions: []*imcSession{session}}

	m.releaseIMCReservationIfHeld(cacheResult{
		imcSession:        session,
		imcSessionID:      session.id,
		imcNewCacheTokens: []llama.Token{1},
		imcSystemCache:    systemCache,
	})
	if session.reserved || systemCache.activeRestores != 0 {
		t.Errorf("release left working/System reservations = %t/%d, want false/0", session.reserved, systemCache.activeRestores)
	}
}
