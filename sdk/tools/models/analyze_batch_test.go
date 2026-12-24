package models

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	"github.com/ardanlabs/kronk/sdk/tools/devices"
	"go.yaml.in/yaml/v2"
)

func TestAnalyzeEvaluationBatch(t *testing.T) {
	devs := devices.Devices{
		GPUCount: 1, SupportsGPUOffload: true,
		Devices: []devices.DeviceInfo{{Type: "gpu_cuda", FreeBytes: 1 << 30, TotalBytes: 1 << 30}},
	}
	// A real 512-token prefill fits. A 2048-token evaluation does not,
	// regardless of any smaller generation-only physical request.
	budget := AutoTuneBudget{GPUBytes: 225 << 20}
	for _, tt := range []struct {
		id, pooling string
		physical    *int
	}{
		{"Julia-1", "", nil},
		{"a", "1", new(128)},
		{"b", "4", new(128)},
	} {
		t.Run(tt.id, func(t *testing.T) {
			info := ModelInfo{ID: tt.id, Size: 168166496, Metadata: map[string]string{
				"general.architecture": "modern-bert", "modern-bert.pooling_type": tt.pooling,
				"modern-bert.block_count": "24", "modern-bert.embedding_length": "384",
				"modern-bert.attention.head_count": "6", "modern-bert.attention.sliding_window": "128",
			}}
			for _, prefill := range []int{2048, 512} {
				cfg := ModelConfig{PtrContextWindow: new(4096), PtrNSeqMax: new(1), PtrPrefillBatchSize: new(prefill), PtrPhysicalBatchSize: tt.physical}
				a, err := analyzeModelWithConfigAndBudget(info, devs, cfg, &budget)
				if err != nil {
					t.Fatal(err)
				}
				for _, rec := range a.Profiles {
					if rec.PhysicalBatchSize != 0 || rec.Fits != (prefill == 512) {
						t.Errorf("%s prefill %d: got physical=%d fits=%t, want physical=0 fits=%t", rec.Name, prefill, rec.PhysicalBatchSize, rec.Fits, prefill == 512)
					}
				}
			}
		})
	}
}

func TestAnalyzePooledGenerationControl(t *testing.T) {
	// Neither the file name nor the architecture implies evaluation.
	info := ModelInfo{ID: "renamed", Size: 1 << 30, Metadata: map[string]string{
		"general.architecture": "llama", "llama.block_count": "4", "llama.embedding_length": "256",
		"llama.attention.head_count": "8", "llama.attention.head_count_kv": "4", "llama.vocab_size": "65536",
	}}
	devs := devices.Devices{GPUCount: 1, SupportsGPUOffload: true, Devices: []devices.DeviceInfo{{Type: "gpu_cuda", FreeBytes: 4 << 30}}}
	cfg := ModelConfig{PtrContextWindow: new(4096), PtrNSeqMax: new(4), PtrPrefillBatchSize: new(2048), PtrPhysicalBatchSize: new(128)}
	for _, tt := range []struct {
		pooling   string
		wantBatch int64
	}{
		{"", 128}, {"1", 0}, {"4", 0},
	} {
		info.Metadata["llama.pooling_type"] = tt.pooling
		a, err := AnalyzeWithConfig(info, devs, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Recommended.PhysicalBatchSize; got != tt.wantBatch {
			t.Errorf("pooling %q physical request: got %d, want %d", tt.pooling, got, tt.wantBatch)
		}
	}
}

func TestAnalyzeDecisionBatch(t *testing.T) {
	for _, tt := range []struct {
		arch, protocol string
		kind           modelprofile.ComputeKind
		rows           int64
	}{
		{"lfm2", "lfm2-d1-omni", modelprofile.ComputeLFM2, 4096},
		{"qwen35", "vllm-d3", modelprofile.ComputeQwen35, 255},
		{"lfm3", "lfm3-d1", modelprofile.ComputeLFM3, 1},
	} {
		t.Run(tt.protocol, func(t *testing.T) {
			p := profileInput{architecture: tt.arch, computeKind: tt.kind, hasGPU: true,
				evaluationBatch:   768,
				decisionExecution: modelprofile.DecisionContractFor(tt.protocol).Execution}
			in := calculateProfile(p, 4096, 4).Input
			if in.NBatch != 4096 || in.NUBatch != 4096 || in.Slots != 1 || !in.KVUnified || in.OutputRows != tt.rows {
				t.Errorf("logical/physical/slots/unified/rows: got %d/%d/%d/%t/%d, want 4096/4096/1/true/%d", in.NBatch, in.NUBatch, in.Slots, in.KVUnified, in.OutputRows, tt.rows)
			}
		})
	}
}

func TestAnalyzeNanoGenerationRows(t *testing.T) {
	// Match the F16 Metal candidate in vram.TestFromBytesNemoChonk. At
	// 262144 tokens, projecting the entire physical batch costs 512 MiB.
	p := profileInput{
		architecture: "nemochonk", computeKind: modelprofile.ComputeNemoChonk,
		hasGPU: true, computeBackend: "metal", vocabSize: 262144, embLen: 3072,
		keyLength: 256, valueLength: 256, headCountKV: 1, headCount: 16,
		attention:   gguf.AttentionFacts{HyperConnections: 3, IndexerHeads: 4, IndexerKeyLength: 128, IndexerTopK: 2048, RecurrentReplayBytesByLayer: []int64{141888}},
		batchConfig: model.Config{PtrPhysicalBatchSize: new(512)}, generationRows: 1,
	}
	result := calculateProfile(p, 32768, 1)
	if in := result.Input; in.OutputRows != 1 || in.NUBatch != 512 {
		t.Errorf("logits/physical rows: got %d/%d, want 1/512", in.OutputRows, in.NUBatch)
	}
	if got, measured := result.ComputeMemory.WorkspaceGPU, int64(206<<20); got < measured*9/10 || got > measured*11/10 {
		t.Errorf("GPU workspace: got %d, want within 10%% of %d", got, measured)
	}
	if got := calculateProfile(p, 32768, 4).Input.OutputRows; got != 4 {
		t.Errorf("four-slot output rows: got %d, want 4", got)
	}
	p.singlePhysicalBatch = true
	p.generationRows = 0
	if got := calculateProfile(p, 32768, 4).Input.OutputRows; got != 0 {
		t.Errorf("unresolved speculative output rows: got %d, want full batch", got)
	}
}

func TestAnalyzeCompanionLogits(t *testing.T) {
	m := newTestModels(t)
	write := func(name string, fields map[string]string) string {
		t.Helper()
		var buf bytes.Buffer
		values := []any{gguf.Header{Magic: gguf.Magic, Version: gguf.Version, MetadataKvCount: uint64(len(fields))}}
		for k, v := range fields {
			values = append(values, uint64(len(k)), []byte(k), gguf.MetadataValueTypeString, uint64(len(v)), []byte(v))
		}
		for _, v := range values {
			if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
				t.Fatal(err)
			}
		}
		file := filepath.Join(m.Path(), name)
		if err := os.WriteFile(file, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	target := write("target.gguf", map[string]string{
		"general.architecture": "llama", "llama.block_count": "4", "llama.embedding_length": "256",
		"llama.attention.head_count": "8", "llama.attention.head_count_kv": "4", "llama.vocab_size": "131072",
	})
	draft := write("dflash2-target.gguf", map[string]string{"general.architecture": "dflash"})
	files := []string{target}
	index, err := yaml.Marshal(map[string]Path{
		"owner/plain":  {ModelFiles: files},
		"owner/target": {ModelFiles: files, DraftFile: draft},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Path(), indexFile), index, 0600); err != nil {
		t.Fatal(err)
	}

	// With a fixed physical batch, the only difference is the logits cap.
	devs := devices.Devices{GPUCount: 1, SupportsGPUOffload: true, Devices: []devices.DeviceInfo{{Type: "gpu_cuda", FreeBytes: 1 << 30}}}
	plain, err := vram.FromFiles(files, vram.Config{ContextWindow: 4096, Slots: 1, NUBatch: 512, BytesPerElement: 2, OutputRows: 1})
	if err != nil {
		t.Fatal(err)
	}
	input := plain.Input
	input.OutputRows = 512
	full := vram.Calculate(input)
	budget := AutoTuneBudget{Devices: devs, GPUBytes: full.TotalVRAM - 1}
	for _, tt := range []struct {
		name, id, companion string
		mode                model.SpeculationMode
		want                int64
	}{
		{"ordinary", "owner/plain", "", model.SpeculationAuto, plain.TotalVRAM},
		{"automatic", "owner/target", draft, model.SpeculationAuto, full.TotalVRAM},
		{"forced", "owner/target", draft, model.SpeculationDFlash2, full.TotalVRAM},
		{"disabled", "owner/target", draft, model.SpeculationDisabled, plain.TotalVRAM},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := ModelConfig{Speculation: tt.mode, PtrContextWindow: new(4096), PtrNSeqMax: new(1), PtrPhysicalBatchSize: new(512)}
			info, err := ModelInfoFromPath("", files, "", tt.companion)
			if err != nil {
				t.Fatal(err)
			}
			installed, err := m.ModelInformation(tt.id)
			if err != nil {
				t.Fatal(err)
			}
			for source, facts := range map[string]ModelInfo{"path": info, "installed": installed} {
				if facts.HasMTP {
					t.Errorf("%s: DFlash2 is not MTP", source)
				}
				a, err := AnalyzeWithConfig(facts, devs, cfg)
				if err != nil {
					t.Fatal(err)
				}
				if got := a.Recommended.EstimatedVRAMBytes; got != tt.want {
					t.Errorf("%s estimate: got %d, want %d", source, got, tt.want)
				}
			}
			_, err = m.ResolvedModelConfigWithBudget(tt.id, map[string]ModelConfig{tt.id: cfg}, budget)
			var wantErr error
			if tt.want > budget.GPUBytes {
				wantErr = resman.ErrNoCapacity
			}
			if !errors.Is(err, wantErr) {
				t.Errorf("catalog budget: got %v, want %v", err, wantErr)
			}
		})
	}
}
