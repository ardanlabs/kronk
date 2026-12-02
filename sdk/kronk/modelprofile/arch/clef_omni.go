package arch

import "github.com/ardanlabs/kronk/sdk/kronk/modelprofile"

// ClefOmni normalizes the Qwen3-Omni thinker with a batch-local Clef head.
type ClefOmni struct{}

// Name returns the adapter's diagnostic name.
func (ClefOmni) Name() string { return "clef-omni" }

// Claims reports whether the architecture uses this adapter.
func (ClefOmni) Claims(architecture string) bool { return architecture == "clef-omni" }

// Apply records b12930's no-memory graph and audio input support. Images still
// require a projector; the protocol rejects video despite the omni name.
func (ClefOmni) Apply(_ Metadata, profile *modelprofile.Profile) error {
	profile.NoPersistentCache = true
	profile.ComputeKind = modelprofile.ComputeClefOmni
	profile.Modalities.Audio = true
	profile.Modalities.Video = false
	return nil
}
