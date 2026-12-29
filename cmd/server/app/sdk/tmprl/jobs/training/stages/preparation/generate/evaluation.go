package generate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/preparation/internal/modeljson"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl/providers"
)

// duplicateQuestion carries correction feedback without exposing source content
// in activity errors or logs.
type duplicateQuestion struct{ prompt string }

func (*duplicateQuestion) Error() string { return "generated record repeats an existing prompt" }

// evaluationPlan puts one representative of each new fact ahead of variants,
// even when extending an existing document. A full base still gets a sample of
// the new knowledge (5% test, half that validation, rounded up). These samples
// count toward any shortfall rather than stacking on top of it.
func evaluationPlan(base, added []training.Record, validation, test, baseTest int) ([]training.Record, []training.Record, int, int) {
	seen := make(map[string]bool)
	for _, r := range base {
		seen[r.FactID] = true
	}
	var fresh, variants []training.Record
	for _, r := range added {
		if seen[r.FactID] {
			variants = append(variants, r)
			continue
		}
		fresh = append(fresh, r)
		seen[r.FactID] = true
	}

	// Bound replacements too: even a model rejecting every question must not
	// work through the entire accumulated dataset. Only use older knowledge
	// to fill an actual shortfall, never in place of a new-fact sample.
	candidates := func(missing, sample, limit int, includeOld bool) ([]training.Record, int) {
		want := missing
		if len(base) > 0 {
			want = max(want, min(limit, sample))
		}
		if missing == 0 {
			return fresh[:min(len(fresh), 3*want)], want
		}
		rows := make([]training.Record, 0, 3*want)
		older := base
		// Reserve an old test when the base has none and the new batch
		// could otherwise fill every slot on its own.
		if includeOld && len(base) > 0 && len(added) >= want && want > 1 {
			rows = append(rows, base[0])
			older = base[1:]
		}
		for _, group := range [][]training.Record{fresh, variants, older} {
			rows = append(rows, group[:min(len(group), cap(rows)-len(rows))]...)
		}
		return rows, want
	}
	validationRows, validation := candidates(validation, (len(fresh)+39)/40, training.MaximumTestQuestions/2, false)
	testRows, test := candidates(test, (len(fresh)+19)/20, training.MaximumTestQuestions, baseTest == 0)
	return validationRows, testRows, validation, test
}

// EvaluationRecord rephrases an existing question for a locked source fact.
// It requests one candidate, using the last rejected question for correction.
// The generation step handles bounded duplicate corrections; Temporal retries errors.
func EvaluationRecord(ctx context.Context, completer preparation.ModelCompleter, request preparation.PreparationRequest, fact training.Record, previous []training.Record, rejections uint32, rejectedPrompt string) (training.Record, providers.Completion, error) {
	var excluded strings.Builder
	for _, r := range previous {
		if r.FactID == fact.FactID {
			fmt.Fprintf(&excluded, "\nDo not repeat: %s", r.Prompt)
		}
	}
	prompt := fmt.Sprintf("Write a new standalone natural question ending in ? for independent evaluation. It must ask for exactly the locked target, without revealing it. Preserve the original question's requested information, entity, quantity, negation and conditions; a percentage question must still request a percentage, not just name its category. Return {\"record_1\":\"question\"}. Original question: %s\nEvidence: %s\nLocked target: %s\nGuidance: %s%s", fact.Prompt, fact.Evidence, fact.Target, request.Instructions, excluded.String())
	question := fact.Prompt
	if rejections > 0 {
		question = rejectedPrompt
	}
	example, err := json.Marshal(map[string]string{"record_1": question})
	if err != nil {
		return training.Record{}, providers.Completion{}, err
	}
	messages := []providers.Message{
		{Role: "system", Content: preparation.DefaultInstructions},
		{Role: "user", Content: prompt},
		{Role: "assistant", Content: string(example)},
		{Role: "user", Content: "That question is already in the dataset. Produce a genuinely different wording. Recast the grammatical construction rather than copying it. Use only the original evidence and locked target; the answer must not change. Do not include the answer in the question. Return only the replacement question in the required JSON schema."},
	}
	usage, err := completer.Complete(ctx, providers.CompletionRequest{Model: request.Model, Messages: messages, ResponseSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"record_1"}, "properties": map[string]any{"record_1": map[string]any{"type": "string"}}}, MaxTokens: 256, Seed: 3407 + rejections})
	if err != nil {
		return training.Record{}, usage, err
	}
	var response struct {
		Prompt string `json:"record_1"`
	}
	if err := modeljson.Decode(usage.Content, &response); err != nil {
		return training.Record{}, usage, err
	}
	fact.Prompt = strings.TrimSpace(response.Prompt)
	if err := ValidateRecord(request.Goal, fact); err != nil {
		return training.Record{}, usage, err
	}
	if slices.ContainsFunc(previous, func(r training.Record) bool { return training.Key(r.Prompt) == training.Key(fact.Prompt) }) {
		return training.Record{}, usage, &duplicateQuestion{prompt: fact.Prompt}
	}
	if err := training.ValidateRecords(append(slices.Clone(previous), fact)); err != nil {
		return training.Record{}, usage, err
	}
	return fact, usage, nil
}
