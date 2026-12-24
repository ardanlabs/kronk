package classic

import "github.com/hybridgroup/yzma/pkg/llama"

// SlotState contains request-local state owned by classic speculation.
type SlotState struct {
	AcceptanceEMA      float64
	ProbeTick          int
	Rounds             int
	DraftStartPosition llama.Pos
	DraftDistributions [][]llama.DraftCandidate
	pendingInputs      []llama.Token
}

// QueueInput saves a committed target input not yet decoded into private KV.
func (s *SlotState) QueueInput(token llama.Token) {
	s.pendingInputs = append(s.pendingInputs, token)
}

// Reset begins a request.
func (s *SlotState) Reset() {
	s.AcceptanceEMA = 1
	s.ProbeTick = 0
	s.Rounds = 0
	s.DraftStartPosition = 0
	s.DraftDistributions = nil
	s.pendingInputs = nil
}
