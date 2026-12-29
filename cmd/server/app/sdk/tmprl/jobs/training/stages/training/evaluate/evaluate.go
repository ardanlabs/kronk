// Package evaluate compares a trained candidate with the frozen base model
// against protected test answers and persists the acceptance decision.
package evaluate

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/tmprl/jobs/training/stages/training/train"
	"github.com/ardanlabs/kronk/cmd/server/foundation/tmprl"
)

// Run snapshots the candidate into the caller-owned scratch directory and
// writes the report to workspace. The caller owns both directory lifetimes.
// Publish, when not nil, receives answers given so far: the base model answers
// every test question, then the candidate does.
func Run(ctx context.Context, workspace *os.Root, trainer training.Trainer, job training.TrainingJob, publish func(tmprl.Progress)) (training.Artifacts, error) {
	file, err := workspace.Open("candidate.gguf")
	if err != nil {
		return training.Artifacts{}, err
	}
	defer file.Close()
	private, err := os.OpenRoot(job.Workdir)
	if err != nil {
		return training.Artifacts{}, err
	}
	defer private.Close()
	if err := train.CopyArtifact(ctx, private, "candidate.gguf", file); err != nil {
		return training.Artifacts{}, err
	}
	report := EvaluationReport{Total: len(job.Dataset.Test)}
	if job.CompareVersion > 0 {
		report.CompareVersion = job.CompareVersion
	}
	// A dataset without test questions trains without the comparison; a report
	// with no answers records that the adapter was not checked.
	if len(job.Dataset.Test) == 0 {
		report.Accepted = true
		if err := tmprl.WriteJSON(workspace, "evaluation.json", report); err != nil {
			return training.Artifacts{}, err
		}
		return training.Artifacts{Report: filepath.Join(workspace.Name(), "evaluation.json"), Accepted: true, NotCompared: true}, nil
	}
	total := 2 * len(job.Dataset.Test)
	answered := func(offset int) func(int) {
		if publish == nil {
			return nil
		}
		return func(n int) { publish(tmprl.Progress{Completed: offset + n, Total: total}) }
	}
	base, err := trainer.Predict(ctx, job, "", job.Dataset.Test, answered(0))
	if err != nil {
		return training.Artifacts{}, err
	}
	adapted, err := trainer.Predict(ctx, job, filepath.Join(job.Workdir, "candidate.gguf"), job.Dataset.Test, answered(len(job.Dataset.Test)))
	if err != nil {
		return training.Artifacts{}, err
	}
	if len(base) != len(job.Dataset.Test) || len(adapted) != len(base) {
		return training.Artifacts{}, training.InvalidOutput("evaluate")
	}
	empty := 0
	for i, record := range job.Dataset.Test {
		adapterPassed := passes(record.Prompt, adapted[i], record.Target)
		if report.CompareVersion > 0 && !job.PreviousFacts[record.FactID] {
			report.NewTotal++
			if adapterPassed {
				report.NewCorrect++
			}
		}
		report.Answers = append(report.Answers, EvaluationAnswer{Prompt: record.Prompt, Expected: record.Target, BaseAnswer: base[i], AdapterAnswer: adapted[i], AdapterPassed: new(adapterPassed)})
		if passes(record.Prompt, base[i], record.Target) {
			report.BaseCorrect++
		}
		if adapterPassed {
			report.AdapterCorrect++
		}
		if strings.TrimSpace(adapted[i]) == "" {
			empty++
		}
	}
	// The adapter is accepted when at least 70% of its answers pass, it passes at
	// least 5 points more of them than the base model, and none is empty.
	report.Checks = []AcceptanceCheck{
		{Code: "answer-score", Actual: report.AdapterCorrect, Required: (report.Total*7 + 9) / 10, Passed: report.AdapterCorrect*10 >= report.Total*7},
		{Code: "gain-over-base", Actual: report.AdapterCorrect - report.BaseCorrect, Required: (report.Total + 19) / 20, Passed: (report.AdapterCorrect-report.BaseCorrect)*20 >= report.Total},
		{Code: "empty-answers", Actual: empty, Required: 0, Passed: empty == 0},
		{Code: "test-questions", Actual: report.Total, Required: training.MinimumTestQuestions, Passed: report.Total >= training.MinimumTestQuestions},
	}
	report.Accepted = !slices.ContainsFunc(report.Checks, func(check AcceptanceCheck) bool { return !check.Passed })
	if err := tmprl.WriteJSON(workspace, "evaluation.json", report); err != nil {
		return training.Artifacts{}, err
	}
	return training.Artifacts{Report: filepath.Join(workspace.Name(), "evaluation.json"), Accepted: report.Accepted}, nil
}

// =============================================================================
// Answer scoring compares words, not exact sentences, so a reworded correct
// answer passes. Text is lowercased and split on spaces and punctuation;
// content words leave out a few stop words such as "the" and "of".

// passes reports whether answer gives target's answer to prompt. It passes when
// it covers at least 70% of target's content words with a word F1 of at least
// 0.6, or when it gives the answer without repeating the question. Neither
// route can override a conflicting fact or excessive repetition.
func passes(prompt, answer, target string) bool {
	expected, actual := answerTokens(target), answerTokens(answer)
	if repetition(actual) > repetition(expected)+.1 || conflictingValues(prompt, answer, target) {
		return false
	}
	expectedContent, actualContent := contentTokens(expected), contentTokens(actual)
	question := contentTokens(answerTokens(prompt))
	want := tokensNotIn(expectedContent, question)
	got := tokensNotIn(actualContent, question)
	shared := tokenOverlap(want, got)
	if len(want) > 0 && shared == 0 {
		return false
	}
	if shared < len(want) && shared < len(got) && asks(prompt, "who ", "whose ", " name", "which routine", "which function", "which method", "which call", "which host", "email", "url", "address", " called") {
		return false
	}
	// A table-of-contents entry can reach the overlap threshold from the
	// chapter and page alone, even when the title is incomplete.
	if asks(prompt, "chapter") && asks(prompt, "page") && shared < len(want) {
		return false
	}
	overlap := tokenOverlap(expected, actual)
	f1 := harmonicMean(fraction(overlap, len(actual)), fraction(overlap, len(expected)))
	if f1 >= .6 && fraction(tokenOverlap(expectedContent, actualContent), len(expectedContent)) >= .7 {
		return true
	}

	// A bare web or email address is complete when it is the only concrete
	// value requested. The value itself was checked before word scoring.
	if contactAddress.MatchString(strings.TrimSpace(answer)) {
		return true
	}

	// A short answer may omit the question's wording, not arbitrary parts
	// of the answer (for example, one of two authors).
	return len(got) > 0 && len(got) <= 3 && shared == len(got) && shared == len(want)
}

const addressPattern = `(?:https?://|www\.)\S+|[\w.+-]+@[\w.-]+\.[a-z]{2,}`

var contactAddress = regexp.MustCompile(`(?i)^(?:` + addressPattern + `)[.,;:!?]?$`)
var concreteAnswer = regexp.MustCompile(`(?i)` + addressPattern + `|\b\d+(?:\.\d+)?(?:[a-z]+\b|%|\b)`)

// Compare numbers and addresses independently of wording. A leading chapter
// number supplied by the question is optional, but must not double as the
// page number when both are the same.
func conflictingValues(prompt, answer, target string) bool {
	expected, actual := concreteValues(target), concreteValues(answer)
	if len(expected) == len(actual)+1 && len(expected) > 1 && asks(prompt, "chapter") && slices.Contains(concreteValues(prompt), expected[0]) &&
		strings.HasPrefix(strings.TrimSpace(target), expected[0]) && !strings.HasPrefix(strings.TrimSpace(answer), expected[0]) {
		expected = expected[1:]
	}
	return len(expected) != len(actual) || tokenOverlap(expected, actual) != len(expected)
}

func concreteValues(text string) []string {
	values := concreteAnswer.FindAllString(strings.ToLower(text), -1)
	for i, value := range values {
		values[i] = strings.TrimRight(value, ".,;:!?)]>")
	}
	return values
}

func asks(prompt string, phrases ...string) bool {
	prompt = strings.ToLower(prompt)
	return slices.ContainsFunc(phrases, func(phrase string) bool { return strings.Contains(prompt, phrase) })
}

func tokensNotIn(tokens, excluded []string) []string {
	return slices.DeleteFunc(slices.Clone(tokens), func(token string) bool { return slices.Contains(excluded, token) })
}

func answerTokens(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.Is(unicode.So, r) })
}

var stopWords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "as": true, "at": true,
	"be": true, "by": true, "for": true, "from": true, "in": true, "is": true,
	"it": true, "of": true, "on": true, "or": true, "that": true, "the": true,
	"this": true, "to": true, "was": true, "when": true, "which": true, "with": true,
}

func contentTokens(tokens []string) []string {
	return slices.DeleteFunc(slices.Clone(tokens), func(token string) bool { return stopWords[token] })
}

// tokenOverlap counts actual tokens found in expected, each expected token once.
func tokenOverlap(expected, actual []string) int {
	available := make(map[string]int, len(expected))
	for _, token := range expected {
		available[token]++
	}
	overlap := 0
	for _, token := range actual {
		if available[token] > 0 {
			overlap++
			available[token]--
		}
	}
	return overlap
}

// repetition is the share of word trigrams that repeat an earlier one.
func repetition(tokens []string) float64 {
	total := len(tokens) - 2
	if total <= 0 {
		return 0
	}
	seen := make(map[string]bool, total)
	repeated := 0
	for i := range total {
		gram := strings.Join(tokens[i:i+3], "\x00")
		if seen[gram] {
			repeated++
		}
		seen[gram] = true
	}
	return fraction(repeated, total)
}

func harmonicMean(left, right float64) float64 {
	if left+right == 0 {
		return 0
	}
	return 2 * left * right / (left + right)
}

func fraction(value, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(value) / float64(total)
}
