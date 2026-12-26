package model

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/ardanlabs/kronk/sdk/applog"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speech"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

func TestSpeechChatterboxDecoder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "decoder.gguf")
	metadata := map[string]any{
		"general.architecture":          "clip",
		"clip.has_gen_audio_encoder":    "true",
		"clip.gen.audio.projector_type": "chatterbox",
	}
	flow := gguf.TensorInfo{Name: "a.gen.est.time_embed_mixer.weight", Dims: []int64{2048, 1024}}
	writeTestGGUFWithTensors(t, file, metadata, flow)
	if err := validateChatterboxDecoder(file); err != nil {
		t.Fatalf("Turbo decoder: %v", err)
	}

	positions := gguf.TensorInfo{Name: "a.gen.t3.text_pos_emb", Dims: []int64{1024, 2048}}
	writeTestGGUFWithTensors(t, file, metadata, flow, positions)
	if err := validateChatterboxDecoder(file); !errors.Is(err, ErrSpeechUnsupported) {
		t.Errorf("multilingual decoder: got %v, want ErrSpeechUnsupported", err)
	}
}

func TestSpeechEngineQueuedCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		step := make(chan struct{})
		slot := testSpeechExecution{step: step}
		e := newTestSpeechEngine(t, &slot)
		active := submitSpeech(t.Context(), e, "active")
		ctx, cancel := context.WithCancel(t.Context())
		queued := submitSpeech(ctx, e, "queued")
		if len(e.requestQ) != 1 || slot.starts != 1 {
			t.Fatalf("before cancel: got queued=%d starts=%d, want 1 each", len(e.requestQ), slot.starts)
		}

		cancel()
		checkSpeechResult(t, queued, "", context.Canceled)
		close(step)
		checkSpeechResult(t, active, "active", nil)
		checkSpeechResult(t, submitSpeech(t.Context(), e, "next"), "next", nil)
		if slot.starts != 2 || slot.resets != 2 {
			t.Errorf("got starts=%d resets=%d, want only active and next", slot.starts, slot.resets)
		}
	})
}

func TestSpeechEngineClaimedCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		yield := make(chan struct{})
		step := make(chan struct{})
		reset := make(chan struct{})
		peer := testSpeechExecution{yield: yield}
		slot := testSpeechExecution{step: step, reset: reset}
		e := newTestSpeechEngine(t, &peer, &slot)
		neighbor := submitSpeech(t.Context(), e, "neighbor")
		ctx, cancel := context.WithCancel(t.Context())
		claimed := submitSpeech(ctx, e, "cancel")
		close(yield)
		synctest.Wait()
		if slot.starts != 1 || peer.resets != 0 {
			t.Fatal("expected two active slots before cancellation")
		}

		cancel()
		synctest.Wait()
		if len(claimed) != 0 {
			t.Error("run returned while Step still held the request")
		}
		close(step)
		synctest.Wait()
		if slot.resets != 1 || len(claimed) != 0 {
			t.Error("run must wait for Reset to finish")
		}

		// Queue the replacement before the next round so it takes slot 1.
		next := submitSpeech(t.Context(), e, "new")
		close(reset)
		checkSpeechResult(t, claimed, "", context.Canceled)
		checkSpeechResult(t, neighbor, "neighbor", nil)
		checkSpeechResult(t, next, "new", nil)
		if slot.starts != 2 || slot.resets != 2 || peer.starts != 1 || peer.resets != 1 {
			t.Errorf("starts/resets: got slot=%d/%d peer=%d/%d, want 2/2 and 1/1", slot.starts, slot.resets, peer.starts, peer.resets)
		}
	})
}

func TestSpeechEngineRequestLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		yield := make(chan struct{})
		peer := testSpeechExecution{yield: yield}
		slot := testSpeechExecution{stepErr: speech.ErrContextLimit}
		e := newTestSpeechEngine(t, &peer, &slot)
		neighbor := submitSpeech(t.Context(), e, "neighbor")
		limited := submitSpeech(t.Context(), e, "too long")
		next := submitSpeech(t.Context(), e, "next")
		close(yield)
		checkSpeechResult(t, limited, "", ErrInvalidRequest)
		checkSpeechResult(t, neighbor, "neighbor", nil)
		checkSpeechResult(t, next, "next", nil)
		if slot.starts != 2 || slot.resets != 2 {
			t.Errorf("limited slot: got starts=%d resets=%d, want 2 each", slot.starts, slot.resets)
		}
	})
}

func TestSpeechEngineFatalDrain(t *testing.T) {
	for _, failure := range []string{"Step", "Reset"} {
		t.Run(failure, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cause := errors.New("failed " + failure)
				yield := make(chan struct{})
				step := make(chan struct{})
				peer := testSpeechExecution{yield: yield}
				slot := testSpeechExecution{step: step}
				switch failure {
				case "Step":
					slot.stepErr = cause
					slot.fatal = true
				case "Reset":
					slot.resetErr = cause
				}
				e := newTestSpeechEngine(t, &peer, &slot)
				e.model.speech = e
				neighbor := submitSpeech(t.Context(), e, "neighbor")
				failing := submitSpeech(t.Context(), e, "failing")
				close(yield)
				queued := submitSpeech(t.Context(), e, "queued")
				if len(e.requestQ) != 1 || slot.starts != 1 || peer.resets != 0 {
					t.Fatal("expected two active slots and one queued request before failure")
				}
				if !e.model.Ready() {
					t.Error("busy model reported unavailable")
				}

				close(step)
				checkSpeechResult(t, failing, "", cause)
				if e.model.Ready() {
					t.Error("model still ready after fatal speech failure")
				}
				checkSpeechResult(t, neighbor, "", cause)
				checkSpeechResult(t, queued, "", cause)
				select {
				case <-e.doneCh:
				default:
					t.Fatal("engine did not stop after fatal failure")
				}
				checkSpeechResult(t, submitSpeech(t.Context(), e, "late"), "", cause)
				if slot.starts != 1 || slot.resets != 1 || peer.starts != 1 || peer.resets != 1 {
					t.Errorf("starts/resets: got slot=%d/%d peer=%d/%d, want 1/1 each", slot.starts, slot.resets, peer.starts, peer.resets)
				}
			})
		})
	}
}

func TestSpeechSlotRollback(t *testing.T) {
	allocationErr := errors.New("allocation failed")
	for _, tt := range []struct {
		name    string
		wantErr error
		want    []string
	}{
		{"second allocation fails", allocationErr, []string{"first", "context"}},
		{"cancel after last allocation", context.Canceled, []string{"second", "first", "context"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var trace []string
			adapter := testSpeechModel{allocate: func(id llama.SeqId) (speech.Execution, error) {
				if id == 1 {
					if errors.Is(tt.wantErr, allocationErr) {
						return nil, allocationErr
					}
					cancel()
				}
				name := []string{"first", "second"}[id]
				return &testSpeechExecution{free: func() { trace = append(trace, name) }}, nil
			}}
			e := speechEngine{adapter: adapter}
			err := func() (err error) {
				defer e.rollback(&err, 1, func(llama.Context) error {
					trace = append(trace, "context")
					return nil
				})
				return e.initSlots(ctx, noopLog, 2, speech.ExecutionConfig{Context: 1})
			}()
			if !errors.Is(err, tt.wantErr) || !slices.Equal(trace, tt.want) {
				t.Errorf("rollback: got %v, %v, want %v, %v", err, trace, tt.wantErr, tt.want)
			}
			if e.slots != nil || e.accepting || e.doneCh != nil || e.model != nil {
				t.Error("failed slot initialization retained slots or started the engine")
			}
		})
	}
}

func TestSpeechUnloadRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		step := make(chan struct{})
		var frees int
		e := newTestSpeechEngine(t, &testSpeechExecution{step: step, free: func() { frees++ }})
		m := e.model
		m.log, m.speech, m.modelInfo.IsSpeechModel = noopLog, e, true
		active := submitSpeech(t.Context(), e, "active")
		expired, cancel := context.WithTimeout(t.Context(), 0)
		defer cancel()
		if err := m.Unload(expired); !errors.Is(err, context.DeadlineExceeded) || frees != 0 {
			t.Errorf("unload: got %v, frees=%d, want timeout without freeing", err, frees)
		}
		if _, err := m.Speech(t.Context(), SpeechRequest{Input: "late"}); err == nil {
			t.Error("accepted speech during shutdown")
		}
		close(step)
		checkSpeechResult(t, active, "active", nil)
		for range 2 {
			if err := m.Unload(t.Context()); err != nil || frees != 1 || m.speech != nil {
				t.Fatalf("retry: got %v, frees=%d, want one release", err, frees)
			}
		}
	})
}

// =============================================================================

type testSpeechModel struct {
	speechModel
	allocate func(llama.SeqId) (speech.Execution, error)
}

func (m testSpeechModel) NewExecution(_ context.Context, _ applog.Logger, cfg speech.ExecutionConfig) (speech.Execution, error) {
	return m.allocate(cfg.Input.SeqID)
}

func (testSpeechModel) Prepare(_ context.Context, _ llama.Vocab, prompt speech.Prompt, _ *mtmd.HelperGenAudioInput) (int, error) {
	return len(prompt.Text), nil
}

type testSpeechExecution struct {
	free     func()
	yield    <-chan struct{}
	step     <-chan struct{}
	reset    <-chan struct{}
	stepErr  error
	fatal    bool
	resetErr error
	starts   int
	resets   int
}

func (x *testSpeechExecution) Start(*mtmd.HelperGenAudioInput) error {
	x.starts++
	return nil
}

func (x *testSpeechExecution) Step(_ context.Context, tokens int) (speech.StepResult, error) {
	// Yield one round to admit a neighbor without completing this request.
	if x.yield != nil {
		<-x.yield
		x.yield = nil
		return speech.StepResult{}, nil
	}
	if x.step != nil {
		<-x.step
	}
	if x.stepErr != nil {
		err := x.stepErr
		x.stepErr = nil
		return speech.StepResult{Fatal: x.fatal}, err
	}
	output := speech.Output{Audio: []byte{byte(tokens)}}
	return speech.StepResult{Output: output, Done: true}, nil
}

func (x *testSpeechExecution) Reset() error {
	x.resets++
	if x.reset != nil {
		<-x.reset
	}
	return x.resetErr
}

func (x *testSpeechExecution) Free() {
	if x.free != nil {
		x.free()
	}
}

func newTestSpeechEngine(t *testing.T, executions ...*testSpeechExecution) *speechEngine {
	e := speechEngine{
		adapter:   testSpeechModel{},
		model:     &Model{},
		requestQ:  make(chan *speechJob, len(executions)),
		stopCh:    make(chan struct{}),
		doneCh:    make(chan struct{}),
		accepting: true,
	}
	for _, x := range executions {
		e.slots = append(e.slots, speechSlot{execution: x})
	}
	go e.processLoop()
	// Let the initial scan finish so the idle loop claims slot 0 first.
	synctest.Wait()
	t.Cleanup(func() { e.shutdown(errSpeechEngineStopped) })
	return &e
}

func submitSpeech(ctx context.Context, e *speechEngine, text string) <-chan speechResult {
	result := make(chan speechResult, 1)
	go func() {
		resp, tokens, err := e.run(ctx, SpeechRequest{Input: text})
		result <- speechResult{response: resp, promptTokens: tokens, err: err}
	}()
	synctest.Wait()
	return result
}

func checkSpeechResult(t *testing.T, result <-chan speechResult, text string, wantErr error) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-result:
		if !errors.Is(got.err, wantErr) {
			t.Errorf("run: got %v, want %v", got.err, wantErr)
		}
		audio := got.response.Audio
		if wantErr != nil {
			if len(audio) != 0 {
				t.Errorf("got audio %v on failure, want none", audio)
			}
			return
		}
		if got.promptTokens != len(text) || len(audio) != 1 || int(audio[0]) != len(text) {
			t.Errorf("%q: got tokens=%d audio=%v, want %d and [%d]", text, got.promptTokens, audio, len(text), len(text))
		}
	default:
		t.Fatalf("run did not return, want error %v", wantErr)
	}
}
