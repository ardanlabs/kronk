package arch_test

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
)

func TestClefOmniProfile(t *testing.T) {
	for _, hint := range []string{"", "omni audio video any-to-any"} {
		t.Run(hint, func(t *testing.T) {
			metadata := map[string]string{
				"general.architecture": "clef-omni", "general.name": hint,
				"clef-omni.block_count": "4", "clef-omni.embedding_length": "256",
				"clef-omni.attention.head_count": "8", "clef-omni.attention.head_count_kv": "4",
				"clef-omni.expert_count": "128", "clef-omni.expert_used_count": "8",
				"clef-omni.decision.type": "cloudflare-clef-omni",
			}
			profile := arch.ResolveBundle(metadata, map[string]string{
				"general.architecture": "clip", "clip.has_gen_audio_encoder": "true",
			}, "")
			if err := profile.ValidateForVRAM(); err != nil {
				t.Fatal(err)
			}
			if profile.ComputeKind != modelprofile.ComputeClefOmni || !profile.NoPersistentCache || profile.TiedOutputFallback {
				t.Errorf("allocation: got kind/cache/tied %v/%t/%t, want %v/true/false", profile.ComputeKind, profile.NoPersistentCache, profile.TiedOutputFallback, modelprofile.ComputeClefOmni)
			}
			if profile.ParameterActivation() != "MoE" || profile.MoE.ExpertCount != 128 || profile.MoE.ExpertUsedCount != 8 || profile.SequenceProcessing != "Attention-only" {
				t.Errorf("backbone: got %+v / %s, want 128 experts, 8 used, attention-only", profile.MoE, profile.SequenceProcessing)
			}
			if !profile.Modalities.Audio || profile.Modalities.Video {
				t.Errorf("modalities: got %+v, want audio without video", profile.Modalities)
			}
			if profile.Role != modelprofile.RoleLanguage || profile.Purpose != modelprofile.PurposeGeneration || profile.Decision.Type != "cloudflare-clef-omni" {
				t.Errorf("decision artifact misclassified: %+v", profile)
			}
		})
	}
}

func TestClefOmniProfileScope(t *testing.T) {
	clef := arch.Resolve(map[string]string{"general.architecture": "clef"})
	if clef.ComputeKind != modelprofile.ComputeClef || !clef.NoPersistentCache {
		t.Errorf("Clef allocation changed: %+v", clef)
	}
	omni := arch.Resolve(map[string]string{"general.architecture": "other-omni"})
	if !omni.Modalities.Audio || !omni.Modalities.Video || omni.NoPersistentCache {
		t.Errorf("generic omni behavior changed: %+v", omni)
	}
	qwen := arch.Resolve(map[string]string{"general.architecture": "qwen3vlmoe", "qwen3vlmoe.expert_count": "128"})
	if qwen.NoPersistentCache || qwen.ComputeKind == modelprofile.ComputeClefOmni || !qwen.MoE.IsMoE {
		t.Errorf("Qwen3VL MoE behavior changed: %+v", qwen)
	}
}
