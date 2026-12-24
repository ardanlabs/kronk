package model

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"testing"
	"testing/iotest"

	"github.com/ardanlabs/bucky/pkg/audio"
	"github.com/ardanlabs/kronk/sdk/tools/ffmpeg"
)

// Two consecutive ID3v2 tags, the second with 8192 bytes of padding so
// skipping it must work across buffered reads.
func taggedAudio(data []byte) io.Reader {
	tags := []byte("ID3\x04\x00\x10\x00\x00\x00\x00" +
		"3DI\x04\x00\x10\x00\x00\x00\x00" +
		"ID3\x03\x00\x00\x00\x00\x40\x00")
	return io.MultiReader(bytes.NewReader(tags), bytes.NewReader(make([]byte, 8192)), bytes.NewReader(data))
}

func encodeMPEGFixture(t *testing.T, format string) (*ffmpeg.FFmpeg, []byte) {
	t.Helper()
	bin, err := ffmpeg.New("")
	if errors.Is(err, ffmpeg.ErrNotInstalled) {
		t.Skip("ffmpeg unavailable for fixture encoding")
	}
	if err != nil {
		t.Fatal(err)
	}
	wav, err := os.ReadFile("../../../examples/samples/which-animal.wav")
	if err != nil {
		t.Fatal(err)
	}
	data, err := bin.Encode(t.Context(), bytes.NewReader(wav), format)
	if err != nil {
		t.Fatal(err)
	}
	return bin, data
}

func TestDecodeADTS(t *testing.T) {
	bin, data := encodeMPEGFixture(t, "aac")
	pcm, err := bin.ToPCM16Bytes(t.Context(), bytes.NewReader(data))
	if err != nil || len(pcm) == 0 {
		t.Fatalf("ffmpeg: got %d PCM bytes, %v, want decoded audio", len(pcm), err)
	}
	want := pcm16ToFloat32(pcm)
	for _, tt := range []struct {
		name  string
		input io.Reader
	}{
		{"raw", bytes.NewReader(data)},
		{"tagged", taggedAudio(data)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode(t.Context(), tt.input)
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("got %d samples, %v, want ffmpeg's %d samples", len(got), err, len(want))
			}
		})
	}
	got, err := decodeAudio(t.Context(), taggedAudio(data), true, len(want)-1)
	if got != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
		t.Errorf("over limit: got %d channels, %v, want invalid audio", len(got), err)
	}
}

func TestDecodeMP3Mono(t *testing.T) {
	_, data := encodeMPEGFixture(t, "mp3")
	want, err := Decode(t.Context(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeAudio(t.Context(), taggedAudio(data), true, len(want))
	if err != nil || len(got) != 1 || !slices.Equal(got[0], want) {
		t.Fatalf("got %d channels, %v, want one channel of %d samples matching Decode", len(got), err, len(want))
	}
}

// A silent MPEG-1 Layer III frame at 128 kbps, 48 kHz. Zero side info
// means no spectral data, so stereo channels are identical by construction.
func silentMP3Frame(mode byte) []byte {
	frame := make([]byte, 384)
	copy(frame, []byte{0xff, 0xfb, 0x94, mode << 6})
	return frame
}

func TestDecodeMP3ChannelBudget(t *testing.T) {
	const samples = 1152 * 16000 / 48000
	for _, tt := range []struct {
		name     string
		mode     byte
		channels int
	}{
		{"mono", 3, 1},
		{"stereo", 0, 2},
		{"joint stereo", 1, 2},
		{"dual channel", 2, 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data := silentMP3Frame(tt.mode)
			mono, err := Decode(t.Context(), bytes.NewReader(data))
			if err != nil || len(mono) != samples {
				t.Fatalf("downmix: got %d samples, %v, want %d", len(mono), err, samples)
			}
			limit := samples * tt.channels
			got, err := decodeAudio(t.Context(), taggedAudio(data), true, limit)
			if err != nil || len(got) != tt.channels {
				t.Fatalf("exact limit: got %d channels, %v, want %d", len(got), err, tt.channels)
			}
			for i, ch := range got {
				if !slices.Equal(ch, mono) {
					t.Errorf("channel %d: got %d samples, want the %d downmixed samples", i, len(ch), samples)
				}
			}
			partial, err := decodeAudio(t.Context(), bytes.NewReader(data), true, limit-1)
			if partial != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
				t.Errorf("over limit: got %d channels, %v, want invalid audio", len(partial), err)
			}
		})
	}
}

func TestDecodeMP3ChannelChange(t *testing.T) {
	const samples = 1152 * 16000 / 48000
	for _, modes := range [][]byte{{3, 0}, {0, 3}, {3, 3, 1, 3}} {
		var data []byte
		for _, mode := range modes {
			data = append(data, silentMP3Frame(mode)...)
		}
		frames := len(modes) * samples
		got, err := decodeAudio(t.Context(), bytes.NewReader(data), true, 2*frames)
		if err != nil || len(got) != 2 || len(got[0]) != frames || len(got[1]) != frames {
			t.Errorf("modes %v: got %d channels, %v, want two channels of %d samples", modes, len(got), err, frames)
		}
		if got, err := decodeAudio(t.Context(), bytes.NewReader(data), true, 2*frames-1); got != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
			t.Errorf("modes %v: got %d channels, %v, want over limit", modes, len(got), err)
		}
	}
}

func TestDecodeMalformedMPEG(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input []byte
	}{
		{"short ID3", []byte("ID3\x04")},
		{"invalid ID3 size", []byte("ID3\x04\x00\x00\x80\x00\x00\x00")},
		{"short frame header", []byte{0xff, 0xfb, 0x94}},
		{"truncated frame", silentMP3Frame(3)[:24]},
		// go-mp3 scans past invalid headers. Never use a rejected header's
		// mono mode to account for a later stereo frame.
		{"reserved emphasis", append([]byte{0xff, 0xfb, 0x94, 0xc2}, silentMP3Frame(0)...)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeChannels(t.Context(), bytes.NewReader(tt.input))
			if got != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
				t.Errorf("got %d channels, %v, want invalid audio", len(got), err)
			}
		})
	}
	r := io.MultiReader(bytes.NewReader([]byte("ID3\x04\x00\x00\x00\x00\x40\x00xx")), iotest.ErrReader(io.ErrClosedPipe))
	if _, err := Decode(t.Context(), r); !errors.Is(err, io.ErrClosedPipe) || errors.Is(err, audio.ErrUnsupportedFormat) {
		t.Errorf("skipping tag: got %v, want source error", err)
	}
}
