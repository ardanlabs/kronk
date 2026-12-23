//go:build speech_integration

package speech_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func loadNonAutoregressive(t *testing.T, id string) *kronk.Kronk {
	t.Helper()
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	mp, err := mdls.FullPath(id)
	if err != nil || len(mp.ModelFiles) == 0 || mp.ProjFile == "" {
		t.Fatalf("missing speech fixture %s: %v; run make install-speak-models", id, err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	opts := []model.Option{model.WithModelFiles(mp.ModelFiles), model.WithProjFile(mp.ProjFile)}
	t.Run("frame override", func(t *testing.T) {
		krn, err := kronk.NewWithContext(t.Context(), append(opts, model.WithSpeech(&model.SpeechConfig{MaxFrames: 511}))...)
		if krn != nil {
			t.Fatalf("accepted MaxFrames override; unload: %v", krn.Unload(context.Background()))
		}
		if !errors.Is(err, model.ErrInvalidRequest) {
			t.Errorf("MaxFrames override: got %v, want ErrInvalidRequest", err)
		}
	})
	krn, err := kronk.NewWithContext(t.Context(), opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return krn
}

func checkSpeechReuseAfterCancel(t *testing.T, krn *kronk.Kronk, req model.SpeechRequest, baseline []byte) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	response, err := krn.Speech(ctx, req)
	if !errors.Is(err, context.Canceled) || len(response.Audio) != 0 {
		t.Fatalf("canceled speech: got %v, bytes=%d", err, len(response.Audio))
	}
	if !bytes.Equal(baseline, speechWAV(t, krn, req)) {
		t.Error("default voice changed after preset selection and cancellation")
	}
}

func speechWAV(t *testing.T, krn *kronk.Kronk, req model.SpeechRequest) []byte {
	t.Helper()
	response, err := krn.Speech(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	wav := response.Audio
	if response.SampleRate != 24000 || response.Samples <= 0 || response.Stereo || len(wav) < 44 || len(wav) != 44+2*response.Samples {
		t.Fatalf("invalid speech output: rate=%d samples=%d stereo=%t bytes=%d", response.SampleRate, response.Samples, response.Stereo, len(wav))
	}
	if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" ||
		binary.LittleEndian.Uint32(wav[4:8]) != uint32(len(wav)-8) ||
		binary.LittleEndian.Uint16(wav[20:22]) != 1 || binary.LittleEndian.Uint16(wav[22:24]) != 1 ||
		binary.LittleEndian.Uint32(wav[24:28]) != uint32(response.SampleRate) ||
		binary.LittleEndian.Uint16(wav[34:36]) != 16 || string(wav[36:40]) != "data" ||
		binary.LittleEndian.Uint32(wav[40:44]) != uint32(len(wav)-44) {
		t.Fatal("speech is not a complete PCM16 mono WAV")
	}
	for _, b := range wav[44:] {
		if b != 0 {
			t.Logf("WAV: rate=%d samples=%d bytes=%d", response.SampleRate, response.Samples, len(wav))
			return wav
		}
	}
	t.Fatal("speech output is silent")
	return nil
}
