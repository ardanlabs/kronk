//go:build speech_integration

package speech_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

func TestKokoroSpeech(t *testing.T) {
	krn := loadNonAutoregressive(t, "ggml-org/Kokoro-82M-F32")
	const text = "There are 221 cats. The year is 2024."
	baseline := bytes.Clone(speechWAV(t, krn, model.SpeechRequest{Input: text}))
	t.Run("default US", func(t *testing.T) {
		us := speechWAV(t, krn, model.SpeechRequest{Input: text, Language: "en-us"})
		if !bytes.Equal(baseline, us) {
			t.Error("default voice did not use US English")
		}
	})
	t.Run("British preset", func(t *testing.T) {
		british := speechWAV(t, krn, model.SpeechRequest{Input: text, Voice: "bf_emma", Language: "en-us"})
		if bytes.Equal(baseline, british) {
			t.Error("different voices returned identical audio with the same dialect")
		}
	})
	t.Run("dialect", func(t *testing.T) {
		req := model.SpeechRequest{Input: "The tomato is in the garage.", Voice: "bf_emma"}
		defaultAudio := speechWAV(t, krn, req)
		req.Language = "en-gb"
		gb := speechWAV(t, krn, req)
		if !bytes.Equal(defaultAudio, gb) {
			t.Error("British voice did not default to British English")
		}
		req.Language = "en-us"
		if bytes.Equal(gb, speechWAV(t, krn, req)) {
			t.Error("US override did not change British pronunciation")
		}
		req.Language = "es"
		if resp, err := krn.Speech(t.Context(), req); !errors.Is(err, model.ErrInvalidRequest) || len(resp.Audio) != 0 {
			t.Fatalf("unsupported language: got %v, bytes=%d", err, len(resp.Audio))
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	response, err := krn.Speech(ctx, model.SpeechRequest{Input: text})
	if !errors.Is(err, context.Canceled) || len(response.Audio) != 0 {
		t.Fatalf("canceled speech: got %v, bytes=%d", err, len(response.Audio))
	}
	if !bytes.Equal(baseline, speechWAV(t, krn, model.SpeechRequest{Input: text})) {
		t.Error("default voice changed after British voice and cancellation")
	}
}
