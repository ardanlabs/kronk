package preview

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/extract"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/generate"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/internal/checkpoint"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/verify"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
)

// Step produces reviewable examples, never a training-ready dataset.
type Step struct{}

// Name identifies the operation within the preparation stage.
func (Step) Name() string { return "preview" }

// Execute saves generation and verification progress in an isolated workspace.
// Foundation owns activity retries, heartbeats, and completed-step commits.
func (Step) Execute(ctx context.Context, input preparation.StepContext) (tmprl.StepResult[preparation.Artifacts], error) {
	if err := ctx.Err(); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if input.Preparation == nil || input.Workspace == nil {
		return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: preview resources are required", preparation.ErrInvalidArgument)
	}
	resources := *input.Preparation
	if resources.Completer == nil {
		return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: preview requires a completer", preparation.ErrInvalidArgument)
	}
	if len(resources.Input.Request.ReviewedRecords) != 0 {
		return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: preview cannot contain accepted examples", preparation.ErrInvalidArgument)
	}
	resources.Input.Kind = preparation.PreparationPreview

	// Extract must already have produced this document. Never convert here.
	document, err := extract.Read(ctx, resources.Extractor, resources.Source, input.Workspace, providers.DocumentOptions{PageStart: resources.Input.Request.PageStart, PageEnd: resources.Input.Request.PageEnd})
	if err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if err := input.Workspace.MkdirAll("preview", 0o700); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	workspace, err := input.Workspace.OpenRoot("preview")
	if err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	defer workspace.Close()

	previewInput := input
	previewInput.Preparation = &resources
	previewInput.Workspace = workspace
	if input.SafePoint != nil {
		previewInput.SafePoint = func(ctx context.Context, path string) error {
			return input.SafePoint(ctx, "preview/"+path)
		}
	}
	state, exists, err := checkpoint.Load(ctx, previewInput, true)
	if err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	report := func(completed, total int, message string) {
		if input.Publish != nil {
			input.Publish(tmprl.Progress{Completed: completed, Total: total, Message: message})
		}
	}

	if !state.Generated {
		var units []preparation.SourceUnit
		var exclusions []preparation.SourceExclusion
		if len(resources.AdditionalSources) > 0 {
			full, _, loadErr := checkpoint.Load(ctx, input, false)
			if loadErr != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, loadErr
			}
			units, exclusions = full.Units, full.Result.Exclusions
		} else {
			units, exclusions, err = Units(document, resources.Input.Request.Goal, resources.Input.Request.PreviewRecords)
		}
		if err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		// Append reserve passages without moving a resumed batch or its cursor.
		seen := make(map[string]bool, len(state.Units))
		for _, unit := range state.Units {
			seen[unit.Reference] = true
		}
		for _, unit := range units {
			if !seen[unit.Reference] {
				state.Units = append(state.Units, unit)
			}
		}
		if !exists {
			state.Result.Exclusions = exclusions
		}
		if err := ctx.Err(); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		if err := tmprl.WriteJSON(workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}

	if !state.Generated {
		report(state.Verified, resources.Input.Request.PreviewRecords, "Generating preview examples")
		// Reuse the generation owner and the same durable batch-attempt protocol.
		// Verify candidates before they count toward the reviewable preview.
		if _, err := (generate.Step{Verify: verify.Batch}).Execute(ctx, previewInput); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		state, _, err = checkpoint.Load(ctx, previewInput, false)
		if err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}

	if state.Verified == 0 && len(state.Records) > resources.Input.Request.PreviewRecords {
		// Sampling is a Preview display bound, not a full-dataset source exclusion.
		state.Records = sampleRecords(state.Units, state.Records, resources.Input.Request.PreviewRecords)
		if err := tmprl.WriteJSON(workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}

	for state.Verified < len(state.Records) {
		if err := checkpoint.SafePoint(ctx, previewInput); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		report(state.Verified, resources.Input.Request.PreviewRecords, "Checking preview examples")
		if err := verify.Batch(ctx, previewInput, &state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}
	exclusions := 0
	for _, exclusion := range state.Result.Exclusions {
		if !strings.HasPrefix(exclusion.Reason, "verification rejected example ") {
			exclusions++
		}
	}
	if exclusions > 0 {
		warning := preparation.ExclusionWarning(exclusions)
		if !slices.Contains(state.Result.Warnings, warning) {
			state.Result.Warnings = append(state.Result.Warnings, warning)
		}
	}
	state.Result.Preview = state.Records
	state.Result.RecordCount = len(state.Records)
	state.Result.TrainingReady = false
	if err := ctx.Err(); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if err := tmprl.WriteJSON(workspace, checkpoint.File, state); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if err := checkpoint.SafePoint(ctx, previewInput); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}

	report(len(state.Records), resources.Input.Request.PreviewRecords, "Preview ready for review")
	artifacts := input.Artifacts
	artifacts.Preview = &state.Result
	return tmprl.StepResult[preparation.Artifacts]{Artifacts: artifacts}, nil
}
