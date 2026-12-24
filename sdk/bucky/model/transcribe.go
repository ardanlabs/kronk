package model

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ardanlabs/bucky/pkg/whisper"
)

// Segment is one decoded segment from a Transcribe call.
type Segment struct {
	Index        int32
	StartMs      int64
	EndMs        int64
	Text         string
	NoSpeechProb float32

	// TextConfidence is the arithmetic mean of the decoded text-token
	// probabilities, excluding timestamp and control tokens. It ranges
	// from 0 to 1, with higher values indicating greater decoder confidence;
	// it is 0 when there are no text tokens. Batch and streaming segments
	// use the same calculation. This is not a calibrated probability that
	// speech occurred or that the text is correct: hallucinations can score
	// highly. A caller might start by rejecting scores below 0.5, but must
	// tune its threshold on representative audio. No filtering is applied.
	TextConfidence float32
}

// Word is one decoded word with its position in the source audio.
type Word struct {
	Text    string
	StartMs int64
	EndMs   int64
}

// Transcription is the full result of a Transcribe call. Text is the
// concatenation of Segment.Text trimmed of leading and trailing
// whitespace. Language is the language code whisper.cpp detected (or
// the hint that was passed in). Duration is the length of the
// transcribed audio in seconds. Words is populated when the call uses
// WithWordTimestamps.
type Transcription struct {
	Text     string
	Language string
	Duration float64
	Segments []Segment
	Words    []Word
}

// =============================================================================

// ChannelTranscription is the transcription of a single source channel
// in a channel-separated (diarized) result. Channel is the zero-based
// source channel index (0 = left, 1 = right for stereo).
type ChannelTranscription struct {
	Channel int
	Transcription
}

// DiarizedSegment is one decoded segment tagged with the source channel
// it came from, so a merged multi-channel transcript can attribute each
// segment to a speaker.
type DiarizedSegment struct {
	Channel int
	Segment
}

// Diarization is the result of a channel-separated transcribe. Channels
// holds one transcription per non-empty source channel; Segments merges
// every channel's segments into a single list sorted by start time, each
// tagged with the channel (speaker) it came from.
type Diarization struct {
	Channels []ChannelTranscription
	Segments []DiarizedSegment
}

// =============================================================================

// TranscribeConfig captures the per-call settings Transcribe consults.
// Defaults match the whisper.cpp greedy-sampling profile with
// progress / realtime printing disabled.
type TranscribeConfig struct {
	// Language is the BCP-47 / ISO 639-1 language hint (e.g. "en",
	// "de"). When empty whisper.cpp auto-detects.
	Language string

	// InitialPrompt biases the decoder with prior context.
	InitialPrompt string

	// PromptTokens seeds the decoder with token ids harvested from a
	// prior decode, carrying linguistic context across windows. Used by
	// the streaming worker for cross-window continuity; empty for batch
	// transcription.
	PromptTokens []whisper.Token

	// Translate, when true, translates the source audio to English.
	Translate bool

	// NThreads overrides Config.NThreads for this call when > 0.
	NThreads int32

	// Temperature overrides whisper.cpp's initial decoding temperature when
	// non-nil. nil leaves the library default in place.
	Temperature *float32

	// TemperatureInc overrides the temperature increase used for fallback
	// decoding when non-nil. nil leaves the library default in place.
	TemperatureInc *float32

	// EntropyThreshold overrides whisper.cpp's entropy threshold when non-nil.
	// nil leaves the library default in place.
	EntropyThreshold *float32

	// NoSpeechThreshold overrides whisper.cpp's no-speech probability
	// threshold when > 0 (the library default is 0.6). A segment whose
	// no-speech probability exceeds this is treated as silence during
	// the decode's temperature-fallback decision, reducing the chance a
	// near-silent window is decoded into hallucinated text. The value is
	// a probability in (0, 1]; zero leaves the library default in place.
	NoSpeechThreshold float32

	// LogProbThreshold overrides whisper.cpp's average log-probability
	// acceptance threshold when non-nil (the library default is -1.0).
	// Decodes whose average token log-probability falls below this are
	// rejected and retried at a higher temperature. nil leaves the
	// library default in place. Unlike NoSpeechThreshold this is a
	// pointer rather than a >0/!=0 sentinel because 0 is a legitimate
	// (maximally strict) threshold the caller must be able to set.
	LogProbThreshold *float32

	// BeamSize, when > 0, switches the sampler to beam search with
	// the specified beam size. Defaults to greedy.
	BeamSize int32

	// GreedyBestOf overrides the number of greedy candidates when non-nil.
	// nil leaves the library default in place.
	GreedyBestOf *int32

	// BeamSearchPatience overrides beam-search patience when non-nil. It is
	// only used when BeamSize selects beam search.
	BeamSearchPatience *float32

	// LengthPenalty overrides the decoder length penalty when non-nil. nil
	// leaves the library default in place.
	LengthPenalty *float32

	// NoTimestamps suppresses per-segment t0/t1 emission in the
	// rendered text output. Segment-level timestamps remain available
	// on each Segment value.
	NoTimestamps bool

	// WordTimestamps enables word-level timestamps in the result. This
	// adds token alignment work to the transcription.
	WordTimestamps bool

	// OnSegment, when non-nil, is invoked once per decoded segment
	// after Full returns. The callback is synchronous and runs on the
	// caller's goroutine.
	OnSegment func(Segment)
}

// TranscribeOption is a functional option for TranscribeConfig.
type TranscribeOption func(*TranscribeConfig)

// WithLanguage sets the language hint.
func WithLanguage(v string) TranscribeOption {
	return func(c *TranscribeConfig) { c.Language = v }
}

// WithInitialPrompt sets the decoder bias prompt.
func WithInitialPrompt(v string) TranscribeOption {
	return func(c *TranscribeConfig) { c.InitialPrompt = v }
}

// WithTranslate enables source-to-English translation.
func WithTranslate(v bool) TranscribeOption {
	return func(c *TranscribeConfig) { c.Translate = v }
}

// WithTranscribeNThreads overrides Config.NThreads for this call.
func WithTranscribeNThreads(v int32) TranscribeOption {
	return func(c *TranscribeConfig) { c.NThreads = v }
}

// WithTemperature overrides whisper.cpp's initial decoding temperature.
func WithTemperature(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.Temperature = &v }
}

// WithTemperatureInc overrides the temperature increase used for fallback
// decoding.
func WithTemperatureInc(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.TemperatureInc = &v }
}

// WithEntropyThreshold overrides whisper.cpp's entropy threshold.
func WithEntropyThreshold(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.EntropyThreshold = &v }
}

// WithNoSpeechThreshold overrides whisper.cpp's no-speech probability
// threshold for this call. 0 leaves the library default (0.6) in place.
func WithNoSpeechThreshold(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.NoSpeechThreshold = v }
}

// WithLogProbThreshold overrides whisper.cpp's average log-probability
// acceptance threshold for this call. Passing a value (including 0) sets
// the override; not calling the option leaves the library default (-1.0)
// in place.
func WithLogProbThreshold(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.LogProbThreshold = &v }
}

// WithBeamSize switches the sampler to beam search of the specified
// size.
func WithBeamSize(v int32) TranscribeOption {
	return func(c *TranscribeConfig) { c.BeamSize = v }
}

// WithGreedyBestOf overrides the number of greedy candidates.
func WithGreedyBestOf(v int32) TranscribeOption {
	return func(c *TranscribeConfig) { c.GreedyBestOf = &v }
}

// WithBeamSearchPatience overrides beam-search patience.
func WithBeamSearchPatience(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.BeamSearchPatience = &v }
}

// WithLengthPenalty overrides the decoder length penalty.
func WithLengthPenalty(v float32) TranscribeOption {
	return func(c *TranscribeConfig) { c.LengthPenalty = &v }
}

// WithNoTimestamps disables timestamp emission in the rendered text
// output.
func WithNoTimestamps(v bool) TranscribeOption {
	return func(c *TranscribeConfig) { c.NoTimestamps = v }
}

// WithWordTimestamps enables word-level timestamps in the transcription.
func WithWordTimestamps(v bool) TranscribeOption {
	return func(c *TranscribeConfig) { c.WordTimestamps = v }
}

// WithOnSegment registers a callback invoked once per decoded
// segment after Full returns.
func WithOnSegment(fn func(Segment)) TranscribeOption {
	return func(c *TranscribeConfig) { c.OnSegment = fn }
}

// =============================================================================

// Transcribe runs the whisper.cpp pipeline on the provided 16 kHz
// mono float32 PCM samples and returns the decoded text along with
// per-segment metadata.
//
// Transcribe acquires a whisper.State from the model's internal
// pool, so up to Config.NSeqMax goroutines may run Transcribe in
// parallel against the same Model. The acquired state is released
// back to the pool when Transcribe returns.
func (m *Model) Transcribe(ctx context.Context, samples []float32, opts ...TranscribeOption) (Transcription, error) {
	if m.handle == 0 {
		return Transcription{}, fmt.Errorf("transcribe: model has been unloaded")
	}
	if len(samples) == 0 {
		return Transcription{}, fmt.Errorf("transcribe: empty samples")
	}

	var tcfg TranscribeConfig
	for _, opt := range opts {
		opt(&tcfg)
	}

	params, refs, err := m.buildFullParams(tcfg)
	if err != nil {
		return Transcription{}, fmt.Errorf("transcribe: %w", err)
	}
	defer refs.KeepAlive()

	ps, err := m.pool.acquire(ctx)
	if err != nil {
		return Transcription{}, fmt.Errorf("transcribe: %w", err)
	}
	defer m.pool.release(ps)

	// Once FullWithState starts, the state must stay owned until it returns.
	if err := ctx.Err(); err != nil {
		return Transcription{}, fmt.Errorf("transcribe: %w", err)
	}
	if err := whisper.FullWithState(m.handle, ps.state, params, samples); err != nil {
		return Transcription{}, fmt.Errorf("transcribe: %w", err)
	}

	tr := collectTranscription(m.handle, ps.state, tcfg.Language, tcfg.WordTimestamps, tcfg.OnSegment)
	tr.Duration = float64(len(samples)) / float64(whisper.SampleRate)
	return tr, nil
}

// TranscribeFile is a convenience wrapper that decodes audio from r
// via Decode and then runs Transcribe on the resulting samples. It is
// intended for HTTP handlers and CLI callers that have an io.Reader
// (form upload, file on disk) rather than pre-decoded PCM.
func (m *Model) TranscribeFile(ctx context.Context, r io.Reader, opts ...TranscribeOption) (Transcription, error) {
	samples, err := Decode(ctx, r)
	if err != nil {
		return Transcription{}, fmt.Errorf("transcribe-file: %w", err)
	}
	return m.Transcribe(ctx, samples, opts...)
}

// TranscribeChannels transcribes each supplied channel of 16 kHz mono
// float32 PCM separately and merges the results into a diarized
// transcript. Each channel is treated as one speaker, the common layout
// for call-center and meeting recordings where every participant has a
// dedicated channel. Pass the slices returned by DecodeChannels.
//
// Channels are transcribed sequentially. Each channel acquires and
// releases a whisper.State from the model's internal pool, so other
// goroutines may still run Transcribe against the same Model between
// channels. Empty channels are skipped.
func (m *Model) TranscribeChannels(ctx context.Context, channels [][]float32, opts ...TranscribeOption) (Diarization, error) {
	if m.handle == 0 {
		return Diarization{}, fmt.Errorf("transcribe-channels: model has been unloaded")
	}
	if len(channels) == 0 {
		return Diarization{}, fmt.Errorf("transcribe-channels: no channels")
	}

	var d Diarization
	for ch, samples := range channels {
		if len(samples) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return Diarization{}, fmt.Errorf("transcribe-channels: channel[%d]: %w", ch, err)
		}

		tr, err := m.Transcribe(ctx, samples, opts...)
		if err != nil {
			return Diarization{}, fmt.Errorf("transcribe-channels: channel[%d]: %w", ch, err)
		}

		d.Channels = append(d.Channels, ChannelTranscription{Channel: ch, Transcription: tr})
		for _, seg := range tr.Segments {
			d.Segments = append(d.Segments, DiarizedSegment{Channel: ch, Segment: seg})
		}
	}

	if len(d.Channels) == 0 {
		return Diarization{}, fmt.Errorf("transcribe-channels: all channels empty")
	}

	sort.SliceStable(d.Segments, func(i, j int) bool {
		return d.Segments[i].StartMs < d.Segments[j].StartMs
	})

	return d, nil
}

// TranscribeChannelsFile decodes audio from r into one 16 kHz mono
// float32 channel per source channel (via DecodeChannels) and then runs
// TranscribeChannels. Native multi-channel formats (WAV, FLAC) yield
// true per-channel diarization; formats that require ffmpeg are
// downmixed to a single channel before transcription.
func (m *Model) TranscribeChannelsFile(ctx context.Context, r io.Reader, opts ...TranscribeOption) (Diarization, error) {
	channels, err := DecodeChannels(ctx, r)
	if err != nil {
		return Diarization{}, fmt.Errorf("transcribe-channels-file: %w", err)
	}
	return m.TranscribeChannels(ctx, channels, opts...)
}

// =============================================================================

func (m *Model) buildFullParams(tcfg TranscribeConfig) (whisper.WhisperFullParams, whisper.StringRefs, error) {
	params := whisper.FullDefaultParams(transcribeSamplingStrategy(tcfg))

	switch {
	case tcfg.NThreads > 0:
		params.NThreads = tcfg.NThreads
	case m.cfg.NThreads > 0:
		params.NThreads = m.cfg.NThreads
	}
	applyFullParamOverrides(&params, tcfg)

	var refs whisper.StringRefs
	if err := refs.SetLanguage(&params, tcfg.Language); err != nil {
		return whisper.WhisperFullParams{}, whisper.StringRefs{}, fmt.Errorf("build-params: language: %w", err)
	}
	if err := refs.SetInitialPrompt(&params, tcfg.InitialPrompt); err != nil {
		return whisper.WhisperFullParams{}, whisper.StringRefs{}, fmt.Errorf("build-params: initial-prompt: %w", err)
	}
	refs.SetPromptTokens(&params, tcfg.PromptTokens)

	return params, refs, nil
}

func transcribeSamplingStrategy(tcfg TranscribeConfig) whisper.SamplingStrategy {
	if tcfg.BeamSize > 0 {
		return whisper.SamplingBeamSearch
	}
	return whisper.SamplingGreedy
}

func applyFullParamOverrides(params *whisper.WhisperFullParams, tcfg TranscribeConfig) {
	if tcfg.BeamSize > 0 {
		params.BeamSearchBeamSize = tcfg.BeamSize
	}
	if tcfg.Temperature != nil {
		params.Temperature = *tcfg.Temperature
	}
	if tcfg.TemperatureInc != nil {
		params.TemperatureInc = *tcfg.TemperatureInc
	}
	if tcfg.EntropyThreshold != nil {
		params.EntropyThold = *tcfg.EntropyThreshold
	}
	if tcfg.Translate {
		params.Translate = 1
	}
	if tcfg.NoTimestamps {
		params.NoTimestamps = 1
	}
	if tcfg.WordTimestamps {
		params.TokenTimestamps = 1
		params.SplitOnWord = 1
	}
	if tcfg.NoSpeechThreshold > 0 {
		params.NoSpeechThold = tcfg.NoSpeechThreshold
	}
	if tcfg.LogProbThreshold != nil {
		params.LogprobThold = *tcfg.LogProbThreshold
	}
	if tcfg.GreedyBestOf != nil {
		params.GreedyBestOf = *tcfg.GreedyBestOf
	}
	if tcfg.BeamSearchPatience != nil {
		params.BeamSearchPatience = *tcfg.BeamSearchPatience
	}
	if tcfg.LengthPenalty != nil {
		params.LengthPenalty = *tcfg.LengthPenalty
	}

	params.PrintProgress = 0
	params.PrintRealtime = 0
	params.PrintTimestamps = 0
}

func collectTranscription(handle whisper.Context, state whisper.State, requestedLang string, wordTimestamps bool, onSegment func(Segment)) Transcription {
	n := whisper.FullNSegmentsFromState(state)

	out := Transcription{
		Segments: make([]Segment, 0, n),
		Language: resolveLanguage(state, requestedLang),
	}

	var sb strings.Builder
	eot := whisper.TokenEOT(handle)
	for i := range n {
		seg := Segment{
			Index:        i,
			StartMs:      whisper.FullGetSegmentT0FromState(state, i) * 10,
			EndMs:        whisper.FullGetSegmentT1FromState(state, i) * 10,
			Text:         whisper.FullGetSegmentTextFromState(state, i),
			NoSpeechProb: whisper.FullGetSegmentNoSpeechProbFromState(state, i),
		}
		var probabilitySum float64
		var textTokens int
		for j := range whisper.FullNTokensFromState(state, i) {
			if whisper.FullGetTokenIDFromState(state, i, j) >= eot {
				continue
			}
			probabilitySum += float64(whisper.FullGetTokenPFromState(state, i, j))
			textTokens++
		}
		if textTokens > 0 {
			seg.TextConfidence = float32(probabilitySum / float64(textTokens))
		}
		out.Segments = append(out.Segments, seg)
		sb.WriteString(seg.Text)

		if onSegment != nil {
			onSegment(seg)
		}
	}

	out.Text = strings.TrimSpace(sb.String())
	if wordTimestamps {
		out.Words = collectWords(handle, state, n)
	}
	return out
}

func collectWords(handle whisper.Context, state whisper.State, nSegments int32) []Word {
	var words []Word
	eot := whisper.TokenEOT(handle)

	for i := range nSegments {
		var segmentWords []Word
		var pending string
		var startMs int64
		var endMs int64

		nTokens := whisper.FullNTokensFromState(state, i)
		for j := range nTokens {
			if whisper.FullGetTokenIDFromState(state, i, j) >= eot {
				continue
			}

			text := whisper.FullGetTokenTextFromState(handle, state, i, j)
			t0 := whisper.FullGetTokenT0FromState(state, i, j) * 10
			t1 := whisper.FullGetTokenT1FromState(state, i, j) * 10
			if text == "" || t0 < 0 || t1 < t0 {
				continue
			}

			if pending == "" {
				startMs = t0
			}
			pending += text
			endMs = t1
			if !utf8.ValidString(pending) {
				continue
			}

			segmentWords = appendWordPiece(segmentWords, pending, startMs, endMs)
			pending = ""
		}

		words = append(words, segmentWords...)
	}

	return words
}

func appendWordPiece(words []Word, piece string, startMs int64, endMs int64) []Word {
	text := strings.TrimSpace(piece)
	if text == "" {
		return words
	}

	startsWord := len(strings.TrimLeftFunc(piece, unicode.IsSpace)) != len(piece)
	if startsWord || len(words) == 0 {
		return append(words, Word{Text: text, StartMs: startMs, EndMs: endMs})
	}

	words[len(words)-1].Text += text
	words[len(words)-1].EndMs = endMs
	return words
}

// resolveLanguage reports the language for a transcription. When the
// caller pinned an explicit language, that is exactly what whisper.cpp
// used, so it is reported verbatim. This also avoids a whisper.cpp
// quirk: when a fixed language is supplied to a non-multilingual model,
// whisper_full_with_state never writes the per-state lang_id, so a
// pooled whisper.State reused after a DetectLanguage pass (which sets
// detect_language=1 and writes the detected id) would otherwise report
// that prior pass's stale language. Only when auto-detecting (empty or
// "auto") does whisper populate the state, so the detected id is read
// back in that case.
func resolveLanguage(state whisper.State, requestedLang string) string {
	if r := strings.ToLower(strings.TrimSpace(requestedLang)); r != "" && r != "auto" {
		return r
	}
	return whisper.LangStr(whisper.FullLangIDFromState(state))
}
