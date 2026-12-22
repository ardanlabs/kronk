package mtp

import (
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

func TestNemoChonkCompanion(t *testing.T) {
	metadata := map[string]string{"general.architecture": "nemochonk", "nemochonk.embedding_length": "3072", "tokenizer.ggml.model": "gpt2"}
	target := Artifact{Metadata: metadata, TokenTable: []byte("abc")}
	draft := Artifact{Metadata: map[string]string{
		"general.architecture": "nemochonk", "nemochonk.embedding_length": "3072", "tokenizer.ggml.model": "gpt2",
		"nemochonk.block_count": "41", "nemochonk.nextn_predict_layers": "1",
	}, TokenTable: target.TokenTable}
	architecture, err := ResolveArtifactArchitecture(draft.Metadata, func(name string) (bool, error) {
		return name == "blk.40.nextn.eh_proj.weight", nil
	})
	if err != nil || architecture != modelprofile.MTPArchitectureNemoChonkOwnKV {
		t.Fatalf("projection: got %v, %v, want NemoChonk", architecture, err)
	}
	draft.Architecture = architecture
	cfg := speculation.Config{Mode: speculation.ModeAuto, MTPAvailable: true, MTPNDraft: 3}
	plan, err := ResolvePlan(t.Context(), nil, "mtp.gguf", target, draft, cfg)
	if err != nil || !plan.Active() || plan.MTPArchitecture != speculation.MTPArchitectureNemoChonkOwnKV || plan.MTPArtifact != speculation.MTPArtifactCompanion || plan.LoadMTP {
		t.Fatalf("auto: got %+v, %v, want companion only", plan, err)
	}
	plan, err = ResolvePlan(t.Context(), nil, "", draft, Artifact{}, cfg)
	if err != nil || plan.Active() || plan.LoadMTP {
		t.Fatalf("embedded: got %+v, %v, want target only", plan, err)
	}
	draft.TokenTable = []byte("bac")
	cfg.Mode = speculation.ModeMTP
	if _, err := ResolvePlan(t.Context(), nil, "mtp.gguf", target, draft, cfg); err == nil || !strings.Contains(err.Error(), "token-ID") {
		t.Fatalf("different token order: got %v, want token-ID mismatch", err)
	}
}

func TestMetadataHasMTP(t *testing.T) {
	tests := []struct {
		name     string
		metadata map[string]string
		want     bool
	}{
		{"no MTP key", map[string]string{"general.architecture": "qwen35moe"}, false},
		{"zero layers", map[string]string{"general.architecture": "qwen35moe", "qwen35moe.nextn_predict_layers": "0"}, false},
		{"positive layers", map[string]string{"general.architecture": "qwen35moe", "qwen35moe.nextn_predict_layers": "1"}, true},
		{"malformed layers", map[string]string{"general.architecture": "qwen35moe", "qwen35moe.nextn_predict_layers": "invalid"}, false},
		{"unsupported architecture", map[string]string{"general.architecture": "cohere2moe", "cohere2moe.nextn_predict_layers": " 2 "}, false},
		{"matching text within unrelated key", map[string]string{"general.architecture": "vendor", "vendor.optional_nextn_predict_layers.count": "3"}, false},
		{"qwen4exp architecture", map[string]string{"general.architecture": "qwen4exp", "qwen4exp.nextn_predict_layers": "1"}, true},
		{"Nemotron architecture", map[string]string{"general.architecture": "nemotron_h_moe", "nemotron_h_moe.nextn_predict_layers": "1"}, true},
		{"glm5-next unsupported runtime", map[string]string{"general.architecture": "glm5-next", "glm5-next.nextn_predict_layers": "1"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MetadataArchitecture(tt.metadata) != modelprofile.MTPArchitectureNone
			if got != tt.want {
				t.Errorf("metadataHasMTP() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestMetadataHasAssistantMTP(t *testing.T) {
	tests := []struct {
		name     string
		metadata map[string]string
		want     bool
	}{
		{"assistant with MTP", map[string]string{"general.architecture": "gemma4-assistant", "gemma4.nextn_predict_layers": "1"}, true},
		{"unknown assistant", map[string]string{"general.architecture": "other-assistant", "other-assistant.nextn_predict_layers": "1"}, false},
		{"assistant without MTP", map[string]string{"general.architecture": "gemma4-assistant"}, false},
		{"target with MTP", map[string]string{"general.architecture": "gemma4", "gemma4.nextn_predict_layers": "1"}, false},
		{"malformed MTP", map[string]string{"general.architecture": "gemma4-assistant", "gemma4.nextn_predict_layers": "invalid"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MetadataHasAssistant(tt.metadata)
			if got != tt.want {
				t.Errorf("metadataHasAssistantMTP() = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestGemmaCompanionCompatibility(t *testing.T) {
	target := Artifact{TokenTable: []byte("tokens"), Metadata: map[string]string{
		"general.architecture": "gemma4", "tokenizer.ggml.model": "gemma4",
		"gemma4.embedding_length": "2816", "gemma4.block_count": "4",
		"gemma4.attention.sliding_window_pattern": "[true true true false]",
		"gemma4.attention.head_count_kv":          "[8 8 8 2]", "gemma4.attention.sliding_window": "1024",
		"gemma4.attention.key_length": "512", "gemma4.attention.value_length": "512",
		"gemma4.attention.key_length_swa": "256", "gemma4.attention.value_length_swa": "256",
	}}
	for _, tt := range []struct{ name, key, value, wantErr string }{
		{"different layer counts", "", "", ""},
		{"wrong target", "general.architecture", "llama", "gemma4 target"},
		{"wrong token IDs", "tokens", "other", "token-ID"},
		{"wrong width", "embedding_length_out", "2560", "output width"},
		{"same average KV heads", "attention.head_count_kv", "[6 10 2]", "KV heads"},
		{"wrong window", "attention.sliding_window", "512", "window"},
		{"wrong full width", "attention.key_length", "256", "widths"},
		{"wrong sliding width", "attention.value_length_swa", "512", "widths"},
		{"missing pattern", "attention.sliding_window_pattern", "", "layout"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			draft := Artifact{TokenTable: []byte("tokens"), Metadata: map[string]string{
				"general.architecture": "gemma4-assistant", "tokenizer.ggml.model": "gemma4",
				"gemma4-assistant.embedding_length_out": "2816", "gemma4-assistant.block_count": "3",
				"gemma4-assistant.nextn_predict_layers": "3", "gemma4-assistant.attention.head_count": "16",
				"gemma4-assistant.attention.sliding_window_pattern": "[true true false]",
				"gemma4-assistant.attention.head_count_kv":          "[8 8 2]", "gemma4-assistant.attention.sliding_window": "1024",
				"gemma4-assistant.attention.key_length": "512", "gemma4-assistant.attention.value_length": "512",
				"gemma4-assistant.attention.key_length_swa": "256", "gemma4-assistant.attention.value_length_swa": "256",
			}}
			base := target
			switch tt.key {
			case "general.architecture":
				base.Metadata = map[string]string{"general.architecture": tt.value, "llama.embedding_length": "2816"}
			case "tokens":
				draft.TokenTable = []byte(tt.value)
			case "":
			default:
				draft.Metadata["gemma4-assistant."+tt.key] = tt.value
			}
			err := validateCompanion(base, draft)
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Errorf("validateCompanion: got %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestResolveEmbeddedMTPCompatibility(t *testing.T) {
	tests := []struct {
		name            string
		plan            speculation.Plan
		targetWidth     int32
		mtpOutputWidth  int32
		wantSource      speculation.Source
		wantErrContains string
	}{
		{"matching widths preserve embedded MTP", speculation.Plan{Mode: speculation.ModeAuto, Source: speculation.SourceMTP, MTPArchitecture: speculation.MTPArchitectureQwen35OwnKV, MTPArtifact: speculation.MTPArtifactEmbedded, Available: true}, 4096, 4096, speculation.SourceMTP, ""},
		{"automatic mode falls back on mismatch", speculation.Plan{Mode: speculation.ModeAuto, Source: speculation.SourceMTP, MTPArchitecture: speculation.MTPArchitectureQwen35OwnKV, MTPArtifact: speculation.MTPArtifactEmbedded, Available: true}, 4096, 3584, speculation.SourceNone, ""},
		{"explicit MTP rejects mismatch", speculation.Plan{Mode: speculation.ModeMTP, Source: speculation.SourceMTP, MTPArchitecture: speculation.MTPArchitectureQwen35OwnKV, MTPArtifact: speculation.MTPArtifactEmbedded, Available: true}, 4096, 3584, speculation.SourceNone, "output width 3584 does not match target embedding width 4096"},
		{"Qwen4Exp accepts wide output", speculation.Plan{Mode: speculation.ModeAuto, Source: speculation.SourceMTP, MTPArchitecture: speculation.MTPArchitectureQwen4ExpOwnKV, MTPArtifact: speculation.MTPArtifactEmbedded, Available: true}, 4096, 16384, speculation.SourceMTP, ""},
		{"Qwen4Exp rejects non-integral output width", speculation.Plan{Mode: speculation.ModeAuto, Source: speculation.SourceMTP, MTPArchitecture: speculation.MTPArchitectureQwen4ExpOwnKV, MTPArtifact: speculation.MTPArtifactEmbedded, Available: true}, 4096, 15000, speculation.SourceNone, ""},
		{"non-embedded source is unchanged", speculation.Plan{Mode: speculation.ModeAuto, Source: speculation.SourceMTP, MTPArchitecture: speculation.MTPArchitectureGemmaSharedKV, MTPArtifact: speculation.MTPArtifactCompanion, Available: true}, 4096, 3584, speculation.SourceMTP, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ResolveEmbeddedCompatibility(tt.plan, tt.targetWidth, tt.mtpOutputWidth)
			if tt.wantErrContains == "" && err != nil {
				t.Fatalf("resolveEmbeddedMTPCompatibility() error = %v", err)
			}
			if tt.wantErrContains != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErrContains)) {
				t.Fatalf("resolveEmbeddedMTPCompatibility() error = %v, want containing %q", err, tt.wantErrContains)
			}
			if got.Source != tt.wantSource {
				t.Errorf("source = %s, want %s", got.Source, tt.wantSource)
			}
		})
	}
}
