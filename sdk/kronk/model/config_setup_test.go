package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestAdjustConfigUsesOneBatchDefault(t *testing.T) {
	tests := []struct {
		name        string
		cfg         Config
		pooled      bool
		wantNBatch  int
		wantNUBatch int
	}{
		{"text", NewConfig(WithContextWindow(8192), WithNSeqMax(4)), false, DefaultPrefillBatchSize + 4, DefaultPrefillBatchSize},
		{"projection", NewConfig(WithContextWindow(8192), WithNSeqMax(4), WithProjFile("mmproj.gguf")), false, DefaultPrefillBatchSize + 4, DefaultPrefillBatchSize},
		{"MoE CPU experts", NewConfig(WithContextWindow(8192), WithNSeqMax(4), WithMoE(&MoEConfig{Mode: MoEModeExpertsCPU})), false, DefaultPrefillBatchSize + 4, DefaultPrefillBatchSize},
		{"embedding", NewConfig(WithModelFiles([]string{"all-MiniLM-L6-v2.gguf"}), WithContextWindow(8192), WithNSeqMax(4)), true, DefaultPrefillBatchSize, DefaultPrefillBatchSize},
		{"rerank", NewConfig(WithModelFiles([]string{"bge-reranker-v2-m3-Q8_0.gguf"}), WithContextWindow(8192), WithNSeqMax(4)), true, DefaultPrefillBatchSize, DefaultPrefillBatchSize},
		{"sequence ignores generation physical size", NewConfig(WithContextWindow(8192), WithPhysicalBatchSize(128)), true, DefaultPrefillBatchSize, DefaultPrefillBatchSize},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := adjustConfig(tt.cfg, 0, tt.pooled)
			if got := cfg.EffectiveNUBatch(); got != tt.wantNUBatch {
				t.Errorf("NUBatch: got %d, want %d", got, tt.wantNUBatch)
			}
			if got := cfg.EffectiveNBatch(); got != tt.wantNBatch {
				t.Errorf("NBatch: got %d, want %d", got, tt.wantNBatch)
			}
			if got := cfg.PrefillBatchSize(); got != DefaultPrefillBatchSize {
				t.Errorf("PrefillBatchSize: got %d, want %d", got, DefaultPrefillBatchSize)
			}
		})
	}
}

func TestAdjustConfigUsesConfiguredPrefillBatchSize(t *testing.T) {
	cfg := NewConfig(
		WithContextWindow(8192),
		WithNSeqMax(4),
		WithPrefillBatchSize(4096),
	)

	got := adjustConfig(cfg, 0, false)

	if got.PrefillBatchSize() != 4096 {
		t.Errorf("PrefillBatchSize: got %d, want %d", got.PrefillBatchSize(), 4096)
	}
	if got.EffectiveNBatch() != 4100 || got.EffectiveNUBatch() != 4096 {
		t.Errorf("effective batch: got %d/%d, want 4100/4096", got.EffectiveNBatch(), got.EffectiveNUBatch())
	}
}

func TestPrefillBatchSizeWhileGenerating(t *testing.T) {
	for _, size := range []int{512, 4096} {
		base := NewConfig(WithPrefillBatchSize(size), WithNSeqMax(3))
		if got := base.PrefillBatchSizeWhileGenerating(); got != size {
			t.Errorf("default contention limit: got %d, want %d", got, size)
		}
		cfg := NewConfig(WithPrefillBatchSize(size), WithNSeqMax(3), WithPrefillBatchSizeWhileGenerating(257))
		if got := cfg.PrefillBatchSizeWhileGenerating(); got != 257 {
			t.Errorf("explicit contention limit: got %d, want 257", got)
		}
		batch, ubatch := base.GenerationBatchSizes(1, false)
		gotBatch, gotUBatch := cfg.GenerationBatchSizes(1, false)
		if gotBatch != batch || gotUBatch != ubatch {
			t.Errorf("native capacities changed: got %d/%d, want %d/%d", gotBatch, gotUBatch, batch, ubatch)
		}
	}
	for _, size := range []int{-1, 0, 512, 4096} {
		cfg := NewConfig(WithModelFiles([]string{"test.gguf"}), WithPrefillBatchSizeWhileGenerating(size))
		err := validateConfig(t.Context(), cfg, func(context.Context, string, ...any) {})
		if (err != nil) != (size <= 0) {
			t.Errorf("limit %d: got %v, want error=%t", size, err, size <= 0)
		}
	}
}

func TestPhysicalBatchSize(t *testing.T) {
	for _, tt := range []struct {
		name       string
		physical   *int
		floor      int
		rows       int
		mtp        bool
		wantBatch  int
		wantUBatch int
	}{
		{"legacy", nil, 0, 1, false, 2051, 2048},
		{"split prefill", new(512), 0, 1, false, 2051, 512},
		{"classic reserve", new(512), 0, 9, false, 2075, 512},
		{"image floor", new(512), 1120, 1, false, 2051, 1120},
		{"logical cap", new(8192), 0, 1, false, 2051, 2051},
		{"MTP default capacity", nil, 0, 0, true, 2060, 2060},
		{"MTP explicit capacity", new(512), 0, 0, true, 2060, 512},
		{"MTP explicit reserve", new(257), 0, 7, true, 2069, 257},
		{"MTP image floor", new(512), 1120, 0, true, 2060, 1120},
		{"MTP logical cap", new(8192), 0, 0, true, 2060, 2060},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithPrefillBatchSize(2048), WithNSeqMax(3), WithImageBatchTokenCapacity(tt.floor))
			cfg.PtrPhysicalBatchSize = tt.physical
			batch, ubatch := cfg.GenerationBatchSizes(tt.rows, tt.mtp)
			if batch != tt.wantBatch || ubatch != tt.wantUBatch {
				t.Errorf("capacities: got %d/%d, want %d/%d", batch, ubatch, tt.wantBatch, tt.wantUBatch)
			}
			if cfg.PrefillBatchSize() != 2048 || cfg.PtrPhysicalBatchSize != tt.physical {
				t.Fatal("sizing changed the requested prompt or physical capacity")
			}
		})
	}
	resolved := adjustConfig(NewConfig(WithPrefillBatchSize(2048), WithPhysicalBatchSize(512), WithNSeqMax(1)), 0, false)
	if resolved.EffectiveNBatch() != 2049 || resolved.EffectiveNUBatch() != 512 || resolved.PrefillBatchSize() != 2048 {
		t.Fatalf("Florin configuration: got prompt=%d batch=%d/%d, want 2048 and 2049/512", resolved.PrefillBatchSize(), resolved.EffectiveNBatch(), resolved.EffectiveNUBatch())
	}
	for _, size := range []int{-1, 0, 512, math.MaxInt32 + 1} {
		cfg := NewConfig(WithModelFiles([]string{"test.gguf"}), WithPhysicalBatchSize(size))
		err := validateConfig(context.Background(), cfg, func(context.Context, string, ...any) {})
		if wantErr := size <= 0 || size > math.MaxInt32; (err != nil) != wantErr {
			t.Errorf("physical %d: got %v, want error=%t", size, err, wantErr)
		}
	}
}

func TestAdjustConfigDoesNotMutateDraftModelConfig(t *testing.T) {
	draft := &DraftModelConfig{ModelFiles: []string{"draft.gguf"}}
	cfg := adjustConfig(Config{PtrDraftModel: draft}, 0, false)

	if draft.NDraft != 0 {
		t.Errorf("caller draft NDraft: got %d, want 0", draft.NDraft)
	}
	if cfg.PtrDraftModel == draft {
		t.Fatal("adjusted config retained caller-owned draft pointer")
	}
	if cfg.PtrDraftModel.NDraft != defNDraft {
		t.Errorf("adjusted draft NDraft: got %d, want %d", cfg.PtrDraftModel.NDraft, defNDraft)
	}
}

func TestAdjustConfigUsesKronkThreadDefault(t *testing.T) {
	previous := runtime.GOMAXPROCS(0)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	for _, limit := range []struct {
		maxProcs int
		want     int
	}{
		{1, 4},
		{2, 4},
		{4, 4},
		{7, 7},
	} {
		runtime.GOMAXPROCS(limit.maxProcs)

		for _, tt := range []struct {
			name             string
			cfg              Config
			wantThreads      int
			wantThreadsBatch int
		}{
			{"unset", NewConfig(WithContextWindow(8192)), limit.want, limit.want},
			{"zero", NewConfig(WithContextWindow(8192), WithNThreads(0), WithNThreadsBatch(0)), limit.want, limit.want},
			{"negative", NewConfig(WithContextWindow(8192), WithNThreads(-1), WithNThreadsBatch(-1)), limit.want, limit.want},
			{"configured", NewConfig(WithContextWindow(8192), WithNThreads(2), WithNThreadsBatch(6)), 2, 6},
			{"generation only", NewConfig(WithContextWindow(8192), WithNThreads(3)), 3, limit.want},
			{"batch only", NewConfig(WithContextWindow(8192), WithNThreadsBatch(9)), limit.want, 9},
		} {
			t.Run(fmt.Sprintf("GOMAXPROCS=%d/%s", limit.maxProcs, tt.name), func(t *testing.T) {
				cfg := adjustConfig(tt.cfg, 0, false)
				if got := cfg.NThreads(); got != tt.wantThreads {
					t.Errorf("NThreads: got %d, want %d", got, tt.wantThreads)
				}
				if got := cfg.NThreadsBatch(); got != tt.wantThreadsBatch {
					t.Errorf("NThreadsBatch: got %d, want %d", got, tt.wantThreadsBatch)
				}
			})
		}
	}
}

func TestImageBatchTokenCapacity(t *testing.T) {
	for _, tt := range []struct {
		name       string
		capacity   int
		budget     int
		prefill    int
		mtp        bool
		wantBatch  int
		wantUBatch int
	}{
		{"no image defaults", 0, 0, 1024, false, 1026, 1024},
		{"default text prefill", 0, 0, 0, false, 2050, 2048},
		{"capacity only", 1120, 0, 512, false, 1122, 1120},
		{"budget only", 0, 768, 512, false, 770, 768},
		{"capacity exceeds budget", 1120, 768, 512, false, 1122, 1120},
		{"budget exceeds capacity", 768, 1120, 512, false, 1122, 1120},
		{"larger text prefill", 1120, 768, 4096, false, 4098, 4096},
		{"MTP generation reserve", 0, 1120, 512, true, 1128, 1128},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithNSeqMax(2), WithPrefillBatchSize(tt.prefill), WithImageBatchTokenCapacity(tt.capacity))
			if tt.budget > 0 {
				WithImageTokenBudget(tt.budget)(&cfg)
			}
			rows := 1
			if tt.mtp {
				rows = 4
			}
			got := adjustGenerationBatch(cfg, rows, tt.mtp)
			if got.PrefillBatchSize() != tt.prefill {
				t.Errorf("text contribution: got %d, want %d", got.PrefillBatchSize(), tt.prefill)
			}
			if got.EffectiveNBatch() != tt.wantBatch || got.EffectiveNUBatch() != tt.wantUBatch {
				t.Errorf("batch capacities: got %d/%d, want %d/%d", got.EffectiveNBatch(), got.EffectiveNUBatch(), tt.wantBatch, tt.wantUBatch)
			}
		})
	}
}

func TestAdjustGenerationBatchUsesPrefillBatchSize(t *testing.T) {
	tests := []struct {
		name                string
		generationRows      int
		singlePhysicalBatch bool
		wantNBatch          int
		wantNUBatch         int
	}{
		{"non-MTP", 1, false, 1028, 1024},
		{"MTP", 1 + defMTPNDraft, true, 1040, 1040},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithNSeqMax(4), WithPrefillBatchSize(1024))
			got := adjustGenerationBatch(cfg, tt.generationRows, tt.singlePhysicalBatch)

			if got.EffectiveNBatch() != tt.wantNBatch || got.EffectiveNUBatch() != tt.wantNUBatch {
				t.Errorf("batch = %d/%d, want %d/%d", got.EffectiveNBatch(), got.EffectiveNUBatch(), tt.wantNBatch, tt.wantNUBatch)
			}
		})
	}
}

func TestAdjustDefaultGenerationBatchBySlotCount(t *testing.T) {
	tests := []struct {
		nSeqMax   int
		wantPlain int
		wantMTP   int
	}{
		{nSeqMax: 1, wantPlain: 2049, wantMTP: 2052},
		{nSeqMax: 2, wantPlain: 2050, wantMTP: 2056},
		{nSeqMax: 4, wantPlain: 2052, wantMTP: 2064},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("slots-%d", tt.nSeqMax), func(t *testing.T) {
			plain := adjustConfig(NewConfig(
				WithContextWindow(8192),
				WithNSeqMax(tt.nSeqMax),
			), 0, false)
			if plain.EffectiveNBatch() != tt.wantPlain || plain.EffectiveNUBatch() != DefaultPrefillBatchSize {
				t.Errorf("plain batch = %d/%d, want %d/%d", plain.EffectiveNBatch(), plain.EffectiveNUBatch(), tt.wantPlain, DefaultPrefillBatchSize)
			}

			mtp := adjustGenerationBatch(plain, 1+defMTPNDraft, true)
			if mtp.EffectiveNBatch() != tt.wantMTP || mtp.EffectiveNUBatch() != tt.wantMTP {
				t.Errorf("MTP batch = %d/%d, want %d/%d", mtp.EffectiveNBatch(), mtp.EffectiveNUBatch(), tt.wantMTP, tt.wantMTP)
			}
		})
	}
}

func TestPrepareClassicBatchLimits(t *testing.T) {
	const last = math.MaxInt32 - DefaultPrefillBatchSize - 1
	for _, tt := range []struct {
		name    string
		mode    SpeculationMode
		nDraft  int
		image   int
		want    int
		wantErr bool
	}{
		{"negative defaults", SpeculationAuto, -1, 0, 1 + defNDraft, false},
		{"disabled ignores count", SpeculationDisabled, math.MaxInt, 0, 1, false},
		{"last logical batch", SpeculationClassic, last, 0, 1 + last, false},
		{"prefill exceeds batch", SpeculationAuto, last + 1, 0, 0, true},
		{"image floor exceeds batch", SpeculationClassic, last, DefaultPrefillBatchSize + 1, 0, true},
		{"base addition wraps", SpeculationAuto, 1, math.MaxInt, 0, true},
		{"row count exceeds int32", SpeculationClassic, math.MaxInt32, 0, 0, true},
		{"row count wraps", SpeculationAuto, math.MaxInt, 0, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{
				ModelFiles: []string{"target.gguf"}, Speculation: tt.mode,
				PtrDraftModel:              &DraftModelConfig{ModelFiles: []string{"draft.gguf"}, NDraft: tt.nDraft},
				PtrImageBatchTokenCapacity: new(tt.image),
			}
			m := Model{cfg: cfg}
			err := m.prepareModelConfig(t.Context())
			if (err != nil) != tt.wantErr {
				t.Fatalf("prepareModelConfig: got %v, wantErr %t", err, tt.wantErr)
			}
			if err == nil && m.cfg.speculationPlan.RowsPerSequence() != tt.want {
				t.Errorf("rows per sequence: got %d, want %d", m.cfg.speculationPlan.RowsPerSequence(), tt.want)
			}
		})
	}
}

func TestGenerationBatchSizeLimits(t *testing.T) {
	for _, tt := range []struct {
		name   string
		slots  int
		nDraft int
		want   int
	}{
		{"last logical batch", 2, math.MaxInt32/2 - 1, math.MaxInt32},
		{"product exceeds int32", 2, math.MaxInt32 / 2, 0},
		{"product wraps", math.MaxInt/2 + 1, 3, 0},
		{"count wraps", 1, math.MaxInt, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{PtrPrefillBatchSize: new(1), PtrNSeqMax: new(tt.slots), PtrDraftModel: &DraftModelConfig{NDraft: tt.nDraft}}
			logical, physical := cfg.GenerationBatchSizes(0, true)
			if logical != tt.want || physical != tt.want {
				t.Errorf("MTP batch: got %d/%d, want %d/%d", logical, physical, tt.want, tt.want)
			}
		})
	}
}

func TestValidateGenerationBatchCapacity(t *testing.T) {
	tests := []struct {
		name              string
		nBatch            int
		generationReserve int
		wantErr           bool
	}{
		{"capacity available", 2056, 8, false},
		{"exact capacity", 8, 8, false},
		{"insufficient capacity", 7, 8, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateGenerationBatchCapacity(tt.nBatch, tt.generationReserve)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateGenerationBatchCapacity() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestContextTopologyParamsProvidesFullContextPerSequence(t *testing.T) {
	for _, tt := range []struct {
		mode    KVCacheMode
		unified uint8
	}{
		{KVCachePartitioned, 0},
		{KVCacheShared, 1},
	} {
		got := contextTopologyParams(llama.ContextParams{}, 32_768, 4, tt.mode)
		if got.NCtx != 131_072 {
			t.Errorf("%s NCtx: got %d, want %d", tt.mode, got.NCtx, 131_072)
		}
		if got.NSeqMax != 4 {
			t.Errorf("%s NSeqMax: got %d, want %d", tt.mode, got.NSeqMax, 4)
		}
		if got.KVUnified != tt.unified {
			t.Errorf("%s KVUnified: got %d, want %d", tt.mode, got.KVUnified, tt.unified)
		}
	}
}

func TestContextParamsTraceDistinguishesTotalAndPerSequenceContext(t *testing.T) {
	params := contextTopologyParams(llama.ContextParams{}, 131_072, 2, KVCachePartitioned)

	var got string
	log := func(_ context.Context, _ string, args ...any) {
		got = fmt.Sprint(args[1])
	}
	logContextParamsTrace(t.Context(), params, 131_072, log)

	for _, want := range []string{"NCtxTotal[262144]", "NCtxPerSeq[131072]"} {
		if !strings.Contains(got, want) {
			t.Errorf("context params trace: got %q, want it to contain %q", got, want)
		}
	}
}

func TestBatchSeqTokenLimit(t *testing.T) {
	tests := []struct {
		name    string
		nBatch  int
		nUBatch int
		want    int
	}{
		{"physical limit smaller", 8192, 2048, 2048},
		{"logical limit smaller", 1024, 2048, 1024},
		{"equal limits", 2048, 2048, 2048},
		{"logical limit unavailable", 0, 2048, 2048},
		{"physical limit unavailable", 2048, 0, 2048},
		{"both unavailable", 0, 0, 0},
		{"negative limits", -1, -1, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := batchSeqTokenLimit(tt.nBatch, tt.nUBatch); got != tt.want {
				t.Errorf("batchSeqTokenLimit: got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestFP8CacheConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name string
		k, v GGMLType
	}{
		{"both", GGMLTypeF8E4M3, GGMLTypeF8E4M3},
		{"keys only", GGMLTypeF8E4M3, GGMLTypeF16},
		{"values only", GGMLTypeF16, GGMLTypeF8E4M3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithCacheTypeK(tt.k), WithCacheTypeV(tt.v),
				WithFlashAttention(FlashAttentionDisabled))
			// Unlike block-quantized Q8_0, FP8 does not require Flash Attention.
			if err := validateConfig(t.Context(), cfg, func(context.Context, string, ...any) {}); err != nil {
				t.Fatal(err)
			}
		})
	}
	if got := GGMLTypeF8E4M3.ToYZMAType(); got != llama.GGMLTypeF8_E4M3 {
		t.Errorf("native FP8 type: got %d, want %d", got, llama.GGMLTypeF8_E4M3)
	}
	if got := GGMLTypeFromYZMA(llama.GGMLTypeF8_E4M3); got != GGMLTypeF8E4M3 {
		t.Errorf("FP8 from native: got %s, want f8_e4m3", got)
	}
	if got := GGMLTypeF8E4M3.ToVRAMType(); got != 43 {
		t.Errorf("VRAM FP8 type: got %d, want 43", got)
	}
}

func TestLoadRejectsUnsupportedLayerCount(t *testing.T) {
	file := filepath.Join(t.TempDir(), "model.gguf")
	writeTestGGUF(t, file, map[string]any{"llama.block_count": uint32(513)})

	// Exercise the native boundary without relying on any earlier model probes.
	for _, files := range [][]string{{file}, {file, "second.gguf"}} {
		_, err := loadModelFromFiles(t.Context(), nil, files, llama.ModelParams{})
		if count, ok := errors.AsType[gguf.LayerCountError](err); !ok || count != 513 {
			t.Errorf("%d files: got %v, want layer count error for 513", len(files), err)
		}
	}
}

func TestValidateConfig(t *testing.T) {
	discardLogger := func(ctx context.Context, msg string, args ...any) {}
	tempDir := t.TempDir()
	adapterFile := filepath.Join(tempDir, "adapter.gguf")
	if err := os.WriteFile(adapterFile, []byte("adapter"), 0600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	tests := []struct {
		want    string
		cfg     Config
		wantErr bool
	}{
		{"multi GPU setup is valid", NewConfig(
			WithDevices([]string{"CUDA0", "CUDA1"}),
			WithModelFiles([]string{"dummy.gguf"}),
		), false},
		{"decision protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolOpenJEV),
		), false},
		{"Granite Switch protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolGraniteSwitch),
		), false},
		{"H2O Lightning protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolH2OLightning),
		), false},
		{"LFM2 D1 Omni protocol is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocolLfm2D1Omni),
		), false},
		{"unknown decision protocol is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDecisionProtocol(DecisionProtocol{value: "unknown"}),
		), true},
		{"mmap mlock load mode is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithLoadMode(LoadModeMMapMLock),
		), false},
		{"lazy mode on is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithLazyMode(LazyModeOn),
		), false},
		{"unknown lazy mode is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithLazyMode(LazyMode{value: "unknown"}),
		), true},
		{"MTP nDraft override (no draft files) is valid even with NSeqMax>1", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithNSeqMax(4),
			WithDraftModel(&DraftModelConfig{NDraft: 6}),
		), false},
		{"MTP nDraft override with zero is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDraftModel(&DraftModelConfig{}),
		), false},
		{"MTP nDraft override rejects negative ndraft", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithDraftModel(&DraftModelConfig{NDraft: -1}),
		), true},
		{"adapter is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: 1}}),
		), false},
		{"zero adapter scale is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: 0}}),
		), false},
		{"relative adapter path is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: "adapter.gguf", Scale: 1}}),
		), true},
		{"negative adapter scale is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: -1}}),
		), true},
		{"non-finite adapter scale is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: float32(math.Inf(1))}}),
		), true},
		{"duplicate adapter path is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdapters([]AdapterConfig{{Path: adapterFile, Scale: 1}, {Path: adapterFile, Scale: 0.5}}),
		), true},
		{"negative queue depth is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithQueueDepth(-1),
		), true},
		{"persistent storage requires portable IMC checkpoints", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithIMCRAMCopy(false),
			WithStorage(StorageConfig{Store: &imcTestStorage{}}),
		), true},
		{"negative IMC session capacity is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithIMCSessionCapacity(-1),
		), true},
		{"IMC session capacity below admission is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithNSeqMax(2),
			WithQueueDepth(2),
			WithIMCSessionCapacity(3),
		), true},
		{"IMC session capacity equal to admission is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithNSeqMax(2),
			WithQueueDepth(2),
			WithIMCSessionCapacity(4),
		), false},
		{"embedding ignores generation admission floor", NewConfig(
			WithModelFiles([]string{"Qwen3-Embedding-0.6B-Q8_0.gguf"}),
			WithNSeqMax(4),
			WithQueueDepth(2),
			WithIMCSessionCapacity(4),
		), false},
		{"negative admission timeout is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithAdmissionTimeout(-time.Second),
		), true},
		{"zero prefill batch size is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithPrefillBatchSize(0),
		), true},
		{"negative prefill batch size is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithPrefillBatchSize(-1),
		), true},
		{"negative image batch token capacity is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithImageBatchTokenCapacity(-1),
		), true},
		{"zero image batch token capacity is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithImageBatchTokenCapacity(0),
		), false},
		{"zero image token budget is invalid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(0)), true},
		{"negative image token budget is invalid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(-1)), true},
		{"oversized image token budget is invalid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(math.MaxInt32+1)), true},
		{"positive image token budget is valid", NewConfig(WithModelFiles([]string{"dummy.gguf"}), WithImageTokenBudget(768)), false},
		{"quantized V cache with Flash Attention disabled is invalid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeQ8_0),
			WithFlashAttention(FlashAttentionDisabled),
		), true},
		{"quantized V cache with Flash Attention auto is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeQ8_0),
			WithFlashAttention(FlashAttentionAuto),
		), false},
		{"quantized V cache with Flash Attention enabled is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeQ8_0),
			WithFlashAttention(FlashAttentionEnabled),
		), false},
		{"F16 V cache with Flash Attention disabled is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithCacheTypeV(GGMLTypeF16),
			WithFlashAttention(FlashAttentionDisabled),
		), false},
		{"projector device is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithProjDevice("CUDA1"),
		), false},
		{"projector device with explicit GPU offload is valid", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithProjDevice("CUDA1"),
			WithProjOnCPU(false),
		), false},
		{"projector device conflicts with CPU placement", NewConfig(
			WithModelFiles([]string{"dummy.gguf"}),
			WithProjDevice("CUDA1"),
			WithProjOnCPU(true),
		), true},
	}
	{
		for _, tt := range tests {
			t.Run(tt.want, func(t *testing.T) {
				err := validateConfig(context.Background(), tt.cfg, discardLogger)
				if err == nil {
					err = validateIMCSessionCapacity(tt.cfg, isEmbedOrRerankConfig(tt.cfg))
				}
				if (err != nil) != tt.wantErr {
					t.Errorf("validateConfig() error = %v, wantErr %v", err, tt.wantErr)
					return
				}
			})
		}
	}
}
