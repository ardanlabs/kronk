package models

import (
	"bytes"
	"encoding/binary"
	"errors"
	"maps"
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

func TestAnalyzeArchitectureMetadataMatchesFromBytes(t *testing.T) {
	writeGGUF := func(dir, name string, fields map[string]string) (string, []byte) {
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
		data := buf.Bytes()
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, data, 0600); err != nil {
			t.Fatal(err)
		}
		return file, data
	}

	devsCUDA := devices.Devices{
		GPUCount: 1, GPUTotalBytes: 256 << 30, SystemRAMBytes: 256 << 30,
		SupportsGPUOffload: true,
		Devices:            []devices.DeviceInfo{{Name: "CUDA0", Type: "gpu_cuda", FreeBytes: 240 << 30, TotalBytes: 256 << 30}},
	}

	t.Run("qwen4exp PLEConvKernel", func(t *testing.T) {
		metadata := map[string]string{
			"general.architecture":                      "qwen4exp",
			"qwen4exp.block_count":                      "48",
			"qwen4exp.context_length":                   "131072",
			"qwen4exp.embedding_length":                 "2560",
			"qwen4exp.attention.head_count":             "24",
			"qwen4exp.attention.head_count_kv":          "2",
			"qwen4exp.attention.key_length":             "256",
			"qwen4exp.attention.value_length":           "256",
			"qwen4exp.ssm.conv_kernel":                  "4",
			"qwen4exp.ssm.inner_size":                   "6144",
			"qwen4exp.ssm.state_size":                   "128",
			"qwen4exp.ssm.group_count":                  "16",
			"qwen4exp.hyper_connection.count":           "4",
			"qwen4exp.attention.indexer.key_length":     "128",
			"qwen4exp.attention.indexer.top_k":          "2048",
			"qwen4exp.attention.compress_ratios":        "[0 0 0 4]",
			"qwen4exp.ple.layers":                       "[0]",
			"qwen4exp.ple.ngram_size":                   "3",
			"qwen4exp.ple.heads_per_ngram":              "4",
			"qwen4exp.embedding_length_per_layer_input": "256",
			"qwen4exp.ple.conv_kernel":                  "4",
		}
		_, data := writeGGUF(t.TempDir(), "qwen4exp.gguf", metadata)
		const modelSize = int64(80 << 30)
		cfg := ModelConfig{PtrContextWindow: new(8192), PtrNSeqMax: new(1), PtrPhysicalBatchSize: new(2048)}
		want, err := vram.FromBytes(data, modelSize, vram.Config{
			ComputeBackend: "cuda", ContextWindow: 8192, Slots: 1,
			NBatch: 2048, NUBatch: 2048, TypeK: 1, TypeV: 1, BytesPerElement: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		a, err := AnalyzeWithConfig(ModelInfo{ID: "Qwen4Exp-PLE", Size: uint64(modelSize), Metadata: metadata}, devsCUDA, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Recommended.EstimatedVRAMBytes; got != want.TotalVRAM {
			t.Errorf("Qwen4Exp PLE VRAM: got %d, want FromBytes %d (diff %d)", got, want.TotalVRAM, want.TotalVRAM-got)
		}

		noPLE := maps.Clone(metadata)
		delete(noPLE, "qwen4exp.ple.conv_kernel")
		_, noPLEData := writeGGUF(t.TempDir(), "qwen4exp-no-ple.gguf", noPLE)
		wantNoPLE, err := vram.FromBytes(noPLEData, modelSize, vram.Config{
			ComputeBackend: "cuda", ContextWindow: 8192, Slots: 1,
			NBatch: 2048, NUBatch: 2048, TypeK: 1, TypeV: 1, BytesPerElement: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		aNoPLE, err := AnalyzeWithConfig(ModelInfo{ID: "Qwen4Exp-NoPLE", Size: uint64(modelSize), Metadata: noPLE}, devsCUDA, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := aNoPLE.Recommended.EstimatedVRAMBytes; got != wantNoPLE.TotalVRAM {
			t.Errorf("Qwen4Exp without PLE VRAM: got %d, want FromBytes %d", got, wantNoPLE.TotalVRAM)
		}
		if a.Recommended.EstimatedVRAMBytes <= aNoPLE.Recommended.EstimatedVRAMBytes {
			t.Errorf("Qwen4Exp PLE (%d) should exceed without PLE (%d)", a.Recommended.EstimatedVRAMBytes, aNoPLE.Recommended.EstimatedVRAMBytes)
		}
	})

	t.Run("nemochonk FFN scratch", func(t *testing.T) {
		metadata := map[string]string{
			"general.architecture": "nemochonk", "general.file_type": "38",
			"nemochonk.block_count": "40", "nemochonk.context_length": "32768", "nemochonk.embedding_length": "3072", "nemochonk.vocab_size": "262144",
			"nemochonk.attention.head_count": "16", "nemochonk.attention.key_length": "256", "nemochonk.attention.value_length": "256",
			"nemochonk.attention.head_count_kv":      "[0 0 0 1 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1 0 0 0 1 0 0 0]",
			"nemochonk.attention.indexer.key_length": "128", "nemochonk.attention.indexer.head_count": "4", "nemochonk.attention.indexer.top_k": "2048",
			"nemochonk.ssm.conv_kernel": "4", "nemochonk.ssm.group_count": "24", "nemochonk.ssm.state_size": "128",
			"nemochonk.ssm.inner_size": "1536", "nemochonk.ssm.time_step_rank": "24", "nemochonk.hyper_connection.count": "3",
			"nemochonk.expert_count": "512", "nemochonk.expert_used_count": "10", "nemochonk.expert_shared_count": "1", "nemochonk.moe_latent_size": "768",
			"nemochonk.feed_forward_length":        "[12288 12288 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 12288 12288]",
			"nemochonk.expert_feed_forward_length": "[0 0 0 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 4096 0 4096 4096 4096 0 4096 4096 0 0]",
		}
		m := newTestModels(t)
		file, data := writeGGUF(m.Path(), "nemochonk.gguf", metadata)
		index, err := yaml.Marshal(map[string]Path{"owner/nemochonk": {ModelFiles: []string{file}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(m.Path(), indexFile), index, 0600); err != nil {
			t.Fatal(err)
		}
		fileSize := int64(len(data))
		cfg := ModelConfig{PtrContextWindow: new(8192), PtrNSeqMax: new(1), PtrPhysicalBatchSize: new(2048)}
		want, err := vram.FromBytes(data, fileSize, vram.Config{
			ComputeBackend: "cuda", ContextWindow: 8192, Slots: 1,
			NBatch: 2048, NUBatch: 2048, TypeK: 1, TypeV: 1, BytesPerElement: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		a, err := AnalyzeWithConfig(ModelInfo{ID: "owner/nemochonk", Size: uint64(fileSize), Metadata: metadata}, devsCUDA, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Recommended.EstimatedVRAMBytes; got != want.TotalVRAM {
			t.Errorf("NemoChonk VRAM: got %d, want FromBytes %d (diff %d)", got, want.TotalVRAM, want.TotalVRAM-got)
		}
		budget := AutoTuneBudget{Devices: devsCUDA, GPUBytes: want.TotalVRAM - 1}
		if _, err := m.ResolvedModelConfigWithBudget("owner/nemochonk", map[string]ModelConfig{"owner/nemochonk": cfg}, budget); !errors.Is(err, resman.ErrNoCapacity) {
			t.Errorf("NemoChonk budget below FromBytes: got %v, want %v", err, resman.ErrNoCapacity)
		}

		bad := maps.Clone(metadata)
		bad["nemochonk.moe_latent_size"] = "0"
		if _, err := AnalyzeWithConfig(ModelInfo{ID: "owner/nemochonk", Size: uint64(fileSize), Metadata: bad}, devsCUDA, cfg); err == nil {
			t.Error("NemoChonk invalid moe_latent_size: got nil error, want error")
		}
	})

	t.Run("clef-omni routed FFN", func(t *testing.T) {
		metadata := map[string]string{
			"general.architecture":  "clef-omni",
			"clef-omni.block_count": "2", "clef-omni.embedding_length": "256",
			"clef-omni.attention.head_count": "8", "clef-omni.attention.head_count_kv": "4",
			"clef-omni.expert_count": "128", "clef-omni.expert_used_count": "8",
			"clef-omni.feed_forward_length": "8192", "clef-omni.expert_feed_forward_length": "1024",
			"clef-omni.decision.type": "cloudflare-clef-omni", "clef-omni.vocab_size": "151936",
		}
		_, data := writeGGUF(t.TempDir(), "clef-omni.gguf", metadata)
		const modelSize = int64(1 << 30)
		cfg := ModelConfig{PtrContextWindow: new(4096), PtrNSeqMax: new(1), PtrPrefillBatchSize: new(2048)}
		want, err := vram.FromBytes(data, modelSize, vram.Config{
			ComputeBackend: "cuda", ContextWindow: 4096, Slots: 1,
			NBatch: 2048, NUBatch: 2048, TypeK: 1, TypeV: 1, BytesPerElement: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		a, err := AnalyzeWithConfig(ModelInfo{ID: "Clef-Omni", Size: uint64(modelSize), Metadata: metadata}, devsCUDA, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if got := a.Recommended.EstimatedVRAMBytes; got != want.TotalVRAM {
			t.Errorf("Clef-Omni VRAM: got %d, want FromBytes %d (diff %d)", got, want.TotalVRAM, want.TotalVRAM-got)
		}
	})
}
