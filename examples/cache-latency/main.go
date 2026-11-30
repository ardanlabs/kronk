// Package main measures conversation-cache latency using installed Kronk fixtures.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

const (
	startupTimeout  = 2 * time.Minute
	requestTimeout  = 10 * time.Minute
	shutdownTimeout = 15 * time.Second
	sessionCapacity = 2
)

type settings struct {
	model                       string
	context, words, runs, slots int
	imc, evict                  bool
}

func main() {
	var s settings
	flag.StringVar(&s.model, "model", "Qwen/Qwen3-8B-Q8_0", "installed model ID (not a download source)")
	flag.IntVar(&s.context, "context", 18432, "context window in tokens")
	flag.IntVar(&s.words, "words", 2550, "synthetic B reference words and requested A answer words")
	flag.IntVar(&s.runs, "runs", 3, "independent conversations on one loaded model")
	flag.IntVar(&s.slots, "slots", 1, "generation slots: 1 sequential or 2 with streaming A")
	flag.BoolVar(&s.imc, "imc", true, "incremental message cache (use -imc=false to disable)")
	flag.BoolVar(&s.evict, "evict", false, "replace B's cache with unrelated conversations before followups/A")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, s); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, s settings) (err error) {
	if s.model == "" || s.context < 512 || s.words < 1 || s.runs < 1 || (s.slots != 1 && s.slots != 2) {
		return errors.New("require model, context >= 512, words/runs > 0, and slots 1 or 2")
	}
	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	krn, err := load(startCtx, s)
	cancel()
	if err != nil {
		return err
	}
	defer func() {
		stopCtx, stop := context.WithTimeout(context.Background(), shutdownTimeout)
		defer stop()
		err = errors.Join(err, unload(stopCtx, krn))
	}()

	cfg := krn.ModelConfig()
	fmt.Printf("model=%s response_model=%s kronk=%s backend=%s\n", s.model, krn.ModelID(), kronk.Version, devices.Backend())
	fmt.Printf("context=%d slots=%d imc=%t sessions=%d queue_depth=%d cache_min_tokens=%d words=%d runs=%d evict=%t\n",
		cfg.ContextWindow(), cfg.NSeqMax(), cfg.IncrementalCache(), cfg.IMCSessionCapacity(), cfg.QueueDepth(), cfg.CacheMinTokens(), s.words, s.runs, s.evict)
	fmt.Printf("auto_tune=%t flash=%s kv=%s/%s prefill=%d prefill_while_generating=%d batch=%d ubatch=%d gpu_layers=%d\n",
		cfg.AutoTune, cfg.FlashAttention(), cfg.CacheTypeK, cfg.CacheTypeV, cfg.PrefillBatchSize(), cfg.PrefillBatchSizeWhileGenerating(), cfg.EffectiveNBatch(), cfg.EffectiveNUBatch(), cfg.NGpuLayers())
	for n := range s.runs {
		if err := conversation(ctx, krn, s, n+1); err != nil {
			return fmt.Errorf("run %d: %w", n+1, err)
		}
	}
	return nil
}

type loaded struct {
	krn *kronk.Kronk
	err error
}

// Init/native loading cannot always be interrupted. Bound the caller's wait;
// if a late load returns, its worker owns cleanup, not the timed-out caller.
func load(ctx context.Context, s settings) (*kronk.Kronk, error) {
	done := make(chan loaded)
	go func() {
		krn, err := loadInstalled(ctx, s)
		select {
		case done <- loaded{krn, err}:
		case <-ctx.Done():
			if krn != nil {
				stopCtx, stop := context.WithTimeout(context.Background(), shutdownTimeout)
				defer stop()
				if err := krn.Unload(stopCtx); err != nil {
					fmt.Fprintln(os.Stderr, "late startup cleanup:", err)
				}
			}
		}
	}()
	select {
	case r := <-done:
		return r.krn, r.err
	case <-ctx.Done():
		return nil, fmt.Errorf("startup: %w (native loading may still be finishing until process exit)", ctx.Err())
	}
}

func unload(ctx context.Context, krn *kronk.Kronk) error {
	done := make(chan error, 1)
	go func() { done <- krn.Unload(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("shutdown: %w (native teardown may still be finishing until process exit)", ctx.Err())
	}
}

func loadInstalled(ctx context.Context, s settings) (*kronk.Kronk, error) {
	mdls, err := models.New()
	if err != nil {
		return nil, fmt.Errorf("opening model store: %w", err)
	}
	mp, err := mdls.FullPath(s.model)
	if err != nil {
		return nil, fmt.Errorf("finding installed model: %w; install it explicitly with kronk model pull SOURCE --local (SOURCE is its catalog source or GGUF URL)", err)
	}
	path := libs.Path("")
	tag, err := libs.ReadVersionFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading installed library metadata: %w; install matching libraries explicitly with kronk libs --local", err)
	}
	fmt.Printf("library_version=%s library_bundle=%s/%s/%s\n", tag.Version, tag.OS, tag.Arch, tag.Processor)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := kronk.Init(kronk.WithLibPath(path)); err != nil {
		return nil, fmt.Errorf("initializing installed libraries: %w", err)
	}
	return kronk.NewWithContext(ctx,
		model.WithModelFiles(mp.ModelFiles), model.WithContextWindow(s.context),
		model.WithNSeqMax(s.slots), model.WithQueueDepth(1),
		model.WithIncrementalCache(s.imc), model.WithCacheMinTokens(1),
		model.WithIMCSessionCapacity(sessionCapacity), model.WithInsecureLogging(false),
		model.WithLog(kronk.FmtLogger))
}

func conversation(ctx context.Context, krn *kronk.Kronk, s settings, n int) error {
	prefix := fmt.Sprintf("%d-%d", time.Now().UnixNano(), n)
	fmt.Printf("run=%d\n", n)
	// Put the unique identity in the first message, with no shared system prefix.
	words := strings.Fields("cedar river meadow cloud stone garden ocean forest")
	var reference strings.Builder
	for i := range s.words {
		reference.WriteString(words[i%len(words)])
		reference.WriteByte(' ')
	}
	messages := model.Messages(
		model.TextMessage(model.RoleUser, prefix+"-B Reference: "+reference.String()),
		model.TextMessage(model.RoleAssistant, "I will use that reference."),
		model.TextMessage(model.RoleUser, "Acknowledge the reference in one short sentence."))
	seed := stream(ctx, krn, "B-seed", messages, 64, true, nil)
	if seed.err != nil {
		return seed.err
	}
	messages = append(messages, model.TextMessage(model.RoleAssistant, seed.answer))
	if s.evict {
		// More unique completed cached prefixes than both the session capacity
		// and slot count. B is idle throughout; no external storage is configured.
		for i := range sessionCapacity + 1 {
			filler := model.Messages(
				model.TextMessage(model.RoleUser, fmt.Sprintf("%s-control-%d Describe a lighthouse.", prefix, i)),
				model.TextMessage(model.RoleAssistant, "It guides ships."),
				model.TextMessage(model.RoleUser, "Add one short detail."))
			r := stream(ctx, krn, "control", filler, 32, false, nil)
			if r.err != nil {
				return r.err
			}
		}
		fmt.Printf("control_completed=%d imc_enabled=%t; B continued only after unrelated replacements\n", sessionCapacity+1, s.imc)
	}
	if s.slots == 1 {
		_, err := followups(ctx, krn, messages)
		return err
	}
	return concurrent(ctx, krn, s, prefix, messages)
}

func followups(ctx context.Context, krn *kronk.Kronk, messages []model.D) ([]result, error) {
	var results []result
	for i := range 2 {
		messages = append(messages, model.TextMessage(model.RoleUser, "Name one feature of the reference in a short sentence."))
		r := stream(ctx, krn, fmt.Sprintf("B-followup-%d", i+1), messages, 64, true, nil)
		results = append(results, r)
		if r.err != nil {
			return results, r.err
		}
		messages = append(messages, model.TextMessage(model.RoleAssistant, r.answer))
	}
	return results, nil
}

func concurrent(ctx context.Context, krn *kronk.Kronk, s settings, prefix string, messages []model.D) (err error) {
	aCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	ready := make(chan struct{})
	done := make(chan result, 1)
	go func() {
		a := model.Messages(
			model.TextMessage(model.RoleUser, fmt.Sprintf("%s-A Write a detailed %d-word essay about the history of navigation. Use many paragraphs and continue until the essay is complete.", prefix, s.words)),
			model.TextMessage(model.RoleAssistant, "I will write the essay."),
			model.TextMessage(model.RoleUser, "Begin the full essay now."))
		done <- stream(aCtx, krn, "A", a, min(s.context/2, s.words*3), false, func() { close(ready) })
	}()
	var a result
	joined := false
	defer func() {
		if joined {
			return
		}
		cancel()
		stopCtx, stop := context.WithTimeout(context.Background(), shutdownTimeout)
		defer stop()
		select {
		case a = <-done:
			err = errors.Join(err, a.err)
		case <-stopCtx.Done():
			err = errors.Join(err, errors.New("stream A worker did not stop before shutdown deadline"))
		}
	}()
	readyCtx, stop := context.WithTimeout(aCtx, time.Minute)
	defer stop()
	select {
	case <-ready:
	case a = <-done:
		joined = true
		return errors.Join(errors.New("stream A terminated before readiness"), a.err)
	case <-readyCtx.Done():
		return fmt.Errorf("waiting for nonempty A content/reasoning: %w", readyCtx.Err())
	}
	select {
	case a = <-done:
		joined = true
		return errors.Join(errors.New("stream A terminated before B admission"), a.err)
	default:
	}
	bs, bErr := followups(aCtx, krn, messages)
	if bErr != nil {
		cancel()
	}
	select {
	case a = <-done:
		joined = true
	case <-aCtx.Done():
		return errors.Join(bErr, fmt.Errorf("waiting for A completion: %w", aCtx.Err()))
	}
	for _, b := range bs {
		reportGaps(a, b)
	}
	return errors.Join(bErr, a.err)
}

type result struct {
	label, id, answer, finish       string
	start, first, firstContent, end time.Time
	chunks                          []chunk
	usage                           *model.Usage
	err                             error
}

func stream(ctx context.Context, krn *kronk.Kronk, label string, messages []model.D, limit int, keep bool, ready func()) (r result) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	r.label, r.start = label, time.Now()
	defer func() {
		r.end = time.Now()
		fmt.Printf("request=%s id=%s admission_begin=%s first_nonempty=%s first_content=%s end=%s finish=%s chunks=%d ttft=%s content_ttft=%s usage=%+v error=%t\n",
			label, r.id, timestamp(r.start), timestamp(r.first), timestamp(r.firstContent), timestamp(r.end), r.finish, len(r.chunks), elapsed(r.start, r.first), elapsed(r.start, r.firstContent), r.usage, r.err != nil)
	}()
	ch, err := krn.ChatStreaming(ctx, model.D{
		"messages": messages, "max_tokens": limit, "temperature": 0.0,
		"enable_thinking": false, "stream_options": model.D{"include_usage": true},
	})
	if err != nil {
		r.err = fmt.Errorf("%s opening stream: %w", label, err)
		return r
	}
	var answer strings.Builder
	for {
		select {
		case <-ctx.Done():
			r.err = fmt.Errorf("%s streaming: %w", label, ctx.Err())
			return r
		case resp, ok := <-ch:
			now := time.Now()
			if !ok {
				r.answer = answer.String()
				if r.finish == "" || r.firstContent.IsZero() {
					r.err = fmt.Errorf("%s terminated without terminal choice or nonempty content", label)
				}
				return r
			}
			if r.id == "" && resp.ID != "" {
				r.id = resp.ID
				fmt.Printf("request=%s id=%s observed=%s\n", label, r.id, timestamp(now))
			}
			if resp.Usage != nil {
				r.usage = resp.Usage
			}
			for _, choice := range resp.Choices {
				// SDK errors use finish_reason=error and Delta.Content as the
				// error text, not Choice.Error. Never count or print that text.
				if choice.FinishReason() == model.FinishReasonError {
					r.finish = model.FinishReasonError
					r.err = fmt.Errorf("%s id=%s: SDK error choice (error text omitted)", label, r.id)
					return r
				}
				if reason := choice.FinishReason(); reason != "" {
					r.finish = reason
				}
				d := choice.Delta
				if d == nil || (d.Content == "" && d.Reasoning == "") {
					continue
				}
				r.chunks = append(r.chunks, chunk{now, len(r.chunks) + 1, d.Content != "", d.Reasoning != ""})
				if r.first.IsZero() {
					r.first = now
					if ready != nil {
						ready()
					}
				}
				if d.Content != "" && r.firstContent.IsZero() {
					r.firstContent = now
				}
				if keep {
					answer.WriteString(d.Content)
				}
			}
		}
	}
}

func timestamp(t time.Time) string {
	if t.IsZero() {
		return "missing"
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func elapsed(start, end time.Time) string {
	if end.IsZero() {
		return "missing"
	}
	return end.Sub(start).String()
}
