package decision

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// decisionD1Labels forms distinct single-token candidate groups. The caller
// supplies its choice-code convention beyond the shared A..Z range.
func decisionD1Labels(typ DecisionQuestionType, options []systemOneOption, choiceCode func(int) string, encode func(string) []llama.Token) ([]string, [][]llama.Token, error) {
	used := make(map[llama.Token]bool, len(options))
	takeToken := func(form string) (llama.Token, bool) {
		ids := encode(form)
		if len(ids) != 1 || used[ids[0]] {
			return 0, false
		}
		used[ids[0]] = true
		return ids[0], true
	}
	var labels []string
	var groups [][]llama.Token
	if typ != DecisionQuestionTypeChoice {
		for _, option := range options {
			forms := []string{option.name}
			if typ == DecisionQuestionTypeNoul {
				forms = []string{"no", "No", "NO"}
				if option.name == "true" {
					forms = []string{"yes", "Yes", "YES"}
				}
			}
			var group []llama.Token
			for _, form := range forms {
				if token, ok := takeToken(form); ok {
					group = append(group, token)
				}
			}
			if len(group) == 0 {
				return nil, nil, fmt.Errorf("%w: label %q has no distinct single token", ErrDecisionRequest, option.name)
			}
			labels = append(labels, option.name)
			groups = append(groups, group)
		}
		return labels, groups, nil
	}
	letters := true
	for _, option := range options {
		key := option.name
		letters = letters && len(key) == 1 && (key[0] >= 'a' && key[0] <= 'z' || key[0] >= 'A' && key[0] <= 'Z')
	}
	take := func(code string) bool {
		token, ok := takeToken(code)
		if !ok {
			return false
		}
		labels = append(labels, code)
		groups = append(groups, []llama.Token{token})
		return true
	}
	var pool []string
	for i, option := range options {
		var code string
		switch {
		case letters:
			code = option.name
		case len(options) <= 26:
			code = string(rune('A' + i))
		default:
			code = choiceCode(i)
		}
		if take(code) {
			continue
		}
		if pool == nil {
			pool = d1FallbackLabels()
		}
		idx := slices.IndexFunc(pool, take)
		if idx < 0 {
			return nil, nil, fmt.Errorf("%w: no single-token label left for %d options", ErrDecisionRequest, len(options))
		}
		// Rejected tokens cannot become available as the used set grows.
		pool = pool[idx+1:]
	}
	// Reserve every bare label before accepting optional space-prefixed forms.
	for i, label := range labels {
		if token, ok := takeToken(" " + label); ok {
			groups[i] = append(groups[i], token)
		}
	}
	return labels, groups, nil
}

func d1FallbackLabels() []string {
	pool := make([]string, 0, 26+100+26+200+26*26)
	for c := 'A'; c <= 'Z'; c++ {
		pool = append(pool, string(c))
	}
	for i := range 100 {
		pool = append(pool, fmt.Sprintf("%02d", i))
	}
	for c := 'a'; c <= 'z'; c++ {
		pool = append(pool, string(c))
	}
	for i := range 200 {
		pool = append(pool, "#"+strconv.Itoa(i))
	}
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			pool = append(pool, string([]rune{a, b}))
		}
	}
	return pool
}
