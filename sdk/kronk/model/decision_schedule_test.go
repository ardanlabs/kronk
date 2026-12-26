package model

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestScheduleDecisionRoundRobin(t *testing.T) {
	jobA := newDecisionJob(context.Background(), []decisionWork{
		decisionTestWork(2, 1),
		decisionTestWork(4, 1),
	})
	jobB := newDecisionJob(context.Background(), []decisionWork{
		decisionTestWork(3, 2),
		decisionTestWork(5, 1),
	})

	schedule, remaining, err := scheduleDecision([]*decisionJob{jobA, jobB}, 3, 20, 10)
	if err != nil {
		t.Fatalf("scheduleDecision: %v", err)
	}
	if len(schedule.entries) != 3 {
		t.Fatalf("entries: got %d, want 3", len(schedule.entries))
	}

	wantJobs := []*decisionJob{jobA, jobB, jobA}
	wantOffsets := []int{0, 0, 1}
	for i, entry := range schedule.entries {
		if entry.job != wantJobs[i] || entry.workOffset != wantOffsets[i] {
			t.Errorf("entry[%d]: got job=%p offset=%d, want job=%p offset=%d", i, entry.job, entry.workOffset, wantJobs[i], wantOffsets[i])
		}
	}
	if schedule.nTokens != 9 || schedule.nOutputs != 4 {
		t.Errorf("capacity: got tokens=%d outputs=%d, want tokens=9 outputs=4", schedule.nTokens, schedule.nOutputs)
	}
	if len(schedule.done) != 1 || schedule.done[0] != jobA {
		t.Errorf("done: got %v, want jobA", schedule.done)
	}
	if len(remaining) != 1 || remaining[0] != jobB {
		t.Errorf("remaining: got %v, want jobB", remaining)
	}
}

func TestScheduleDecisionRespectsTokenAndOutputCapacity(t *testing.T) {
	tooLarge := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(8, 1)})
	fits := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(3, 2)})
	deferred := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(2, 2)})

	schedule, remaining, err := scheduleDecision([]*decisionJob{tooLarge, fits, deferred}, 3, 5, 3)
	if err != nil {
		t.Fatalf("scheduleDecision: %v", err)
	}
	if len(schedule.failed) != 1 || schedule.failed[0].job != tooLarge {
		t.Fatalf("failed: got %v, want tooLarge", schedule.failed)
	}
	if len(schedule.entries) != 1 || schedule.entries[0].job != fits {
		t.Fatalf("entries: got %v, want fits", schedule.entries)
	}
	if len(remaining) != 1 || remaining[0] != deferred {
		t.Fatalf("remaining: got %v, want deferred", remaining)
	}
}

func TestScheduleDecisionEmbeddingRows(t *testing.T) {
	job := func(rows int) *decisionJob {
		return newDecisionJob(t.Context(), []decisionWork{{
			tokens:   make([]llama.Token, rows),
			readouts: []decisionReadout{{position: rows - 1, embeddingWidth: 3}},
		}})
	}
	for _, rows := range []int{254, 255, 256} {
		first, second := job(120), job(rows-120)
		batch, remaining, err := scheduleDecision([]*decisionJob{first, second}, 2, 512, 255)
		if err != nil {
			t.Fatal(err)
		}
		if rows <= 255 {
			if batch.nOutputs != rows || len(batch.entries) != 2 || len(remaining) != 0 {
				t.Errorf("%d rows: got %d outputs in %d entries, want both jobs in one batch", rows, batch.nOutputs, len(batch.entries))
			}
			continue
		}
		if batch.nOutputs != 120 || len(remaining) != 1 || remaining[0] != second || second.next != 0 {
			t.Errorf("%d rows: got %d outputs, remaining %v, want second job deferred", rows, batch.nOutputs, remaining)
		}
	}
}

func TestScheduleDecisionIsolatesJointWork(t *testing.T) {
	regular := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(2, 1)})
	joint := newDecisionJob(context.Background(), []decisionWork{{
		tokens:        make([]llama.Token, 4),
		poolSpans:     []int32{1, 1, 2, 3},
		poolSpanTypes: []llama.PoolSpanType{llama.PoolSpanTypeDecisionQuestionChoice, llama.PoolSpanTypeDecisionOption, llama.PoolSpanTypeDecisionOption},
		jointScores:   2,
	}})
	after := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(2, 1)})

	first, remaining, err := scheduleDecision([]*decisionJob{joint, regular, after}, 3, 20, 20)
	if err != nil {
		t.Fatalf("schedule joint first: %v", err)
	}
	if len(first.entries) != 1 || first.entries[0].job != joint || first.nOutputs != 4 {
		t.Fatalf("joint schedule: got entries=%v outputs=%d", first.entries, first.nOutputs)
	}
	if len(remaining) != 2 {
		t.Fatalf("remaining jobs: got %d, want 2", len(remaining))
	}

	joint = newDecisionJob(t.Context(), joint.work)
	second, remaining, err := scheduleDecision([]*decisionJob{regular, joint, after}, 3, 20, 20)
	if err != nil {
		t.Fatalf("schedule regular first: %v", err)
	}
	if len(second.entries) != 2 || second.entries[0].job != regular || second.entries[1].job != after {
		t.Fatalf("regular schedule should defer joint work: got %v", second.entries)
	}
	if len(remaining) != 1 || remaining[0] != joint || joint.next != 0 {
		t.Fatalf("remaining: got %v, want untouched joint job", remaining)
	}
}

func TestDecisionSchedulerIsolatesReadouts(t *testing.T) {
	for _, cancelDuringBatch := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		engine := decisionEngine{maxSequences: 4, maxTokens: 5, maxOutputs: 3}
		scheduler := newDecisionScheduler(&engine, 1)
		work := func(id llama.Token, rows, outputs int) decisionWork {
			w := decisionTestWork(rows, outputs)
			w.tokens[0] = id
			return w
		}
		a := newDecisionJob(ctx, []decisionWork{work(10, 2, 1), work(11, 3, 2)})
		b := newDecisionJob(t.Context(), []decisionWork{work(20, 3, 2), work(21, 2, 1)})
		var batches [][]llama.Token
		scheduler.evaluate = func(entries []decisionScheduledEntry) ([][][]float32, bool, error) {
			var ids []llama.Token
			var outputs [][][]float32
			for _, entry := range entries {
				id := entry.work.tokens[0]
				ids = append(ids, id)
				var out [][]float32
				for i := range entry.work.readouts {
					out = append(out, []float32{float32(id*10) + float32(i)})
				}
				outputs = append(outputs, out)
			}
			batches = append(batches, ids)
			if cancelDuringBatch && len(batches) == 1 {
				cancel()
			}
			return outputs, false, nil
		}
		scheduler.requestQ <- a
		scheduler.requestQ <- b
		scheduler.start()
		first, second := <-a.resultCh, <-b.resultCh
		<-scheduler.stop()
		cancel()

		want := [][]llama.Token{{10, 20}, {11, 21}}
		if cancelDuringBatch {
			want[1] = []llama.Token{21}
			if !errors.Is(first.err, context.Canceled) || first.outputs != nil {
				t.Errorf("canceled job: got %+v, want cancellation without outputs", first)
			}
		} else if first.err != nil || !reflect.DeepEqual(first.outputs, [][][]float32{{{100}}, {{110}, {111}}}) {
			t.Errorf("first job: unexpected result %+v", first)
		}
		if !reflect.DeepEqual(batches, want) {
			t.Errorf("batches: got %v, want %v", batches, want)
		}
		if second.err != nil || !reflect.DeepEqual(second.outputs, [][][]float32{{{200}, {201}}, {{210}}}) {
			t.Errorf("second job: unexpected result %+v", second)
		}
	}
}

func TestDecisionSchedulerCoalescesQueuedJobs(t *testing.T) {
	engine := decisionEngine{
		maxSequences: 4,
		maxTokens:    100,
		maxOutputs:   10,
	}
	scheduler := newDecisionScheduler(&engine, 1)

	batchWidths := make(chan int, 1)
	scheduler.evaluate = func(entries []decisionScheduledEntry) ([][][]float32, bool, error) {
		batchWidths <- len(entries)
		outputs := make([][][]float32, len(entries))
		for i, entry := range entries {
			outputs[i] = make([][]float32, len(entry.work.readouts))
		}
		return outputs, false, nil
	}

	jobs := []*decisionJob{
		newDecisionJob(context.Background(), []decisionWork{decisionTestWork(2, 1)}),
		newDecisionJob(context.Background(), []decisionWork{decisionTestWork(3, 1)}),
		newDecisionJob(context.Background(), []decisionWork{decisionTestWork(4, 1)}),
	}
	for _, job := range jobs {
		scheduler.requestQ <- job
	}

	scheduler.start()
	t.Cleanup(func() { <-scheduler.stop() })

	for i, job := range jobs {
		result := <-job.resultCh
		if result.err != nil {
			t.Fatalf("job[%d]: %v", i, result.err)
		}
	}

	if got := <-batchWidths; got != len(jobs) {
		t.Fatalf("batch width: got %d, want %d", got, len(jobs))
	}
}

func TestDecisionJobCompaction(t *testing.T) {
	for _, canceled := range []bool{true, false} {
		ctx, cancel := context.WithCancel(t.Context())
		a, b := newDecisionJob(ctx, nil), newDecisionJob(ctx, nil)
		c, d := newDecisionJob(t.Context(), nil), newDecisionJob(t.Context(), nil)
		jobs := []*decisionJob{a, c, b, d}
		cancel()
		var remaining []*decisionJob
		if canceled {
			remaining = completeCanceledDecisionJobs(jobs)
			for _, job := range []*decisionJob{a, b} {
				if result := <-job.resultCh; !errors.Is(result.err, context.Canceled) {
					t.Errorf("canceled job: got %v, want cancellation", result.err)
				}
			}
		} else {
			remaining = removeDecisionJobs(jobs, []*decisionJob{a, b})
		}
		if len(remaining) != 2 || !slices.Equal(jobs, []*decisionJob{c, d, nil, nil}) {
			t.Errorf("canceled=%t: got %v, want survivors in order and cleared tail", canceled, jobs)
		}
		if canceled {
			c.ctx, d.ctx = ctx, ctx
			remaining = completeCanceledDecisionJobs(remaining)
		} else {
			remaining = removeDecisionJobs(remaining, []*decisionJob{c, d})
		}
		if len(remaining) != 0 || !slices.Equal(jobs, []*decisionJob{nil, nil, nil, nil}) {
			t.Errorf("canceled=%t: idle queue retained jobs: %v", canceled, jobs)
		}
	}
}

func TestDecisionSchedulerStopDrainsQueuedJobs(t *testing.T) {
	engine := decisionEngine{
		maxSequences: 1,
		maxTokens:    100,
		maxOutputs:   10,
	}
	scheduler := newDecisionScheduler(&engine, 2)

	evaluating := make(chan struct{})
	release := make(chan struct{})
	scheduler.evaluate = func(entries []decisionScheduledEntry) ([][][]float32, bool, error) {
		close(evaluating)
		<-release
		return make([][][]float32, len(entries)), false, nil
	}

	first := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(2, 1)})
	second := newDecisionJob(context.Background(), []decisionWork{decisionTestWork(2, 1)})
	scheduler.requestQ <- first
	scheduler.start()
	<-evaluating
	scheduler.requestQ <- second

	stopped := scheduler.stop()
	<-scheduler.admissionCh
	close(release)
	<-stopped

	if result := <-first.resultCh; result.err != nil {
		t.Errorf("active job: got error %v, want success", result.err)
	}
	if result := <-second.resultCh; !errors.Is(result.err, errDecisionEngineStopped) {
		t.Errorf("queued job: got error %v, want %v", result.err, errDecisionEngineStopped)
	}
	if _, err := scheduler.run(context.Background(), []decisionWork{decisionTestWork(2, 1)}); !errors.Is(err, errDecisionEngineStopped) {
		t.Errorf("new job: got error %v, want %v", err, errDecisionEngineStopped)
	}
}

func TestDecisionSchedulerFatalError(t *testing.T) {
	engine := decisionEngine{maxSequences: 1, maxTokens: 8, maxOutputs: 2}
	engine.scheduler = newDecisionScheduler(&engine, 1)
	m := Model{decision: &engine}
	cause := errors.New("native failure")
	engine.scheduler.evaluate = func([]decisionScheduledEntry) ([][][]float32, bool, error) {
		return nil, true, cause
	}
	engine.scheduler.start()
	t.Cleanup(func() { <-engine.scheduler.stop() })

	if _, err := engine.scheduler.run(t.Context(), []decisionWork{decisionTestWork(2, 1)}); !errors.Is(err, cause) {
		t.Fatalf("evaluation: got %v, want %v", err, cause)
	}
	if m.Ready() {
		t.Error("model still ready after fatal evaluation")
	}
}

func TestDecisionSchedulerContinuesAfterRecoverableEvaluationError(t *testing.T) {
	engine := decisionEngine{
		maxSequences: 1,
		maxTokens:    100,
		maxOutputs:   10,
	}
	scheduler := newDecisionScheduler(&engine, 2)
	engine.scheduler = scheduler
	m := Model{decision: &engine}

	recoverableErr := errors.New("no KV slot")
	evaluations := 0
	scheduler.evaluate = func(entries []decisionScheduledEntry) ([][][]float32, bool, error) {
		evaluations++
		if evaluations == 1 {
			return nil, false, recoverableErr
		}
		return [][][]float32{{{float32(len(entries[0].work.tokens))}}}, false, nil
	}

	first := newDecisionJob(t.Context(), []decisionWork{decisionTestWork(2, 1), decisionTestWork(4, 1)})
	second := newDecisionJob(t.Context(), []decisionWork{decisionTestWork(3, 1)})
	scheduler.requestQ <- first
	scheduler.requestQ <- second
	scheduler.start()
	t.Cleanup(func() { <-scheduler.stop() })

	if result := <-first.resultCh; !errors.Is(result.err, recoverableErr) {
		t.Fatalf("first job: got %v, want %v", result.err, recoverableErr)
	}
	if result := <-second.resultCh; result.err != nil || !reflect.DeepEqual(result.outputs, [][][]float32{{{3}}}) {
		t.Fatalf("second job: got %+v, want only its own readout", result)
	}
	if !m.Ready() {
		t.Fatal("model unavailable after recoverable error")
	}
	<-scheduler.stop()
	if evaluations != 2 {
		t.Errorf("evaluations: got %d, want 2", evaluations)
	}
}

func decisionTestWork(tokens, readouts int) decisionWork {
	work := decisionWork{
		tokens: make([]llama.Token, tokens),
	}
	for i := range readouts {
		work.readouts = append(work.readouts, decisionReadout{
			position:   min(i, tokens-1),
			candidates: []llama.Token{1},
		})
	}
	return work
}
