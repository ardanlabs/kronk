package vram_test

import (
	"math"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
)

func TestMoECacheBudget(t *testing.T) {
	for _, tt := range []struct {
		name  string
		moe   bool
		slots int64
		want  int64
	}{
		{"dense ignores cache", false, 1, 0},
		{"moe one sequence", true, 1, 1003},
		{"moe sequences share cache", true, 3, 1003},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := vram.Input{
				ModelSizeBytes: 4096, BlockCount: 2, ContextWindow: 16,
				HeadCountKV: 1, KeyLength: 8, ValueLength: 8,
				BytesPerElement: 2, Slots: tt.slots,
				MoE: &gguf.MoEInfo{IsMoE: tt.moe},
			}
			baseline := vram.Calculate(input)
			input.MoECacheSize = 1003
			result := vram.Calculate(input)
			if result.MoECacheBytes != tt.want || result.TotalVRAM-baseline.TotalVRAM != tt.want || result.UnifiedFootprint()-baseline.UnifiedFootprint() != tt.want {
				t.Fatalf("cache reservation: got cache %d, VRAM delta %d, unified delta %d, want %d", result.MoECacheBytes, result.TotalVRAM-baseline.TotalVRAM, result.UnifiedFootprint()-baseline.UnifiedFootprint(), tt.want)
			}
			if result.TotalSystemRAMEst != baseline.TotalSystemRAMEst {
				t.Fatal("cache changed original host memory estimate")
			}
			if !tt.moe {
				if result.Input.MoECacheSize != 0 {
					t.Fatal("dense model retained effective cache size")
				}
				return
			}
			devices := result.CalculatePerDevice(2, []float64{3, 1}, nil, 0)
			if devices[0].MoECacheBytes != 752 || devices[1].MoECacheBytes != 251 || devices[0].TotalBytes+devices[1].TotalBytes != result.TotalVRAM {
				t.Fatalf("global cache split: got %+v, want cache bytes 752/251 and total %d", devices, result.TotalVRAM)
			}
			fit := vram.AssessFit(result, vram.FitConstraints{CombinedFreeBytes: baseline.TotalVRAM + 1002, Threshold: 1})
			if fit.Fits {
				t.Fatal("cache budget was omitted from fit assessment")
			}
		})
	}
}

func TestMoEHostCacheBudget(t *testing.T) {
	input := vram.Input{
		ModelSizeBytes: 4 << 30, BlockCount: 2, ContextWindow: 16,
		HeadCountKV: 1, KeyLength: 8, ValueLength: 8, BytesPerElement: 2,
		Slots: 3, ComputeContexts: 2, WeightLoading: vram.WeightLoading{MoEStagingBytes: 128 << 20},
		MoE: &gguf.MoEInfo{IsMoE: true}, MoECacheSize: 1 << 30,
	}
	base := vram.Calculate(input)
	const host = 5 << 30
	input.MoECacheHostSize = host
	result := vram.Calculate(input)
	if result.MoECacheHostBytes != host || result.TotalSystemRAMEst-base.TotalSystemRAMEst != host || result.UnifiedFootprint()-base.UnifiedFootprint() != host {
		t.Fatalf("host cache: got %d, RAM delta %d, unified delta %d, want %d", result.MoECacheHostBytes, result.TotalSystemRAMEst-base.TotalSystemRAMEst, result.UnifiedFootprint()-base.UnifiedFootprint(), host)
	}
	if result.TotalVRAM != base.TotalVRAM || result.ComputeBufferCPU != base.ComputeBufferCPU || result.ModelWeightsCPU != base.ModelWeightsCPU {
		t.Fatal("host cache changed VRAM, host workspace, or model weights")
	}
	for _, unified := range []bool{false, true} {
		capacity := base.TotalSystemRAMEst + host
		if unified {
			capacity = base.UnifiedFootprint() + host
		}
		limits := vram.FitConstraints{UnifiedMemory: unified, CombinedFreeBytes: base.TotalVRAM, SystemRAMBytes: capacity, Threshold: 1}
		if !vram.AssessFit(result, limits).Fits {
			t.Errorf("unified=%t: rejected exact fit", unified)
		}
		limits.SystemRAMBytes--
		if vram.AssessFit(result, limits).Fits {
			t.Errorf("unified=%t: accepted one byte short", unified)
		}
	}
	input.MoECacheHostSize = math.MaxInt64
	if huge := vram.Calculate(input); huge.TotalSystemRAMEst < host || huge.UnifiedFootprint() < host {
		t.Fatal("host budget overflowed the memory estimate")
	}
	input.MoECacheSize = 0
	if got := vram.Calculate(input).MoECacheHostBytes; got != 0 {
		t.Errorf("without GPU cache: got %d host bytes, want 0", got)
	}
	input.MoECacheSize, input.MoE = 1<<30, nil
	if got := vram.Calculate(input).MoECacheHostBytes; got != 0 {
		t.Errorf("dense model: got %d host bytes, want 0", got)
	}
}

func TestMoEHostStaging(t *testing.T) {
	for _, tt := range []struct {
		name     string
		moe      bool
		cache    int64
		experts  int64
		layers   int64
		contexts int64
		staging  int64
		want     int64
	}{
		{"one reader", true, 1 << 30, 0, 0, 1, 64 << 20, 64 << 20},
		{"partial expert offload", true, 1 << 30, 1, 0, 1, 64 << 20, 64 << 20},
		{"two devices with MTP", true, 1 << 30, 0, 0, 2, 128 << 20, 128 << 20},
		{"dense", false, 1 << 30, 0, 0, 1, 64 << 20, 0},
		{"disabled cache", true, 0, 0, 0, 1, 64 << 20, 0},
		{"all experts on GPU", true, 1 << 30, 2, 0, 1, 64 << 20, 0},
		{"CPU only", true, 1 << 30, 0, -1, 1, 64 << 20, 0},
		{"output only", true, 1 << 30, 0, 1, 1, 64 << 20, 0},
		{"reader unavailable", true, 1 << 30, 0, 0, 1, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := vram.Input{
				ModelSizeBytes: 4 << 30, BlockCount: 2, ContextWindow: 16,
				HeadCountKV: 1, KeyLength: 8, ValueLength: 8, BytesPerElement: 2, Slots: 3,
				MoE: &gguf.MoEInfo{IsMoE: tt.moe}, MoECacheSize: tt.cache,
				Weights:           &gguf.WeightBreakdown{AlwaysActiveBytes: 1 << 30, ExpertBytesTotal: 3 << 30, ExpertBytesByLayer: []int64{1536 << 20, 1536 << 20}},
				ExpertLayersOnGPU: tt.experts, GPULayers: tt.layers, ComputeContexts: tt.contexts,
			}
			baseline := vram.Calculate(input)
			input.WeightLoading.MoEStagingBytes = tt.staging
			result := vram.Calculate(input)
			if got := result.TotalSystemRAMEst - baseline.TotalSystemRAMEst; got != tt.want {
				t.Fatalf("host staging: got %d, want %d", got, tt.want)
			}
			if got := result.UnifiedFootprint() - baseline.UnifiedFootprint(); got != tt.want {
				t.Errorf("unified staging: got %d, want %d", got, tt.want)
			}
			if result.TotalVRAM != baseline.TotalVRAM || result.ModelWeightsCPU != baseline.ModelWeightsCPU || result.MoECacheBytes != baseline.MoECacheBytes {
				t.Fatal("host staging changed GPU memory, original host weights, or the GPU cache budget")
			}
			if tt.want > 0 {
				fit := vram.AssessFit(result, vram.FitConstraints{
					CombinedFreeBytes: result.TotalVRAM, SystemRAMBytes: baseline.TotalSystemRAMEst + tt.want - 1, Threshold: 1,
				})
				if fit.Fits {
					t.Fatal("host fit omitted staging memory")
				}
				fit = vram.AssessFit(result, vram.FitConstraints{
					CombinedFreeBytes: result.TotalVRAM, SystemRAMBytes: baseline.TotalSystemRAMEst + tt.want, Threshold: 1,
				})
				if !fit.Fits {
					t.Fatal("host fit charged more than the staging allowance")
				}
			}
		})
	}
}
