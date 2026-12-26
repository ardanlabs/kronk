package model

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestDecisionUnloadDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		engine := decisionEngine{maxSequences: 1, maxTokens: 8, maxOutputs: 2}
		engine.scheduler = newDecisionScheduler(&engine, 1)
		m := Model{decision: &engine, log: noopLog}
		release := make(chan struct{})
		engine.scheduler.evaluate = func([]decisionScheduledEntry) ([][][]float32, bool, error) {
			<-release
			return [][][]float32{{{1}}}, false, nil
		}
		engine.scheduler.start()
		ctx, cancel := context.WithCancel(t.Context())
		result := make(chan error, 1)
		go func() {
			_, err := engine.scheduler.run(ctx, []decisionWork{decisionTestWork(2, 1)})
			result <- err
		}()
		synctest.Wait()
		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("request: got %v, want cancellation", err)
		}
		if !m.Ready() {
			t.Error("request cancellation made the model unavailable")
		}

		deadline, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		go func() { result <- m.Unload(deadline) }()
		synctest.Wait()
		if m.Ready() {
			t.Error("model still ready during unload")
		}
		if err := m.Unload(t.Context()); err == nil {
			t.Error("competing unload reported success during evaluation")
		}
		synctest.Sleep(time.Second)
		select {
		case err := <-result:
			if !errors.Is(err, context.DeadlineExceeded) || m.decision != &engine {
				t.Errorf("unload: got %v, want deadline with engine retained", err)
			}
		default:
			t.Error("unload outwaited its deadline")
		}
		close(release)
		synctest.Wait()
		if err := m.Unload(t.Context()); err != nil || m.decision != nil {
			t.Errorf("retry: got %v, want engine released", err)
		}
	})
}

type blockedDecisionProtocol struct{ release <-chan struct{} }

func (p blockedDecisionProtocol) Decide(context.Context, DecisionRequest) (DecisionResponse, error) {
	<-p.release
	return DecisionResponse{}, nil
}

func TestUnloadDuringPreparation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		m := Model{protocol: blockedDecisionProtocol{release}}
		m.log = func(_ context.Context, msg string, _ ...any) {
			if msg == "applyJinjaTemplate" {
				<-release
			}
		}
		tokens := make(chan error, 1)
		decision := make(chan error, 1)
		go func() {
			_, err := m.Tokenize(t.Context(), D{"input": "hello", "apply_template": true})
			tokens <- err
		}()
		go func() {
			_, err := m.Decision(t.Context(), DecisionRequest{Questions: []DecisionQuestion{DecisionQuestionNoul("q", "Ready?", nil)}})
			decision <- err
		}()
		synctest.Wait()
		if got := m.activeStreams.Load(); got != 2 {
			t.Errorf("preparing: got %d active, want 2", got)
		}
		expired, cancel := context.WithTimeout(t.Context(), 0)
		defer cancel()
		if err := m.Unload(expired); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("unload: got %v, want deadline", err)
		}
		close(release)
		if err := <-tokens; err == nil {
			t.Error("expected missing template error")
		}
		if err := <-decision; err != nil {
			t.Fatal(err)
		}
		if _, err := m.Tokenize(t.Context(), D{"input": "late", "apply_template": true}); !errors.Is(err, errModelUnloading) {
			t.Errorf("late tokenize: got %v, want closed admission", err)
		}
		if _, err := m.Decision(t.Context(), DecisionRequest{}); !errors.Is(err, errModelUnloading) {
			t.Errorf("late decision: got %v, want closed admission", err)
		}
		if got := m.activeStreams.Load(); got != 0 {
			t.Errorf("after preparation: got %d active, want 0", got)
		}
		if err := m.Unload(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestChatUnloadRetry(t *testing.T) {
	m := Model{log: noopLog}
	m.batch = &batchEngine{
		model: &m, admissionCh: make(chan struct{}),
		shutdownCh: make(chan struct{}), loopDone: make(chan struct{}),
	}
	expired, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	if err := m.Unload(expired); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("unload: got %v, want deadline", err)
	}
	if _, err := m.ChatStreaming(t.Context(), D{}); !errors.Is(err, errModelUnloading) {
		t.Errorf("late chat: got %v, want closed admission", err)
	}
	close(m.batch.loopDone)
	if err := m.Unload(t.Context()); err != nil {
		t.Fatal(err)
	}
}
