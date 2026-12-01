package model_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestResolveSpeechConfig(t *testing.T) {
	for _, tt := range []struct {
		name string
		cfg  model.Config
	}{
		{"defaults", model.Config{}},
		{"overrides", model.Config{PtrNSeqMax: new(3), PtrSpeech: &model.SpeechConfig{MaxFrames: 137}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := model.ResolveSpeechConfig(tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.ContextWindow() != 2048 || cfg.PrefillBatchSize() != 512 || cfg.PhysicalBatchSize() != 512 || cfg.EffectiveNBatch() != 512 || cfg.EffectiveNUBatch() != 512 {
				t.Fatalf("speech limits: got context=%d prefill=%d physical=%d batch=%d ubatch=%d", cfg.ContextWindow(), cfg.PrefillBatchSize(), cfg.PhysicalBatchSize(), cfg.EffectiveNBatch(), cfg.EffectiveNUBatch())
			}
			if cfg.NSeqMax() != max(1, tt.cfg.NSeqMax()) || cfg.SpeechMaxFrames() != tt.cfg.SpeechMaxFrames() {
				t.Errorf("overrides: got slots=%d frames=%d", cfg.NSeqMax(), cfg.SpeechMaxFrames())
			}
			if cfg.CacheTypeK != model.GGMLTypeF16 || cfg.CacheTypeV != model.GGMLTypeF16 || cfg.IncrementalCache() || cfg.SpeculationMode() != model.SpeculationDisabled {
				t.Errorf("speech cache/speculation: got K=%s V=%s IMC=%t speculation=%s", cfg.CacheTypeK, cfg.CacheTypeV, cfg.IncrementalCache(), cfg.SpeculationMode())
			}
			loaded, err := model.ResolveSpeechConfig(cfg)
			if err != nil || loaded.NSeqMax() != cfg.NSeqMax() || loaded.SpeechMaxFrames() != cfg.SpeechMaxFrames() || loaded.EffectiveNUBatch() != cfg.EffectiveNUBatch() {
				t.Fatalf("resolving prepared config changed limits: %+v, %v", loaded, err)
			}
			cfg.PtrSpeech.MaxFrames = 1
			if tt.cfg.SpeechMaxFrames() != loaded.SpeechMaxFrames() {
				t.Error("resolution mutated caller-owned speech settings")
			}
		})
	}

	for _, tt := range []struct {
		name string
		cfg  model.Config
	}{
		{"context", model.Config{PtrContextWindow: new(8192)}},
		{"prefill", model.Config{PtrPrefillBatchSize: new(256)}},
		{"physical", model.Config{PtrPhysicalBatchSize: new(1024)}},
		{"cache", model.Config{CacheTypeV: model.GGMLTypeQ8_0}},
		{"shared KV", model.Config{PtrKVCacheMode: new(model.KVCacheShared)}},
		{"IMC", model.Config{PtrIncrementalCache: new(true)}},
		{"draft", model.Config{PtrDraftModel: &model.DraftModelConfig{}}},
		{"frames", model.Config{PtrSpeech: &model.SpeechConfig{MaxFrames: 513}}},
		{"aggregate context", model.Config{PtrNSeqMax: new(1 << 21)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := model.ResolveSpeechConfig(tt.cfg); !errors.Is(err, model.ErrInvalidRequest) {
				t.Fatalf("got %v, want ErrInvalidRequest", err)
			}
		})
	}
}

// TestSpeechVoices checks the public voice contract across all supported bundles.
func TestSpeechVoices(t *testing.T) {
	if testing.Short() {
		t.Skip("native speech voices skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id       string
		presets  []string
		rejected []string
	}{
		{id: "ggml-org/chatterbox-turbo-Q8_0"},
		{id: "ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0"},
		{id: "ggml-org/Kokoro-82M-F32", presets: []string{"af_heart", "bf_emma", "bm_lewis"}, rejected: []string{"ff_siwis", "af_missing"}},
		{id: "ggml-org/tiny-voca-F32", presets: []string{"M2", "F2"}, rejected: []string{"m2"}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			mp, err := mdls.FullPath(tc.id)
			if err != nil || len(mp.ModelFiles) == 0 || mp.ProjFile == "" {
				t.Fatalf("missing speech fixture %s: %v; run make install-speak-models", tc.id, err)
			}
			krn, err := kronk.NewWithContext(t.Context(), model.WithModelFiles(mp.ModelFiles), model.WithProjFile(mp.ProjFile))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})
			const input = "Your turn!"
			baseline, err := krn.Speech(t.Context(), model.SpeechRequest{Input: input})
			if err != nil || len(baseline.Audio) <= 44 {
				t.Fatalf("default conditioning: got %v, bytes=%d", err, len(baseline.Audio))
			}
			if baseline.SampleRate != 24000 || baseline.Stereo || baseline.Samples <= 0 ||
				binary.LittleEndian.Uint32(baseline.Audio[24:28]) != 24000 || binary.LittleEndian.Uint16(baseline.Audio[22:24]) != 1 {
				t.Fatalf("speech format: got rate=%d stereo=%t samples=%d, want 24000 Hz mono audio", baseline.SampleRate, baseline.Stereo, baseline.Samples)
			}
			for _, voice := range append([]string{"not-a-voice"}, tc.rejected...) {
				resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: input, Voice: voice})
				if !errors.Is(err, model.ErrInvalidRequest) || len(resp.Audio) != 0 {
					t.Fatalf("voice %q: got %v, bytes=%d, want invalid request without audio", voice, err, len(resp.Audio))
				}
				_, choices, ok := strings.Cut(err.Error(), "supported voices: ")
				if !ok {
					t.Fatalf("voice %q: error does not list supported voices: %v", voice, err)
				}
				for _, preset := range append([]string{"default"}, tc.presets...) {
					if !strings.Contains(choices, fmt.Sprintf("%q", preset)) {
						t.Errorf("voice %q: choices %s missing %q", voice, choices, preset)
					}
				}
				for _, rejected := range append([]string{"not-a-voice"}, tc.rejected...) {
					if strings.Contains(choices, fmt.Sprintf("%q", rejected)) {
						t.Errorf("voice %q: choices %s include unsupported %q", voice, choices, rejected)
					}
				}
			}
			for _, voice := range append([]string{"default"}, tc.presets...) {
				resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: input, Voice: voice})
				if err != nil || len(resp.Audio) <= 44 {
					t.Fatalf("voice %q after rejected requests: got %v, bytes=%d", voice, err, len(resp.Audio))
				}
				if voice == "default" && !bytes.Equal(resp.Audio, baseline.Audio) {
					t.Error("default alias differs from empty voice after rejected requests")
				}
			}
			if active := krn.ActiveStreams(); active != 0 {
				t.Errorf("completed speech: got active=%d, want 0", active)
			}
		})
	}
}

// TestSpeechUnsupportedDefaultVoice rejects a valid native decoder whose default
// preset cannot be prepared by Kronk's supported speech protocol.
func TestSpeechUnsupportedDefaultVoice(t *testing.T) {
	if testing.Short() {
		t.Skip("native speech bundle validation skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	mp, err := mdls.FullPath("ggml-org/Kokoro-82M-F32")
	if err != nil || len(mp.ModelFiles) == 0 || mp.ProjFile == "" {
		t.Fatalf("missing Kokoro speech fixture: %v; run make install-speak-models", err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(mp.ProjFile)
	if err != nil {
		t.Fatal(err)
	}
	// Change only the GGUF default-voice string in a private copy. The French
	// preset exists in the decoder, but Kronk's Kokoro protocol is English-only.
	key := binary.LittleEndian.AppendUint32([]byte("clip.gen.audio.default_voice"), gguf.MetadataValueTypeString)
	key = binary.LittleEndian.AppendUint64(key, uint64(len("af_heart")))
	key = append(key, "af_heart"...)
	i := bytes.Index(data, key)
	if i < 0 {
		t.Fatal("Kokoro fixture has no af_heart default-voice metadata")
	}
	copy(data[i+len(key)-len("af_heart"):], "ff_siwis")
	decoder := filepath.Join(t.TempDir(), "mmproj-kokoro-french-default.gguf")
	if err := os.WriteFile(decoder, data, 0600); err != nil {
		t.Fatal(err)
	}
	krn, err := kronk.NewWithContext(t.Context(), model.WithModelFiles(mp.ModelFiles), model.WithProjFile(decoder))
	if krn != nil {
		if unloadErr := krn.Unload(context.Background()); unloadErr != nil {
			t.Error(unloadErr)
		}
		t.Fatal("unsupported default voice constructed a speech handle")
	}
	if !errors.Is(err, model.ErrSpeechUnsupported) {
		t.Fatalf("unsupported default voice: got %v, want ErrSpeechUnsupported", err)
	}
}

// TestSpeechModelLifecycle exercises both speech bundles installed by
// make install-test-models. Missing fixtures fail rather than skip.
func TestSpeechModelLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("native speech lifecycle skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{
		"ggml-org/chatterbox-turbo-Q8_0",
		"ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0",
	} {
		t.Run(id, func(t *testing.T) {
			mp, err := mdls.FullPath(id)
			if err != nil || len(mp.ModelFiles) == 0 || mp.ProjFile == "" {
				t.Fatalf("missing speech fixture %s: %v; run make install-test-models", id, err)
			}
			testSpeechModelLifecycle(t, mp)
		})
	}
}

func testSpeechModelLifecycle(t *testing.T, mp models.Path) {
	t.Helper()
	opts := []model.Option{
		model.WithModelFiles(mp.ModelFiles), model.WithProjFile(mp.ProjFile),
		// A speech load must never try to retrieve a chat template.
		model.WithJinjaFile("/does-not-exist/speech-must-not-load-chat.jinja"),
	}
	for _, nSlots := range []int{1, 2, 4} {
		t.Run(fmt.Sprintf("slots-%d", nSlots), func(t *testing.T) {
			// Exercise both direct loading and speech-aware AutoTune resolution.
			krn, err := kronk.NewWithContext(t.Context(), append(opts, model.WithNSeqMax(nSlots), model.WithAutoTune(nSlots == 2))...)
			if err != nil {
				t.Fatal(err)
			}
			unloaded := false
			t.Cleanup(func() {
				if !unloaded {
					if err := krn.Unload(context.Background()); err != nil {
						t.Errorf("unload: %v", err)
					}
				}
			})
			info := krn.ModelInfo()
			if !info.IsSpeechModel || info.IsEmbedModel || info.IsRerankModel || info.IsDecisionModel || info.Template.FileName != "" {
				t.Errorf("model information: got %+v, want dedicated speech without a chat template", info)
			}
			cfg := krn.ModelConfig()
			if cfg.ContextWindow() != 2048 || cfg.NSeqMax() != nSlots || cfg.EffectiveNBatch() != 512 || cfg.EffectiveNUBatch() != 512 {
				t.Errorf("speech resource envelope: got context=%d slots=%d batch=%d ubatch=%d", cfg.ContextWindow(), cfg.NSeqMax(), cfg.EffectiveNBatch(), cfg.EffectiveNUBatch())
			}
			if cfg.IncrementalCache() || cfg.CacheTypeK != model.GGMLTypeF16 || cfg.CacheTypeV != model.GGMLTypeF16 || cfg.SpeculationMode() != model.SpeculationDisabled {
				t.Errorf("speech settings: got IMC=%t K=%s V=%s speculation=%s", cfg.IncrementalCache(), cfg.CacheTypeK, cfg.CacheTypeV, cfg.SpeculationMode())
			}
			if caps := krn.InputCapabilities(); !caps.Available || caps.Chat || caps.Vision || caps.Audio {
				t.Errorf("input capabilities: got %+v, want no chat or media inputs", caps)
			}
			if _, ok := krn.BatchEngineSnapshot(); ok {
				t.Error("speech model exposes a chat batch engine")
			}
			if _, err := krn.Chat(t.Context(), model.D{"messages": model.Messages(model.TextMessage(model.RoleUser, "Hello"))}); err == nil {
				t.Error("speech model accepted a chat request")
			}
			if _, err := krn.Embeddings(t.Context(), model.D{"input": "Hello"}); err == nil {
				t.Error("speech model accepted an embedding request")
			}
			if _, err := krn.Rerank(t.Context(), model.D{"query": "Hello", "documents": []string{"World"}}); err == nil {
				t.Error("speech model accepted a rerank request")
			}

			prompts := []string{"I played column four. Your turn!", "Watch out for the diagonal. You can still block it in column three."}
			references := make([]model.SpeechResponse, len(prompts))
			for i, prompt := range prompts {
				resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: prompt})
				if err != nil {
					t.Fatal(err)
				}
				if len(resp.Audio) < 44 || resp.SampleRate != 24000 || resp.Samples <= 0 || resp.Stereo {
					t.Fatalf("speech: got rate=%d samples=%d bytes=%d", resp.SampleRate, resp.Samples, len(resp.Audio))
				}
				wav := resp.Audio
				if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || binary.LittleEndian.Uint32(wav[4:8]) != uint32(len(wav)-8) ||
					binary.LittleEndian.Uint16(wav[20:22]) != 1 || binary.LittleEndian.Uint16(wav[22:24]) != 1 ||
					binary.LittleEndian.Uint16(wav[34:36]) != 16 || len(wav) != 44+2*resp.Samples {
					t.Fatal("speech is not a complete PCM16 mono WAV")
				}
				references[i] = resp
			}
			if bytes.Equal(references[0].Audio, references[1].Audio) {
				t.Fatal("asymmetric utterances returned identical audio")
			}
			// Establish serial repeatability and the default-voice alias before
			// attributing a later mismatch to overlapping requests.
			for _, voice := range []string{"", "default"} {
				for i, prompt := range prompts {
					resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: prompt, Voice: voice})
					if err != nil {
						t.Fatalf("serial repeat %d voice %q: %v", i, voice, err)
					}
					compareSpeechAudio(t, fmt.Sprintf("serial repeat %d voice %q", i, voice), resp, references[i])
				}
			}
			for _, req := range []model.SpeechRequest{
				{}, {Input: " \n"}, {Input: "bad\x00text"}, {Input: string([]byte{0xff})},
				{Input: strings.Repeat("x", 65537)}, {Input: strings.Repeat("hello ", 3000)},
				{Input: prompts[0], Voice: "not-a-voice"},
			} {
				resp, err := krn.Speech(t.Context(), req)
				if !errors.Is(err, model.ErrInvalidRequest) || len(resp.Audio) != 0 {
					t.Errorf("invalid speech request: got %v, bytes=%d", err, len(resp.Audio))
				}
			}

			// Four callers also exercise queueing on the one- and two-slot runs.
			outputs := make([]model.SpeechResponse, 4)
			errorsByCall := make([]error, len(outputs))
			start := make(chan struct{})
			var wg sync.WaitGroup
			for i := range outputs {
				wg.Go(func() {
					<-start
					outputs[i], errorsByCall[i] = krn.Speech(t.Context(), model.SpeechRequest{Input: prompts[i%len(prompts)], Voice: "default"})
				})
			}
			close(start)
			wg.Wait()
			for i, output := range outputs {
				if errorsByCall[i] != nil {
					t.Errorf("overlapping speech %d: %v", i, errorsByCall[i])
					continue
				}
				compareSpeechAudio(t, fmt.Sprintf("overlapping speech %d", i), output, references[i%len(prompts)])
			}

			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			wg.Go(func() {
				outputs[0], errorsByCall[0] = krn.Speech(ctx, model.SpeechRequest{Input: prompts[1]})
			})
			wg.Go(func() {
				outputs[1], errorsByCall[1] = krn.Speech(t.Context(), model.SpeechRequest{Input: prompts[0]})
			})
			wg.Wait()
			if !errors.Is(errorsByCall[0], context.DeadlineExceeded) || len(outputs[0].Audio) != 0 {
				t.Errorf("canceled speech: got %v, bytes=%d", errorsByCall[0], len(outputs[0].Audio))
			}
			if errorsByCall[1] != nil {
				t.Fatalf("neighboring speech during cancellation: %v", errorsByCall[1])
			}
			compareSpeechAudio(t, "neighboring speech during cancellation", outputs[1], references[0])
			resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: prompts[1]})
			if err != nil {
				t.Fatalf("speech reuse after cancellation: %v", err)
			}
			if active := krn.ActiveStreams(); active != 0 {
				t.Errorf("speech reuse after cancellation: got %d active requests, want 0", active)
			}
			compareSpeechAudio(t, "speech reuse after cancellation", resp, references[1])
			owned := bytes.Clone(resp.Audio)
			if err := krn.Unload(context.Background()); err != nil {
				t.Fatal(err)
			}
			unloaded = true
			if !bytes.Equal(resp.Audio, owned) {
				t.Error("returned audio changed after unload")
			}
			if resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: prompts[0]}); err == nil || len(resp.Audio) != 0 {
				t.Error("speech succeeded after unload")
			}
		})
	}

	t.Run("frame limit", func(t *testing.T) {
		krn, err := kronk.NewWithContext(t.Context(), append(opts, model.WithSpeech(&model.SpeechConfig{MaxFrames: 1}))...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := krn.Unload(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if got := krn.ModelConfig().SpeechMaxFrames(); got != 1 {
			t.Fatalf("configured frame cap: got %d, want 1", got)
		}
		for range 2 {
			resp, err := krn.Speech(t.Context(), model.SpeechRequest{Input: "I played column four. Your turn!"})
			if !errors.Is(err, model.ErrSpeechLimit) || len(resp.Audio) != 0 || krn.ActiveStreams() != 0 {
				t.Fatalf("frame limit/reuse: got %v, bytes=%d active=%d", err, len(resp.Audio), krn.ActiveStreams())
			}
		}
	})

	t.Run("incompatible settings", func(t *testing.T) {
		for _, tt := range []struct {
			name   string
			option model.Option
		}{
			{"context", model.WithContextWindow(4096)},
			{"prefill", model.WithPrefillBatchSize(256)},
			{"physical batch", model.WithPhysicalBatchSize(256)},
			{"shared KV", model.WithKVCacheMode(model.KVCacheShared)},
			{"IMC", model.WithIncrementalCache(true)},
			{"quantized KV", model.WithCacheTypeV(model.GGMLTypeQ8_0)},
		} {
			t.Run(tt.name, func(t *testing.T) {
				krn, err := kronk.NewWithContext(t.Context(), append(opts, tt.option)...)
				if krn != nil {
					unloadErr := krn.Unload(context.Background())
					t.Fatalf("incompatible speech settings constructed a handle; unload: %v", unloadErr)
				}
				if !errors.Is(err, model.ErrInvalidRequest) {
					t.Errorf("load: got %v, want ErrInvalidRequest", err)
				}
			})
		}
	})

	t.Run("missing decoder", func(t *testing.T) {
		mdl, err := model.NewModel(t.Context(), model.NewConfig(model.WithModelFiles(mp.ModelFiles)))
		if mdl != nil {
			unloadErr := mdl.Unload(context.Background())
			t.Fatalf("speech without a decoder constructed a model; unload: %v", unloadErr)
		}
		if !errors.Is(err, model.ErrSpeechUnsupported) {
			t.Errorf("load: got %v, want ErrSpeechUnsupported", err)
		}
	})
}

// TestSpeechReferenceLifecycle exercises conditioning through the public handle,
// including rejection, sequence reuse, overlapping conditioned/default requests,
// and cancellation. The generated clip keeps the fixture self-contained.
func TestSpeechReferenceLifecycle(t *testing.T) {
	if testing.Short() {
		t.Skip("native speech lifecycle skipped in short mode")
	}
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"ggml-org/chatterbox-turbo-Q8_0", "ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0"} {
		t.Run(id, func(t *testing.T) {
			mp, err := mdls.FullPath(id)
			if err != nil {
				t.Fatal(err)
			}
			krn, err := kronk.NewWithContext(t.Context(), model.WithModelFiles(mp.ModelFiles), model.WithProjFile(mp.ProjFile), model.WithNSeqMax(2))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})
			// Give the speaker encoder several seconds of speech. The shorter
			// clip made Chatterbox exhaust its frame budget on some backends.
			const referenceText = "The little bird is singing in the garden. The sun is shining and the sky is blue."
			recording, err := krn.Speech(t.Context(), model.SpeechRequest{Input: referenceText})
			if err != nil {
				t.Fatal(err)
			}
			plain := model.SpeechRequest{Input: "The train arrives at noon."}
			baseline, err := krn.Speech(t.Context(), plain)
			if err != nil {
				t.Fatal(err)
			}
			req := plain
			req.Reference.Audio = recording.Audio
			conditioned, err := krn.Speech(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if conditioned.SampleRate != 24000 || conditioned.Samples <= 0 || conditioned.Stereo || len(conditioned.Audio) != 44+2*conditioned.Samples || bytes.Equal(conditioned.Audio, baseline.Audio) {
				t.Fatal("reference conditioning did not produce distinct, complete speech")
			}
			// Extra RIFF chunks must not change the interpreted recording.
			padded := req
			padded.Reference.Audio = append(bytes.Clone(recording.Audio), []byte("JUNK\x03\x00\x00\x00abc\x00")...)
			binary.LittleEndian.PutUint32(padded.Reference.Audio[4:8], uint32(len(padded.Reference.Audio)-8))
			withMetadata, err := krn.Speech(t.Context(), padded)
			if err != nil {
				t.Fatal(err)
			}
			compareSpeechAudio(t, "reference WAV metadata", withMetadata, conditioned)
			// Exercise the accepted duration/rate boundary, not just rejection
			// beyond it. Repeating generated PCM avoids another fixture.
			limit := make([]byte, 44+2*30*48000)
			copy(limit, recording.Audio[:44])
			for offset := 44; offset < len(limit); {
				offset += copy(limit[offset:], recording.Audio[44:])
			}
			binary.LittleEndian.PutUint32(limit[4:8], uint32(len(limit)-8))
			binary.LittleEndian.PutUint32(limit[24:28], 48000)
			binary.LittleEndian.PutUint32(limit[28:32], 96000)
			binary.LittleEndian.PutUint32(limit[40:44], uint32(len(limit)-44))
			if response, err := krn.Speech(t.Context(), model.SpeechRequest{Input: plain.Input, Reference: model.SpeechReference{Audio: limit}}); err != nil || response.Samples <= 0 {
				t.Fatalf("30-second 48 kHz reference: samples=%d err=%v", response.Samples, err)
			}

			invalid := []model.SpeechRequest{
				{Input: plain.Input, Reference: model.SpeechReference{Text: referenceText}},
				{Input: plain.Input, Reference: model.SpeechReference{Audio: []byte("not audio")}},
				{Input: plain.Input, Voice: "preset", Reference: req.Reference},
				{Input: plain.Input, Language: "unknown"},
				{Input: plain.Input, Reference: model.SpeechReference{Audio: recording.Audio, Text: "bad\x00transcript"}},
				{Input: plain.Input, Reference: model.SpeechReference{Audio: recording.Audio[:len(recording.Audio)-1]}},
			}
			// A well-formed one-sample WAV passes container validation but
			// cannot supply speaker features. Its native preparation failure
			// must not stop the engine or contaminate subsequent requests.
			tooShort := bytes.Clone(recording.Audio[:46])
			binary.LittleEndian.PutUint32(tooShort[4:8], uint32(len(tooShort)-8))
			binary.LittleEndian.PutUint32(tooShort[24:28], 8000)
			binary.LittleEndian.PutUint32(tooShort[28:32], 16000)
			binary.LittleEndian.PutUint32(tooShort[40:44], 2)
			binary.LittleEndian.PutUint16(tooShort[44:46], 8192)
			invalid = append(invalid, model.SpeechRequest{Input: plain.Input, Reference: model.SpeechReference{Audio: tooShort}})
			oversized := make([]byte, 44+2*(30*8000+1))
			copy(oversized, recording.Audio[:44])
			binary.LittleEndian.PutUint32(oversized[4:8], uint32(len(oversized)-8))
			binary.LittleEndian.PutUint32(oversized[24:28], 8000)
			binary.LittleEndian.PutUint32(oversized[28:32], 16000)
			binary.LittleEndian.PutUint32(oversized[40:44], uint32(len(oversized)-44))
			invalid = append(invalid, model.SpeechRequest{Input: plain.Input, Reference: model.SpeechReference{Audio: oversized}})
			qwen := krn.ModelInfo().Architecture == "qwen3tts"
			if !qwen {
				invalid = append(invalid,
					model.SpeechRequest{Input: plain.Input, Language: "en"},
					model.SpeechRequest{Input: plain.Input, Reference: model.SpeechReference{Audio: recording.Audio, Text: referenceText}},
				)
			}
			for _, input := range invalid {
				if response, err := krn.Speech(t.Context(), input); !errors.Is(err, model.ErrInvalidRequest) || len(response.Audio) != 0 {
					t.Fatalf("invalid request: got %v and %d audio bytes", err, len(response.Audio))
				}
			}
			if qwen {
				english, err := krn.Speech(t.Context(), model.SpeechRequest{Input: plain.Input, Language: "EN"})
				if err != nil {
					t.Fatal(err)
				}
				compareSpeechAudio(t, "explicit English", english, baseline)
				spanish, err := krn.Speech(t.Context(), model.SpeechRequest{Input: plain.Input, Language: "es"})
				if err != nil || spanish.Samples <= 0 || bytes.Equal(spanish.Audio, baseline.Audio) {
					t.Fatalf("Spanish conditioning: samples=%d err=%v", spanish.Samples, err)
				}
				withText := req
				withText.Reference.Text = referenceText
				response, err := krn.Speech(t.Context(), withText)
				if err != nil || response.Samples <= 0 {
					t.Fatalf("reference transcript: samples=%d err=%v", response.Samples, err)
				}
				data, err := gguf.ReadHeaderBytes(mp.ProjFile)
				if err != nil {
					t.Fatal(err)
				}
				_, tensors, err := gguf.ParseHeaderAndTensors(data, 0)
				if err != nil {
					t.Fatal(err)
				}
				hasEncoder := false
				for _, tensor := range tensors {
					hasEncoder = hasEncoder || tensor.Name == "a.gen.enc.quant.rest.codebook.weight"
				}
				if hasEncoder && bytes.Equal(response.Audio, conditioned.Audio) {
					t.Fatal("reference encoder ignored transcript conditioning")
				}
				if !hasEncoder {
					t.Log("decoder has no reference codec encoder; verifying speaker-only fallback, not ICL")
					compareSpeechAudio(t, "legacy decoder transcript fallback", response, conditioned)
				}
			}
			var wg sync.WaitGroup
			requests := []model.SpeechRequest{plain, req, req, plain}
			outputs, failures := make([]model.SpeechResponse, len(requests)), make([]error, len(requests))
			for i, request := range requests {
				wg.Go(func() { outputs[i], failures[i] = krn.Speech(t.Context(), request) })
			}
			wg.Wait()
			for i := range requests {
				if failures[i] != nil {
					t.Fatal(failures[i])
				}
				expected := baseline
				if len(requests[i].Reference.Audio) > 0 {
					expected = conditioned
				}
				compareSpeechAudio(t, fmt.Sprintf("conditioned overlap %d", i), outputs[i], expected)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			if response, err := krn.Speech(ctx, req); !errors.Is(err, context.DeadlineExceeded) || len(response.Audio) != 0 {
				t.Fatalf("reference cancellation: bytes=%d err=%v", len(response.Audio), err)
			}
			after, err := krn.Speech(t.Context(), plain)
			if err != nil {
				t.Fatal(err)
			}
			compareSpeechAudio(t, "default after reference cancellation", after, baseline)
		})
	}
}

// compareSpeechAudio retains exact equality checks but reports metadata and
// waveform differences independently so backend variation is distinguishable
// from changed duration, malformed output, or an operation failure.
func compareSpeechAudio(t *testing.T, label string, got, want model.SpeechResponse) {
	t.Helper()
	if got.SampleRate != want.SampleRate {
		t.Errorf("%s sample rate: got %d, want %d", label, got.SampleRate, want.SampleRate)
	}
	if got.Samples != want.Samples {
		t.Errorf("%s sample count: got %d, want %d", label, got.Samples, want.Samples)
	}
	if len(got.Audio) != len(want.Audio) {
		t.Errorf("%s WAV length: got %d, want %d", label, len(got.Audio), len(want.Audio))
	}
	if bytes.Equal(got.Audio, want.Audio) {
		return
	}
	for i := range min(len(got.Audio), len(want.Audio)) {
		if got.Audio[i] != want.Audio[i] {
			t.Errorf("%s WAV first differing byte at offset %d: got %#02x, want %#02x", label, i, got.Audio[i], want.Audio[i])
			break
		}
	}
	// WAV payload starts at byte 44 for this API's PCM16 mono output.
	var different, maximumDelta, totalDelta int64
	paired := max(0, (min(len(got.Audio), len(want.Audio))-44)/2)
	for i := range paired {
		offset := 44 + 2*i
		actual := int64(int16(binary.LittleEndian.Uint16(got.Audio[offset:])))
		expected := int64(int16(binary.LittleEndian.Uint16(want.Audio[offset:])))
		delta := max(actual-expected, expected-actual)
		if delta != 0 {
			different++
		}
		maximumDelta = max(maximumDelta, delta)
		totalDelta += delta
	}
	t.Logf("%s PCM comparison: differing=%d/%d paired samples, max absolute delta=%d, mean absolute delta=%.4f", label, different, paired, maximumDelta, float64(totalDelta)/float64(max(paired, 1)))
}
