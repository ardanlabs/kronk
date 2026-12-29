package generate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/internal/checkpoint"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
	"go.temporal.io/sdk/temporal"
)

// Three durable request reservations per pending source batch, across activity runs.
const maxRequestAttempts uint32 = 3

// Step generates examples and held-out questions with durable batch checkpoints.
type Step struct {
	// Verify checks pending records so full preparation and Preview replace
	// rejected candidates before counting them toward their record limits.
	Verify func(context.Context, preparation.StepContext, *checkpoint.State) error
}

// Name identifies the generation step within the preparation stage.
func (Step) Name() string { return "generate" }

// Replenish runs at most one extra source pass after publication overlap. A
// retry uses the pinned dataset and existing cursor; it never grants a new pass.
func (s Step) Replenish(ctx context.Context, input preparation.StepContext, existing []training.Record) error {
	state, _, err := checkpoint.Load(ctx, input, false)
	if err != nil {
		return err
	}
	if s.Verify == nil || input.Preparation.Input.Kind != preparation.PreparationFull || input.Preparation.Input.Request.MaxQuestions < 1 {
		return fmt.Errorf("%w: replenishment requires bounded full preparation and verification", preparation.ErrInvalidArgument)
	}
	if state.Replenishment == nil {
		if !state.Generated || state.Verified != len(state.Records) {
			return fmt.Errorf("publication replenishment requires completed verification")
		}
		replacement := &checkpoint.Replenishment{DatasetRecords: slices.Clone(existing)}
		for _, r := range state.Records {
			switch {
			case r.ValidationPrompt:
				replacement.ValidationQuestions++
			case r.IndependentPrompt:
				replacement.TestQuestions++
			default:
				replacement.TrainingRecords++
			}
		}
		state.Replenishment = replacement
		state.Generated = false
		state.Next = 0
		state.EvaluationNext = 0
		state.GenerationRound++
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return err
		}
	}
	if state.Generated {
		return nil
	}
	_, err = s.Execute(ctx, input)
	return err
}

// Execute resumes generation without repeating committed batches. It never
// publishes a dataset; the verify step owns publication.
func (s Step) Execute(ctx context.Context, input preparation.StepContext) (tmprl.StepResult[preparation.Artifacts], error) {
	state, _, err := checkpoint.Load(ctx, input, false)
	if err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	p := input.Preparation
	if state.Replenishment != nil {
		resources := *p
		resources.DatasetRecords = state.Replenishment.DatasetRecords
		p = &resources
		input.Preparation = p
	}
	limit := p.Input.Request.MaxQuestions
	if p.Input.Kind == preparation.PreparationPreview {
		limit = p.Input.Request.PreviewRecords
	}
	if p.Completer == nil {
		return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: preparation completer is required", preparation.ErrInvalidArgument)
	}
	if input.Review != nil && state.ReviewID == "" {
		if input.ReviewID == "" || len(input.Review.Records) == 0 || len(input.Review.Records) > preparation.MaxPreviewRecords || len(state.Records) != 0 || state.Next != 0 || state.Generated {
			return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: review must precede full generation", preparation.ErrInvalidArgument)
		}
		if err := training.ValidateReviewedRecords(input.Review.Records); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: %s", preparation.ErrInvalidArgument, err)
		}
		if limit > 0 && len(input.Review.Records) > limit {
			return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: reviewed examples exceed max_questions", preparation.ErrInvalidArgument)
		}
		for _, r := range input.Review.Records {
			if r.UserApproved == p.Input.Request.SkipReview || !slices.ContainsFunc(state.Units, func(u preparation.SourceUnit) bool {
				return cmp.Or(u.SourceDocument, p.Source.ID) == r.SourceDocument && u.Evidence == r.Evidence
			}) {
				return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: reviewed example must belong to the extracted passages", preparation.ErrInvalidArgument)
			}
			if err := ValidateRecord(p.Input.Request.Goal, r); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: %s", preparation.ErrInvalidArgument, err)
			}
		}
		state.Records = slices.Clone(input.Review.Records)
		state.ReviewID, state.ReviewedCount = input.ReviewID, len(state.Records)
		if p.Input.Request.SkipReview {
			if input.Artifacts.Preview == nil || !slices.Equal(state.Records, input.Artifacts.Preview.Preview) {
				return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("%w: automatic preview changed", preparation.ErrInvalidArgument)
			}
			state.Verified = len(state.Records)
		}
		// Save the order with the review so a resume never reshuffles passages.
		if len(p.AdditionalSources) == 0 {
			state.Units = MidpointUnits(state.Units, limit-state.ReviewedCount)
		} else {
			// Continue the rotation with the first passage outside the review.
			n := min(state.ReviewedCount, len(state.Units))
			state.Units = slices.Concat(state.Units[n:], state.Units[:n])
		}

		// Reviewed examples count toward the requested records.
		if input.Artifacts.Preview != nil {
			state.Result.ProcessingTime += input.Artifacts.Preview.ProcessingTime
			state.Result.PromptTokens += input.Artifacts.Preview.PromptTokens
			state.Result.CompletionTokens += input.Artifacts.Preview.CompletionTokens
		}
		if err := ctx.Err(); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}
	// Keep the sampled order within each group. Previously used passages can
	// still contribute when the unused ones run out. Never move a pending batch.
	extending := p.Input.Request.ExtendDocumentID != ""
	if extending && state.Next == 0 && state.GenerationRound == 0 && len(state.GenerationDecisions) == 0 {
		used := make(map[string]int)
		for _, records := range [][]training.Record{p.DatasetRecords, state.Records} {
			for _, record := range records {
				used[record.Evidence] = 1
			}
		}
		slices.SortStableFunc(state.Units, func(a, b preparation.SourceUnit) int {
			return used[a.Evidence] - used[b.Evidence]
		})
	}
	retained := func() []training.Record {
		if state.Replenishment != nil {
			return training.ContributionRecords(p.DatasetRecords, state.Records)
		}
		return state.Records
	}
	count := func() int {
		return training.TrainingRecordCount(retained())
	}
	evaluationPhase := false
	report := func(progress tmprl.Progress) {
		// Resume directly into evaluation without briefly showing training again.
		if !evaluationPhase && state.EvaluationNext > 0 {
			return
		}
		if !evaluationPhase && limit > 0 {
			// Preview and capped training count verified records, not passages.
			// Accepted previews count toward training; evaluation is separate.
			records := state.Records
			if s.Verify != nil {
				records = records[:min(len(records), max(state.Verified, state.ReviewedCount))]
			}
			if state.Replenishment != nil {
				records = training.ContributionRecords(p.DatasetRecords, records)
			}
			progress.Completed, progress.Total = training.TrainingRecordCount(records), limit
		}
		if input.Publish != nil {
			input.Publish(progress)
		}
	}
	// The dataset's base version decides which evaluation questions it still
	// needs. Datasets without fact identities cannot hold evaluation questions.
	var base []training.Record
	baseKeys := make(map[string]bool)
	baseValidation, baseTest := 0, 0
	for _, r := range p.DatasetRecords {
		baseKeys[training.Key(r.Prompt)] = true
		switch {
		case r.ValidationPrompt:
			baseValidation++
		case r.IndependentPrompt:
			baseTest++
		default:
			base = append(base, r)
		}
	}
	evaluate := p.Input.Kind == preparation.PreparationFull && p.Input.Request.Goal == preparation.GoalQuestionAnswer && !slices.ContainsFunc(p.DatasetRecords, func(r training.Record) bool { return r.FactID == "" })
	// Evaluation questions are additional to this run's training target.
	target := limit
	if state.Replenishment != nil {
		target = state.Replenishment.TrainingRecords
	}
	// verifyAll verifies pending records so rejected ones are replaced while
	// passages or evaluation candidates remain.
	verifyAll := func() error {
		for s.Verify != nil && state.Verified < len(state.Records) {
			if err := checkpoint.SafePoint(ctx, input); err != nil {
				return err
			}
			if err := s.Verify(ctx, input, &state); err != nil {
				return err
			}
		}
		return nil
	}
	commitBatch := func(end int) error {
		// Take one example from each passage before revisiting any passage.
		if p.Input.Kind == preparation.PreparationPreview {
			for round := range target {
				for _, decision := range state.GenerationDecisions {
					if round < len(decision.Records) && len(state.Records) < target {
						state.Records = append(state.Records, decision.Records[round])
					}
				}
			}
		}
		var batch []training.Record
		for _, decision := range state.GenerationDecisions {
			if p.Input.Kind == preparation.PreparationFull {
				batch = append(batch, decision.Records...)
			}
			switch {
			case !decision.Complete:
				reason := fmt.Sprintf("generation failed after %d batch requests; valid candidates retained: %s", state.GenerationAttempts, decision.Reason)
				state.Result.Exclusions = append(state.Result.Exclusions, preparation.SourceExclusion{Reference: decision.Reference, Reason: reason})
				state.Result.Warnings = append(state.Result.Warnings, "Incomplete source coverage: "+decision.Reference+": "+reason)
			case decision.Reason == "model abstained: no_supported_example":
				state.Result.Exclusions = append(state.Result.Exclusions, preparation.SourceExclusion{Reference: decision.Reference, Reason: decision.Reason})
			}
		}
		if limit > 0 && p.Input.Request.Goal == preparation.GoalQuestionAnswer {
			// Spend capped capacity on new answer identities before additional
			// wordings of an answer already represented in this run or batch.
			seen := make(map[string]bool)
			for _, record := range state.Records {
				seen[record.FactID] = true
			}
			var fresh, variants []training.Record
			for _, record := range batch {
				if seen[record.FactID] {
					variants = append(variants, record)
					continue
				}
				fresh = append(fresh, record)
				seen[record.FactID] = true
			}
			batch = append(fresh, variants...)
		}
		if target > 0 {
			batch = batch[:min(len(batch), max(0, target-count()))]
		}
		state.Records = append(state.Records, batch...)
		state.Next = end
		state.GenerationAttempts = 0
		state.GenerationRejections, state.GenerationRejectedPrompt, state.GenerationRejectionReason, state.GenerationLastRejected = 0, "", "", false
		state.GenerationDecisions = nil
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return err
		}
		if limit > 0 {
			if err := verifyAll(); err != nil {
				return err
			}
		}
		if target > 0 && count() >= target {
			// Verified records count toward the limit; rejected ones are replaced.
			if err := verifyAll(); err != nil {
				return err
			}
			if count() >= target {
				state.Next = len(state.Units)
				if p.Input.Kind == preparation.PreparationFull && state.Replenishment == nil {
					state.Result.Warnings = append(state.Result.Warnings, "Record limit reached; the remaining passages were not used")
				}
				if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
					return err
				}
			}
		}
		report(tmprl.Progress{Completed: state.Next, Total: len(state.Units), Message: "Generated batch saved; verification still required"})
		return nil
	}
	report(tmprl.Progress{Completed: state.Next, Total: len(state.Units), Message: "Generating training examples"})
	timed := p.Budget != nil && p.Input.Kind == preparation.PreparationFull && state.Replenishment == nil
	for !state.Generated {
		if err := checkpoint.SafePoint(ctx, input); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		// Verify the review and every completed batch before accepting Finish,
		// even without a record goal. Never abandon an in-flight reservation.
		if timed && len(state.GenerationDecisions) == 0 && state.EvaluationNext == 0 {
			if err := verifyAll(); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			b := p.Budget
			if !b.CanFinish && (target == 0 || count() < target) {
				added := training.TrainingRecordCount(training.ContributionRecords(p.DatasetRecords, state.Records))
				if added > 0 && len(base)+added >= training.MinimumTrainingRecords {
					b.CanFinish = true
					if err := b.Save(); err != nil {
						return tmprl.StepResult[preparation.Artifacts]{}, err
					}
				}
			}
			if err := b.CheckFinish(); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			if b.CanFinish && b.FinishRequested {
				state.Next = len(state.Units)
				if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, err
				}
				break
			}
		}
		if state.Next == len(state.Units) {
			if err := verifyAll(); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			if state.Replenishment != nil || target == 0 || count() >= target || len(state.Units) == 0 || state.EvaluationNext > 0 {
				break
			}
			// Preview retries verified rejections, not explicit source omissions.
			if p.Input.Kind == preparation.PreparationPreview && !slices.ContainsFunc(state.Result.Exclusions, func(exclusion preparation.SourceExclusion) bool {
				return strings.HasPrefix(exclusion.Reason, "verification rejected example ")
			}) {
				break
			}
			state.GenerationStalls++
			if count() > state.GenerationRoundStart {
				state.GenerationStalls = 0
			}
			if state.GenerationStalls >= 3 {
				state.Result.Warnings = append(state.Result.Warnings, fmt.Sprintf("Requested %d records; generation stopped after three passes without additional verified records", limit))
				break
			}
			state.GenerationRound++
			state.GenerationRoundStart = count()
			state.Next = 0
			if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			report(tmprl.Progress{Completed: count(), Total: limit, Message: "Generating additional training records to reach the requested count"})
		}
		if target > 0 && count() >= target {
			if err := commitBatch(state.Next); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			continue
		}
		batchSize := 5
		if target > 0 {
			batchSize = min(batchSize, target-count())
		}
		// A resumed request keeps its original passage boundaries.
		if len(state.GenerationDecisions) > 0 {
			batchSize = len(state.GenerationDecisions)
		}
		end := min(state.Next+batchSize, len(state.Units))
		if len(state.GenerationDecisions) == 0 {
			for _, unit := range state.Units[state.Next:end] {
				state.GenerationDecisions = append(state.GenerationDecisions, checkpoint.GenerationDecision{Reference: unit.Reference})
			}
		}
		var pending []preparation.SourceUnit
		var positions []int
		previous := slices.Clone(state.Records)
		if state.Replenishment != nil || extending {
			prompts := make(map[string]bool, len(previous))
			for _, r := range previous {
				prompts[training.Key(r.Prompt)] = true
			}
			for _, r := range p.DatasetRecords {
				if !prompts[training.Key(r.Prompt)] {
					previous = append(previous, r)
				}
			}
		}
		priorCount := len(previous)
		var feedback strings.Builder
		feedback.WriteString(state.GenerationRejectionReason)
		if state.GenerationRejectedPrompt != "" {
			feedback.WriteString(" The previous batch contained this rejected duplicate prompt: ")
			feedback.WriteString(strconv.Quote(state.GenerationRejectedPrompt))
		}
		for i, decision := range state.GenerationDecisions {
			for _, record := range decision.Records {
				if err := ValidateRecord(p.Input.Request.Goal, record); err != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, fmt.Errorf("invalid staged candidate: %w", err)
				}
				previous = append(previous, record)
			}
			if decision.Complete {
				continue
			}
			unit := state.Units[state.Next+i]
			if state.Replenishment != nil {
				unit.Targets = slices.DeleteFunc(slices.Clone(unit.Targets), func(target string) bool {
					return slices.ContainsFunc(state.Records[:state.Verified], func(r training.Record) bool {
						return !r.ValidationPrompt && !r.IndependentPrompt &&
							r.Evidence == unit.Evidence &&
							training.Normalized(r.Target) == training.Normalized(target)
					})
				})
				if len(unit.Targets) == 0 {
					state.GenerationDecisions[i].Complete = true
					state.GenerationDecisions[i].Reason = ""
					continue
				}
			}
			pending = append(pending, unit)
			positions = append(positions, i)
			if decision.Reason != "" {
				feedback.WriteString(fmt.Sprintf("\nSource %s: %s", decision.Reference, decision.Reason))
			}
			// Verification exclusions survive batch commits and checkpoint resumes.
			// Supply only the latest rejection for this pending passage.
			for _, exclusion := range slices.Backward(state.Result.Exclusions) {
				if exclusion.Reference != decision.Reference || !strings.HasPrefix(exclusion.Reason, "verification rejected example ") {
					continue
				}
				var repair string
				switch {
				case strings.HasSuffix(exclusion.Reason, ": grounding"):
					repair = "Recheck the entire evidence, including headings, negation, conditions and named referents. Ask only what the quoted answer fully supports."
				case strings.HasSuffix(exclusion.Reason, ": task_quality"):
					repair = "Write a useful standalone prompt for the requested goal. Request the answer without disclosing it or relying on unseen context."
				case strings.HasSuffix(exclusion.Reason, ": user_requirements"):
					repair = "Follow the requested topic and explicit guidance using only supported evidence; do not invent facts to satisfy guidance."
				default:
					continue
				}
				fmt.Fprintf(&feedback, "\nEVIDENCE %d prior %s. %s", len(pending), exclusion.Reason, repair)
				break
			}
		}
		if limit > 0 && p.Input.Kind == preparation.PreparationFull {
			needed := max(0, target-count()-(len(previous)-priorCount))
			switch {
			case state.Replenishment != nil:
				fmt.Fprintf(&feedback, "\nReplace only the %d missing training records. Return at most %d new examples across all evidence blocks in this request, using supported facts. Do not add alternate wordings of saved examples merely to fill the count. Do not repeat saved prompts or invent facts.", needed, needed)
			default:
				fmt.Fprintf(&feedback, "\nGenerate toward the requested %d verified training records. Evaluation questions are generated separately. %d more training records are needed. Return up to three NEW questions per passage on this request. Prefer unused supported facts; different standalone questions about a saved fact are also allowed. Do not repeat saved prompts or invent facts.", limit, needed)
			}
		}
		if len(pending) == 0 {
			if err := commitBatch(end); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			continue
		}
		if state.GenerationAttempts >= maxRequestAttempts {
			// Only a last reply that failed validation excludes the unresolved
			// passages. An interrupted request has an unknown outcome and stops the run.
			if !state.GenerationLastRejected {
				var references []string
				for _, unit := range pending {
					references = append(references, unit.Reference)
				}
				return tmprl.StepResult[preparation.Artifacts]{}, temporal.NewNonRetryableApplicationError(fmt.Sprintf("generation request budget exhausted at source index %d after a request with an unknown outcome; unresolved sources: %s; provisional candidates preserved", state.Next, strings.Join(references, ", ")), "preparation-request-budget-exhausted", nil)
			}
			// Passages that already resolved, and candidates already staged, are kept.
			for _, i := range positions {
				state.GenerationDecisions[i].Reason = "invalid model reply: " + state.GenerationRejectionReason
			}
			if err := commitBatch(end); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			continue
		}
		lastRejected := state.GenerationLastRejected
		state.GenerationAttempts++
		state.GenerationLastRejected = false
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		model := preparation.TimedCompleter{ModelCompleter: p.Completer, Result: &state.Result, Budget: p.Budget}
		outcome, usage, err := Run(ctx, model, p.Input, pending, previous, uint32(state.GenerationRound)*maxRequestAttempts+state.GenerationAttempts-1, feedback.String())
		if errors.Is(err, preparation.ErrTimeLimit) {
			// A known deadline did not produce a reply. Restore the same
			// reservation and correction feedback for Add time.
			state.GenerationAttempts--
			state.GenerationLastRejected = lastRejected
			if state.GenerationAttempts == 0 {
				state.GenerationDecisions = nil
			}
			if saveErr := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); saveErr != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, saveErr
			}
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		if canceled := ctx.Err(); canceled != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, canceled
		}
		state.Result.PromptTokens += usage.PromptTokens
		state.Result.CompletionTokens += usage.CompletionTokens
		if err != nil {
			if rejected, ok := errors.AsType[*rejectedCompletion](err); ok {
				state.GenerationRejections++
				state.GenerationRejectionReason = rejected.reason
				state.GenerationRejectedPrompt = ""
				state.GenerationLastRejected = true
				if saveErr := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); saveErr != nil {
					return tmprl.StepResult[preparation.Artifacts]{}, saveErr
				}
				continue // Local correction; does not spend a Temporal retry.
			}
			if saveErr := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); saveErr != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, saveErr
			}
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		state.GenerationRejectionReason, state.GenerationRejectedPrompt = "", outcome.RejectedPrompt
		unresolved := false
		for i, decision := range outcome.Decisions {
			for j := range decision.Records {
				decision.Records[j].SourceDocument = cmp.Or(pending[i].SourceDocument, p.Source.ID)
			}
			if !decision.Complete {
				unresolved = true
			}
			decision.Records = append(state.GenerationDecisions[positions[i]].Records, decision.Records...)
			state.GenerationDecisions[positions[i]] = decision
		}
		candidates := count()
		for _, decision := range state.GenerationDecisions {
			candidates += len(decision.Records)
		}
		// The envelope was validated and these candidates passed grounding and
		// integrity checks. Unneeded candidates must not block a capped run.
		if target > 0 && candidates >= target {
			if err := commitBatch(end); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			continue
		}
		// Only a validated final response can resolve individual source failures.
		// Unknown/interrupted requests and malformed envelopes retain the fatal gate.
		if unresolved && state.GenerationAttempts == maxRequestAttempts {
			if err := commitBatch(end); err != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			continue
		}
		if unresolved {
			state.GenerationRejections++
			state.GenerationRejectionReason = "repair only the unresolved source units; saved candidates must not be repeated"
		} else if state.GenerationRejections > 0 {
			state.GenerationRejectionReason = "all batch candidates staged; commit pending"
		}
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}
	if len(state.Records) == 0 {
		// Committed exclusions preserve exhausted generation attempts on replay.
		// Distinguish rejected replies from a valid model-selected abstention.
		if slices.ContainsFunc(state.Result.Exclusions, func(exclusion preparation.SourceExclusion) bool {
			return strings.HasPrefix(exclusion.Reason, "generation failed after ")
		}) {
			return tmprl.StepResult[preparation.Artifacts]{}, temporal.NewNonRetryableApplicationError("generation request budget exhausted without valid examples; rejected model replies are recorded in the preparation checkpoint", "preparation-request-budget-exhausted", nil)
		}
		if slices.ContainsFunc(state.Result.Exclusions, func(exclusion preparation.SourceExclusion) bool {
			return strings.HasPrefix(exclusion.Reason, "verification rejected example ")
		}) {
			return tmprl.StepResult[preparation.Artifacts]{}, temporal.NewNonRetryableApplicationError("no generated records passed verification; rejections are saved in the preparation checkpoint", "preparation-no-verified-examples", nil)
		}
		return tmprl.StepResult[preparation.Artifacts]{}, temporal.NewNonRetryableApplicationError("no supported examples were generated; source exclusions are saved in the preparation checkpoint", "preparation-no-examples", nil)
	}
	if err := verifyAll(); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	if timed && p.Budget.CanFinish {
		p.Budget.CanFinish = false
		if err := p.Budget.Save(); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}
	// Evaluation questions reword training records from any document in the
	// dataset: validation questions first, then test questions. Different records
	// may share a fact. A rejected question is replaced from the next record.
	facts := slices.DeleteFunc(slices.Clone(retained()), func(r training.Record) bool {
		return r.ValidationPrompt || r.IndependentPrompt || baseKeys[training.Key(r.Prompt)]
	})
	total := len(facts) + len(base)
	needValidation, needTest := 0, 0
	switch {
	case state.Replenishment != nil:
		needValidation, needTest = state.Replenishment.ValidationQuestions, state.Replenishment.TestQuestions
	case evaluate && total >= training.MinimumTrainingRecords:
		validation, test := training.EvaluationNeeds(total)
		needValidation, needTest = max(0, validation-baseValidation), max(0, test-baseTest)
	}
	// Never reinterpret a saved cursor or its pending duplicate correction.
	if !state.Generated && state.EvaluationNext == 0 && state.EvaluationRejections == 0 && evaluate && total >= training.MinimumTrainingRecords {
		state.CoveragePlan = true
	}
	var validationFacts, testFacts []training.Record
	if state.CoveragePlan {
		validationFacts, testFacts, needValidation, needTest = evaluationPlan(base, facts, needValidation, needTest, baseTest)
	} else {
		validationFacts = append(facts, base...)
		testFacts = validationFacts
	}
	asked := func() (validation, test int) {
		for _, r := range retained() {
			switch {
			case r.ValidationPrompt:
				validation++
			case r.IndependentPrompt:
				test++
			}
		}
		return validation, test
	}
	evaluationPhase = true
	type slot struct {
		fact       training.Record
		validation bool
	}
	var slots []slot
	for _, f := range validationFacts {
		slots = append(slots, slot{f, true})
	}
	for _, f := range testFacts {
		slots = append(slots, slot{f, false})
	}
	if needValidation+needTest > 0 {
		validation, test := asked()
		report(tmprl.Progress{Completed: validation + test, Total: needValidation + needTest, Message: "Generating evaluation questions"})
	}
	for !state.Generated && state.EvaluationNext < len(slots) {
		validation, test := asked()
		if validation >= needValidation && test >= needTest {
			break
		}
		next := slots[state.EvaluationNext]
		if next.validation && validation >= needValidation || !next.validation && test >= needTest {
			state.EvaluationNext++
			continue
		}
		if err := checkpoint.SafePoint(ctx, input); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		// A run record that repeats a dataset question is skipped when saved.
		previous := append(slices.Clone(p.DatasetRecords), slices.DeleteFunc(slices.Clone(state.Records), func(r training.Record) bool { return baseKeys[training.Key(r.Prompt)] })...)
		model := preparation.TimedCompleter{ModelCompleter: p.Completer, Result: &state.Result, Evaluation: true, Budget: p.Budget}
		r, usage, err := EvaluationRecord(ctx, model, p.Input.Request, next.fact, previous, state.EvaluationRejections, state.EvaluationRejectedPrompt)
		if canceled := ctx.Err(); canceled != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, canceled
		}
		if err != nil {
			duplicate, ok := errors.AsType[*duplicateQuestion](err)
			if !ok {
				return tmprl.StepResult[preparation.Artifacts]{}, err
			}
			state.EvaluationRejections++
			state.EvaluationRejectedPrompt = duplicate.prompt
			state.Result.PromptTokens += usage.PromptTokens
			state.Result.CompletionTokens += usage.CompletionTokens
			// Try a different wording up to three times for this record.
			// If every attempt repeats an existing question, move on.
			if state.EvaluationRejections >= 3 {
				state.EvaluationNext++
				state.EvaluationRejections = 0
				state.EvaluationRejectedPrompt = ""
			}
			if saveErr := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); saveErr != nil {
				return tmprl.StepResult[preparation.Artifacts]{}, saveErr
			}
			continue
		}
		r.SourceDocument = p.Source.ID
		if slices.ContainsFunc(p.Input.Request.AdditionalSources, func(src preparation.Source) bool { return src.DatasetID == next.fact.SourceDocument }) {
			r.SourceDocument = next.fact.SourceDocument
		}
		r.UserApproved = false
		r.ValidationPrompt = next.validation
		r.IndependentPrompt = !next.validation
		state.Records = append(state.Records, r)
		state.Result.PromptTokens += usage.PromptTokens
		state.Result.CompletionTokens += usage.CompletionTokens
		state.EvaluationNext++
		state.EvaluationRejections, state.EvaluationRejectedPrompt = 0, ""
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		if err := verifyAll(); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
		validation, test = asked()
		report(tmprl.Progress{Completed: validation + test, Total: needValidation + needTest, Message: "Generating evaluation questions"})
	}
	if !state.Generated {
		if validation, test := asked(); validation < needValidation || test < needTest {
			state.Result.Warnings = append(state.Result.Warnings, fmt.Sprintf("Evaluation incomplete: %d of %d validation questions and %d of %d test questions passed verification; training remains available with at least %d training records", validation, needValidation, test, needTest, training.MinimumTrainingRecords))
		}
		state.Generated = true
		if err := tmprl.WriteJSON(input.Workspace, checkpoint.File, state); err != nil {
			return tmprl.StepResult[preparation.Artifacts]{}, err
		}
	}
	if limit > 0 && p.Input.Kind == preparation.PreparationFull {
		validation, test := asked()
		report(tmprl.Progress{Completed: validation + test, Total: needValidation + needTest, Message: "Evaluation generation complete"})
	}
	if err := checkpoint.SafePoint(ctx, input); err != nil {
		return tmprl.StepResult[preparation.Artifacts]{}, err
	}
	return tmprl.StepResult[preparation.Artifacts]{Artifacts: input.Artifacts}, nil
}

// MidpointUnits starts at the middle of each region and visits one passage
// per region each round, keeping every passage available for replacements.
func MidpointUnits(units []preparation.SourceUnit, remaining int) []preparation.SourceUnit {
	if remaining <= 0 || remaining >= len(units) {
		return units
	}

	ordered := make([]preparation.SourceUnit, 0, len(units))
	for offset := 0; len(ordered) < len(units); offset++ {
		for i := range remaining {
			start := i * len(units) / remaining
			end := (i + 1) * len(units) / remaining
			size := end - start
			if offset >= size {
				continue
			}
			index := start + (size/2+offset)%size
			ordered = append(ordered, units[index])
		}
	}
	return ordered
}
