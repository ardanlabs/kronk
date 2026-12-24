package arch

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile"
)

// Vision identifies projection artifacts rather than language models.
type Vision struct{}

// Name returns the adapter's diagnostic name.
func (Vision) Name() string { return "vision-encoder" }

// Claims reports whether the architecture can identify a vision encoder.
func (Vision) Claims(architecture string) bool {
	switch strings.ToLower(architecture) {
	case "clip", "qwen2vl":
		return true
	default:
		return false
	}
}

// Apply preserves the language role for Qwen2-VL backbones. Unlike sparse
// projector headers, they declare blocks and Qwen attention heads.
func (Vision) Apply(_ Metadata, profile *modelprofile.Profile) error {
	if strings.EqualFold(profile.Architecture, "qwen2vl") && profile.Dimensions.BlockCount > 0 && profile.Dimensions.HeadCountKV > 0 {
		return nil
	}

	profile.Role = modelprofile.RoleVisionEncoder
	return nil
}
