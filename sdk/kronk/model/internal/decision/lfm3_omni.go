package decision

import (
	"context"
	"slices"
	"strings"

	"github.com/ardanlabs/jinja"
)

// lfm3D1OmniProtocol shares the text protocol's labels, calibration and answer
// semantics. Only media placement and spoken instructions differ.
type lfm3D1OmniProtocol struct {
	lfm3D1Protocol
}

func newLFM3D1OmniProtocol(runtime *Runtime) (Protocol, error) {
	base, err := newLFM3D1Protocol(runtime)
	if err != nil {
		return nil, err
	}
	p := lfm3D1OmniProtocol{lfm3D1Protocol: *base}
	return &p, nil
}

func (p *lfm3D1OmniProtocol) SupportsImages() bool {
	return true
}

func (p *lfm3D1OmniProtocol) SupportsAudio() bool {
	return true
}

func (p *lfm3D1OmniProtocol) Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error) {
	// Strip audio payloads before serializing template values. Their markers
	// are inserted only after user text has been escaped.
	text := req
	text.Questions = slices.Clone(req.Questions)
	for i, question := range text.Questions {
		if _, spoken := question.Instructions.(DecisionAudioInstructions); spoken {
			text.Questions[i].Instructions = ""
		}
	}
	questions, err := p.questions(ctx, text)
	if err != nil {
		return DecisionResponse{}, err
	}
	stateFiles := slices.Concat(req.Images, req.Files)
	for i := range questions {
		if err := ctx.Err(); err != nil {
			return DecisionResponse{}, err
		}
		files := stateFiles
		audio, spoken := req.Questions[i].Instructions.(DecisionAudioInstructions)
		if spoken {
			files = append(slices.Clone(stateFiles), audio.Data)
		}
		if len(files) == 0 {
			continue
		}
		marker := p.runtime.MediaMarker()
		values := questions[i].values
		for key, value := range values {
			if native, ok := value.(jinja.Value); ok {
				values[key] = escapeDecisionValue(native, func(text string) string {
					return strings.ReplaceAll(text, marker, " ")
				})
			}
		}
		markers := make([]string, len(stateFiles))
		for j := range markers {
			markers[j] = marker
		}
		values["images"] = markers
		if spoken {
			values["instructions"] = marker
		}
		questions[i].files = files
	}
	return p.runQuestions(ctx, req, questions)
}
