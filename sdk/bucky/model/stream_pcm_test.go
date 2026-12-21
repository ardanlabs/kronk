package model

import (
	"slices"
	"testing"

	"github.com/ardanlabs/bucky/pkg/whisper"
)

func TestStream_ResetPCM(t *testing.T) {
	for _, tt := range []struct {
		name   string
		format AudioFormat
		before []byte
		after  []byte
		opts   []ResetOption
		want   []float32
	}{
		{
			name:   "partial int16",
			format: AudioFormat{SampleRate: 16000, Channels: 1, Sample: Int16LE},
			before: []byte{0x11},
			after:  []byte{0x00, 0x40, 0x00, 0xc0},
			want:   []float32{0.5, -0.5},
		},
		{
			name:   "partial float32",
			format: AudioFormat{SampleRate: 16000, Channels: 1, Sample: Float32LE},
			before: []byte{0x11, 0x22, 0x33},
			after:  []byte{0x00, 0x00, 0x00, 0xbf},
			want:   []float32{-0.5},
		},
		{
			name:   "missing stereo channel",
			format: AudioFormat{SampleRate: 16000, Channels: 2, Sample: Int16LE},
			before: []byte{0x00, 0xc0},
			after:  []byte{0x00, 0x40, 0x00, 0x00},
			opts:   []ResetOption{WithFlushPending(false)},
			want:   []float32{0.25},
		},
		{
			// The resampler holds a lone sample for interpolation with the
			// next block. Only the new session's -0.5 and +0.5 should mix.
			name:   "resampler history",
			format: AudioFormat{SampleRate: 8000, Channels: 1, Sample: Int16LE},
			before: []byte{0x00, 0x20},
			after:  []byte{0x00, 0xc0, 0x00, 0x40},
			want:   []float32{-0.5, 0},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got []float32
			decode := func(samples []float32, _ bool, _ []whisper.Token) (Transcription, []whisper.Token, error) {
				got = append(got, samples...)
				return Transcription{}, nil, nil
			}
			cfg := StreamConfig{DisableVAD: true, PartialEveryMs: -1}.withDefaults()
			s := newStream(cfg, decode, func() {})
			defer s.Close()
			ctx := t.Context()
			if err := s.FeedPCM(ctx, tt.before, tt.format); err != nil {
				t.Fatal(err)
			}
			if err := s.Reset(ctx, tt.opts...); err != nil {
				t.Fatal(err)
			}

			// Split the first frame across calls within the new session.
			if err := s.FeedPCM(ctx, tt.after[:1], tt.format); err != nil {
				t.Fatal(err)
			}
			if err := s.FeedPCM(ctx, tt.after[1:], tt.format); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("decoded samples: got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStream_ResetConcurrentFeedPCM(t *testing.T) {
	fd := &fakeDecoder{}
	s := newStream(StreamConfig{DisableVAD: true, PartialEveryMs: -1}.withDefaults(), fd.decode, func() {})
	defer s.Close()
	ctx := t.Context()
	f := AudioFormat{SampleRate: 8000, Channels: 1, Sample: Int16LE}

	// A lone sample and a trailing byte touch both conversion buffers but
	// produce no queued audio. Either side of the concurrent reset is valid.
	done := make(chan error, 1)
	go func() { done <- s.Reset(ctx) }()
	if err := s.FeedPCM(ctx, []byte{0x00, 0x20, 0x11}, f); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := s.Reset(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.FeedPCM(ctx, []byte{0x00, 0x40}, f); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if got := len(fd.promptCalls()); got != 0 {
		t.Errorf("decodes after isolated samples: got %d, want 0", got)
	}
}
