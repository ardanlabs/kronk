package model

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/applog"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// graphAllocationLog tracks one native context's lifetime reallocation totals.
// Same/changed compare graph sizes, not allocated bytes. Without shared compute
// buffers a scheduler reservation can count even when no buffer grows.
// Its owner samples at serialized inference boundaries, never per token or via
// a scrape callback. PerfContext does not lock or synchronize; these host-side
// counters require no additional GPU synchronization.
type graphAllocationLog struct {
	same    int32
	changed int32
}

func (g *graphAllocationLog) record(ctx context.Context, log applog.Logger, modelID, contextRole string, lctx llama.Context) {
	if lctx == 0 {
		return
	}

	perf := llama.PerfContext(lctx)
	same := int64(perf.NReallocsSame) - int64(g.same)
	changed := int64(perf.NReallocsDiff) - int64(g.changed)
	g.same = perf.NReallocsSame
	g.changed = perf.NReallocsDiff
	if same == 0 && changed == 0 {
		return
	}

	log(ctx, "graph-allocation", "model_id", modelID, "context", contextRole,
		"reallocations_same", same, "reallocations_changed", changed,
		"reallocations_same_total", perf.NReallocsSame, "reallocations_changed_total", perf.NReallocsDiff)
}

// =============================================================================

// StreamingResponseLogger captures the final streaming response for logging.
// It must capture data before forwarding since the caller may mutate the response.
type StreamingResponseLogger struct {
	finishReason string
	content      string
	reasoning    string
	toolCalls    string
}

// Capture captures data from a streaming response. Call this for each response
// before forwarding it. It only captures from the final response (when FinishReason is set).
func (l *StreamingResponseLogger) Capture(resp ChatResponse) {
	if len(resp.Choices) == 0 {
		return
	}

	fr := resp.Choices[0].FinishReason()
	if fr == "" {
		return
	}

	l.finishReason = fr
	if msg := resp.Choices[0].Message; msg != nil {
		l.content = msg.Content
		l.reasoning = msg.Reasoning
		var b strings.Builder
		if len(msg.ToolCalls) > 0 {
			fmt.Fprintf(&b, "ToolCalls len=%d\n", len(msg.ToolCalls))
			for j, tc := range msg.ToolCalls {
				args, err := json.Marshal(map[string]any(tc.Function.Arguments))
				if err != nil {
					args = []byte("<invalid JSON>")
				}
				fmt.Fprintf(&b, "  tc[%d]: id=%s funcName=%s args=%s\n", j, tc.ID, tc.Function.Name, args)
			}
		}
		l.toolCalls = b.String()
	}
}

// String returns a formatted string for logging.
func (l *StreamingResponseLogger) String() string {
	var b strings.Builder
	b.WriteString("\n")

	fmt.Fprintf(&b, "FinishReason: %s\n", l.finishReason)
	fmt.Fprintf(&b, "Role: assistant\n")

	if l.content != "" {
		fmt.Fprintf(&b, "Content (%d bytes total, first 400 characters shown): %.400s\n", len(l.content), l.content)
	}

	if l.reasoning != "" {
		fmt.Fprintf(&b, "Reasoning (%d bytes total, first 400 characters shown): %.400s\n", len(l.reasoning), l.reasoning)
	}

	b.WriteString(l.toolCalls)

	return b.String()
}

// fmtBytes formats a byte count using binary units (e.g. "6.79 GiB").
func fmtBytes(n uint64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)

	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.2f MiB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.2f KiB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// fmtDur formats a duration as whole milliseconds (e.g. "103ms").
func fmtDur(d time.Duration) string {
	return fmt.Sprintf("%dms", d.Milliseconds())
}
