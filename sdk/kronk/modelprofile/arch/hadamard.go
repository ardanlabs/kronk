package arch

import "github.com/ardanlabs/kronk/sdk/kronk/modelprofile"

// Hadamard applies capability restrictions for Hadamard-folded weights.
type Hadamard struct{}

// Name returns the adapter's diagnostic name.
func (Hadamard) Name() string { return "hadamard" }

// Claims reports whether the adapter can apply to the architecture.
// Hadamard folding is independent of architecture.
func (Hadamard) Claims(_ string) bool { return true }

// Apply disables tensor parallelism when folding metadata is present.
func (Hadamard) Apply(metadata Metadata, profile *modelprofile.Profile) error {
	if _, folded := metadata.values["prism.hadamard.version"]; folded {
		profile.SupportsTensorParallel = false
	}
	return nil
}
