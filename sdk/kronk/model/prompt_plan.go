package model

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"

	"github.com/hybridgroup/yzma/pkg/llama"
)

type promptUnit struct {
	token   llama.Token
	media   [sha256.Size]byte
	isMedia bool
}

type promptPlan struct {
	units      []promptUnit
	textTokens int
	mediaCount int
	mediaBytes [][]byte // Immutable payloads retained for collision-safe resident verification.
}

func buildPromptPlan(vocab llama.Vocab, prompt renderedPrompt, media [][]byte) (promptPlan, error) {
	// A token-v2 media plan is used as an immutable cache identity. An
	// automatically appended EOS is not safe at an append boundary: the EOS
	// belongs at the end of the old render, but must move when more text is
	// appended. Fall back to the authoritative mtmd rebuild path instead of
	// treating that old EOS as an immutable prefix token.
	if llama.VocabGetAddEOS(vocab) {
		return promptPlan{}, errors.New("prompt-plan: automatic EOS is not append-safe")
	}

	return buildPromptPlanTokens(prompt.text, prompt.mediaMarker, media, llama.VocabBOS(vocab), llama.VocabGetAddBOS(vocab), func(text string) []llama.Token {
		// mtmd tokenizes each marker-delimited text chunk independently.
		// Special tokens are added globally below, never once per chunk.
		return llama.Tokenize(vocab, text, false, true)
	})
}

func buildPromptPlanTokens(prompt, marker string, media [][]byte, bos llama.Token, addBOS bool, tokenize func(string) []llama.Token) (promptPlan, error) {
	segments := []string{prompt}
	if marker != "" {
		segments = strings.Split(prompt, marker)
	}
	if len(segments)-1 != len(media) {
		return promptPlan{}, errors.New("prompt-plan: marker/media count mismatch")
	}

	plan := promptPlan{mediaBytes: slices.Clone(media)}
	if addBOS {
		plan.units = append(plan.units, promptUnit{token: bos})
		plan.textTokens++
	}
	for i, segment := range segments {
		tokens := tokenize(segment)
		for _, token := range tokens {
			plan.units = append(plan.units, promptUnit{token: token})
		}
		plan.textTokens += len(tokens)
		if i < len(media) {
			plan.units = append(plan.units, promptUnit{media: sha256.Sum256(media[i]), isMedia: true})
			plan.mediaCount++
		}
	}

	return plan, nil
}

func (p promptPlan) hasPrefix(prefix promptPlan) bool {
	if len(prefix.units) > len(p.units) || !slices.Equal(p.units[:len(prefix.units)], prefix.units) || len(prefix.mediaBytes) > len(p.mediaBytes) {
		return false
	}
	return slices.EqualFunc(p.mediaBytes[:len(prefix.mediaBytes)], prefix.mediaBytes, bytes.Equal)
}

func (p promptPlan) hasTextPrefix(tokens []llama.Token) bool {
	if len(tokens) > len(p.units) {
		return false
	}
	for i, token := range tokens {
		if p.units[i].isMedia || p.units[i].token != token {
			return false
		}
	}
	return true
}

func (p promptPlan) equal(other promptPlan) bool {
	return len(p.units) == len(other.units) && p.hasPrefix(other)
}

func (p promptPlan) textTail(prefix promptPlan) ([]llama.Token, bool) {
	if !p.hasPrefix(prefix) {
		return nil, false
	}
	tokens := make([]llama.Token, 0, len(p.units)-len(prefix.units))
	for _, unit := range p.units[len(prefix.units):] {
		if unit.isMedia {
			return nil, false
		}
		tokens = append(tokens, unit.token)
	}
	return tokens, true
}
