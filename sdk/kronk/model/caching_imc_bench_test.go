package model

import (
	"crypto/sha256"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// BenchmarkIMCTextPlan starts after rendering and tokenization. One byte stands
// in for native state; BenchmarkIMCCheckpointReset measures clearing separately.
func BenchmarkIMCTextPlan(b *testing.B) {
	for _, size := range []int{1024, 8192, 32768, 65536, 131072} {
		for _, entries := range []int{1, 4, 16, 64} {
			for _, scenario := range []string{"exact", "append", "early-miss", "late-miss", "system", "rollback", "read-only"} {
				b.Run(fmt.Sprintf("tokens=%d/entries=%d/%s", size, entries, scenario), func(b *testing.B) {
					benchmarkIMCTextPlan(b, size, entries, scenario)
				})
			}
		}
	}
}

func benchmarkIMCTextPlan(b *testing.B, size, entries int, scenario string) {
	m, d, actual := benchmarkIMCModel(b, size, entries)
	stable := actual[:size]
	selected := m.imcSessions[entries-1]
	wantKind, wantReuse := "exact", size
	var system []llama.Token
	switch scenario {
	case "append":
		wantKind, wantReuse = "append", size-128
		selected.cache.cachedTokens = selected.cache.cachedTokens[:wantReuse]
		selected.cache.totalTokensCached = wantReuse
	case "early-miss", "late-miss":
		wantKind, wantReuse = "rebuild", 0
		for _, s := range m.imcSessions {
			if scenario == "early-miss" {
				s.cache.cachedTokens[0] = -1
			} else {
				s.cache.cachedTokens[0] = stable[0]
				s.cache.cachedTokens[size-1] = llama.Token(30000 + s.id)
			}
		}
	case "system":
		wantKind, wantReuse = "append", size/2
		selected.cache.cachedTokens[size-1]++
		system = stable[:wantReuse]
		m.imcSystemCaches = []*imcSystemCache{{cachedTokens: slices.Clone(system), kvState: populatedTestSessionStore(b)}}
	case "rollback":
		m.modelInfo.profile = modelprofile.Profile{Architecture: "qwen35"}
		selected.cache.cachedTokens[size-1]++
		selected.rollbackPosition = size - 512
		selected.rollbackState = *populatedTestSessionStore(b)
		wantKind, wantReuse = "rollback", 0
	}
	publishTestIMCPrefixes(m)
	// A miss resets the oldest session. Restore its published state outside
	// the timer so every iteration searches a full pool, never an empty slot.
	victim := m.imcSessions[0]
	before, prefix, checkpoint := *victim, *victim.cache, *victim.kvState
	ctx := b.Context()
	b.ReportAllocs()
	for b.Loop() {
		if scenario == "read-only" {
			fingerprint, ok := m.imcRenderFingerprint(d, dMessages(d))
			s := m.borrowIMCTextCheckpoint(stable, fingerprint)
			if !ok || s != selected {
				b.Fatal("read-only lookup missed the complete checkpoint")
			}
			m.releaseIMCTextCheckpoint(s)
			continue
		}
		plan := m.processIMCTokenPlan(ctx, d, actual, stable, system, time.Now())
		if plan.err != nil || plan.imcMatchKind != wantKind || int(plan.cacheIdx) != wantReuse {
			b.Fatalf("plan: got %s/%d, %v; want %s/%d", plan.imcMatchKind, plan.cacheIdx, plan.err, wantKind, wantReuse)
		}
		switch scenario {
		case "rollback":
			// Slot startup tries the full checkpoint again before rollback.
			if m.borrowIMCTextCheckpoint(stable, plan.imcExpectedRenderHash) != nil {
				b.Fatal("unexpected complete checkpoint")
			}
			s, pos := m.borrowIMCRollbackCheckpoint(stable)
			if s != selected || pos != size-512 || plan.imcReadTarget != size {
				b.Fatal("missing rollback boundary")
			}
			m.releaseIMCTextCheckpoint(s)
		case "early-miss", "late-miss", "system":
			if plan.imcSession != victim || (plan.imcSystemCache != nil) != (scenario == "system") {
				b.Fatal("unexpected replacement or system cache selection")
			}
			m.releaseIMCReservationIfHeld(plan)
			b.StopTimer()
			*victim = before
			*victim.cache = prefix
			*victim.kvState = checkpoint
			victim.kvState.buf[0] = 1
			b.StartTimer()
		default:
			if plan.imcSession != selected || len(plan.imcNewCacheTokens) != size-wantReuse {
				b.Fatal("unexpected session or extension")
			}
			m.releaseIMCReservationIfHeld(plan)
		}
	}
}

// Each session differs at the first token. The last matches the input.
// Scale the fingerprint and message hashing workload at four bytes per token.
func benchmarkIMCModel(b *testing.B, size, entries int) (*Model, D, []llama.Token) {
	m := &Model{cfg: Config{PtrContextWindow: new(size + 512)}, log: applog.DiscardLogger}
	d := D{"messages": Messages(TextMessage(RoleUser, strings.Repeat(" abc", size)))}
	fingerprint, ok := m.imcRenderFingerprint(d, dMessages(d))
	if !ok {
		b.Fatal("render fingerprint failed")
	}
	actual := make([]llama.Token, size+1)
	for i := range actual {
		actual[i] = llama.Token(i%29000 + 1)
	}
	for i := range entries {
		tokens := slices.Clone(actual[:size])
		tokens[0] += llama.Token(entries - 1 - i)
		prefix := &imcPrefix{cachedTokens: tokens, totalTokensCached: size, cachedRenderInputHash: fingerprint}
		m.imcSessions = append(m.imcSessions, &imcSession{id: i, cache: prefix, kvState: populatedTestSessionStore(b)})
	}
	return m, d, actual
}

// Give each worker a different session so contention measures shared planning,
// not the cost of rebuilding a conversation another worker has reserved.
func BenchmarkIMCParallelPlan(b *testing.B) {
	const size = 32768
	workers := runtime.GOMAXPROCS(0)
	m, d, actual := benchmarkIMCModel(b, size, max(64, workers))
	publishTestIMCPrefixes(m)
	inputs := make([][]llama.Token, workers)
	for i := range inputs {
		inputs[i] = slices.Clone(actual)
		inputs[i][0] = m.imcSessions[i].cache.cachedTokens[0]
	}
	var next atomic.Int64
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := next.Add(1) - 1
		input := inputs[i]
		for pb.Next() {
			plan := m.processIMCTokenPlan(ctx, d, input, input[:size], nil, time.Now())
			if plan.err != nil || plan.imcSession != m.imcSessions[i] || plan.imcMatchKind != "exact" {
				b.Errorf("worker %d: got %s, %v; want own exact hit", i, plan.imcMatchKind, plan.err)
				return
			}
			m.releaseIMCReservationIfHeld(plan)
		}
	})
}

func BenchmarkIMCCheckpointReset(b *testing.B) {
	for _, mib := range []int{1, 64, 256} {
		b.Run(fmt.Sprintf("capacity=%dMiB", mib), func(b *testing.B) {
			ctx := b.Context()
			var store imcCheckpoint
			size := mib << 20
			prepareTestStore(b, &store, size)
			resetTestStore(b, &store)
			for _, prepared := range slices.Compact([]int{1, 1 << 20, size}) {
				b.Run(fmt.Sprintf("prepared=%d", prepared), func(b *testing.B) {
					b.SetBytes(int64(prepared))
					b.ReportAllocs()
					for b.Loop() {
						buf, err := store.Prepare(ctx, prepared)
						if err != nil {
							b.Fatal(err)
						}
						buf[prepared-1] = 1
						if err := store.Commit(ctx, prepared); err != nil {
							b.Fatal(err)
						}
						if err := store.Reset(ctx); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

func BenchmarkIMCMediaPlan(b *testing.B) {
	for _, kib := range []int{64, 1024} {
		b.Run(fmt.Sprintf("image=%dKiB", kib), func(b *testing.B) {
			image := make([]byte, kib<<10)
			d := D{"messages": []D{{"role": RoleUser, "content": []any{"describe", image}}}}
			stable := mediaPlan(promptUnit{token: 1}, promptUnit{isMedia: true, media: sha256.Sum256(image)}, promptUnit{token: 2})
			stable.mediaBytes = [][]byte{image}
			actual := mediaPlan(append(slices.Clone(stable.units), promptUnit{token: 3})...)
			actual.mediaBytes = stable.mediaBytes
			cached := stable
			cached.units = slices.Clone(stable.units)
			cached.mediaBytes = [][]byte{slices.Clone(image)}
			m := &Model{log: applog.DiscardLogger}
			fingerprint, _ := m.imcRenderFingerprint(d, dMessages(d))
			prefix := &imcPrefix{hasMedia: true, promptPlan: cached, totalTokensCached: 258, mediaKVCounts: []int{256},
				samplerPromptTokens: []llama.Token{1, 2}, cachedRenderInputHash: fingerprint}
			m.imcSessions = []*imcSession{{cache: prefix, kvState: populatedTestSessionStore(b)}}
			publishTestIMCPrefixes(m)
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				plan := m.processIMCMediaPlans(ctx, d, d, actual, stable, []llama.Token{3}, nil, time.Now())
				if plan.err != nil || plan.imcMatchKind != "exact" || plan.cacheIdx != 258 {
					b.Fatalf("media plan: got %s/%d, %v; want exact/258", plan.imcMatchKind, plan.cacheIdx, plan.err)
				}
				m.releaseIMCReservationIfHeld(plan)
			}
		})
	}
}
