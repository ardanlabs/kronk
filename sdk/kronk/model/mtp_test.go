package model

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

func TestQwen4ExpCompanionMTPResourceEstimates(t *testing.T) {
	file := filepath.Join(t.TempDir(), "qwen4exp-mtp.gguf")
	target := filepath.Join(t.TempDir(), "target.gguf")
	metadata := map[string]any{
		"general.architecture":            "qwen4exp",
		"qwen4exp.embedding_length":       uint32(2560),
		"qwen4exp.block_count":            uint32(48),
		"qwen4exp.hyper_connection.count": uint32(4),
		"tokenizer.ggml.model":            "gpt2",
		"tokenizer.ggml.tokens":           []string{"a b", "c"},
	}
	writeTestGGUF(t, target, metadata)
	metadata["qwen4exp.block_count"] = uint32(49)
	metadata["qwen4exp.nextn_predict_layers"] = uint32(1)
	writeTestGGUF(t, file, metadata)
	cfg := Config{ModelFiles: []string{target}, DrafterFile: file}

	plan, err := resolveSpeculationPlan(t.Context(), nil, cfg)
	if err != nil || plan.Source != speculationSourceMTP || plan.MTPArtifact != mtpArtifactCompanion {
		t.Fatalf("auto companion plan = %+v, %v, want companion MTP", plan, err)
	}

	if !mtpFilesEnabled([]string{file}, mtpArtifactCompanion) {
		t.Fatal("mtpFilesEnabled = false, want Qwen4Exp MTP enabled")
	}
	if got := SpeculativeContextCount(cfg); got != 2 {
		t.Errorf("SpeculativeContextCount = %d, want 2 for Qwen4Exp companion MTP", got)
	}
}

func TestMTPCompanionSelection(t *testing.T) {
	for _, tt := range []struct {
		name, key string
		value     any
		wantErr   string
	}{
		{"same width wrong architecture", "general.architecture", "qwen35moe", "architecture"},
		{"different token order", "tokenizer.ggml.tokens", []string{"c", "a b"}, "token-ID"},
		{"same display different boundaries", "tokenizer.ggml.tokens", []string{"a", "b c"}, "token-ID"},
		{"missing tokens", "tokenizer.ggml.tokens", nil, "token-ID"},
		{"different tokenizer", "tokenizer.ggml.model", "other", "tokenizer"},
		{"different width", "qwen35.embedding_length", uint32(4096), "output width"},
		{"multiple own-KV blocks", "qwen35.nextn_predict_layers", uint32(2), "one MTP block"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			target, draft := filepath.Join(dir, "target.gguf"), filepath.Join(dir, "draft.gguf")
			metadata := map[string]any{
				"general.architecture": "qwen35", "qwen35.embedding_length": uint32(5120), "qwen35.block_count": uint32(65),
				"tokenizer.ggml.model": "gpt2", "tokenizer.ggml.tokens": []string{"a b", "c"},
			}
			writeTestGGUF(t, target, metadata)
			metadata["qwen35.nextn_predict_layers"] = uint32(1)
			metadata[tt.key] = tt.value
			if tt.value == nil {
				delete(metadata, tt.key)
			}
			writeTestGGUF(t, draft, metadata, "blk.64.nextn.eh_proj.weight")
			cfg := Config{ModelFiles: []string{target}, DrafterFile: draft}
			plan, err := resolveSpeculationPlan(t.Context(), nil, cfg)
			if err != nil || plan.Source != speculationSourceNone {
				t.Fatalf("auto: got %+v, %v, want target only", plan, err)
			}
			cfg.Speculation = SpeculationMTP
			if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("mtp: got %v, want %q", err, tt.wantErr)
			}
			cfg.Speculation = SpeculationAuto
			writeTestGGUF(t, target, map[string]any{"general.architecture": "qwen35", "qwen35.block_count": uint32(65), "qwen35.nextn_predict_layers": uint32(1)}, "blk.64.nextn.eh_proj.weight")
			plan, err = resolveSpeculationPlan(t.Context(), nil, cfg)
			if err != nil || plan.MTPArtifact != mtpArtifactEmbedded {
				t.Errorf("auto: got %+v, %v, want embedded fallback", plan, err)
			}
		})
	}
}

func TestEmbeddedMTPBlockCount(t *testing.T) {
	for _, arch := range []string{"qwen35", "qwen35moe", "qwen4exp", "nemotron_h_moe"} {
		t.Run(arch, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "model.gguf")
			cfg := Config{ModelFiles: []string{file}}
			metadata := map[string]any{
				"general.architecture":         arch,
				arch + ".block_count":          uint32(42),
				arch + ".nextn_predict_layers": uint32(2),
			}
			writeTestGGUF(t, file, metadata, "blk.40.nextn.eh_proj.weight", "blk.41.nextn.eh_proj.weight")
			plan, err := resolveSpeculationPlan(t.Context(), nil, cfg)
			if err != nil || plan.Source != speculationSourceNone || plan.LoadMTP || mtpFilesEnabled(cfg.ModelFiles, mtpArtifactEmbedded) {
				t.Errorf("two blocks: got %+v, %v, want target only without MTP resources", plan, err)
			}
			cfg.Speculation = SpeculationMTP
			if _, err := resolveSpeculationPlan(t.Context(), nil, cfg); err == nil || !strings.Contains(err.Error(), "one MTP block, got 2") {
				t.Errorf("explicit MTP: got %v, want block count error", err)
			}

			metadata[arch+".nextn_predict_layers"] = uint32(1)
			writeTestGGUF(t, file, metadata, "blk.41.nextn.eh_proj.weight")
			cfg.Speculation = SpeculationAuto
			plan, err = resolveSpeculationPlan(t.Context(), nil, cfg)
			if err != nil || plan.MTPArtifact != mtpArtifactEmbedded || plan.NDraft != 3 {
				t.Errorf("one block: got %+v, %v, want embedded MTP with depth 3", plan, err)
			}
		})
	}
}

func TestUnsupportedMTPResourceEstimates(t *testing.T) {
	for _, arch := range []string{"glm4moe", "glm5-next"} {
		t.Run(arch, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "model.gguf")
			writeTestGGUF(t, file, map[string]any{
				"general.architecture":         arch,
				arch + ".nextn_predict_layers": uint32(1),
			})
			if got := SpeculativeContextCount(Config{DrafterFile: file}); got != 1 {
				t.Errorf("SpeculativeContextCount: got %d, want 1", got)
			}
			if got := RecurrentStateCopies(Config{ModelFiles: []string{file}}, true); got != 1 {
				t.Errorf("RecurrentStateCopies: got %d, want 1", got)
			}
		})
	}
}

func TestResolveSpeculationPlanGLM5Next(t *testing.T) {
	file := filepath.Join(t.TempDir(), "glm5-next.gguf")
	writeTestGGUF(t, file, map[string]any{
		"general.architecture":           "glm5-next",
		"glm5-next.nextn_predict_layers": uint32(1),
	})

	plan, err := resolveSpeculationPlan(context.Background(), nil, Config{ModelFiles: []string{file}})
	if err != nil {
		t.Fatalf("resolveSpeculationPlan(auto) error = %v", err)
	}
	if plan.Source != speculationSourceNone || plan.LoadMTP {
		t.Fatalf("resolveSpeculationPlan(auto) = %+v, want target-only plan", plan)
	}
	if mtpFilesEnabled([]string{file}, mtpArtifactEmbedded) {
		t.Fatal("mtpFilesEnabled = true, want false for GLM5-Next")
	}

	_, err = resolveSpeculationPlan(context.Background(), nil, Config{
		ModelFiles:  []string{file},
		Speculation: SpeculationMTP,
	})
	if err == nil || !strings.Contains(err.Error(), "MTP architecture glm5-next is unsupported") {
		t.Fatalf("resolveSpeculationPlan(mtp) error = %v, want unsupported glm5-next error", err)
	}
}

func TestModelFilesLoadMTPUsesFirstShard(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "model-00001-of-00002.gguf")
	second := filepath.Join(dir, "model-00002-of-00002.gguf")

	writeTestGGUF(t, first, map[string]any{"general.architecture": "qwen35moe", "qwen35moe.block_count": uint32(41), "qwen35moe.nextn_predict_layers": uint32(1)})
	writeTestGGUF(t, second, nil, "blk.40.nextn.eh_proj.weight")

	got, err := modelFilesMTPArchitecture([]string{first, second})
	if err != nil {
		t.Fatalf("modelFilesMTPArchitecture() error = %v", err)
	}
	if got != modelprofile.MTPArchitectureQwen35OwnKV {
		t.Errorf("modelFilesMTPArchitecture() = %q, want %q", got, modelprofile.MTPArchitectureQwen35OwnKV)
	}

	writeTestGGUF(t, first, nil)
	writeTestGGUF(t, second, map[string]any{"general.architecture": "qwen35moe", "qwen35moe.nextn_predict_layers": uint32(1)})

	got, err = modelFilesMTPArchitecture([]string{first, second})
	if err != nil {
		t.Fatalf("modelFilesMTPArchitecture() error = %v", err)
	}
	if got != modelprofile.MTPArchitectureNone {
		t.Errorf("modelFilesMTPArchitecture() = %q, want none", got)
	}
}

func TestNemoChonkMTPResourceEstimates(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mtp.gguf")
	writeTestGGUF(t, file, map[string]any{
		"general.architecture": "nemochonk", "nemochonk.block_count": uint32(41), "nemochonk.nextn_predict_layers": uint32(1),
	}, "blk.40.nextn.eh_proj.weight")
	if got := SpeculativeContextCount(Config{DrafterFile: file}); got != 2 {
		t.Errorf("companion contexts: got %d, want 2", got)
	}
	if mtpFilesEnabled([]string{file}, mtpArtifactEmbedded) {
		t.Error("NemoChonk companion reserved embedded MTP resources")
	}
}

func TestSpeculationRejectsStrippedMTP(t *testing.T) {
	for _, arch := range []string{"qwen35", "qwen35moe", "nemochonk"} {
		t.Run(arch, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "model.gguf")
			writeTestGGUF(t, file, map[string]any{
				"general.architecture":         arch,
				arch + ".block_count":          uint32(41),
				arch + ".nextn_predict_layers": uint32(1),
			}, "blk.39.nextn.eh_proj.weight")
			plan, err := resolveSpeculationPlan(context.Background(), nil, Config{ModelFiles: []string{file}})
			if err != nil {
				t.Fatalf("automatic speculation: %v", err)
			}
			if plan.Source != speculationSourceNone || plan.LoadMTP {
				t.Fatalf("plan = %+v, want target only for missing MTP block 40", plan)
			}
			if mtpFilesEnabled([]string{file}, mtpArtifactEmbedded) {
				t.Fatal("missing MTP weights reserve draft resources")
			}
			if _, err := resolveSpeculationPlan(context.Background(), nil, Config{ModelFiles: []string{file}, Speculation: SpeculationMTP}); err == nil {
				t.Fatal("explicit MTP accepted an artifact without its MTP head")
			}

			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, data[:len(data)-1], 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := resolveSpeculationPlan(context.Background(), nil, Config{ModelFiles: []string{file}}); err == nil {
				t.Fatal("truncated tensor directory treated as confirmed absent MTP weights")
			}
		})
	}
}

func writeTestGGUF(t *testing.T, file string, metadata map[string]any, tensorNames ...string) {
	t.Helper()

	tensors := make([]gguf.TensorInfo, len(tensorNames))
	for i, name := range tensorNames {
		tensors[i] = gguf.TensorInfo{Name: name, Dims: []int64{1}}
	}
	writeTestGGUFWithTensors(t, file, metadata, tensors...)
}

func writeTestGGUFWithTensors(t *testing.T, file string, metadata map[string]any, tensors ...gguf.TensorInfo) {
	t.Helper()

	var data bytes.Buffer
	values := []any{gguf.Magic, uint32(3), uint64(len(tensors)), uint64(len(metadata))}
	for _, value := range values {
		if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
			t.Fatalf("binary.Write() error = %v", err)
		}
	}

	for key, value := range metadata {
		if err := binary.Write(&data, binary.LittleEndian, uint64(len(key))); err != nil {
			t.Fatalf("binary.Write() key length error = %v", err)
		}
		if _, err := data.WriteString(key); err != nil {
			t.Fatalf("WriteString() error = %v", err)
		}
		switch value := value.(type) {
		case uint32:
			if err := binary.Write(&data, binary.LittleEndian, gguf.MetadataValueTypeUInt32); err != nil {
				t.Fatalf("binary.Write() value type error = %v", err)
			}
			if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
				t.Fatalf("binary.Write() value error = %v", err)
			}
		case []string:
			for _, field := range []any{gguf.MetadataValueTypeArray, gguf.MetadataValueTypeString, uint64(len(value))} {
				if err := binary.Write(&data, binary.LittleEndian, field); err != nil {
					t.Fatal(err)
				}
			}
			for _, token := range value {
				if err := binary.Write(&data, binary.LittleEndian, uint64(len(token))); err != nil {
					t.Fatal(err)
				}
				data.WriteString(token)
			}
		case string:
			if err := binary.Write(&data, binary.LittleEndian, gguf.MetadataValueTypeString); err != nil {
				t.Fatalf("binary.Write() value type error = %v", err)
			}
			if err := binary.Write(&data, binary.LittleEndian, uint64(len(value))); err != nil {
				t.Fatalf("binary.Write() string length error = %v", err)
			}
			if _, err := data.WriteString(value); err != nil {
				t.Fatalf("WriteString() value error = %v", err)
			}
		default:
			t.Fatalf("unsupported metadata value type %T", value)
		}
	}

	for _, tensor := range tensors {
		for _, value := range []any{uint64(len(tensor.Name)), []byte(tensor.Name), uint32(len(tensor.Dims))} {
			if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
				t.Fatalf("write tensor descriptor: %v", err)
			}
		}
		for _, dim := range tensor.Dims {
			if err := binary.Write(&data, binary.LittleEndian, uint64(dim)); err != nil {
				t.Fatalf("write tensor dimension: %v", err)
			}
		}
		for _, value := range []any{tensor.GGMLType, tensor.Offset} {
			if err := binary.Write(&data, binary.LittleEndian, value); err != nil {
				t.Fatalf("write tensor storage: %v", err)
			}
		}
	}

	if err := os.WriteFile(file, data.Bytes(), 0600); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
}
