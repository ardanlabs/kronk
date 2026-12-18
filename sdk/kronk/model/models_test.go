package model

import (
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

func TestGraniteSwitchProtocolDetection(t *testing.T) {
	profile := arch.Resolve(map[string]string{
		"general.architecture":        "graniteswitch",
		"graniteswitch.decision.type": "granite-switch",
	})
	if got := detectDecisionProtocol(DecisionProtocol{}, profile); !got.Equal(DecisionProtocolGraniteSwitch) {
		t.Errorf("detected protocol: got %v, want granite-switch", got)
	}
}

func TestH2OLightningProtocolDetection(t *testing.T) {
	profile := arch.Resolve(map[string]string{
		"general.architecture": "qwen35",
		"qwen35.decision.type": "h2o-lightning",
	})
	if got := detectDecisionProtocol(DecisionProtocol{}, profile); !got.Equal(DecisionProtocolH2OLightning) {
		t.Errorf("detected protocol: got %v, want h2o-lightning", got)
	}
}

func TestLFM2D1OmniProtocolDetection(t *testing.T) {
	profile := arch.Resolve(map[string]string{
		"general.architecture": "lfm2",
		"lfm2.decision.type":   "lfm2-d1-omni",
	})
	if got := detectDecisionProtocol(DecisionProtocol{}, profile); !got.Equal(DecisionProtocolLfm2D1Omni) {
		t.Errorf("detected protocol: got %v, want lfm2-d1-omni", got)
	}
}

func TestModelInfoStringIncludesNSWA(t *testing.T) {
	const nSWA = 4096

	got := (ModelInfo{NSWA: nSWA, FileType: 15, Quantization: "Q4_K - Medium"}).String()
	if !strings.Contains(got, "NSWA[4096]") {
		t.Errorf("ModelInfo.String: got %q, want NSWA[%d]", got, nSWA)
	}
	if !strings.Contains(got, "FileType[15]") || !strings.Contains(got, "Quantization[Q4_K - Medium]") {
		t.Errorf("ModelInfo.String: got %q, want friendly quantization", got)
	}
}
