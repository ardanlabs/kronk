package audioapp

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/sdk/bucky/model"
)

func TestMultipartQueryErrorCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	file, err := w.CreateFormFile("file", "audio.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(make([]byte, maxUploadBytes+1)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	// Timeout passes a copy whose form net/http cannot clean up.
	original := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions?x=a;b", &body)
	original.Header.Set("Content-Type", w.FormDataContentType())
	r := original.WithContext(t.Context())
	resp := new(app).transcriptions(t.Context(), r)
	if e, ok := resp.(*errs.Error); !ok || e.HTTPStatus() != http.StatusBadRequest || !strings.Contains(e.Message, "invalid semicolon") {
		t.Errorf("got %v, want 400 for invalid query", resp)
	}
	if r.MultipartForm == nil || len(r.MultipartForm.File["file"]) != 1 || r.MultipartForm.File["file"][0].Size <= maxUploadBytes {
		t.Fatal("expected a file larger than the in-memory limit on the request copy")
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Errorf("temporary files: got %v, want none", files)
	}
}

func TestMultipartEpilogue(t *testing.T) {
	const limit = maxUploadBytes + maxMultipartOverhead
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	// Omit the model so a valid-sized request stops at field validation.
	if err := w.WriteField("language", "en"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, limit+1)
	copy(data, body.Bytes())
	for _, tt := range []struct {
		name    string
		size    int
		chunked bool
		want    string
	}{
		{"fixed exact", limit, false, "missing model"},
		{"fixed over", limit + 1, false, "exceeds 26 MiB"},
		{"chunked exact", limit, true, "missing model"},
		{"chunked over", limit + 1, true, "request body too large"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(data[:tt.size]))
			r.Header.Set("Content-Type", w.FormDataContentType())
			if tt.chunked {
				r.ContentLength = -1
				r.TransferEncoding = []string{"chunked"}
			}
			var a app
			resp := a.transcribe(t.Context(), r, false)
			e, ok := resp.(*errs.Error)
			if !ok || e.HTTPStatus() != http.StatusBadRequest || !strings.Contains(e.Message, tt.want) {
				t.Errorf("got %v, want 400 containing %q", resp, tt.want)
			}
		})
	}
}

func TestParseWhisperOptions(t *testing.T) {
	form := url.Values{
		"temperature":          {"0"},
		"temperature_inc":      {"0.3"},
		"entropy_threshold":    {"2.1"},
		"logprob_threshold":    {"-0.8"},
		"no_speech_threshold":  {"0.5"},
		"greedy_best_of":       {"3"},
		"beam_size":            {"5"},
		"beam_search_patience": {"1.2"},
		"length_penalty":       {"-0.5"},
	}

	options, err := parseWhisperOptions(form)
	if err != nil {
		t.Fatalf("parseWhisperOptions: %v", err)
	}

	var cfg model.TranscribeConfig
	for _, option := range options {
		option(&cfg)
	}

	if cfg.Temperature == nil || *cfg.Temperature != 0 {
		t.Errorf("Temperature: got %v, want pointer to 0", cfg.Temperature)
	}
	if cfg.TemperatureInc == nil || *cfg.TemperatureInc != 0.3 {
		t.Errorf("TemperatureInc: got %v, want pointer to 0.3", cfg.TemperatureInc)
	}
	if cfg.EntropyThreshold == nil || *cfg.EntropyThreshold != 2.1 {
		t.Errorf("EntropyThreshold: got %v, want pointer to 2.1", cfg.EntropyThreshold)
	}
	if cfg.LogProbThreshold == nil || *cfg.LogProbThreshold != -0.8 {
		t.Errorf("LogProbThreshold: got %v, want pointer to -0.8", cfg.LogProbThreshold)
	}
	if cfg.NoSpeechThreshold != 0.5 {
		t.Errorf("NoSpeechThreshold: got %v, want 0.5", cfg.NoSpeechThreshold)
	}
	if cfg.GreedyBestOf == nil || *cfg.GreedyBestOf != 3 {
		t.Errorf("GreedyBestOf: got %v, want pointer to 3", cfg.GreedyBestOf)
	}
	if cfg.BeamSize != 5 {
		t.Errorf("BeamSize: got %d, want 5", cfg.BeamSize)
	}
	if cfg.BeamSearchPatience == nil || *cfg.BeamSearchPatience != 1.2 {
		t.Errorf("BeamSearchPatience: got %v, want pointer to 1.2", cfg.BeamSearchPatience)
	}
	if cfg.LengthPenalty == nil || *cfg.LengthPenalty != -0.5 {
		t.Errorf("LengthPenalty: got %v, want pointer to -0.5", cfg.LengthPenalty)
	}
}

func TestParseWhisperOptionsOmitted(t *testing.T) {
	options, err := parseWhisperOptions(nil)
	if err != nil {
		t.Fatalf("parseWhisperOptions: %v", err)
	}
	if len(options) != 0 {
		t.Errorf("options: got %d, want 0", len(options))
	}
}

func TestParseWhisperOptionsRejectsInvalidNumbers(t *testing.T) {
	tests := []struct {
		name  string
		field string
		value string
	}{
		{name: "empty float", field: "temperature"},
		{name: "invalid float", field: "length_penalty", value: "invalid"},
		{name: "not a number", field: "temperature", value: "NaN"},
		{name: "infinite", field: "temperature_inc", value: "Inf"},
		{name: "empty integer", field: "beam_size"},
		{name: "fractional integer", field: "greedy_best_of", value: "2.5"},
		{name: "integer overflow", field: "beam_size", value: "2147483648"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseWhisperOptions(url.Values{tt.field: {tt.value}})
			if err == nil {
				t.Fatalf("parseWhisperOptions(%s=%q): got nil error", tt.field, tt.value)
			}
		})
	}
}

func TestVerboseJSONWordTimestamps(t *testing.T) {
	tr := model.Transcription{
		Text:     "hello world",
		Language: "en",
		Words: []model.Word{
			{Text: "hello", StartMs: 120, EndMs: 450},
			{Text: "world", StartMs: 500, EndMs: 900},
		},
	}

	got := verboseJSON(tr, 1, true, false)
	words, ok := got["words"].([]map[string]any)
	if !ok {
		t.Fatalf("words: got %T, want []map[string]any", got["words"])
	}
	if len(words) != 2 {
		t.Fatalf("words: got %d, want 2", len(words))
	}
	if words[0]["word"] != "hello" || words[0]["start"] != 0.12 || words[0]["end"] != 0.45 {
		t.Errorf("words[0]: got %+v, want hello from 0.12 to 0.45", words[0])
	}
	if words[1]["word"] != "world" || words[1]["start"] != 0.5 || words[1]["end"] != 0.9 {
		t.Errorf("words[1]: got %+v, want world from 0.5 to 0.9", words[1])
	}
}

func TestVerboseJSONTranslation(t *testing.T) {
	tr := model.Transcription{
		Text:     "hello world",
		Language: "fr",
	}

	got := verboseJSON(tr, 1, false, true)
	if got["task"] != "translate" {
		t.Errorf("task: got %q, want translate", got["task"])
	}
	if got["language"] != "english" {
		t.Errorf("language: got %q, want english", got["language"])
	}
}
