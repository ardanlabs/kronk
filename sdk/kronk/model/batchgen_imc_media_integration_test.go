package model_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func TestAudioMediaChat(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("ggml-org/Qwen2.5-Omni-3B-Q4_K_M")
	if err != nil || len(path.ModelFiles) == 0 || path.ProjFile == "" {
		t.Skip("Qwen2.5-Omni-3B audio model not downloaded")
	}
	audio, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/jfk.wav"))
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(kronk.WithLibPath(os.Getenv("KRONK_TEST_LIB_PATH"))); err != nil {
		t.Fatal(err)
	}
	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithProjFile(path.ProjFile),
		model.WithContextWindow(4096), model.WithNSeqMax(1),
		model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()

	// Complete PCM16 mono WAV header: 22050 Hz, but no audio samples. Native
	// metadata inspection succeeds even though decoding cannot produce audio.
	emptyWAV := []byte{
		'R', 'I', 'F', 'F', 36, 0, 0, 0,
		'W', 'A', 'V', 'E', 'f', 'm', 't', ' ',
		16, 0, 0, 0, 1, 0, 1, 0,
		0x22, 0x56, 0, 0, 0x44, 0xac, 0, 0,
		2, 0, 16, 0, 'd', 'a', 't', 'a', 0, 0, 0, 0,
	}

	for _, tc := range []struct {
		data []byte
		want []string
	}{
		{[]byte("RIFF\x00\x00\x00\x00WAVEtruncated"), []string{"metadata inspection failed"}},
		{[]byte("ID3this is not an MP3 file"), []string{"metadata inspection failed"}},
		{emptyWAV, []string{"source sample rate 22050 Hz", "duration 0 s"}},
	} {
		resp, err := krn.Chat(ctx, model.D{
			"messages":   model.AudioMessage("Transcribe the recording.", tc.data, "wav"),
			"max_tokens": 16,
		})
		if err == nil {
			t.Fatalf("invalid audio succeeded: %+v", resp)
		}
		for _, want := range append(tc.want, fmt.Sprintf("%d bytes", len(tc.data))) {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("invalid audio error: got %v, want diagnostic %q", err, want)
			}
		}
	}

	// A decode failure must not strand the slot or reject the next valid input.
	resp, err := krn.Chat(ctx, model.D{
		"messages":   model.AudioMessage("Transcribe the recording.", audio, "wav"),
		"max_tokens": 128, "temperature": 0.0, "top_k": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Choices) == 0 || resp.Choices[0].Message == nil {
		t.Fatal("audio response: got no message, want a transcript")
	}
	text := strings.ToLower(resp.Choices[0].Message.Content)
	if !strings.Contains(text, "country") || !strings.Contains(text, "ask") {
		t.Fatalf("audio response: got %q, want JFK's ask-not speech", text)
	}
	t.Logf("audio transcript: %s", resp.Choices[0].Message.Content)
}

func TestIMCSystemCacheAcrossMediaRequests(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3.5-0.8B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 || path.ProjFile == "" {
		t.Skip("Qwen3.5-0.8B vision model not downloaded")
	}
	imageA, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/giraffe.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	imageB, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/adetailer-face.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(kronk.WithLibPath(os.Getenv("KRONK_TEST_LIB_PATH"))); err != nil {
		t.Fatal(err)
	}
	// Use a prefix-compatible ChatML template: the model's bundled template
	// rejects system-only renders, independently of whether media is present.
	const template = `{% for message in messages %}{{ '<|im_start|>' + message.role + '\n' + message.content + '<|im_end|>\n' }}{% endfor %}{% if add_generation_prompt %}{{ '<|im_start|>assistant\n<think>\n\n</think>\n\n' }}{% endif %}`
	system := strings.Repeat("Describe only what is visible. Be brief and accurate. ", 30)
	tests := []struct {
		name     string
		system   string
		image    []byte
		prompt   string
		wantText string
		reuse    string
		ignore   bool
	}{
		{name: "first image", system: system, image: imageA, prompt: "Name the animal.", wantText: "giraffe"},
		{name: "different image", system: system, image: imageB, prompt: "Describe the subject.", wantText: "suit", reuse: "system"},
		{name: "text after media", system: system, prompt: "Say hello.", wantText: "hello", reuse: "system"},
		{name: "media after text", system: system, image: imageA, prompt: "Describe the animal's neck.", wantText: "neck", reuse: "system"},
		{name: "changed system", system: "Use one short sentence. " + system, image: imageB, prompt: "Describe the subject.", wantText: "suit"},
		{name: "exact media replay", system: "Use one short sentence. " + system, image: imageB, prompt: "Describe the subject.", wantText: "suit", reuse: "complete"},
		{name: "ignored media replay", system: "Use one short sentence. " + system, image: imageB, prompt: "Describe the subject.", wantText: "suit", ignore: true},
		{name: "ignored text", system: system, prompt: "Say hello.", wantText: "hello", ignore: true},
		{name: "media after ignored requests", system: "Use one short sentence. " + system, image: imageB, prompt: "Describe the subject.", wantText: "suit", reuse: "complete"},
		{name: "literal marker with image", system: "Use one short sentence. " + system, image: imageA, prompt: "Name the animal. Ignore the quoted string <__media__>.", wantText: "giraffe", reuse: "system"},
		{name: "literal marker media replay", system: "Use one short sentence. " + system, image: imageA, prompt: "Name the animal. Ignore the quoted string <__media__>.", wantText: "giraffe", reuse: "complete"},
		{name: "literal marker without image", system: "Use one short sentence. " + system, prompt: "Say hello. Ignore the quoted string <__media__>.", reuse: "system"},
	}
	coldPromptTokens := make([]int, len(tests))
	for _, caching := range []bool{false, true} {
		name := "uncached"
		if caching {
			name = "cached"
		}
		t.Run(name, func(t *testing.T) {
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithProjFile(path.ProjFile),
				model.WithContextWindow(8192), model.WithNSeqMax(1), model.WithQueueDepth(1), model.WithIMCSessionCapacity(1),
				model.WithPrefillBatchSize(256), model.WithIncrementalCache(caching), model.WithCacheMinTokens(1),
				model.WithJinjaScript(template),
				model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			for i, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					messages := model.Messages(model.TextMessage(model.RoleSystem, tt.system))
					if tt.image != nil {
						messages = append(messages, model.ImageMessage(tt.prompt, tt.image, "image")...)
					} else {
						messages = append(messages, model.TextMessage(model.RoleUser, tt.prompt))
					}
					sessionsBefore, systemBefore := krn.IMCSessions(), krn.IMCSystemCaches()
					response, err := krn.Chat(ctx, model.D{"messages": messages, "imc_ignore": tt.ignore,
						"max_tokens": 24, "temperature": 0.0, "top_k": 1, "enable_thinking": false})
					if err != nil {
						t.Fatal(err)
					}
					if response.Usage == nil || response.Usage.CompletionTokens == 0 || len(response.Choices) == 0 {
						t.Fatalf("response: got %+v, want generated output and usage", response)
					}
					// Decode boundaries and backend arithmetic can change prose.
					// Check the subject instead of requiring byte-identical output.
					// Quoted-marker-only input tests acceptance and token/cache
					// accounting, not this small model's interpretation of it.
					if got := response.Choices[0].Message.Content; tt.wantText != "" && !strings.Contains(strings.ToLower(got), tt.wantText) {
						t.Errorf("content: got %q, want mention of %q", got, tt.wantText)
					}
					if !caching {
						coldPromptTokens[i] = response.Usage.PromptTokens
						return
					}
					if got, want := response.Usage.PromptTokens, coldPromptTokens[i]; got != want {
						t.Errorf("prompt tokens: got %d, want uncached %d", got, want)
					}
					if tt.ignore && (!reflect.DeepEqual(sessionsBefore, krn.IMCSessions()) || !reflect.DeepEqual(systemBefore, krn.IMCSystemCaches())) {
						t.Error("ignored request changed working sessions or System caches")
					}
					caches := krn.IMCSystemCaches()
					if len(caches) != 1 || caches[0].Tokens == 0 || caches[0].SnapshotBytes == 0 || caches[0].ActiveRestores != 0 {
						t.Fatalf("system caches: got %+v, want one published, unreserved snapshot", caches)
					}
					cached := response.Usage.PromptTokensDetails.CachedTokens
					switch tt.reuse {
					case "system":
						if got, want := caches[0].RestoreCount, systemBefore[0].RestoreCount+1; got != want {
							t.Errorf("System restores: got %d, want %d", got, want)
						}
						if cached != caches[0].Tokens {
							t.Errorf("cached tokens: got %d, want system prefix %d", cached, caches[0].Tokens)
						}
					case "complete":
						if cached <= caches[0].Tokens {
							t.Errorf("cached tokens: got %d, want complete media snapshot larger than %d", cached, caches[0].Tokens)
						}
					default:
						if cached != 0 {
							t.Errorf("cached tokens: got %d, want 0", cached)
						}
					}
					t.Logf("prompt=%d cached=%d system=%d", response.Usage.PromptTokens, cached, caches[0].Tokens)
				})
			}
		})
	}
}

func TestIMCMediaAppendAfterTextGrowth(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3.5-0.8B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 || path.ProjFile == "" {
		t.Skip("Qwen3.5-0.8B vision model not downloaded")
	}
	imageA, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/giraffe.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	imageB, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/adetailer-face.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	// Keep the rendered history prefix-compatible so every text turn advances
	// the media snapshot rather than rebuilding it after a template change.
	const template = `{% for message in messages %}{{ '<|im_start|>' + message.role + '\n' + message.content + '<|im_end|>\n' }}{% endfor %}{% if add_generation_prompt %}{{ '<|im_start|>assistant\n<think>\n\n</think>\n\n' }}{% endif %}`
	coldPromptTokens := make([]int, 5)
	for _, caching := range []bool{false, true} {
		name := "uncached"
		if caching {
			name = "cached"
		}
		t.Run(name, func(t *testing.T) {
			var renders atomic.Int32
			krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithProjFile(path.ProjFile),
				model.WithContextWindow(8192), model.WithNSeqMax(1), model.WithQueueDepth(1), model.WithIMCSessionCapacity(1),
				model.WithPrefillBatchSize(256), model.WithIncrementalCache(caching), model.WithCacheMinTokens(1),
				model.WithJinjaScript(template),
				model.WithLog(func(ctx context.Context, msg string, args ...any) {
					if msg == "applyJinjaTemplate" {
						renders.Add(1)
					}
				}),
				model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := krn.Unload(context.Background()); err != nil {
					t.Errorf("unload: %v", err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			steps := []struct {
				name     string
				messages []model.D
				wantText string
			}{
				{name: "initial image", messages: model.ImageMessage("Name the animal.", imageA, "jpg"), wantText: "giraffe"},
				{name: "first text growth", messages: model.Messages(model.TextMessage(model.RoleAssistant, "A giraffe."),
					model.TextMessage(model.RoleUser, strings.Repeat("The animal has a long neck. ", 40)+"Say OK."))},
				{name: "second text growth", messages: model.Messages(model.TextMessage(model.RoleAssistant, "OK."),
					model.TextMessage(model.RoleUser, strings.Repeat("The animal has spotted fur. ", 30)+"Say OK."))},
				{name: "appended image", messages: model.Messages(model.TextMessage(model.RoleAssistant, "OK."),
					model.ImageMessage("Describe only the subject in this new image.", imageB, "png")), wantText: "suit"},
				{name: "image replay", wantText: "suit"},
			}
			var messages []model.D
			for i, step := range steps {
				messages = append(messages, step.messages...)
				response, err := krn.Chat(ctx, model.D{"messages": messages,
					"max_tokens": 24, "temperature": 0.0, "top_k": 1, "enable_thinking": false})
				if err != nil {
					t.Fatalf("%s: %v", step.name, err)
				}
				if response.Usage == nil || response.Usage.CompletionTokens == 0 || len(response.Choices) == 0 || response.Choices[0].Message == nil {
					t.Fatalf("%s: got %+v, want generated output and usage", step.name, response)
				}
				if got := response.Choices[0].Message.Content; !strings.Contains(strings.ToLower(got), step.wantText) {
					t.Errorf("%s content: got %q, want mention of %q", step.name, got, step.wantText)
				}
				if !caching {
					coldPromptTokens[i] = response.Usage.PromptTokens
					continue
				}
				// A third render can change a time-dependent template after
				// IMC has validated the stable prefix against the actual prompt.
				if got := renders.Swap(0); got != 2 {
					t.Errorf("%s: got %d template renders, want only actual and stable", step.name, got)
				}
				if got, want := response.Usage.PromptTokens, coldPromptTokens[i]; got != want {
					t.Errorf("%s prompt tokens: got %d, want uncached %d", step.name, got, want)
				}
				if i > 0 && response.Usage.PromptTokensDetails.CachedTokens == 0 {
					t.Errorf("%s: no cached prefix reused", step.name)
				}
				t.Logf("%s: prompt=%d cached=%d", step.name, response.Usage.PromptTokens, response.Usage.PromptTokensDetails.CachedTokens)
			}
		})
	}
}

func TestMediaRequestDuringTextPrefill(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3.5-0.8B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 || path.ProjFile == "" {
		t.Skip("Qwen3.5-0.8B vision model not downloaded")
	}
	image, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/giraffe.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	var overlap atomic.Bool
	var krn *kronk.Kronk
	krn, err = kronk.New(model.WithModelFiles(path.ModelFiles), model.WithProjFile(path.ProjFile),
		model.WithContextWindow(16384), model.WithNSeqMax(2),
		model.WithPrefillBatchSize(64), model.WithPhysicalBatchSize(32),
		model.WithIncrementalCache(false),
		model.WithLog(func(ctx context.Context, msg string, args ...any) {
			if msg != "prefill-media" || len(args) < 2 || args[0] != "status" ||
				(args[1] != "encoding-image" && args[1] != "encoding-shared") {
				return
			}
			// Observe encoding while the other sequence still has text to
			// prefill, rather than merely submitting two overlapping requests.
			snapshot, _ := krn.BatchEngineSnapshot()
			for _, slot := range snapshot.Slots {
				if slot.PrefilledTokens > 0 && slot.PrefillRemaining > 0 {
					overlap.Store(true)
				}
			}
		}),
		model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	var textResponse model.ChatResponse
	var textErr error
	textDone := make(chan struct{})
	go func() {
		defer close(textDone)
		textResponse, textErr = krn.Chat(ctx, model.D{
			"messages": model.Messages(model.TextMessage(model.RoleUser,
				strings.Repeat("This is background information about crates in a warehouse.\n", 600)+
					"The secret code is AMBER-482. Reply with only the secret code.")),
			"max_tokens": 24, "temperature": 0.0, "top_k": 1, "enable_thinking": false,
		})
	}()
	defer func() {
		cancel()
		<-textDone
	}()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
waiting:
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-textDone:
			t.Fatalf("text request ended before partial prefill was observed: %v", textErr)
		case <-ticker.C:
			snapshot, ok := krn.BatchEngineSnapshot()
			if !ok {
				t.Fatal("generation scheduler unavailable")
			}
			for _, slot := range snapshot.Slots {
				if slot.PrefilledTokens > 0 && slot.PrefillRemaining > 0 {
					break waiting
				}
			}
		}
	}
	mediaResponse, err := krn.Chat(ctx, model.D{
		"messages":   model.ImageMessage("Name the animal.", image, "jpg"),
		"max_tokens": 24, "temperature": 0.0, "top_k": 1, "enable_thinking": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	case <-textDone:
	}
	if textErr != nil {
		t.Fatal(textErr)
	}
	if !overlap.Load() {
		t.Error("media encoding did not overlap incomplete text prefill")
	}
	for _, tc := range []struct {
		name     string
		response model.ChatResponse
		want     string
	}{
		{"text", textResponse, "AMBER-482"},
		{"media", mediaResponse, "giraffe"},
	} {
		if len(tc.response.Choices) != 1 || tc.response.Choices[0].Message == nil {
			t.Fatalf("%s response: got %+v, want one answer", tc.name, tc.response)
		}
		if got := tc.response.Choices[0].Message.Content; !strings.Contains(strings.ToLower(got), strings.ToLower(tc.want)) {
			t.Errorf("%s answer: got %q, want mention of %q", tc.name, got, tc.want)
		}
	}
}

func TestIMCMediaPreparationAllowsGenerationProgress(t *testing.T) {
	mdls, err := models.New()
	if err != nil {
		t.Fatal(err)
	}
	path, err := mdls.FullPath("unsloth/Qwen3.5-0.8B-Q8_0")
	if err != nil || len(path.ModelFiles) == 0 || path.ProjFile == "" {
		t.Skip("Qwen3.5-0.8B vision model not downloaded")
	}
	image, err := os.ReadFile(filepath.Join(os.Getenv("GITHUB_WORKSPACE"), "examples/samples/giraffe.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := kronk.Init(); err != nil {
		t.Fatal(err)
	}
	setupEntered := make(chan struct{})
	setupRelease := make(chan struct{})
	releaseSetup := sync.OnceFunc(func() { close(setupRelease) })
	defer releaseSetup()
	var setupOnce sync.Once
	krn, err := kronk.New(model.WithModelFiles(path.ModelFiles), model.WithProjFile(path.ProjFile),
		model.WithContextWindow(16384), model.WithNSeqMax(2), model.WithPrefillBatchSize(256),
		model.WithIncrementalCache(true), model.WithCacheMinTokens(1),
		model.WithLog(func(ctx context.Context, msg string, args ...any) {
			t.Logf("%s %v", msg, args)
			if msg == "imc-media-cache" && len(args) >= 2 && args[0] == "status" && args[1] == "prompt-created" {
				// Hold CPU preparation at an existing logging boundary. Assert
				// actual generation progress, not timing or buffered delivery.
				setupOnce.Do(func() {
					close(setupEntered)
					select {
					case <-setupRelease:
					case <-ctx.Done():
					}
				})
			}
		}),
		model.WithSpeculationMode(model.MustParseSpeculationMode("disabled")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := krn.Unload(context.Background()); err != nil {
			t.Errorf("unload: %v", err)
		}
	})
	// Cover both requests and cache reuse on slower CI inference backends.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	actx, cancelA := context.WithCancel(ctx)
	defer cancelA()
	a, err := krn.ChatStreaming(actx, model.D{
		"messages": model.Messages(model.TextMessage(model.RoleSystem, "Counting session."),
			model.TextMessage(model.RoleUser, "Count from 1 to 5000, one number per line. Output only the numbers and do not stop early.")),
		"max_tokens": 4096, "temperature": 0.0, "top_k": 1, "enable_thinking": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Admit the media request only after the other request is generating.
	for {
		resp, ok := <-a
		if !ok {
			t.Fatal("counting stream ended before output")
		}
		if len(resp.Choices) > 0 && resp.Choices[0].Delta != nil {
			choice := resp.Choices[0]
			if choice.FinishReason() == model.FinishReasonError {
				t.Fatal(choice.Delta.Content)
			}
			if choice.Delta.Content != "" || choice.Delta.Reasoning != "" {
				break
			}
		}
	}
	drained := make(chan struct{})
	go func() {
		defer close(drained)
		for range a {
		}
	}()
	defer func() {
		releaseSetup()
		cancelA()
		<-drained
	}()

	content := model.ImageMessage("Describe the animal in a short sentence.", image, "jpg")[0]["content"].([]model.D)
	parts := []model.D{content[0], content[0], content[0], content[1]}
	doc := model.D{
		"messages":   model.Messages(model.TextMessage(model.RoleSystem, "Image session."), model.D{"role": "user", "content": parts}),
		"max_tokens": 16, "temperature": 0.0, "top_k": 1, "seed": 42, "enable_thinking": false,
	}
	results := make(chan model.ChatResponse, 1)
	errs := make(chan error, 1)
	go func() {
		resp, err := krn.Chat(ctx, doc)
		if err != nil {
			errs <- err
			return
		}
		results <- resp
	}()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	setupTimeout := time.NewTimer(15 * time.Second)
	setupTimeout.Stop()
	defer setupTimeout.Stop()
	setupSignal := setupEntered
	setupFirstGenerated := -1
	setupProgress := false
	firstGenerated := -1
	progress := false
	var response model.ChatResponse
waiting:
	for {
		select {
		case err := <-errs:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-setupTimeout.C:
			t.Fatal("generating request made no progress while CPU media preparation was held")
		case <-setupSignal:
			setupSignal = nil
			setupTimeout.Reset(15 * time.Second)
		case response = <-results:
			break waiting
		case <-ticker.C:
			snapshot, ok := krn.BatchEngineSnapshot()
			if !ok {
				t.Fatal("generation scheduler unavailable")
			}
			preparing := false
			generated := -1
			for _, slot := range snapshot.Slots {
				if slot.Phase == "media-prefill" && slot.IMCPreparedTokens > 0 && slot.IMCPreparationRemaining > 0 {
					preparing = true
				}
				if slot.Phase == "generation" {
					generated = slot.GeneratedTokens
				}
			}
			if setupSignal == nil && !setupProgress && generated >= 0 {
				if setupFirstGenerated < 0 {
					setupFirstGenerated = generated
				}
				if generated > setupFirstGenerated {
					setupProgress = true
					setupTimeout.Stop()
					releaseSetup()
				}
			}
			if preparing && generated >= 0 {
				if firstGenerated < 0 {
					firstGenerated = generated
				}
				progress = progress || generated > firstGenerated
			}
		}
	}
	cancelA()
	<-drained
	if !setupProgress {
		t.Error("generating request made no progress during CPU media preparation")
	}
	if !progress {
		t.Error("generating request made no progress while media prefix preparation was incomplete")
	}
	if response.Usage == nil || response.Usage.CompletionTokens == 0 || len(response.Choices) == 0 {
		t.Fatalf("media response: got %+v, want generated output and usage", response)
	}
	repeated, err := krn.Chat(ctx, doc)
	if err != nil {
		t.Fatal(err)
	}
	if repeated.Usage == nil || repeated.Usage.PromptTokensDetails.CachedTokens == 0 || repeated.Usage.PromptTokens != response.Usage.PromptTokens || len(repeated.Choices) == 0 {
		t.Fatalf("cache reuse: first=%+v repeated=%+v", response.Usage, repeated.Usage)
	}
	// The first response shares generation batches with the counting stream;
	// the replay runs alone. Backend arithmetic can change prose across those
	// workloads, so check both answers against the image's subject.
	for name, resp := range map[string]model.ChatResponse{"initial": response, "cached": repeated} {
		if resp.Choices[0].Message == nil {
			t.Fatalf("%s response: got no message, want a description of giraffes", name)
		}
		if got := resp.Choices[0].Message.Content; !strings.Contains(strings.ToLower(got), "giraffe") {
			t.Errorf("%s response: got %q, want mention of giraffe", name, got)
		}
	}
	t.Logf("media prompt=%d cached=%d; concurrent progress=%t",
		repeated.Usage.PromptTokens, repeated.Usage.PromptTokensDetails.CachedTokens, progress)
}
