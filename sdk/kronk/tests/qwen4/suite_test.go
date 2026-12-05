// Package qwen4_test exercises Qwen4's hybrid MoE and companion MTP.
package qwen4_test

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/tests/testlib"
)

func TestSuite(t *testing.T) {
	testlib.TestSpeculation(t, testlib.CfgQwen4Chat(1), "qwen4exp-own-kv", "draft-model-mtp-separate", "recurrent-native")
}

func TestSuiteMultiSlot(t *testing.T) {
	testlib.SkipOnBackends(t, "two sequences sharing one decode batch come back with corrupted logits", "rocm")
	testlib.TestSpeculation(t, testlib.CfgQwen4Chat(2), "qwen4exp-own-kv", "draft-model-mtp-separate", "recurrent-native")
}

func TestVision(t *testing.T) {
	cfg := testlib.CfgQwen4Chat(1)
	cfg.ProjFile = testlib.MPQwen4.ProjFile
	cfg.Speculation = model.SpeculationDisabled
	cfg.PtrIncrementalCache = new(true)
	cfg.PtrCacheMinTokens = new(1)
	testlib.WithModel(t, cfg, func(t *testing.T, krn *kronk.Kronk) {
		testlib.TestModelProfile(t, krn, "MoE", "Hybrid", "qwen4exp")
		testlib.TestIMCState(t, krn, true)
		testlib.TestMediaState(t, krn)
	})
}
