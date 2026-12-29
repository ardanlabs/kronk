package extract

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/generate"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/internal/checkpoint"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
	"go.temporal.io/sdk/temporal"
)

// Step extracts source passages and commits the preparation checkpoint.
type Step struct{}

// Name identifies the extraction step within the preparation stage.
func (Step) Name() string { return "extract" }

// Execute initializes source-grounded records and passages once per execution.
// Replays preserve committed generation and verification progress.
func (Step) Execute(ctx context.Context, input preparation.StepContext) (tmprl.StepResult[preparation.Artifacts], error) {
	state, exists, err := checkpoint.Load(ctx, input, true)
	if err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if !exists {
		p := input.Preparation
		pages := providers.DocumentOptions{PageStart: p.Input.Request.PageStart, PageEnd: p.Input.Request.PageEnd}
		// A page range has a known total; a whole document reports pages read without one.
		total := 0
		if pages.PageStart > 0 {
			total = pages.PageEnd - pages.PageStart + 1
		}
		var progress func(int)
		if input.Publish != nil {
			message := "Reading source document"
			switch p.Source.Format {
			case ".pdf":
				message = "Converting PDF pages; waiting for the next completed page batch"
			case ".docx":
				message = "Converting Word document; waiting for extraction results"
			}
			input.Publish(tmprl.Progress{Total: total, Message: message})
			progress = func(read int) {
				input.Publish(tmprl.Progress{Completed: read, Total: total, Message: "Page batch extracted; continuing document conversion"})
			}
		}
		// Record only document failures. A pause, shutdown, or storage error
		// must never offer to drop an otherwise valid document.
		failed := func(index int, err error) error {
			if len(p.AdditionalSources) > 0 && (err == nil || errors.Is(err, providers.ErrEmptyDocument) || errors.Is(err, providers.ErrPageRangePastEnd) || errors.Is(err, providers.ErrExtractionFailed) || errors.Is(err, providers.ErrExtractorUnavailable)) {
				if writeErr := tmprl.WriteJSON(input.Workspace, "failed-source.json", index); writeErr != nil {
					return writeErr
				}
			}
			if err == nil {
				return temporal.NewNonRetryableApplicationError("no supported passages; no documents were saved", "preparation-no-source-units", nil)
			}
			return err
		}
		document, err := run(ctx, p.Extractor, p.Source, p.OpenSource, input.Workspace, progress, input.SafePoint, pages)
		if err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, failed(1, err)
		}
		// The assembled document is durable here. PDF conversion also checks
		// Stop after each saved batch; an in-flight batch must finish first.
		if input.SafePoint != nil {
			if err := input.SafePoint(ctx, "extraction.json"); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
		}
		units, exclusions, err := SourceUnits(document, p.Input.Request.Goal)
		if err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		if len(p.AdditionalSources) > 0 && len(units) == 0 {
			return tmprl.StepResult[preparation.Artifacts]{}, failed(1, nil)
		}
		if len(p.AdditionalSources) > 0 {
			groups := [][]preparation.SourceUnit{units}
			for i, src := range p.AdditionalSources {
				dir := fmt.Sprintf("source-%d", i+2)
				if err := input.Workspace.MkdirAll(dir, 0o700); err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, err
				}
				root, err := input.Workspace.OpenRoot(dir)
				if err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, err
				}
				open := func(ctx context.Context) (io.ReadCloser, error) { return p.OpenAdditional(ctx, src.Source.ID) }
				safe := func(ctx context.Context, file string) error {
					if input.SafePoint == nil {
						return ctx.Err()
					}
					return input.SafePoint(ctx, filepath.Join(dir, file))
				}
				if input.Publish != nil {
					input.Publish(tmprl.Progress{Completed: i + 1, Total: len(p.AdditionalSources) + 1, Message: "Reading source document"})
				}
				doc, err := run(ctx, p.Extractor, src.Source, open, root, nil, safe, providers.DocumentOptions{PageStart: src.PageStart, PageEnd: src.PageEnd})
				root.Close()
				if err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, failed(i+2, err)
				}
				if err := safe(ctx, "extraction.json"); err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, err
				}
				more, omitted, err := SourceUnits(doc, p.Input.Request.Goal)
				if err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, err
				}
				if len(more) == 0 {
					return tmprl.StepResult[preparation.Artifacts]{}, failed(i+2, nil)
				}
				for k := range more {
					more[k].SourceDocument = src.Source.ID
					more[k].Reference = dir + "/" + more[k].Reference
				}
				for k := range omitted {
					omitted[k].Reference = dir + "/" + omitted[k].Reference
				}
				groups = append(groups, more)
				exclusions = append(exclusions, omitted...)
			}
			// Sample across each document before rotating through the group.
			if limit := p.Input.Request.MaxQuestions; limit > 0 {
				for i, group := range groups {
					groups[i] = generate.MidpointUnits(group, 1+(limit-1-i)/len(groups))
				}
			}
			// Give each source a turn before taking more from longer documents.
			units = nil
			for len(groups) > 0 {
				remaining := groups[:0]
				for _, group := range groups {
					units = append(units, group[0])
					if len(group) > 1 {
						remaining = append(remaining, group[1:])
					}
				}
				groups = remaining
			}
		}
		if len(units) == 0 {
			state.Result.Exclusions = exclusions
			if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			return tmprl.StepResult[preparation.Artifacts]{}, temporal.NewNonRetryableApplicationError("document contains no supported source units for this goal; exclusions are saved", "preparation-no-source-units", nil)
		}
		state.Result.Exclusions = exclusions
		if len(exclusions) > 0 {
			state.Result.Warnings = append(state.Result.Warnings, preparation.ExclusionWarning(len(exclusions)))
		}
		if p.Input.Kind == preparation.PreparationPreview {
			count := min(p.Input.Request.PreviewRecords, len(units))
			for i := range count {
				state.Units = append(state.Units, units[i*len(units)/count])
			}
		} else {
			state.Records = slices.Clone(p.Input.Request.ReviewedRecords)
			for i, r := range state.Records {
				r.Prompt = strings.TrimSpace(r.Prompt)
				r.Target = training.Normalized(r.Target)
				if r.SourceDocument != p.Source.ID || !r.UserApproved || !slices.ContainsFunc(units, func(u preparation.SourceUnit) bool { return u.Evidence == r.Evidence }) {
					return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("reviewed evidence must belong to this source-unit plan; obtain a fresh Preview for an older plan")
				}
				if err := generate.ValidateRecord(p.Input.Request.Goal, r); err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, err
				}
				r.FactID = training.FactID(r.Evidence, r.Target)
				r.SourceDocument = p.Source.ID
				state.Records[i] = r
			}
			// Accepted examples consume capacity, not all facts in their passage.
			state.Units = units
		}
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}
	if err := checkpoint.SafePoint(ctx, input); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if input.Publish != nil {
		input.Publish(tmprl.Progress{Completed: 1, Total: 1, Message: "Source extraction complete"})
	}
	return tmprl.StepResult[preparation.Artifacts]{Artifacts: input.Artifacts}, nil
}
