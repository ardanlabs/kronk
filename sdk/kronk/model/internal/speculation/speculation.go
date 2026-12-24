// Package speculation defines the model-internal speculative-decoding contract.
package speculation

import (
	"fmt"
	"math"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// Active reports whether the selected implementation can run.
func (p Plan) Active() bool {
	return p.Source != SourceNone && p.Available
}

// MTP reports whether the plan selects an MTP implementation.
func (p Plan) MTP() bool {
	return p.Source == SourceMTP
}

// ProposalRows includes the sampled token. Zero means the effective proposal
// count cannot be represented in a native batch or TargetRange.
func ProposalRows(nDraft int) int {
	if nDraft < 0 || nDraft >= math.MaxInt32 {
		return 0
	}
	return 1 + nDraft
}

// RowsPerSequence returns the worst-case target rows contributed per sequence.
func (p Plan) RowsPerSequence() int {
	if !p.Active() {
		return 1
	}
	return ProposalRows(p.NDraft)
}

// Resolve selects one concrete implementation from config and capabilities.
func Resolve(cfg Config) (Plan, error) {
	plan, err := selectPlan(cfg)
	if err != nil {
		return Plan{}, err
	}
	if plan.RowsPerSequence() == 0 {
		return Plan{}, fmt.Errorf("%s NDraft=%d cannot fit the sampled token and proposals in a native batch", plan.Source, plan.NDraft)
	}
	return plan, nil
}

func selectPlan(cfg Config) (Plan, error) {
	switch cfg.Mode {
	case ModeDisabled:
		return Plan{Mode: cfg.Mode}, nil

	case ModeClassic:
		if !cfg.ClassicConfigured {
			return Plan{}, fmt.Errorf("speculation mode %q requires a separate draft model", cfg.Mode)
		}
		return Plan{Mode: cfg.Mode, Source: SourceClassic, NDraft: cfg.ClassicNDraft, Available: true}, nil

	case ModeDSpark:
		if cfg.ClassicConfigured {
			return Plan{}, fmt.Errorf("speculation mode %q cannot use a separate draft model", cfg.Mode)
		}
		if !cfg.DSparkConfigured {
			return Plan{}, fmt.Errorf("speculation mode %q requires a compatible DSpark companion in DrafterFile", cfg.Mode)
		}
		if !cfg.DSparkAvailable {
			return Plan{}, fmt.Errorf("speculation mode %q requested but DSpark execution is not yet available in this Kronk release", cfg.Mode)
		}
		return Plan{Mode: cfg.Mode, Source: SourceDSpark, NDraft: cfg.DSparkNDraft, Available: true}, nil

	case ModeDFlash2:
		if cfg.ClassicConfigured {
			return Plan{}, fmt.Errorf("speculation mode %q cannot use a separate draft model", cfg.Mode)
		}
		if !cfg.DFlash2Configured {
			return Plan{}, fmt.Errorf("speculation mode %q requires a compatible DFlash2 companion in DrafterFile", cfg.Mode)
		}
		if !cfg.DFlash2Available {
			return Plan{}, fmt.Errorf("speculation mode %q requested but DFlash2 execution is not yet available in this Kronk release", cfg.Mode)
		}
		return Plan{Mode: cfg.Mode, Source: SourceDFlash2, NDraft: cfg.DFlash2NDraft, Available: true}, nil

	case ModeMTP:
		if cfg.ClassicConfigured {
			return Plan{}, fmt.Errorf("speculation mode %q cannot use a separate draft model", cfg.Mode)
		}

	case ModeAuto:
		if cfg.ClassicConfigured {
			return Plan{Mode: cfg.Mode, Source: SourceClassic, NDraft: cfg.ClassicNDraft, Available: true}, nil
		}
		if cfg.MTPAvailable && cfg.MTPArchitectureEnabled && (cfg.CompanionMTPArchitecture != MTPArchitectureNone || cfg.EmbeddedMTPArchitecture != MTPArchitectureNone) {
			break
		}
		if cfg.DFlash2Configured {
			return Plan{Mode: cfg.Mode, Source: SourceDFlash2, NDraft: cfg.DFlash2NDraft, Available: cfg.DFlash2Available}, nil
		}
		if cfg.DSparkConfigured {
			return Plan{Mode: cfg.Mode, Source: SourceDSpark, NDraft: cfg.DSparkNDraft, Available: cfg.DSparkAvailable}, nil
		}

	default:
		return Plan{}, fmt.Errorf("unknown speculation mode %q", cfg.Mode)
	}

	plan := Plan{
		Mode:      cfg.Mode,
		NDraft:    cfg.MTPNDraft,
		Available: cfg.MTPAvailable,
	}
	switch {
	case cfg.CompanionMTPArchitecture != MTPArchitectureNone:
		plan.Source = SourceMTP
		plan.MTPArchitecture = cfg.CompanionMTPArchitecture
		plan.MTPArtifact = MTPArtifactCompanion
	case cfg.EmbeddedMTPArchitecture != MTPArchitectureNone:
		plan.Source = SourceMTP
		plan.MTPArchitecture = cfg.EmbeddedMTPArchitecture
		plan.MTPArtifact = MTPArtifactEmbedded
	case cfg.Mode == ModeMTP:
		return Plan{}, fmt.Errorf("speculation mode %q requested but the model has no companion or embedded MTP implementation", cfg.Mode)
	}
	if plan.Source == SourceMTP && !cfg.MTPArchitectureEnabled {
		if cfg.Mode == ModeMTP {
			return Plan{}, fmt.Errorf("speculation mode %q requested but MTP architecture %s is unsupported by this Kronk release", cfg.Mode, plan.MTPArchitecture)
		}
		return Plan{Mode: cfg.Mode}, nil
	}
	plan.LoadMTP = plan.MTPArtifact == MTPArtifactEmbedded && plan.Available
	if cfg.Mode == ModeMTP && !plan.Available {
		return Plan{}, fmt.Errorf("speculation mode %q requested but MTP is unavailable in the loaded llama library", cfg.Mode)
	}

	return plan, nil
}

// TargetRange identifies rows contributed by one slot to a target decode.
type TargetRange struct {
	Start   int32
	Count   int32
	BasePos llama.Pos
}

// Prefill identifies a completed contribution in the borrowed target batch.
// NextPosition is the logical continuation position, which need not equal the
// starting position plus Count for media inputs.
type Prefill struct {
	Start        int32
	Count        int32
	NextPosition llama.Pos
}

// Generation contains candidates proposed for one target verification round.
type Generation struct {
	Candidates []llama.Token
	Mode       string
}

// Host is the narrow batch-engine surface available to implementations.
type Host interface {
	SlotCount() int
	SlotActive(slot int) bool
	ProcessOrdinary(slot int, buf []byte)
}

// Controller owns the speculative lifecycle around each target decode.
// AfterPrefill runs under the host's decode lock and must consume borrowed
// target outputs before returning. It must not process or emit target tokens.
type Controller interface {
	Mode() Mode
	Enabled() bool
	// DeferFinish reports whether a successful stop during verification must
	// wait for accepted-state finalization, including retained sequence state.
	DeferFinish(retainingSequence bool) bool
	StartRequest(slot int) error
	AfterPrefill(slot int, prefill Prefill) error
	DisableReason(slot int) string
	BeginBatch()
	Prepare()
	PlanGeneration(slot int) (Generation, error)
	CommitGeneration(slot int, candidates []llama.Token, targetRange TargetRange) error
	TargetRowsStaged(slot int, targetRange TargetRange)
	AfterTargetDecode(buf []byte)
}
