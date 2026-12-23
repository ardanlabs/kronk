//go:build speech_integration

package speech_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestTinyVocaSpeech(t *testing.T) {
	krn := loadNonAutoregressive(t, "ggml-org/tiny-voca-F32")
	const text = "Hello! The meeting moved to 3:30 pm. Blorfle has 221 cats."
	baseline := bytes.Clone(speechWAV(t, krn, model.SpeechRequest{Input: text}))
	t.Run("default M2", func(t *testing.T) {
		if !bytes.Equal(baseline, speechWAV(t, krn, model.SpeechRequest{Input: text, Voice: "M2"})) {
			t.Error("default voice did not match M2")
		}
	})
	t.Run("F2 preset", func(t *testing.T) {
		f2 := speechWAV(t, krn, model.SpeechRequest{Input: text, Voice: "F2", Language: "english"})
		if bytes.Equal(baseline, f2) {
			t.Error("M2 and F2 voices returned identical audio")
		}
	})
	for _, request := range []model.SpeechRequest{
		{Input: "Hello", Language: "es"},
		{Input: "Hello", Voice: "unknown"},
		{Input: "Hello", Reference: model.SpeechReference{Audio: baseline}},
		{Input: strings.Repeat("cat ", 180)},
	} {
		response, err := krn.Speech(t.Context(), request)
		if !errors.Is(err, model.ErrInvalidRequest) || len(response.Audio) != 0 {
			t.Fatalf("unsupported input returned %v, bytes=%d", err, len(response.Audio))
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	response, err := krn.Speech(ctx, model.SpeechRequest{Input: text})
	if !errors.Is(err, context.Canceled) || len(response.Audio) != 0 {
		t.Fatalf("canceled speech: got %v, bytes=%d", err, len(response.Audio))
	}
	if !bytes.Equal(baseline, speechWAV(t, krn, model.SpeechRequest{Input: text, Voice: "M2", Language: "en-us"})) {
		t.Error("default voice changed after F2, rejected requests and cancellation")
	}
}
