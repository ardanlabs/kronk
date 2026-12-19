package mtp

import "github.com/hybridgroup/yzma/pkg/llama"

// DraftInput contains the MTP-owned inputs for one autoregressive draft round.
// DecodeStep is deliberately limited to one llama decode operation; the token
// loop, hidden-state progression, and fixed-position policy live here.
type DraftInput struct {
	Token         llama.Token
	Position      llama.Pos
	Hidden        []float32
	Count         int
	FixedPosition bool
	Candidates    []llama.Token
	IsEOG         func(llama.Token) bool
	DecodeStep    func(token llama.Token, position llama.Pos, hidden []float32) (llama.Token, bool, error)
	// NextHidden borrows the last draft output. DecodeStep must copy it into
	// the next batch before any decode or synchronization invalidates it.
	NextHidden func() []float32
}

// DraftResult contains the candidates and resulting MTP position. Only
// target rows establish pending state for the next verification round.
type DraftResult struct {
	Candidates []llama.Token
	Position   llama.Pos
}

// Generate runs one MTP autoregressive candidate-generation round.
func Generate(input DraftInput) (DraftResult, error) {
	result := DraftResult{
		Candidates: input.Candidates[:0],
		Position:   input.Position,
	}

	token, hidden := input.Token, input.Hidden
	for step := range input.Count {
		if step > 0 {
			hidden = input.NextHidden()
		}
		if len(hidden) == 0 {
			break
		}
		nextToken, decoded, err := input.DecodeStep(token, result.Position, hidden)
		if err != nil {
			return DraftResult{}, err
		}
		if !decoded {
			break
		}
		if !input.FixedPosition {
			result.Position++
		}

		result.Candidates = append(result.Candidates, nextToken)
		if input.IsEOG(nextToken) {
			break
		}
		token = nextToken
	}

	return result, nil
}
