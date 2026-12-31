package arch

import "strings"

// SupportsTensorParallel mirrors llm_arch_supports_sm_tensor in the bundled
// llama.cpp release. Keep this list synchronized when the native dependency is
// updated.
func SupportsTensorParallel(architecture string) bool {
	if architecture == "" {
		return false
	}

	switch strings.ToLower(architecture) {
	case "apertus", "grok", "mpt", "bloom", "jais", "refact", "plamo2", "minicpm3", "gemma3n",
		"mamba", "mamba2", "jamba", "falcon-h1", "olmo2", "olmoe",
		"deepseek2", "deepseek32", "hy_v4", "hy_v4_next_dfly", "hy_v4_flash", "dots3note", "glm-dsa", "glm-loop",
		"bitnet", "t5", "nemotron_h", "nemotron_h_moe", "nemochonk", "granitehybrid",
		"lfm3", "minimax-01", "minimax-m2", "minimax-m3", "mistral4", "kimi-linear",
		"bailingmoe3", "kimi-k3", "kimi-k31", "raon1", "qwen3tts", "qwen4exp", "inkling2", "inkling2_loop":
		return false
	default:
		return true
	}
}
