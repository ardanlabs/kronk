package modelprofile_test

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

func TestSupportsTensorParallel(t *testing.T) {
	tests := []struct {
		name         string
		architecture string
		want         bool
	}{
		{"missing architecture", "", false},
		{"supported dense architecture", "llama", true},
		{"supported MoE architecture", "qwen3moe", true},
		{"unsupported recurrent architecture", "mamba", false},
		{"unsupported NemoChonk architecture", "NemoChonk", false},
		{"unsupported MoE architecture", "deepseek2", false},
		{"supported GLM5 Next architecture", "glm5-next", true},
		{"mixed-case GLM5 Next architecture", "GLM5-NEXT", true},
		{"supported GLM4 MoE architecture", "glm4moe", true},
		{"unsupported GLM DSA architecture", "glm-dsa", false},
		{"unsupported GLM Loop architecture", "glm-loop", false},
		{"mixed-case GLM Loop architecture", "GLM-LOOP", false},
		{"unsupported experimental architecture", "qwen4exp", false},
		{"unsupported Kimi K3.1 architecture", "kimi-k31", false},
		{"mixed-case Kimi K3.1 architecture", "KIMI-K31", false},
		{"unsupported Inkling2 architecture", "inkling2", false},
		{"mixed-case Inkling2 architecture", "INKLING2", false},
		{"unsupported Apertus architecture", "apertus", false},
		{"unsupported BLOOM architecture", "bloom", false},
		{"unsupported JAIS architecture", "jais", false},
		{"unsupported REFACT architecture", "refact", false},
		{"unsupported Hy4 Flash architecture", "hy_v4_flash", false},
		{"unsupported HY4 DFly2 architecture", "hy_v4_next_dfly", false},
		{"unsupported RAON architecture", "raon1", false},
		{"mixed-case Hy4 Flash architecture", "HY_V4_FLASH", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := arch.Resolve(map[string]string{"general.architecture": tt.architecture}).SupportsTensorParallel; got != tt.want {
				t.Errorf("SupportsTensorParallel = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestSupportsTensorParallelHadamard(t *testing.T) {
	tests := []struct {
		name     string
		metadata map[string]string
		want     bool
	}{
		{"no folding metadata", map[string]string{}, true},
		{"folded version 1", map[string]string{"prism.hadamard.version": "1"}, false},
		{"folded version 2", map[string]string{"prism.hadamard.version": "2", "prism.hadamard.tied_output": "true"}, false},
		{"other folding metadata", map[string]string{"prism.hadamard.tied_output": "false"}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.metadata["general.architecture"] = "llama"
			if got := arch.Resolve(tt.metadata).SupportsTensorParallel; got != tt.want {
				t.Errorf("SupportsTensorParallel = %t, want %t", got, tt.want)
			}
		})
	}
}
