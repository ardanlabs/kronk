package model

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// imcSystemTokens renders the same system-only candidate for text and media
// requests. Each planner must verify it against its complete stable rendering.
func (m *Model) imcSystemTokens(ctx context.Context, stableD D) []llama.Token {
	if !m.cfg.IMCRAMCopy() {
		return nil
	}
	messages := dMessages(stableD)
	systemMessages := 0
	for systemMessages < len(messages) {
		role, _ := messages[systemMessages]["role"].(string)
		if role != "system" {
			break
		}
		systemMessages++
	}
	if systemMessages == 0 {
		return nil
	}
	systemD := maps.Clone(stableD)
	systemD["messages"] = messages[:systemMessages]
	prompt, media, err := m.createPrompt(ctx, systemD)
	if err != nil {
		m.log(ctx, "imc", "status", "system-cache-skipped", "reason", "render-failed", "err", err)
		return nil
	}
	if len(media) > 0 {
		return nil
	}
	return llama.Tokenize(m.vocab, prompt.text, m.addBOSToken, true)
}

// imcFindSystemCache reserves an immutable preload for restoration. The caller
// holds cacheMu and has verified tokens against the request's stable prefix.
func (m *Model) imcFindSystemCache(tokens []llama.Token) *imcSystemCache {
	if len(tokens) == 0 {
		return nil
	}
	for _, candidate := range m.imcSystemCaches {
		if candidate != nil && !candidate.building && candidate.kvState != nil && candidate.kvState.Len() > 0 && slices.Equal(candidate.cachedTokens, tokens) {
			// Pin the fallback now. A resident sequence may still win at startup.
			candidate.activeRestores++
			return candidate
		}
	}
	return nil
}

// IMCSystemCacheDetail is a scalar snapshot of one System cache pool entry.
type IMCSystemCacheDetail struct {
	ID             int
	Tokens         int
	Allocated      int
	SnapshotBytes  int
	RestoreCount   uint64
	ActiveRestores int
	LastUsed       time.Time
}

// IMCSystemCaches returns every entry in the immutable System preload pool.
func (m *Model) IMCSystemCaches() []IMCSystemCacheDetail {
	m.cacheMu.RLock()
	defer m.cacheMu.RUnlock()

	details := make([]IMCSystemCacheDetail, 0, len(m.imcSystemCaches))
	for _, cache := range m.imcSystemCaches {
		if cache == nil {
			continue
		}
		snapshotBytes := cache.snapshotBytes
		if snapshotBytes == 0 && !cache.building {
			snapshotBytes = imcSnapshotBytes(cache.kvState, cache.draftKVState, cache.pendingH)
		}
		details = append(details, IMCSystemCacheDetail{
			ID:             cache.id,
			Tokens:         len(cache.cachedTokens),
			Allocated:      max(cache.allocatedContext, len(cache.cachedTokens)),
			SnapshotBytes:  snapshotBytes,
			RestoreCount:   cache.restoreCount,
			ActiveRestores: cache.activeRestores,
			LastUsed:       cache.lastUsed,
		})
	}

	return details
}

func (m *Model) imcReleaseSystemCache(cache *imcSystemCache) {
	if cache == nil {
		return
	}

	m.cacheMu.Lock()
	if cache.activeRestores > 0 {
		cache.activeRestores--
	}
	m.cacheMu.Unlock()
}

func (m *Model) imcReserveSystemCache(tokens []llama.Token) *imcSystemCache {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()

	for _, cache := range m.imcSystemCaches {
		if cache == nil {
			continue
		}
		if cache.building && slices.Equal(cache.buildingTokens, tokens) {
			return nil
		}
		if !cache.building && cache.kvState != nil && cache.kvState.Len() > 0 && slices.Equal(cache.cachedTokens, tokens) {
			return nil
		}
	}

	var selected *imcSystemCache
	for _, cache := range m.imcSystemCaches {
		if cache == nil || cache.building || cache.activeRestores > 0 {
			continue
		}
		if len(cache.cachedTokens) == 0 {
			selected = cache
			break
		}
		if selected == nil || cache.lastUsed.Before(selected.lastUsed) {
			selected = cache
		}
	}
	if selected == nil {
		return nil
	}

	selected.building = true
	selected.buildingTokens = append(selected.buildingTokens[:0], tokens...)
	return selected
}

func (m *Model) imcSystemCacheStore(cache *imcSystemCache, draft bool) *imcCheckpoint {
	m.cacheMu.Lock()
	var store *imcCheckpoint
	if draft {
		store = cache.draftKVState
	} else {
		store = cache.kvState
	}
	m.cacheMu.Unlock()
	if store != nil {
		return store
	}

	store = &imcCheckpoint{}

	m.cacheMu.Lock()
	if draft {
		cache.draftKVState = store
	} else {
		cache.kvState = store
	}
	m.cacheMu.Unlock()
	return store
}

func (m *Model) imcAbortSystemCache(ctx context.Context, cache *imcSystemCache) error {
	if cache == nil {
		return nil
	}

	// Cancellation can cause the abort. Both stores must still be reset
	// before the entry becomes available for another build.
	ctx = context.WithoutCancel(ctx)
	var errs []error
	if cache.kvState != nil {
		if err := cache.kvState.Reset(ctx); err != nil {
			errs = append(errs, fmt.Errorf("reset target store: %w", err))
		}
	}
	if cache.draftKVState != nil {
		if err := cache.draftKVState.Reset(ctx); err != nil {
			errs = append(errs, fmt.Errorf("reset draft store: %w", err))
		}
	}
	snapshotBytes := imcSnapshotBytes(cache.kvState, cache.draftKVState, cache.pendingH)

	m.cacheMu.Lock()
	cache.cachedTokens = cache.cachedTokens[:0]
	cache.buildingTokens = cache.buildingTokens[:0]
	cache.pendingH = cache.pendingH[:0]
	cache.allocatedContext = 0
	cache.snapshotBytes = snapshotBytes
	cache.restoreCount = 0
	cache.lastUsed = time.Time{}
	cache.building = false
	m.cacheMu.Unlock()

	return errors.Join(errs...)
}

func (m *Model) imcPublishSystemCache(ctx context.Context, cache *imcSystemCache, pendingH []float32) bool {
	if cache == nil || cache.kvState == nil || cache.kvState.Len() == 0 {
		if err := m.imcAbortSystemCache(ctx, cache); err != nil {
			m.log(ctx, "imc", "status", "system-cache-abort-failed", "err", err)
		}
		return false
	}

	m.cacheMu.Lock()
	if !cache.building {
		m.cacheMu.Unlock()
		return false
	}
	cache.cachedTokens = append(cache.cachedTokens[:0], cache.buildingTokens...)
	cache.buildingTokens = cache.buildingTokens[:0]
	cache.pendingH = append(cache.pendingH[:0], pendingH...)
	cache.allocatedContext = len(cache.cachedTokens)
	cache.snapshotBytes = imcSnapshotBytes(cache.kvState, cache.draftKVState, cache.pendingH)
	cache.lastUsed = time.Now()
	cache.restoreCount = 0
	cache.building = false
	entryID := cache.id
	tokens := len(cache.cachedTokens)
	snapshotBytes := cache.snapshotBytes
	m.cacheMu.Unlock()

	m.log(ctx, "imc", "status", "system-cache-published", "system_cache_entry", entryID,
		"tokens", tokens, "snapshot_bytes", fmtBytes(uint64(snapshotBytes)))
	return true
}
