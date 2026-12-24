package model

import (
	"fmt"
	"math"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/vram"
	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
)

// CompanionMemory estimates independently shaped companion allocations in
// addition to target-context accounting. SpeculativeContextCount accounts for
// target-shaped MTP contexts. CompanionMemory covers independent contexts and
// feature storage for DFlash2 and DSpark. Disabled or unselected companions
// contribute nothing.
func CompanionMemory(cfg Config, target vram.Config) (vram.Result, error) {
	if (cfg.SpeculationMode() != SpeculationAuto && cfg.SpeculationMode() != SpeculationDSpark && cfg.SpeculationMode() != SpeculationDFlash2) || cfg.DrafterFile == "" ||
		cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate() {
		return vram.Result{}, nil
	}

	switch {
	case cfg.speculationPlan.Source == speculation.SourceDFlash2, cfg.SpeculationMode() == SpeculationDFlash2:
		// Detection alone must not charge resources that are never loaded.
		if !cfg.speculationPlan.Active() {
			return vram.Result{}, nil
		}
		rows := int64(cfg.speculationPlan.RowsPerSequence())
		slots := max(target.Slots, 1)
		if rows == 0 || slots > math.MaxInt32/rows {
			return vram.Result{}, fmt.Errorf("DFlash2 output capacity exceeded: slots=%d rows per sequence=%d", slots, rows)
		}
		target.OutputRows = rows * slots
	default:
		if _, err := dsparkProposalLimit(cfg); err != nil {
			return vram.Result{}, nil
		}
	}

	target.ComputeContexts = 1
	target.RecurrentStateCopies = 1
	target.EmbeddedMTPStateCopies = 1
	target.MoECacheSize = 0
	target.KVCacheOffload = false
	target.MTPContext = false

	return vram.FromFiles([]string{cfg.DrafterFile}, target)
}

// RecurrentStateCopies returns one plus the configured recurrent rollback depth.
// Snapshot architectures allocate that many state planes; replay architectures
// retain one state plus that many pending input columns. The same bound sizes
// speculative output rows independently of the recurrent allocation strategy.
// embeddedMTP selects the auto-detected MTP path; false selects an explicit
// separate drafter or companion MTP file.
func RecurrentStateCopies(cfg Config, embeddedMTP bool) int64 {
	mode := cfg.SpeculationMode()
	if mode == SpeculationDisabled {
		return 1
	}

	if cfg.speculationPlan.Source == speculation.SourceDFlash2 || mode == SpeculationDFlash2 {
		if !embeddedMTP && cfg.speculationPlan.Active() {
			return int64(cfg.speculationPlan.RowsPerSequence())
		}
		return 1
	}

	if !embeddedMTP && (mode == SpeculationAuto || mode == SpeculationDSpark) && cfg.DrafterFile != "" &&
		(cfg.PtrDraftModel == nil || !cfg.PtrDraftModel.IsSeparate()) {
		if count, err := dsparkProposalLimit(cfg); err == nil {
			return int64(speculation.ProposalRows(count))
		}
	}

	if embeddedMTP {
		if mode != SpeculationClassic && yzmaspec.Available() && mtpFilesEnabled(cfg.ModelFiles, mtpArtifactEmbedded) {
			return int64(speculation.ProposalRows(mtpNDraft(cfg)))
		}
		return 1
	}

	if mode != SpeculationMTP && cfg.PtrDraftModel != nil && cfg.PtrDraftModel.IsSeparate() {
		return int64(speculation.ProposalRows(configuredClassicNDraft(cfg)))
	}

	if mode != SpeculationClassic && cfg.DrafterFile != "" && yzmaspec.Available() && mtpFilesEnabled([]string{cfg.DrafterFile}, mtpArtifactCompanion) {
		return int64(speculation.ProposalRows(mtpNDraft(cfg)))
	}

	return 1
}

// SpeculativeContextCount returns the native contexts known from configuration
// before the target GGUF metadata is inspected. A companion MTP model creates
// a second target-shaped context. A separate classic drafter is estimated from
// its own GGUF, while embedded MTP is detected from the target's NextN metadata.
func SpeculativeContextCount(cfg Config) int64 {
	if cfg.SpeculationMode() == SpeculationDisabled || cfg.SpeculationMode() == SpeculationClassic || cfg.SpeculationMode() == SpeculationDSpark || cfg.SpeculationMode() == SpeculationDFlash2 {
		return 1
	}
	if cfg.DrafterFile != "" && mtpFilesEnabled([]string{cfg.DrafterFile}, mtpArtifactCompanion) {
		return 2
	}
	return 1
}
