package kronk

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestEmbedOrRerankAdmissionCapacity(t *testing.T) {
	tests := []struct {
		name       string
		nSeqMax    int
		queueDepth int
		want       int
	}{
		{"minimum", 0, 2, 1},
		{"single sequence", 1, 4, 1},
		{"multiple sequences", 4, 7, 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := model.NewConfig(model.WithNSeqMax(tt.nSeqMax), model.WithQueueDepth(tt.queueDepth))
			if got := embedOrRerankAdmissionCapacity(cfg); got != tt.want {
				t.Errorf("embedOrRerankAdmissionCapacity: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDecisionAdmissionCapacity(t *testing.T) {
	tests := []struct {
		name       string
		nSeqMax    int
		queueDepth int
		want       int
	}{
		{"minimum", 0, 2, 2},
		{"single sequence", 1, 4, 4},
		{"multiple sequences", 4, 2, 8},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := model.NewConfig(model.WithNSeqMax(tt.nSeqMax), model.WithQueueDepth(tt.queueDepth))
			if got := decisionAdmissionCapacity(cfg); got != tt.want {
				t.Errorf("decisionAdmissionCapacity: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestGenerationAdmissionCapacity(t *testing.T) {
	tests := []struct {
		name       string
		nSlots     int
		queueDepth int
		want       int
	}{
		{"resolved default", 1, 2, 2},
		{"one", 3, 1, 3},
		{"two", 4, 2, 8},
		{"three", 2, 3, 6},
		{"four", 5, 4, 20},
		{"seven", 2, 7, 14},
		{"minimum slot", 0, 2, 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := model.NewConfig(model.WithNSeqMax(tt.nSlots), model.WithQueueDepth(tt.queueDepth))
			if got := generationAdmissionCapacity(cfg); got != tt.want {
				t.Errorf("generationAdmissionCapacity: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRestoreAutoTunedSizing(t *testing.T) {
	recommended := model.NewConfig(
		model.WithContextWindow(131072),
		model.WithNSeqMax(2),
		model.WithCacheTypeK(model.GGMLTypeQ8_0),
		model.WithCacheTypeV(model.GGMLTypeQ8_0),
		model.WithFlashAttention(model.FlashAttentionEnabled),
		model.WithSplitMode(model.SplitModeNone),
		model.WithNGpuLayers(0),
	)
	tuned := model.NewConfig(
		model.WithContextWindow(8192),
		model.WithNSeqMax(8),
		model.WithCacheTypeK(model.GGMLTypeAuto),
		model.WithCacheTypeV(model.GGMLTypeAuto),
		model.WithFlashAttention(model.FlashAttentionDisabled),
		model.WithSplitMode(model.SplitModeRow),
		model.WithNGpuLayers(17),
	)

	restoreAutoTunedFields(&tuned, recommended)

	if tuned.ContextWindow() != 8192 || tuned.NSeqMax() != 8 {
		t.Errorf("context/slots: got %d/%d, want 8192/8", tuned.ContextWindow(), tuned.NSeqMax())
	}
	if tuned.CacheTypeK != recommended.CacheTypeK {
		t.Errorf("CacheTypeK: got %s, want %s", tuned.CacheTypeK, recommended.CacheTypeK)
	}
	if tuned.CacheTypeV != recommended.CacheTypeV {
		t.Errorf("CacheTypeV: got %s, want %s", tuned.CacheTypeV, recommended.CacheTypeV)
	}
	if tuned.FlashAttention() != model.FlashAttentionDisabled || tuned.PtrSplitMode == nil || *tuned.PtrSplitMode != model.SplitModeRow || tuned.NGpuLayers() != 17 {
		t.Errorf("overwrote explicit execution settings: %s", tuned)
	}
}

func TestAutoTuneLogValues(t *testing.T) {
	contextWindow := 131072
	flashAttention := model.FlashAttentionEnabled
	nGpuLayers := 0
	cfg := model.NewConfig(
		model.WithContextWindow(contextWindow),
		model.WithNSeqMax(2),
		model.WithCacheTypeK(model.GGMLTypeQ8_0),
		model.WithCacheTypeV(model.GGMLTypeQ8_0),
		model.WithFlashAttention(flashAttention),
		model.WithSplitMode(model.SplitModeNone),
		model.WithNGpuLayers(nGpuLayers),
	)
	constraints := models.ModelConfig{
		PtrContextWindow: &contextWindow,
		FlashAttention:   &flashAttention,
		PtrNGpuLayers:    &nGpuLayers,
	}

	selected, constrained := autoTuneLogValues(cfg, constraints)
	wantSelected := []string{
		"nseq_max=2",
		"cache_type_k=q8_0",
		"cache_type_v=q8_0",
		"split_mode=none",
	}
	wantConstrained := []string{
		"context_window=131072",
		"flash_attention=enabled",
		"ngpu_layers=0",
	}

	if !slices.Equal(selected, wantSelected) {
		t.Errorf("selected: got %v, want %v", selected, wantSelected)
	}
	if !slices.Equal(constrained, wantConstrained) {
		t.Errorf("constrained: got %v, want %v", constrained, wantConstrained)
	}
}

func TestAcquireAdmissionWait(t *testing.T) {
	krn := Kronk{
		cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Hour)),
		admissionCh: make(chan struct{}, 1),
	}
	krn.admissionCh <- struct{}{}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := krn.acquireAdmission(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("acquireAdmission: got error %v, want %v", err, context.Canceled)
	}

	if active := krn.ActiveStreams(); active != 0 {
		t.Errorf("ActiveStreams: got %d, want 0", active)
	}
}

func TestAdmissionCanceledWithFreeCapacity(t *testing.T) {
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithTimeout(t.Context(), 0)
	defer stop()
	for _, tt := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"canceled", canceled, context.Canceled},
		{"expired", expired, context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			krn := newStreamTestKronk()
			for range 64 {
				called, err := nonStreaming(tt.ctx, krn, func(*model.Model) (bool, error) { return true, nil })
				if called || !errors.Is(err, tt.want) {
					t.Fatalf("called=%t, err=%v, want no dispatch and %v", called, err, tt.want)
				}
				if krn.ActiveStreams() != 0 || len(krn.admissionCh) != 0 {
					t.Fatal("canceled request retained admission")
				}
			}
		})
	}
}

func TestAcquireAdmissionConfiguredTimeout(t *testing.T) {
	krn := Kronk{
		cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Millisecond)),
		admissionCh: make(chan struct{}, 1),
	}
	krn.admissionCh <- struct{}{}

	_, err := krn.acquireAdmission(t.Context())
	if !errors.Is(err, ErrAdmissionTimeout) {
		t.Fatalf("acquireAdmission: got error %v, want %v", err, ErrAdmissionTimeout)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquireAdmission: got context deadline for admission timeout: %v", err)
	}

	if active := krn.ActiveStreams(); active != 0 {
		t.Errorf("ActiveStreams: got %d, want 0", active)
	}
}

func TestAcquireAdmissionCallerDeadline(t *testing.T) {
	krn := Kronk{
		cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Hour)),
		admissionCh: make(chan struct{}, 1),
	}
	krn.admissionCh <- struct{}{}

	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()

	_, err := krn.acquireAdmission(ctx)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquireAdmission: got error %v, want %v", err, context.DeadlineExceeded)
	}
	if errors.Is(err, ErrAdmissionTimeout) {
		t.Fatalf("acquireAdmission: got admission timeout for caller deadline: %v", err)
	}

	if active := krn.ActiveStreams(); active != 0 {
		t.Errorf("ActiveStreams: got %d, want 0", active)
	}
}

func TestAcquireAdmissionTimeoutIsLocal(t *testing.T) {
	krn := Kronk{
		cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Hour)),
		admissionCh: make(chan struct{}, 1),
	}

	ctx := t.Context()
	if _, err := krn.acquireAdmission(ctx); err != nil {
		t.Fatalf("acquireAdmission() error = %v", err)
	}
	defer krn.releaseAdmission()

	if err := ctx.Err(); err != nil {
		t.Errorf("caller context after admission = %v, want nil", err)
	}
}

func newStreamTestKronk() *Kronk {
	return &Kronk{
		cfg:         model.NewConfig(model.WithAdmissionTimeout(time.Hour)),
		model:       &model.Model{},
		admissionCh: make(chan struct{}, 1),
	}
}

func TestStreamCancellationWaitsForSource(t *testing.T) {
	for _, api := range []string{"chat", "responses"} {
		t.Run(api, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				krn := newStreamTestKronk()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				source := make(chan int, streamChBuffer+1)
				for i := range cap(source) {
					source <- i
				}
				start := func(*model.Model) (<-chan int, error) { return source, nil }
				ef := func(error) int { return -1 }
				var out <-chan int
				var err error
				if api == "chat" {
					out, err = streaming(ctx, krn, start, ef)
				} else {
					p := streamProcessor[int, int]{
						Start:    func() []int { return make([]int, streamChBuffer+1) },
						Process:  func(i int) []int { return []int{i} },
						Complete: func() []int { return nil },
					}
					out, err = streamingWith(ctx, krn, start, p, ef)
				}
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				cancel()
				synctest.Wait()
				<-out
				synctest.Wait()
				if krn.ActiveStreams() != 1 || len(krn.admissionCh) != 1 {
					t.Error("admission released before producer cleanup")
				}
				close(source)
				for range out {
				}
				if len(source) != 0 || krn.ActiveStreams() != 0 || len(krn.admissionCh) != 0 {
					t.Error("output closed before draining source and releasing admission")
				}
			})
		})
	}
}

func TestStreamingStartupPanicReleasesAdmission(t *testing.T) {
	krn := newStreamTestKronk()
	want := errors.New("startup panic")
	check := func() {
		t.Helper()
		defer func() {
			if got := recover(); got != want {
				t.Errorf("panic: got %v, want %v", got, want)
			}
			if krn.ActiveStreams() != 0 || len(krn.admissionCh) != 0 {
				t.Fatal("startup panic leaked admission")
			}
		}()
		start := func(*model.Model) (<-chan int, error) { panic(want) }
		if _, err := streaming(t.Context(), krn, start, func(error) int { return -1 }); err != nil {
			t.Fatal(err)
		}
	}
	check()
	krn.cfg.Log = func(context.Context, string, ...any) {
		if len(krn.admissionCh) != 0 {
			panic(want)
		}
	}
	check()
	krn.cfg.Log = nil
	if _, err := krn.acquireAdmission(t.Context()); err != nil {
		t.Fatal(err)
	}
	krn.releaseAdmission()
}

func TestStreamingStartupErrorReleasesAdmission(t *testing.T) {
	wantErr := errors.New("startup failed")
	krn := newStreamTestKronk()

	f := func(*model.Model) (<-chan model.ChatResponse, error) {
		return nil, wantErr
	}
	ef := func(err error) model.ChatResponse {
		return model.ChatResponseErr("id", model.ObjectChatUnknown, "model", 0, err, model.Usage{})
	}

	ch, err := streaming(t.Context(), krn, f, ef)
	if !errors.Is(err, wantErr) {
		t.Fatalf("streaming: got %v, want %v", err, wantErr)
	}
	if ch != nil {
		t.Error("streaming: got non-nil channel, want nil")
	}
	if active := krn.ActiveStreams(); active != 0 {
		t.Errorf("ActiveStreams: got %d, want 0", active)
	}
	if admitted := len(krn.admissionCh); admitted != 0 {
		t.Errorf("admission permits: got %d, want 0", admitted)
	}
}
