package preparation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	datasetstore "github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/datasets/store"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/uploads"
)

// ValidateRequest normalizes and validates full document preparation without
// starting execution. The returned request owns a copy of ReviewedRecords.
func ValidateRequest(ctx context.Context, store *uploads.Store, input PreparationRequest) (PreparationRequest, error) {
	if err := ctx.Err(); err != nil {
		return PreparationRequest{}, err
	}
	if store == nil {
		return PreparationRequest{}, fmt.Errorf("%w: dataset service is required", ErrInvalidArgument)
	}
	input.DatasetID = strings.TrimSpace(input.DatasetID)
	input.TargetDatasetID = strings.TrimSpace(input.TargetDatasetID)
	input.AdditionalSources = slices.Clone(input.AdditionalSources)
	if input.ExtendDocumentID != "" && (input.TargetDatasetID == "" || len(input.AdditionalSources) != 0) {
		return PreparationRequest{}, fmt.Errorf("%w: generate more requires one saved document and its dataset", ErrInvalidArgument)
	}
	if len(input.AdditionalSources) > 0 {
		if input.TargetDatasetID == "" || len(input.ReviewedRecords) > 0 {
			return PreparationRequest{}, fmt.Errorf("%w: grouped preparation requires a destination and a shared review", ErrInvalidArgument)
		}
		if input.MaxQuestions > 0 && input.MaxQuestions <= len(input.AdditionalSources) {
			return PreparationRequest{}, fmt.Errorf("%w: choose at least one record per document", ErrInvalidArgument)
		}
		if input.PreviewRecords == 0 {
			input.PreviewRecords = 3
		}
	}
	if (input.TargetDatasetID == "") != (input.BaseVersion == 0) || input.BaseVersion < 0 || input.TargetDatasetID != "" && !datasetstore.ValidID(input.TargetDatasetID) {
		return PreparationRequest{}, fmt.Errorf("%w: select a valid destination dataset and base version together", ErrInvalidArgument)
	}
	input.Model = strings.TrimSpace(input.Model)
	input.Instructions = strings.TrimSpace(input.Instructions)
	input.ReviewedRecords = slices.Clone(input.ReviewedRecords)
	if input.TimeLimitMinutes < 0 || input.TimeLimitMinutes > 1440 {
		return PreparationRequest{}, fmt.Errorf("%w: processing time must be between 1 and 1440 minutes when set", ErrInvalidArgument)
	}
	if input.Model == "" || utf8.RuneCountInString(input.Instructions) > 2000 {
		return PreparationRequest{}, fmt.Errorf("%w: invalid preparation model or instructions", ErrInvalidArgument)
	}
	switch input.Goal {
	case GoalQuestionAnswer, GoalClassification, GoalNumericPrediction, GoalTextGeneration:
	default:
		return PreparationRequest{}, fmt.Errorf("%w: unsupported preparation goal", ErrInvalidArgument)
	}
	if input.PreviewRecords < 0 || input.PreviewRecords > MaxPreviewRecords || len(input.ReviewedRecords) > MaxPreviewRecords {
		return PreparationRequest{}, fmt.Errorf("%w: preview and review counts must be between 0 and %d", ErrInvalidArgument, MaxPreviewRecords)
	}
	if input.MaxQuestions < 0 || input.MaxQuestions > 0 && len(input.ReviewedRecords) > input.MaxQuestions {
		return PreparationRequest{}, fmt.Errorf("%w: max_questions must be nonnegative and include all reviewed records", ErrInvalidArgument)
	}
	if err := training.ValidateReviewedRecords(input.ReviewedRecords); err != nil {
		return PreparationRequest{}, fmt.Errorf("%w: reviewed records: %s", ErrInvalidArgument, err)
	}
	data, err := json.Marshal(input)
	if err != nil {
		return PreparationRequest{}, err
	}
	if len(data) > 64<<10 {
		return PreparationRequest{}, fmt.Errorf("%w: preparation input exceeds 64 KiB", ErrInvalidArgument)
	}
	_, err = input.Sources(ctx, store)
	if err != nil {
		return PreparationRequest{}, err
	}
	return input, nil
}

// Sources resolves the ordered upload list without trusting client file metadata.
func (input PreparationRequest) Sources(ctx context.Context, store *uploads.Store) ([]datasetstore.DocumentSource, error) {
	var sources []datasetstore.DocumentSource
	for _, item := range append([]Source{{DatasetID: input.DatasetID, PageStart: input.PageStart, PageEnd: input.PageEnd}}, input.AdditionalSources...) {
		if err := (providers.DocumentOptions{PageStart: item.PageStart, PageEnd: item.PageEnd}).Validate(); err != nil {
			return nil, err
		}
		var source uploads.File
		var err error
		if input.CachedSource != nil && input.ExtendDocumentID != "" && input.CachedSource.ID == item.DatasetID {
			source = *input.CachedSource
		} else {
			source, err = store.Get(ctx, item.DatasetID)
		}
		if errors.Is(err, uploads.ErrInvalidArgument) {
			return nil, fmt.Errorf("%w: source: %s", ErrInvalidArgument, err)
		}
		if err != nil {
			return nil, err
		}
		if source.Format == ".jsonl" {
			return nil, fmt.Errorf("%w: prepared JSONL does not need document preparation", ErrInvalidArgument)
		}
		if (item.PageStart != 0 || item.PageEnd != 0) && source.Format != ".pdf" {
			return nil, fmt.Errorf("%w: page ranges require a PDF", ErrInvalidArgument)
		}
		switch source.Format {
		case ".pdf", ".docx", ".md", ".txt":
		default:
			return nil, fmt.Errorf("%w: unsupported document format %q", ErrInvalidArgument, source.Format)
		}
		for _, previous := range sources {
			if previous.Source.ID == source.ID || previous.Source.SHA256 == source.SHA256 && previous.PageStart == item.PageStart && previous.PageEnd == item.PageEnd {
				return nil, datasetstore.ErrDocumentExists
			}
		}
		sources = append(sources, datasetstore.DocumentSource{Source: source, PageStart: item.PageStart, PageEnd: item.PageEnd})
	}
	return sources, nil
}
