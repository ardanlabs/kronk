package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func collectEvidence(file *os.File, initial os.FileInfo, path string, c *client, r *report) error {
	current, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(initial, current) || current.Size() < initial.Size() {
		return fmt.Errorf("server log rotated or truncated; evidence incomplete")
	}
	requests := make(map[string]*result)
	if r.WarmupRequest != nil {
		requests[r.WarmupRequest.TraceID] = r.WarmupRequest
	}
	for i := range r.Results {
		requests[r.Results[i].TraceID] = &r.Results[i]
	}
	startup := make(map[string]time.Time)
	var errorEvents []map[string]any
	selected, loaded := make(map[string]bool), make(map[string]bool)
	targetFile := "Inkling-2-Mini-Q8_0.gguf"
	if strings.HasPrefix(r.ID, "Inkling-UD/") {
		targetFile = "Inkling-2-Mini-UD-Q8_K_XL.gguf"
	}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 65536), 4*1024*1024)
	for scanner.Scan() {
		var event map[string]any
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		trace, _ := event["trace_id"].(string)
		phase, ok := c.traces[trace]
		if !ok {
			continue
		}
		if err := c.events.Encode(map[string]any{"source": "server", "cell_id": c.cell, "repetition": c.repetition, "phase": phase, "event": event}); err != nil {
			return err
		}
		if event["level"] == "ERROR" {
			errorEvents = append(errorEvents, event)
		}
		msg, _ := event["msg"].(string)
		if phase == "warmup" {
			status, _ := event["status"].(string)
			stamp, _ := event["time"].(string)
			if at, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
				startup[msg+"/"+status] = at
			}
		}
		if phase == "warmup" && strings.HasPrefix(msg, "draft-model-mtp") && event["status"] == "loaded" {
			r.MTPBackend, _ = event["backend"].(string)
		}
		// DFlash2's load event has no execution or hidden-state field.
		for _, backend := range []string{"dspark", "dflash2"} {
			if phase == "warmup" && msg == "draft-model-"+backend && event["status"] == "loaded" {
				file, _ := event["file"].(string)
				loaded[backend] = filepath.Base(file) == backend+"-"+targetFile && eventInt(event, "nDraft") == 3 && eventInt(event, "nCtx") > 0
			}
			if phase == "warmup" && msg == "speculation" && event["source"] == backend {
				selected[backend] = event["active"] == true && event["execution"] == "text"
			}
		}
		if res := requests[trace]; res != nil {
			recordExecution(res, event)
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	for _, backend := range []string{"dspark", "dflash2"} {
		if loaded[backend] && selected[backend] {
			r.MTPBackend = backend
		}
	}
	if r.WarmupRequest != nil {
		r.WarmupRequest.StartupTimings = startupTimings(startup)
	}
	for _, event := range errorEvents {
		trace, _ := event["trace_id"].(string)
		res := requests[trace]
		// The HTTP middleware logs a deliberate disconnect as ERROR. Accept only
		// cancellation or a streaming TCP disconnect on a trace we actively
		// cancelled and whose engine also acknowledged cancellation. A socket
		// write can fail before the HTTP context observes the disconnect.
		if res != nil && res.Cancelled && res.Execution.TerminalStatus == "cancel" && event["msg"] == "handled error during request" {
			outer, _ := event["err"].(map[string]any)
			inner, _ := outer["error"].(map[string]any)
			text, _ := inner["message"].(string)
			canceled := inner["code"] == "canceled" && strings.HasSuffix(text, "context canceled")
			disconnected := inner["code"] == "internal" &&
				strings.HasPrefix(text, "chat-streaming-http: response already committed: write event: write tcp ") &&
				(strings.HasSuffix(text, ": write: connection reset by peer") || strings.HasSuffix(text, ": write: broken pipe"))
			if canceled || disconnected {
				res.Execution.ExpectedErrors++
				continue
			}
		}
		r.Findings = append(r.Findings, fmt.Sprintf("%s: unexpected server ERROR: %v: %v", c.traces[trace], event["msg"], event["err"]))
	}
	validateExecution(r)
	measured := append([]result{}, r.Results...)
	if r.WarmupRequest != nil {
		measured = append(measured, *r.WarmupRequest)
	}
	for _, res := range measured {
		for _, key := range []string{"admission_seconds", "prepare_seconds", "queue_wait_seconds", "slot_execution_seconds", "slot_prefill_ttft_seconds", "generation_seconds"} {
			if _, ok := res.ServerTimings[key]; !ok {
				r.Findings = append(r.Findings, res.Phase+": missing or invalid server timing "+key)
			}
		}
	}
	r.evidenceValidated = true
	return nil
}

// Same-server timestamps, not client/server clock subtraction. The offline
// comparator verifies the saved metrics against these recorded timestamps.
func startupTimings(bounds map[string]time.Time) map[string]float64 {
	timings := make(map[string]float64)
	for _, interval := range []struct{ metric, start, end string }{
		{"server_request_seconds", "request started/", "request completed/"},
		{"pre_chat_seconds", "request started/", "chat-completions/"},
		{"native_model_load_seconds", "loading model from file/started", "loading model from file/completed"},
		{"projection_load_seconds", "loading-prof-file/started", "loading-prof-file/completed"},
		{"mtp_load_seconds", "draft-model-mtp/loading", "draft-model-mtp/loaded"},
	} {
		start, end := bounds[interval.start], bounds[interval.end]
		if !start.IsZero() && !end.IsZero() && !end.Before(start) {
			timings[interval.metric] = end.Sub(start).Seconds()
		}
	}
	return timings
}

func recordDuration(r *result, event map[string]any, field, metric string) {
	text, _ := event[field].(string)
	duration, err := time.ParseDuration(text)
	if err != nil || duration < 0 {
		return
	}
	if r.ServerTimings == nil {
		r.ServerTimings = make(map[string]float64)
	}
	r.ServerTimings[metric] = duration.Seconds()
}

func eventInt(event map[string]any, key string) int {
	n, _ := event[key].(float64)
	return int(n)
}

func recordExecution(r *result, event map[string]any) {
	e := &r.Execution
	if slot, ok := event["slot"].(float64); ok && e.Slot != nil && int(slot) != *e.Slot {
		e.SlotConflict = true
	}
	msg, _ := event["msg"].(string)
	status, _ := event["status"].(string)
	switch msg {
	case "imc-media-cache":
		switch status {
		case "plan-ready":
			r.MediaPlan = true
			r.MediaCount = eventInt(event, "media_count")
			r.ReusableTokens = eventInt(event, "reusable_logical_position")
			r.MediaAnchorKV = eventInt(event, "anchor_physical_kv")
			r.CacheMatch, _ = event["match_kind"].(string)
			r.CacheReason, _ = event["match_reason"].(string)
			r.TailTokens = eventInt(event, "replay_text_tokens")
		case "encoded-media-chunk":
			r.EncodedTokens += eventInt(event, "tokens")
		case "decoded-media-chunk":
			r.DecodedTokens += eventInt(event, "decoded_tokens")
		}
	case "imc":
		if entry, ok := event["imc_cache_entry"].(float64); ok {
			e.CacheEntry = int(entry)
		}
		if status == "rollback-checkpoint" {
			e.RollbackSaved = eventInt(event, "position")
		}
		if status == "rollback-restored" && event["read_only"] == true {
			e.RollbackRestored = eventInt(event, "position")
		}
		if status == "plan-ready" {
			e.ReadOnly = event["read_only"] == true
			r.CacheMatch, _ = event["match_kind"].(string)
			r.CacheReason, _ = event["match_reason"].(string)
			r.ReusableTokens = eventInt(event, "reusable_tokens")
			r.StableTokens = eventInt(event, "stable_tokens")
			r.ExtensionTokens = eventInt(event, "extension_tokens")
			r.TailTokens = eventInt(event, "tail_tokens")
			r.SystemBoundary = eventInt(event, "system_boundary_tokens")
		}
		if status == "system-cache-published" {
			e.SystemPublished = eventInt(event, "tokens")
		}
	case "start-slot":
		switch status {
		case "tokenized":
			if e.ReadOnly {
				r.TailTokens = eventInt(event, "suffix_tokens")
			}
		case "imc-resident-hit":
			e.ResidentHit = true
			e.ResidentReused = eventInt(event, "reused_input_tokens")
			e.ResidentDecode = eventInt(event, "input_tokens_to_decode")
			e.ResidentFallback = eventInt(event, "fallback_position")
			e.ResidentStable = eventInt(event, "stable_position")
			e.ResidentNoRestore = event["execution_source"] == "resident" &&
				event["target_restore_calls"] == float64(0) && event["draft_restore_calls"] == float64(0)
		case "imc-cache-ready":
			if event["media"] == true {
				r.MediaPosition = eventInt(event, "next_logical_position")
			}
		case "imc-restore-done":
			e.TargetRestored = true
		case "imc-draft-restore-done":
			e.DraftRestored = true
		case "imc-snapshot-done":
			e.TargetSnapshotted = true
		case "imc-draft-snapshot-done":
			e.DraftSnapshotted = true
		}
	case "start-slot-media":
		if status == "tokenized" {
			r.MediaPrefill = true
			r.ReusableTokens = eventInt(event, "cached_tokens")
		}
	case "prefill-media":
		if status == "encoding-shared" || status == "encoding-image" {
			r.EncodedTokens += eventInt(event, "tokens")
		}
	case "speculative":
		if status == "draft-kv-cleared" || status == "draft-kv-trimmed" {
			e.DraftCleaned = true
		}
	case "finish-slot":
		if status == "seq-cleared" {
			e.SequenceCleared = true
		}
		if status == "seq-retained" {
			e.SequenceRetained = true
			e.ResidentTokens = eventInt(event, "resident_tokens")
			e.ResidentPosition = eventInt(event, "next_position")
			e.ResidentDraft = eventInt(event, "draft_position")
			e.ResidentHidden = eventInt(event, "hidden_values")
		}
	case "batch-engine":
		if status == "prefill-done" {
			recordDuration(r, event, "ttft", "slot_prefill_ttft_seconds")
			stamp, _ := event["time"].(string)
			e.FirstToken, _ = time.Parse(time.RFC3339Nano, stamp)
		}
		if status == "slot-finished" {
			recordDuration(r, event, "elapsed", "generation_seconds")
			e.SlotFinished = true
			e.ReusedTokens = eventInt(event, "imc_actual_reused_tokens")
			e.InputTokens = eventInt(event, "total_prompt")
			e.OutputTokens = eventInt(event, "output_tokens")
			e.DraftTokens = eventInt(event, "draft_tokens")
			e.DraftAccepted = eventInt(event, "draft_accepted_tokens")
			e.DraftResume, _ = event["draft_resume_source"].(string)
		}
	case "request-lifecycle":
		stage := eventInt(event, "stage")
		if status == "complete" {
			switch stage {
			case 1:
				recordDuration(r, event, "elapsed", "admission_seconds")
			case 2:
				recordDuration(r, event, "elapsed", "prepare_seconds")
			case 3:
				recordDuration(r, event, "queue_wait", "queue_wait_seconds")
			}
		}
		if stage != 4 {
			return
		}
		timestamp, _ := event["time"].(string)
		at, _ := time.Parse(time.RFC3339Nano, timestamp)
		if status == "started" {
			if slot, ok := event["slot"].(float64); ok {
				id := int(slot)
				e.Slot = &id
			}
			e.Started = at
		} else {
			recordDuration(r, event, "elapsed", "slot_execution_seconds")
			e.TerminalStatus, e.Finished = status, at
		}
	}
}

func validateExecution(r *report) {
	fail := func(phase, text string) { r.Findings = append(r.Findings, phase+": "+text) }
	if !r.TargetOnly && (r.MTPBackend == "" || r.isInkling() && r.MTPBackend != strings.ToLower(r.draftMethod()) || r.isQwen4() && r.MTPBackend != "qwen4exp-own-kv") {
		fail("warmup", r.draftMethod()+" backend activation not attested")
	}
	if r.TargetOnly && r.MTPBackend != "" {
		fail("warmup", "target-only model loaded an "+r.draftMethod()+" backend")
	}
	if len(r.Results) != len(r.phases()) {
		fail("workload", "incomplete: all workload phases required")
	}
	if r.TwoSlots {
		defer validateConcurrentExecution(r)
	}
	var coldStable, freshStable, systemTokens int
	var cancelledAt time.Time
	for _, res := range r.Results {
		e := res.Execution
		validSlot := e.Slot != nil && ((!r.TwoSlots && *e.Slot == r.Slot) || (r.TwoSlots && slices.Contains(r.ConfiguredSlots, *e.Slot)))
		if !validSlot || e.SlotConflict || e.Started.IsZero() || e.Finished.Before(e.Started) || !e.SlotFinished ||
			(!e.SequenceRetained && (!e.SequenceCleared || (!r.TargetOnly && !e.DraftCleaned))) {
			fail(res.Phase, "execution on configured slot, target cleanup, and any required draft cleanup not attested")
		}
		validateResidentExecution(r, res)
		if r.TargetOnly && (e.DraftTokens != 0 || e.DraftAccepted != 0 || e.DraftRestored || e.DraftSnapshotted || e.DraftResume != "" || res.Usage.DraftTokens != 0 || res.Usage.DraftAcceptedTokens != 0 || res.Usage.DraftCoverage != 0 || res.Usage.DraftDisableReason != "") {
			fail(res.Phase, "target-only execution reported speculative activity")
		}
		terminal := "complete"
		if res.Phase == "cancel" {
			terminal = "cancel"
			cancelledAt = e.Finished
			if !res.Cancelled || (res.Content == "" && !(r.isInkling() && r.TwoSlots && res.FirstOutput > 0)) {
				fail(res.Phase, "client did not cancel after required output")
			}
		}
		if e.TerminalStatus != terminal {
			fail(res.Phase, "server terminal status must be "+terminal)
		}
		if !res.Cancelled && (e.OutputTokens != res.Usage.CompletionTokens || e.DraftTokens != res.Usage.DraftTokens || e.DraftAccepted != res.Usage.DraftAcceptedTokens || e.ReusedTokens != res.Usage.PromptTokensDetails.CachedTokens) {
			fail(res.Phase, "server completion/drafting/reuse counters disagree with client usage")
		}
		if res.Phase == "recovery" && (cancelledAt.IsZero() || e.Started.Before(cancelledAt)) {
			fail(res.Phase, "recovery must execute after cancelled request cleanup on the same slot")
		}
		if r.NoCache {
			if e.ReusedTokens != 0 || res.ReusableTokens != 0 || res.Usage.PromptTokensDetails.CachedTokens != 0 || res.CacheMatch != "" || res.MediaPlan || e.SystemPublished != 0 || e.TargetRestored || e.DraftRestored || e.TargetSnapshotted || e.DraftSnapshotted || e.ReadOnly || e.RollbackSaved != 0 || e.RollbackRestored != 0 {
				fail(res.Phase, "IMC-off execution reported cache planning, reuse, or saved state")
			}
			if e.InputTokens <= r.SystemTokens || (!res.Cancelled && e.InputTokens != res.Usage.PromptTokens) || (!r.TargetOnly && e.DraftResume != "fresh-prefill") {
				fail(res.Phase, "full prompt prefill and any required fresh "+r.draftMethod()+" prefill not attested")
			}
			// Ordinary media prefill has no IMC decode-chunk event. Encoding,
			// successful prefill/slot completion, and semantic answers attest it.
			media := r.Images && (!r.TwoSlots || (res.Phase != "cold" && res.Phase != "replay" && res.Phase != "recovery"))
			if media && (!res.MediaPrefill || res.EncodedTokens <= 0) {
				fail(res.Phase, "IMC-off image must be processed again on every request")
			}
			continue
		}
		// These fixtures support rollback. This request runs before concurrent
		// admission and shares the saved handbook prefix, so silently reverting
		// to the old writable System path must not pass.
		if res.Phase == "fresh-session" && !r.Images && !r.isInkling() && !e.ReadOnly {
			fail(res.Phase, "rollback checkpoint must serve the divergent conversation read-only")
		}
		if strings.HasPrefix(res.CacheMatch, "read-only-") || e.ReadOnly || e.RollbackRestored > 0 {
			validateRollbackExecution(r, res)
			continue
		}
		if r.TwoSlots {
			continue // Concurrent cache paths are validated after common cleanup/mode checks.
		}
		if r.Images {
			if res.Phase == "cold" {
				coldStable = res.MediaPosition
				systemTokens = e.SystemPublished
			}
			if res.Phase == "fresh-session" {
				freshStable = res.MediaPosition
			}
			validateImageExecution(r, res, coldStable, freshStable, systemTokens)
			continue
		}
		if res.StableTokens < r.SystemTokens || res.TailTokens <= 0 || res.ReusableTokens+res.ExtensionTokens != res.StableTokens || e.ReusedTokens != res.actualReusedTokens() {
			fail(res.Phase, "actual cache reuse and stable-prefix accounting not attested")
		}
		if !res.Cancelled && res.StableTokens+res.TailTokens != res.Usage.PromptTokens {
			fail(res.Phase, "rendered prompt accounting disagrees with client usage")
		}
		if res.Phase == "cold" {
			coldStable, systemTokens = res.StableTokens, e.SystemPublished
			if res.CacheMatch != "rebuild" || res.ReusableTokens != 0 || res.SystemBoundary != systemTokens || systemTokens < r.SystemTokens || (!r.TargetOnly && e.DraftResume != "fresh-prefill") {
				fail(res.Phase, "uncached build and large System-prefix publication not attested")
			}
		} else {
			kind, reason, reused := "append", "complete-prefix-append", coldStable
			if res.Phase == "cancel" {
				reused = freshStable
			}
			if res.Phase == "replay" {
				kind, reason = "exact", "complete-prefix-equal"
			}
			if res.Phase == "fresh-session" || res.Phase == "recovery" {
				reason, reused = "system-cache-prefix", systemTokens
			}
			if res.CacheMatch != kind || res.CacheReason != reason || reused <= 0 || res.ReusableTokens != reused || (kind == "exact" && res.ExtensionTokens != 0) || (kind == "append" && res.ExtensionTokens <= 0) {
				fail(res.Phase, "required "+reason+" reuse extent not attested")
			}
			if !res.restoredOrResident(r.TargetOnly) {
				fail(res.Phase, "target restore and any required "+r.draftMethod()+" continuation not attested")
			}
		}
		if res.Phase == "fresh-session" {
			freshStable = res.StableTokens
		}
		if res.Phase != "replay" && (!e.TargetSnapshotted || (!r.TargetOnly && !e.DraftSnapshotted)) {
			fail(res.Phase, "target snapshot and any required "+r.draftMethod()+" snapshot publication not attested")
		}
	}
}

// A rollback fork restores a published parent checkpoint without publishing a
// child session. It has no stable/extension plan of its own; its entire remaining
// prompt is the inference tail. Writable descendants may later use System when
// the parent is reserved by another request.
func validateRollbackExecution(r *report, res result) {
	fail := func(text string) { r.Findings = append(r.Findings, res.Phase+": "+text) }
	e := res.Execution
	if r.NoCache || r.Images || r.isInkling() || !slices.Contains([]string{"fresh-session", "peer-append", "cancel", "recovery"}, res.Phase) {
		fail("rollback fork outside supported text divergence phases")
	}
	if res.CacheMatch != "read-only-hit" || !e.ReadOnly || e.RollbackRestored <= 0 ||
		res.ReusableTokens != e.RollbackRestored || e.ReusedTokens != e.RollbackRestored ||
		res.TailTokens <= 0 || res.ReusableTokens+res.TailTokens != e.InputTokens ||
		(!res.Cancelled && e.InputTokens != res.Usage.PromptTokens) {
		fail("read-only rollback restore and prompt accounting not attested")
	}
	if e.TargetSnapshotted || e.DraftSnapshotted || e.SystemPublished != 0 || e.RollbackSaved != 0 || e.SequenceRetained {
		fail("rollback fork published or retained mutable cache state")
	}
	if !r.TargetOnly && (!e.DraftRestored || e.DraftResume != "rollback-checkpoint") {
		fail("paired draft rollback continuation not attested")
	}
	parent := false
	for _, candidate := range r.Results {
		p := candidate.Execution
		if p.CacheEntry == e.CacheEntry && p.RollbackSaved == e.RollbackRestored && p.RollbackSaved > 0 &&
			p.TargetSnapshotted && p.RollbackSaved < candidate.StableTokens &&
			!p.Finished.IsZero() && !p.Finished.After(e.Started) {
			parent = true
		}
	}
	if !parent {
		fail("rollback source must match a previously published parent checkpoint")
	}
}

// A resident hit changes actual execution, not the portable checkpoint plan.
func (res result) actualReusedTokens() int {
	if res.Execution.ResidentHit {
		return res.Execution.ResidentReused
	}
	return res.ReusableTokens
}

func (res result) restoredOrResident(targetOnly bool) bool {
	e := res.Execution
	if e.ResidentHit {
		return targetOnly || e.DraftResume == "resident-sequence"
	}
	return e.TargetRestored && (targetOnly || e.DraftRestored && e.DraftResume == "restored-draft-kv")
}

func validateResidentExecution(r *report, res result) {
	fail := func(text string) { r.Findings = append(r.Findings, res.Phase+": "+text) }
	e := res.Execution
	if !e.SequenceRetained && !e.ResidentHit {
		return
	}
	if r.NoCache || res.MediaPlan || res.MediaPrefill || res.EncodedTokens != 0 || res.DecodedTokens != 0 {
		fail("resident state requires IMC text execution")
	}
	if e.SequenceRetained {
		if res.Cancelled || res.Phase == "cancel" || e.TerminalStatus != "complete" || e.SequenceCleared || e.DraftCleaned ||
			e.InputTokens <= 0 || e.ResidentTokens < e.InputTokens || e.ResidentPosition != e.ResidentTokens {
			fail("successful resident target retention not attested")
		}
		switch {
		case r.TargetOnly:
			if e.ResidentDraft != 0 || e.ResidentHidden != 0 {
				fail("target-only retention reported sidecar state")
			}
		case e.ResidentDraft != e.ResidentPosition || (!r.isInkling() && e.ResidentHidden <= 0):
			fail("paired resident draft continuation not attested")
		case r.draftMethod() == "DFlash2" && e.ResidentHidden != 0:
			fail("DFlash2 retention reported auxiliary hidden state")
		}
	}
	if !e.ResidentHit {
		return
	}
	if !e.ResidentNoRestore || e.TargetRestored || e.DraftRestored || !res.restoredOrResident(r.TargetOnly) ||
		e.ResidentReused <= 0 || e.ResidentReused < res.ReusableTokens || e.ResidentReused >= e.InputTokens ||
		e.ResidentReused != e.ReusedTokens || e.ResidentDecode != e.InputTokens-e.ResidentReused ||
		e.ResidentFallback != res.ReusableTokens || e.ResidentStable != res.StableTokens {
		fail("resident reuse accounting and restore-free continuation not attested")
	}
	// The most recent completed owner of this physical slot must have retained
	// enough state. A cancelled or reassigned slot cannot borrow another's KV.
	var previous execution
	for _, candidate := range r.Results {
		p := candidate.Execution
		if p.Slot != nil && e.Slot != nil && *p.Slot == *e.Slot &&
			p.Finished.After(previous.Finished) && !p.Finished.After(e.Started) {
			previous = p
		}
	}
	if !previous.SequenceRetained || e.ResidentReused > previous.ResidentTokens ||
		(!r.TargetOnly && e.ResidentReused != previous.ResidentTokens) {
		fail("resident reuse from the preceding same-slot owner not attested")
	}
}

// Media plans separate logical positions from physical KV cells. Reuse counters
// follow logical positions; prompt counts include physical image embeddings.
func validateImageExecution(r *report, res result, cold, fresh, system int) {
	fail := func(text string) { r.Findings = append(r.Findings, res.Phase+": "+text) }
	e := res.Execution
	if !res.MediaPlan || res.MediaCount != 1 || res.TailTokens <= 0 {
		fail("single-image cache plan not attested")
	}
	if res.Phase == "fresh-session" || res.Phase == "recovery" {
		// The immutable text prefix can be restored independently of images.
		// This is not a media-anchor restore: the new image must still be processed.
		if res.CacheMatch != "append" || res.CacheReason != "system-cache-prefix" || system < r.SystemTokens || system <= 0 || e.ReusedTokens != system || res.ReusableTokens != system || res.MediaAnchorKV != 0 || res.MediaPosition <= system || res.EncodedTokens <= 0 || res.DecodedTokens <= 0 {
			fail("System-prefix reuse with new image encoding/decoding not attested")
		}
		if !e.TargetRestored || (!r.TargetOnly && (!e.DraftRestored || e.DraftResume != "restored-draft-kv")) {
			fail("System target restore and any required MTP restore not attested")
		}
	} else if res.Phase == "cold" {
		if res.CacheMatch != "rebuild" || e.ReusedTokens != 0 || res.ReusableTokens != 0 || system < r.SystemTokens || system <= 0 || res.MediaPosition <= system || res.EncodedTokens <= 0 || res.DecodedTokens <= 0 || (!r.TargetOnly && e.DraftResume != "fresh-prefill") {
			fail("uncached image build and large System-prefix publication not attested")
		}
	} else {
		kind, reason, reused := "anchor", "media-prefix-text-replay", cold
		if res.Phase == "replay" {
			kind, reason = "exact", "logical-plan-equal"
		}
		if res.Phase == "cancel" {
			reused = fresh
		}
		if res.CacheMatch != kind || res.CacheReason != reason || reused <= 0 || e.ReusedTokens != reused || res.ReusableTokens != reused || res.MediaAnchorKV <= 0 || res.EncodedTokens != 0 || res.DecodedTokens != 0 {
			fail("required media-prefix reuse without image re-encoding not attested")
		}
		if !e.TargetRestored || (!r.TargetOnly && (!e.DraftRestored || e.DraftResume != "restored-draft-kv")) {
			fail("media target restore and any required MTP restore not attested")
		}
	}
	if res.CacheMatch != "exact" && (!e.TargetSnapshotted || (!r.TargetOnly && !e.DraftSnapshotted)) {
		fail("target snapshot and any required MTP snapshot publication not attested")
	}
}
