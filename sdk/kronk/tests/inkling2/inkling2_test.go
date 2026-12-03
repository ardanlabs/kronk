// Package inkling2_test exercises the same Unsloth Inkling2 target with both
// DSpark and DFlash2 companions, including disabled speculation controls.
package inkling2_test

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/tests/testlib"
)

func TestSuite(t *testing.T) {
	for _, mode := range []model.SpeculationMode{model.SpeculationDSpark, model.SpeculationDFlash2} {
		t.Run(mode.String(), func(t *testing.T) {
			testlib.TestSpeculation(t, testlib.CfgInklingChat(mode, 1), mode.String(), "draft-model-"+mode.String(), "recurrent-native")
		})
	}
}

func TestSuiteMultiSlot(t *testing.T) {
	testlib.SkipOnBackends(t, "two sequences sharing one decode batch come back with corrupted logits", "rocm")
	for _, mode := range []model.SpeculationMode{model.SpeculationDSpark, model.SpeculationDFlash2} {
		t.Run(mode.String(), func(t *testing.T) {
			testlib.TestSpeculation(t, testlib.CfgInklingChat(mode, 2), mode.String(), "draft-model-"+mode.String(), "recurrent-native")
		})
	}
}
