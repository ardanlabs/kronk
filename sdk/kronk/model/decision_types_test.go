package model

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/decision"
	"github.com/ardanlabs/kronk/sdk/kronk/modelprofile/arch"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

func TestValidateDecisionRequest(t *testing.T) {
	tests := []struct {
		name    string
		req     DecisionRequest
		wantErr bool
	}{
		{
			name: "mixed questions",
			req: DecisionRequest{Questions: []DecisionQuestion{
				DecisionQuestionChoice("route", "Where?", DecisionQuestionOpt("billing", nil), DecisionQuestionOpt("support", "Technical help")),
				DecisionQuestionScore("urgency", "How urgent?", "low", "high"),
				DecisionQuestionNoul("escalate", "Escalate?", nil),
			}},
		},
		{
			name:    "no questions",
			req:     DecisionRequest{},
			wantErr: true,
		},
		{
			name: "duplicate ids",
			req: DecisionRequest{Questions: []DecisionQuestion{
				DecisionQuestionNoul("same", "First?", nil),
				DecisionQuestionNoul("same", "Second?", nil),
			}},
			wantErr: true,
		},
		{
			name: "duplicate options",
			req: DecisionRequest{Questions: []DecisionQuestion{
				DecisionQuestionChoice("route", "Where?", DecisionQuestionOpt("billing", nil), DecisionQuestionOpt("billing", nil)),
			}},
			wantErr: true,
		},
		{
			name: "eleven score levels",
			req: DecisionRequest{Questions: []DecisionQuestion{
				DecisionQuestionScore("score", "Rate it", 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10),
			}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateDecisionRequest(tt.req, DecisionProtocol{})
			if tt.wantErr && !errors.Is(err, ErrDecisionRequest) {
				t.Fatalf("error: got %v, want ErrDecisionRequest", err)
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("error: got %v, want nil", err)
			}
		})
	}
}

func TestDecisionRejectsUnsupportedImages(t *testing.T) {
	for _, tt := range []struct {
		name     string
		protocol decision.Protocol
		image    []byte
		want     string
	}{
		{"missing projector", decisionImageTestProtocol{true}, []byte("\x89PNG\r\n\x1a\n"), "vision projector"},
		{"no image contract", decisionTestProtocol{}, []byte("\x89PNG\r\n\x1a\n"), "does not support images"},
		{"text only", decisionImageTestProtocol{false}, []byte("\x89PNG\r\n\x1a\n"), "does not support images"},
		{"audio", decisionImageTestProtocol{true}, []byte("RIFF\x00\x00\x00\x00WAVE"), "images[0]"},
		{"video", decisionImageTestProtocol{true}, []byte("\x00\x00\x00\x18ftypmp42"), "images[0]"},
		{"empty", decisionImageTestProtocol{true}, nil, "images[0]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{protocol: tt.protocol}
			_, err := m.Decision(t.Context(), DecisionRequest{
				Images:    [][]byte{tt.image},
				Questions: []DecisionQuestion{DecisionQuestionNoul("q", "Is it red?", nil)},
			})
			if !errors.Is(err, ErrDecisionRequest) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Decision: got %v, want ErrDecisionRequest containing %q", err, tt.want)
			}
		})
	}
}

type decisionTestProtocol struct{}

func (decisionTestProtocol) Decide(context.Context, DecisionRequest) (DecisionResponse, error) {
	return DecisionResponse{}, errors.New("unexpected protocol invocation")
}

type decisionImageTestProtocol struct {
	supportsImages bool
}

func (decisionImageTestProtocol) Decide(context.Context, DecisionRequest) (DecisionResponse, error) {
	return DecisionResponse{}, errors.New("unexpected protocol invocation")
}

func (p decisionImageTestProtocol) SupportsImages() bool {
	return p.supportsImages
}

func TestDecisionRejectsUnsupportedAudio(t *testing.T) {
	audio := []byte("RIFF\x00\x00\x00\x00WAVE")
	for _, tt := range []struct {
		name         string
		protocol     decision.Protocol
		files        [][]byte
		instructions any
		want         string
	}{
		{"no audio contract", decisionTestProtocol{}, [][]byte{audio}, "Question?", "does not support audio"},
		{"image-only protocol", decisionImageTestProtocol{true}, nil, DecisionAudioInstructions{Data: audio}, "does not support audio"},
		{"missing audio projector", decisionAudioTestProtocol{}, [][]byte{audio}, "Question?", "audio projector"},
		{"spoken question missing projector", decisionAudioTestProtocol{}, nil, DecisionAudioInstructions{Data: audio}, "audio projector"},
		{"empty file", decisionAudioTestProtocol{}, [][]byte{nil}, "Question?", "files[0]"},
		{"video file", decisionAudioTestProtocol{}, [][]byte{[]byte("\x00\x00\x00\x18ftypmp42")}, "Question?", "files[0]"},
		{"empty instructions audio", decisionAudioTestProtocol{}, nil, DecisionAudioInstructions{}, "instructions"},
		{"image instructions", decisionAudioTestProtocol{}, nil, DecisionAudioInstructions{Data: []byte("\x89PNG\r\n\x1a\n")}, "instructions"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := Model{protocol: tt.protocol}
			_, err := m.Decision(t.Context(), DecisionRequest{Files: tt.files, Questions: []DecisionQuestion{DecisionQuestionNoul("q", tt.instructions, nil)}})
			if !errors.Is(err, ErrDecisionRequest) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Decision: got %v, want ErrDecisionRequest containing %q", err, tt.want)
			}
		})
	}
}

type decisionAudioTestProtocol struct{ decisionTestProtocol }

func (decisionAudioTestProtocol) SupportsAudio() bool { return true }

type decisionMediaTestProtocol struct {
	got DecisionRequest
}

func (*decisionMediaTestProtocol) SupportsImages() bool { return true }
func (*decisionMediaTestProtocol) SupportsAudio() bool  { return true }
func (p *decisionMediaTestProtocol) Decide(_ context.Context, req DecisionRequest) (DecisionResponse, error) {
	p.got = req
	return DecisionResponse{}, nil
}

func TestDecisionClefOmniMediaOrder(t *testing.T) {
	image := []byte("\x89PNG\r\n\x1a\n")
	image2 := append([]byte("\x89PNG\r\n\x1a\n"), 2)
	audio := []byte("RIFF\x00\x00\x00\x00WAVE")
	audio2 := append([]byte("RIFF\x00\x00\x00\x00WAVE"), 2)
	for _, protocol := range []DecisionProtocol{DecisionProtocolClefOmni, DecisionProtocolLfm3D1Omni} {
		t.Run(protocol.String(), func(t *testing.T) {
			p := &decisionMediaTestProtocol{}
			m := Model{protocol: p, modelInfo: ModelInfo{decisionProtocol: protocol}, mtmdMetaCtx: 1, mtmdCapabilities: mtmd.HelperCap{Vision: true, Audio: true}}
			req := DecisionRequest{Images: [][]byte{image}, Files: [][]byte{audio, image2, audio2}, Questions: []DecisionQuestion{DecisionQuestionNoul("q", "Question?", nil)}}
			if _, err := m.Decision(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			want := [][]byte{image, audio, image2, audio2}
			if protocol == DecisionProtocolClefOmni {
				want = [][]byte{image, image2, audio, audio2}
			}
			got := append(p.got.Images, p.got.Files...)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("media: got %q, want %q", got, want)
			}
			if !reflect.DeepEqual(req.Files, [][]byte{audio, image2, audio2}) || !reflect.DeepEqual(req.Images, [][]byte{image}) {
				t.Errorf("caller media mutated: %+v", req)
			}
		})
	}
}

func TestDecisionResponseMarshalJSON(t *testing.T) {
	resp := DecisionResponse{
		Model: "decision-model",
		Answers: map[string]DecisionAnswer{
			"approve": {Type: DecisionQuestionTypeNoul},
			"route":   {Type: DecisionQuestionTypeChoice, Probabilities: map[string]float64{}},
			"urgency": {Type: DecisionQuestionTypeScore, Legend: map[string]any{}, Probabilities: map[string]float64{}},
		},
		Usage: DecisionUsage{InputTokens: 42},
	}

	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	answers := got["answers"].(map[string]any)
	if want := map[string]any{"type": "choice", "choice": "", "probabilities": map[string]any{}, "confidence": float64(0)}; !reflect.DeepEqual(answers["route"], want) {
		t.Errorf("route answer: got %#v, want %#v", answers["route"], want)
	}
	if want := map[string]any{"type": "score", "score": float64(0), "legend": map[string]any{}, "probabilities": map[string]any{}, "confidence": float64(0)}; !reflect.DeepEqual(answers["urgency"], want) {
		t.Errorf("urgency answer: got %#v, want %#v", answers["urgency"], want)
	}
	if want := map[string]any{"type": "noul", "noul": float64(0)}; !reflect.DeepEqual(answers["approve"], want) {
		t.Errorf("approve answer: got %#v, want %#v", answers["approve"], want)
	}
	if want := map[string]any{"input_tokens": float64(42), "output_tokens": float64(0)}; !reflect.DeepEqual(got["usage"], want) {
		t.Errorf("usage: got %#v, want %#v", got["usage"], want)
	}
}

func TestDetectDecisionProtocol(t *testing.T) {
	tests := []struct {
		name       string
		configured DecisionProtocol
		modelID    string
		metadata   map[string]string
		want       DecisionProtocol
	}{
		{
			name:     "Jev-Style metadata survives renamed file",
			modelID:  "renamed-model-Q8_0",
			metadata: map[string]string{"general.name": "Jev-Style-0.8B-Decision-v3"},
			want:     DecisionProtocolJevStyle,
		},
		{
			name:    "OpenJEV filename fallback",
			modelID: "OpenJev-Q4_K_M",
			metadata: map[string]string{
				"general.name": "Snapshot_Cfg",
			},
			want: DecisionProtocolOpenJEV,
		},
		{
			name:    "OpenJEV decision metadata",
			modelID: "renamed-model",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"qwen35.decision.type": "openjev",
			},
			want: DecisionProtocolOpenJEV,
		},
		{
			name:    "Laya decision metadata",
			modelID: "renamed-model",
			metadata: map[string]string{
				"general.architecture":      "modern-bert",
				"modern-bert.decision.type": "laya",
			},
			want: DecisionProtocolLaya,
		},
		{
			name:    "Lev decision metadata",
			modelID: "renamed-model",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"qwen35.decision.type": "lev",
			},
			want: DecisionProtocolLev,
		},
		{
			name:    "Kev decision metadata",
			modelID: "renamed-model",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"qwen35.decision.type": "kev",
			},
			want: DecisionProtocolKev,
		},
		{
			name:    "Nimble decision metadata",
			modelID: "renamed-model",
			metadata: map[string]string{
				"general.architecture": "qwen35",
				"qwen35.decision.type": "nimble",
			},
			want: DecisionProtocolNimble,
		},
		{
			name:    "Clef decision metadata",
			modelID: "renamed-model",
			metadata: map[string]string{
				"general.architecture": "clef",
				"clef.decision.type":   "clef",
			},
			want: DecisionProtocolClef,
		},
		{name: "Clef-omni metadata", metadata: map[string]string{"general.architecture": "clef-omni", "clef-omni.decision.type": "cloudflare-clef-omni"}, want: DecisionProtocolClefOmni},
		{name: "pplx-decider metadata", metadata: map[string]string{"general.architecture": "qwen35", "qwen35.decision.type": "pplx-decider"}, want: DecisionProtocolPplxDecider},
		{name: "lfm2-d1 metadata", metadata: map[string]string{"general.architecture": "lfm2", "lfm2.decision.type": "lfm2-d1"}, want: DecisionProtocolLfm2D1},
		{name: "lfm3-d1 metadata", metadata: map[string]string{"general.architecture": "lfm3", "lfm3.decision.type": "lfm3-d1"}, want: DecisionProtocolLfm3D1},
		{name: "lfm3-d1-omni metadata", metadata: map[string]string{"general.architecture": "lfm3", "lfm3.decision.type": "lfm3-d1-omni"}, want: DecisionProtocolLfm3D1Omni},
		{name: "decision2 metadata", metadata: map[string]string{"general.architecture": "vllm-decision2", "vllm-decision2.decision.type": "vllm-decision2"}, want: DecisionProtocolVllmDecision2},
		{name: "D3 metadata", metadata: map[string]string{"general.architecture": "qwen35", "qwen35.decision.type": "vllm-d3"}, want: DecisionProtocolVllmD3},
		{
			name:       "explicit override survives unknown identity",
			configured: DecisionProtocolOpenJEV,
			modelID:    "renamed-model",
			want:       DecisionProtocolOpenJEV,
		},
		{
			name:    "ordinary model",
			modelID: "Qwen3.5-0.8B-Q8_0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectDecisionProtocol(tt.configured, arch.ResolveForModel(tt.metadata, tt.modelID))
			if got != tt.want {
				t.Fatalf("protocol: got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestModelWithoutGenerationRuntimeRejectsChat(t *testing.T) {
	m := Model{modelInfo: ModelInfo{ID: "non-generation"}}
	_, err := m.ChatStreaming(context.Background(), D{})
	if err == nil {
		t.Fatal("ChatStreaming: got nil error, want unsupported operation")
	}
	for _, fragment := range []string{"non-generation", "doesn't support chat"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("ChatStreaming error %q does not contain %q", err, fragment)
		}
	}
}

func TestDecisionReportsUndetectedProtocol(t *testing.T) {
	m := Model{modelInfo: ModelInfo{ID: "renamed-model"}}

	_, err := m.Decision(context.Background(), DecisionRequest{})
	if err == nil {
		t.Fatal("Decision: got nil error, want undetected protocol error")
	}

	for _, fragment := range []string{"renamed-model", "model.WithDecisionProtocol(...)"} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("Decision error %q does not contain %q", err, fragment)
		}
	}
}
