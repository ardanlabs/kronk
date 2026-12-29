package training

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
)

// Evaluation sizing: a dataset holds back test questions for 5% of its training
// records, between MinimumTestQuestions and MaximumTestQuestions, and half as many
// validation questions, at least MinimumValidationQuestions.
const (
	MinimumTrainingRecords     = 20
	MinimumTestQuestions       = 16
	MaximumTestQuestions       = 128
	MinimumValidationQuestions = 8
)

// EvaluationNeeds returns the validation and test questions a dataset with the
// given number of training records needs.
func EvaluationNeeds(trainingRecords int) (validation, test int) {
	test = min(max(trainingRecords*5/100, MinimumTestQuestions), MaximumTestQuestions)
	return max(MinimumValidationQuestions, test/2), test
}

// TrainingReadiness checks whether records can be split for training without
// performing training. Explicit fact-mode evaluation rows stay separate;
// unflagged exact-answer records are split by evidence without sharing source
// groups across splits.
func TrainingReadiness(records []Record) error {
	_, err := Split(records)
	return err
}

// Split preserves explicit split assignments, including partial evaluation.
// Unflagged datasets use fixed-seed allocation where possible, or train without
// evaluation with at least MinimumTrainingRecords.
func Split(records []Record) (TrainingDataset, error) {
	if err := ValidateRecords(records); err != nil {
		return TrainingDataset{}, err
	}
	if slices.ContainsFunc(records, func(r Record) bool { return r.ValidationPrompt || r.IndependentPrompt }) {
		var dataset TrainingDataset
		trained := make(map[string]bool)
		for _, r := range records {
			switch {
			case r.ValidationPrompt:
				dataset.Validation = append(dataset.Validation, r)
			case r.IndependentPrompt:
				dataset.Test = append(dataset.Test, r)
			default:
				dataset.Train = append(dataset.Train, r)
				trained[r.FactID] = true
			}
		}
		if len(dataset.Train) < MinimumTrainingRecords {
			return TrainingDataset{}, fmt.Errorf("training requires at least %d training records", MinimumTrainingRecords)
		}
		for _, r := range records {
			if (r.ValidationPrompt || r.IndependentPrompt) && !trained[r.FactID] {
				return TrainingDataset{}, fmt.Errorf("evaluation questions require retained training knowledge")
			}
		}
		// Saved versions accumulate independent questions across extensions.
		// Bound each run without ever moving an unused question into training.
		dataset.Validation = evaluationSample(dataset.Validation, MaximumTestQuestions/2)
		dataset.Test = evaluationSample(dataset.Test, MaximumTestQuestions)
		return dataset, nil
	}
	dataset, err := split(records)
	if err == nil {
		return dataset, nil
	}
	train := slices.DeleteFunc(slices.Clone(records), func(r Record) bool { return r.ValidationPrompt || r.IndependentPrompt })
	if len(train) < MinimumTrainingRecords {
		return TrainingDataset{}, err
	}
	return TrainingDataset{Train: train}, nil
}

// evaluationSample takes turns across sources, alternating their newest and
// oldest questions. Extensions append within a document, not necessarily at
// the end of the dataset. Keep both ends represented even for a single source.
func evaluationSample(rows []Record, limit int) []Record {
	if len(rows) <= limit {
		return rows
	}
	groups := make(map[string][]Record)
	var sources []string
	for _, r := range rows {
		if len(groups[r.SourceDocument]) == 0 {
			sources = append(sources, r.SourceDocument)
		}
		groups[r.SourceDocument] = append(groups[r.SourceDocument], r)
	}
	sample := make([]Record, 0, limit)
	for round := 0; len(sample) < limit; round++ {
		for _, source := range slices.Backward(sources) {
			group := groups[source]
			if round >= len(group) {
				continue
			}
			i := round / 2
			if round%2 == 0 {
				i = len(group) - 1 - i
			}
			sample = append(sample, group[i])
			if len(sample) == limit {
				break
			}
		}
	}
	return sample
}

// split allocates unflagged fact variants and non-fact examples without
// introducing source-group leakage.
func split(records []Record) (TrainingDataset, error) {
	if len(records) == 0 {
		return TrainingDataset{}, fmt.Errorf("empty dataset")
	}
	dataset := TrainingDataset{}
	validation, test := 10, 20
	if records[0].FactID != "" {
		groups := make(map[string][]Record)
		for _, r := range records {
			groups[r.FactID] = append(groups[r.FactID], r)
		}
		keys := make([]string, 0, len(groups))
		for key := range groups {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		if len(keys) < 30 {
			return TrainingDataset{}, fmt.Errorf("unflagged evaluation requires at least 30 independently testable facts")
		}
		for _, key := range keys {
			rows := groups[key]
			if len(rows) < 5 {
				return TrainingDataset{}, fmt.Errorf("unflagged facts require five question variants per fact")
			}
			for _, r := range rows {
				if r.UserApproved {
					dataset.Train = append(dataset.Train, r)
				}
			}
			rows = slices.DeleteFunc(rows, func(r Record) bool { return r.UserApproved })
			if len(rows) < 2 {
				return TrainingDataset{}, fmt.Errorf("unflagged facts require unapproved questions for validation and protected testing")
			}
			slices.SortFunc(rows, func(a, b Record) int { return compareTrainingOrder(Key(a.Prompt), Key(b.Prompt)) })
			dataset.Validation = append(dataset.Validation, rows[0])
			rows = rows[1:]
			dataset.Test = append(dataset.Test, rows[0])
			rows = rows[1:]
			dataset.Train = append(dataset.Train, rows...)
		}
	} else {
		groups := make(map[string][]Record)
		for _, r := range records {
			if len(strings.Fields(r.Target)) > 8 {
				return TrainingDataset{}, fmt.Errorf("generation datasets require fact identities and independent evaluation prompts")
			}
			key := Key(r.Evidence)
			groups[key] = append(groups[key], r)
		}
		keys := make([]string, 0, len(groups))
		for key := range groups {
			keys = append(keys, key)
		}
		slices.SortFunc(keys, compareTrainingOrder)
		for _, key := range keys {
			rows := groups[key]
			switch {
			case slices.ContainsFunc(rows, func(r Record) bool { return r.UserApproved }):
				dataset.Train = append(dataset.Train, rows...)
			case len(dataset.Test) < 20:
				dataset.Test = append(dataset.Test, rows...)
			case len(dataset.Validation) < 10:
				dataset.Validation = append(dataset.Validation, rows...)
			default:
				dataset.Train = append(dataset.Train, rows...)
			}
		}
	}
	if len(dataset.Train) < MinimumTrainingRecords || len(dataset.Validation) < validation || len(dataset.Test) < test {
		return TrainingDataset{}, fmt.Errorf("training splits require %d train, %d validation and %d protected test rows", MinimumTrainingRecords, validation, test)
	}
	return dataset, nil
}

func compareTrainingOrder(a, b string) int {
	ah, bh := sha256.Sum256([]byte("3407/"+a)), sha256.Sum256([]byte("3407/"+b))
	return slices.Compare(ah[:], bh[:])
}
