// Package playgroundapp provides endpoints for the model playground.
package playgroundapp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/cmd/server/foundation/web"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	kronkpool "github.com/ardanlabs/kronk/sdk/kronk/pool"
	"github.com/ardanlabs/kronk/sdk/pool"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

type sessionEntry struct {
	cacheKey      string
	custom        bool
	pendingDelete bool
}

type app struct {
	log      *logger.Logger
	pool     *pool.Pool
	models   *models.Models
	mu       sync.Mutex
	sessions map[string]sessionEntry // session_id -> session entry
	done     chan struct{}
}

func newApp(cfg Config) *app {
	a := &app{
		log:      cfg.Log,
		pool:     cfg.Pool,
		models:   cfg.Models,
		sessions: make(map[string]sessionEntry),
		done:     make(chan struct{}),
	}

	go a.cleanupLoop()

	return a
}

func (a *app) createSession(ctx context.Context, r *http.Request) web.Encoder {
	var req SessionRequest
	if err := web.Decode(r, &req); err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	if req.ModelID == "" {
		return errs.Errorf(errs.InvalidArgument, "missing model_id")
	}

	baseCfg, err := a.pool.Kronk.ResolvedKronkConfig(req.ModelID)
	if err != nil {
		return errs.FromSDK(fmt.Errorf("resolving model config: %w", err))
	}

	sessionID, err := generateSessionID()
	if err != nil {
		return errs.New(errs.Internal, fmt.Errorf("generating session id: %w", err))
	}

	cfg := req.Config.ApplyTo(baseCfg)
	switch req.TemplateMode {
	case "custom":
		cfg.JinjaScript = req.TemplateScript
	case "builtin":
		if req.TemplateName != "" {
			cfg.JinjaFile = filepath.Join(defaults.JinjaDir(a.models.BasePath()), req.TemplateName)
		}
	}

	// Resolve draft model file paths when the user specifies a draft model ID.
	if req.Config.DraftModelID != nil && *req.Config.DraftModelID != "" {
		draftPath, err := a.models.FullPath(*req.Config.DraftModelID)
		if err != nil {
			return errs.FromSDK(fmt.Errorf("resolving draft model: %w", err))
		}
		if cfg.PtrDraftModel == nil {
			cfg.PtrDraftModel = &model.DraftModelConfig{}
		}
		cfg.PtrDraftModel.ModelFiles = draftPath.ModelFiles

		// Speculative decoding requires single-slot mode.
		cfg.PtrNSeqMax = new(1)
	}

	var (
		cacheKey string
		krn      *kronk.Kronk
	)

	switch {
	case req.HasOverrides():
		cacheKey = fmt.Sprintf("%s/playground/%s", req.ModelID, sessionID)
		krn, err = a.pool.Kronk.AquireCustom(ctx, cacheKey, cfg)
		if err != nil && kronkpool.IsPlacementOverrideError(err, req.Config.ApplyTo(model.Config{})) {
			err = fmt.Errorf("%w: %w", model.ErrInvalidRequest, err)
		}
	default:
		cacheKey = req.ModelID
		krn, err = a.pool.Kronk.AquireModel(ctx, req.ModelID)
	}
	if err != nil {
		return errs.FromSDK(err)
	}

	a.log.Info(ctx, "playground-session",
		"session-id", sessionID,
		"model-id", req.ModelID,
		"cache-key", cacheKey,
		"shared", !req.HasOverrides(),
		"krn-ptr", fmt.Sprintf("%p", krn),
		"context-window", krn.ModelConfig().ContextWindow(),
		"prefill-batch-size", krn.ModelConfig().PrefillBatchSize(),
		"prefill-batch-size-while-generating", krn.ModelConfig().PrefillBatchSizeWhileGenerating(),
		"physical-batch-size", krn.ModelConfig().PtrPhysicalBatchSize,
		"image-batch-token-capacity", krn.ModelConfig().ImageBatchTokenCapacity(),
		"image-token-budget", krn.ModelConfig().ImageTokenBudget(),
		"effective-nbatch", krn.ModelConfig().EffectiveNBatch(),
		"effective-nubatch", krn.ModelConfig().EffectiveNUBatch(),
		"flash-attention", krn.ModelConfig().FlashAttention().String(),
		"cache-type-k", krn.ModelConfig().CacheTypeK.String(),
		"cache-type-v", krn.ModelConfig().CacheTypeV.String(),
		"load-mode", krn.ModelConfig().LoadMode.String(),
		"nseq-max", krn.ModelConfig().NSeqMax(),
	)

	a.mu.Lock()
	a.sessions[sessionID] = sessionEntry{
		cacheKey: cacheKey,
		custom:   req.HasOverrides(),
	}
	a.mu.Unlock()

	effectiveConfig := map[string]any{
		"context_window":                      krn.ModelConfig().ContextWindow(),
		"prefill_batch_size":                  krn.ModelConfig().PrefillBatchSize(),
		"prefill_batch_size_while_generating": krn.ModelConfig().PrefillBatchSizeWhileGenerating(),
		"physical_batch_size":                 krn.ModelConfig().PtrPhysicalBatchSize,
		"image_batch_token_capacity":          krn.ModelConfig().ImageBatchTokenCapacity(),
		"image_token_budget":                  krn.ModelConfig().PtrImageTokenBudget,
		"effective_nbatch":                    krn.ModelConfig().EffectiveNBatch(),
		"effective_nubatch":                   krn.ModelConfig().EffectiveNUBatch(),
		"nseq_max":                            krn.ModelConfig().NSeqMax(),
		"flash_attention":                     krn.ModelConfig().FlashAttention().String(),
		"cache_type_k":                        krn.ModelConfig().CacheTypeK.String(),
		"cache_type_v":                        krn.ModelConfig().CacheTypeV.String(),
		"kv_cache_mode":                       krn.ModelConfig().KVCacheMode(),
		"kv_cache_offload":                    krn.ModelConfig().KVCacheOffload(),
		"load_mode":                           krn.ModelConfig().LoadMode.String(),
		"incremental_cache":                   krn.ModelConfig().IncrementalCache(),
		"split_mode":                          formatSplitMode(krn.ModelConfig().PtrSplitMode),
		"parameter_activation":                krn.ModelInfo().Type,
		"sequence_processing":                 krn.ModelInfo().SequenceProcessing,
		"architecture":                        krn.ModelInfo().Architecture,
	}

	// Report the active drafter. A separate-GGUF draft carries model files;
	// an MTP nDraft override carries only the draft-token count.
	if dm := krn.ModelConfig().PtrDraftModel; dm != nil {
		if dm.IsSeparate() {
			effectiveConfig["draft_model"] = dm.ModelFiles[0]
		}
		effectiveConfig["draft_ndraft"] = dm.NDraft
	}

	return SessionResponse{
		SessionID:         sessionID,
		CacheKey:          cacheKey,
		Status:            "loaded",
		EffectiveConfig:   effectiveConfig,
		InputCapabilities: krn.InputCapabilities(),
	}
}

func (a *app) deleteSession(ctx context.Context, r *http.Request) web.Encoder {
	id := web.Param(r, "id")
	if id == "" {
		return errs.Errorf(errs.InvalidArgument, "missing session id")
	}

	a.mu.Lock()
	entry, exists := a.sessions[id]
	if !exists {
		a.mu.Unlock()
		return errs.Errorf(errs.NotFound, "session not found: %s", id)
	}

	// Defer the unload while streams are still in flight on this model
	// instance. The cleanup loop performs the unload once they drain.
	// This protects in-flight requests on both custom and shared
	// (cacheKey == modelID) instances, including the regular chat path.
	if krn, found := a.pool.Kronk.GetExisting(entry.cacheKey); found && krn.ActiveStreams() > 0 {
		entry.pendingDelete = true
		a.sessions[id] = entry
		a.mu.Unlock()
		a.log.Info(ctx, "playground-delete-deferred", "session-id", id, "cache-key", entry.cacheKey, "active-streams", krn.ActiveStreams())
		return SessionDeleteResponse{Status: "unloaded"}
	}

	delete(a.sessions, id)

	// Unload the model unless another live session still shares the same
	// pooled instance. Custom sessions always have a unique cache key, so
	// this only protects concurrent shared sessions for the same model.
	stillShared := a.cacheKeyShared(entry.cacheKey)
	a.mu.Unlock()

	if !stillShared {
		a.pool.Kronk.Invalidate(entry.cacheKey)
	}
	a.log.Info(ctx, "playground-delete", "session-id", id, "cache-key", entry.cacheKey, "unloaded", !stillShared)

	return SessionDeleteResponse{Status: "unloaded"}
}

// cacheKeyShared reports whether any remaining session still references
// cacheKey. The caller must hold a.mu.
func (a *app) cacheKeyShared(cacheKey string) bool {
	for _, e := range a.sessions {
		if e.cacheKey == cacheKey {
			return true
		}
	}
	return false
}

func (a *app) chatCompletions(ctx context.Context, r *http.Request) web.Encoder {
	var raw model.D
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		return errs.New(errs.InvalidArgument, err)
	}

	sessionIDRaw, exists := raw["session_id"]
	if !exists {
		return errs.Errorf(errs.InvalidArgument, "missing session_id field")
	}

	sessionID, ok := sessionIDRaw.(string)
	if !ok {
		return errs.Errorf(errs.InvalidArgument, "session_id must be a string")
	}

	a.mu.Lock()
	entry, exists := a.sessions[sessionID]
	a.mu.Unlock()

	if !exists {
		return errs.Errorf(errs.NotFound, "session not found or expired: %s", sessionID)
	}

	if entry.pendingDelete {
		return errs.Errorf(errs.InvalidArgument, "session is being deleted")
	}

	krn, found := a.pool.Kronk.GetExisting(entry.cacheKey)
	if !found {
		a.mu.Lock()
		delete(a.sessions, sessionID)
		a.mu.Unlock()
		return errs.Errorf(errs.NotFound, "session expired: %s", sessionID)
	}

	ctx, cancel := context.WithTimeout(ctx, 29*time.Minute)
	defer cancel()

	d := model.MapToModelD(raw)

	if _, err := krn.ChatStreamingHTTP(ctx, web.GetWriter(ctx), d); err != nil {
		appErr := errs.FromSDK(err)

		// Request exceeded the 29-minute deadline. Clean up the session
		// so the next automated-test trial starts with a clean slate.
		// Only invalidate the cache entry for custom (session-scoped)
		// models; shared models (cacheKey == modelID) may be serving
		// other sessions and must not be unloaded.
		if ctx.Err() == context.DeadlineExceeded {
			a.log.Info(ctx, "playground-chat-timeout", "session-id", sessionID, "cache-key", entry.cacheKey)
			if entry.custom {
				a.pool.Kronk.Invalidate(entry.cacheKey)
			}
			a.mu.Lock()
			delete(a.sessions, sessionID)
			a.mu.Unlock()
		}

		if errors.Is(err, kronk.ErrResponseCommitted) {
			return web.NewNoResponseError(appErr)
		}

		return appErr
	}

	return web.NewNoResponse()
}

func generateSessionID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "pg-" + hex.EncodeToString(b), nil
}

func (a *app) cleanupLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-a.done:
			return
		case <-ticker.C:
			a.mu.Lock()
			var pending []struct {
				id       string
				cacheKey string
			}
			for id, entry := range a.sessions {
				if entry.pendingDelete {
					pending = append(pending, struct {
						id       string
						cacheKey string
					}{id: id, cacheKey: entry.cacheKey})
				}
			}
			a.mu.Unlock()

			for _, p := range pending {
				krn, found := a.pool.Kronk.GetExisting(p.cacheKey)
				if found && krn.ActiveStreams() > 0 {
					continue
				}

				// Drop the pending session, then unload only if no other
				// live session still shares the same pooled instance.
				a.mu.Lock()
				delete(a.sessions, p.id)
				stillShared := a.cacheKeyShared(p.cacheKey)
				a.mu.Unlock()

				if found && !stillShared {
					a.pool.Kronk.Invalidate(p.cacheKey)
				}
			}

			// Prune sessions whose cache entry has been evicted.
			// Collect candidates under lock, then check cache without holding it.
			type candidate struct {
				id       string
				cacheKey string
			}
			var stale []candidate
			a.mu.Lock()
			for id, entry := range a.sessions {
				if !entry.pendingDelete {
					stale = append(stale, candidate{id: id, cacheKey: entry.cacheKey})
				}
			}
			a.mu.Unlock()

			for _, c := range stale {
				if _, found := a.pool.Kronk.GetExisting(c.cacheKey); !found {
					a.mu.Lock()
					delete(a.sessions, c.id)
					a.mu.Unlock()
				}
			}
		}
	}
}

func formatSplitMode(sm *model.SplitMode) string {
	if sm == nil {
		return "auto"
	}
	return sm.String()
}
