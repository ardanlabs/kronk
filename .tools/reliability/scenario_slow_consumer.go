package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"
)

func runSlowConsumer(rc *runContext) scenarioResult {
	model := rc.cfg.BatchModel
	result := scenarioResult{Models: []string{model}, Details: map[string]any{}}
	loaded, err := rc.ensureModel(model)
	if err != nil {
		result.Failures = append(result.Failures, err.Error())
		return result
	}
	if loaded.Slots != rc.cfg.BatchSlots {
		appendFailure(&result.Failures, "loaded model reports %d slots, want %d", loaded.Slots, rc.cfg.BatchSlots)
		return result
	}

	// Only the stalled reader gets a small receive window. The callback
	// runs synchronously, so no SSE reads occur during the peer request.
	reader := newAPIClient(rc.client.host, rc.client.token, rc.cfg.Timeout, rc.client.traces)
	reader.client.Transport = &http.Transport{DialContext: dialSlowReader, DisableKeepAlives: true}
	body := map[string]any{
		"model": model, "stream": true, "temperature": 0, "seed": rc.cfg.Seed,
		"max_tokens": 16384, "enable_thinking": false, "top_logprobs": 5,
		"messages": []map[string]any{{"role": "user", "content": "Write the integers from 1 upward, one integer per line. Continue without commentary until the output limit."}},
	}
	coverage := pathCoverage{Path: "peer completion during blocked delivery", Status: "not exercised", Note: "no sustained delivery pressure observed for the reader"}
	runID := fmt.Sprintf("%06X", time.Now().UnixNano()&0xFFFFFF)
	stream, err := reader.stream(rc, rc.scenario, body, func(chunk chatChunk, _ time.Time) error {
		if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
			return nil
		}
		if chunk.ID == "" {
			return errors.New("stream content lacks a request ID")
		}
		return probeBlockedPeer(*rc, chunk.ID, runID, &result, &coverage)
	})
	result.Details["reader"] = stream
	result.Coverage = append(result.Coverage, coverage)
	if !errors.Is(err, errStopStream) {
		appendFailure(&result.Failures, "expected disconnect after content: %v", err)
	}
	if err := rc.waitForIdle(model, loaded.Slots); err != nil {
		appendFailure(&result.Failures, "reader disconnect did not release all slots: %v", err)
		return result
	}
	if err := checkDeliveryMarker(rc, &result, "RECOVERY", runID); err != nil {
		appendFailure(&result.Failures, "recovery: %v", err)
	}
	return result
}

func dialSlowReader(ctx context.Context, network, address string) (net.Conn, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	if err := conn.(*net.TCPConn).SetReadBuffer(4096); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return conn, nil
}

func probeBlockedPeer(rc runContext, id, runID string, result *scenarioResult, coverage *pathCoverage) error {
	ctx, cancel := context.WithTimeout(rc.Context, min(rc.cfg.Timeout, 2*time.Minute))
	defer cancel()
	rc.Context = ctx
	for {
		before, err := rc.engine(rc.cfg.BatchModel)
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() != nil {
			return errStopStream
		}
		if err != nil {
			return err
		}
		if before == nil || len(before.Slots) != rc.cfg.BatchSlots {
			return errors.New("reader scheduler diagnostics unavailable")
		}
		for _, slot := range before.Slots {
			if slot.RequestID != id || slot.Phase != "delivery" {
				continue
			}
			result.Details["before_peer"] = before
			if err := checkDeliveryMarker(&rc, result, "PEER", runID); err != nil {
				return fmt.Errorf("blocked reader peer: %w", err)
			}
			after, err := rc.engine(rc.cfg.BatchModel)
			if err != nil {
				return err
			}
			result.Details["after_peer"] = after
			if after != nil && len(after.Slots) == len(before.Slots) && after.Iteration > before.Iteration && slices.Contains(after.Slots, slot) {
				coverage.Status = "exercised"
				coverage.Note = fmt.Sprintf("reader %s stayed parked on slot %d at %d tokens across peer completion", id, slot.ID, slot.GeneratedTokens)
			}
			return errStopStream
		}
		select {
		case <-ctx.Done():
			return errStopStream
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func checkDeliveryMarker(rc *runContext, result *scenarioResult, phase, runID string) error {
	marker := phase + "-" + runID
	reply, err := rc.completion(rc.cfg.BatchModel, []map[string]any{{
		"role": "user", "content": "Reply with exactly " + marker + " and nothing else.",
	}}, 64)
	result.Details[strings.ToLower(phase)] = reply
	if err != nil {
		return err
	}
	if reply.FinishReason != "stop" || strings.TrimSpace(reply.Content) != marker {
		return fmt.Errorf("expected exact marker %s and normal stop, got %q (%s)", marker, reply.Content, reply.FinishReason)
	}
	return nil
}
