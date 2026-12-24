package model

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os/exec"
	"testing"
	"testing/iotest"

	"github.com/ardanlabs/bucky/pkg/audio"
)

func stereoWAV() []byte {
	return []byte("RIFF\x2c\x00\x00\x00WAVEfmt \x10\x00\x00\x00" +
		"\x01\x00\x02\x00\x80\x3e\x00\x00\x00\xfa\x00\x00\x04\x00\x10\x00" +
		"data\x08\x00\x00\x00\x00\x40\x00\xc0\x00\x20\x00\x20")
}

func TestDecodeWAVLimits(t *testing.T) {
	for _, tt := range []struct {
		name     string
		separate bool
		limit    int
		rate     uint32
		want     int
	}{
		{"mono", false, 2, 16000, 2},
		{"mono over", false, 1, 16000, 0},
		{"stereo", true, 4, 16000, 2},
		{"stereo over", true, 3, 16000, 0},
		{"upsample", false, 4, 8000, 4},
		{"upsample over", false, 3, 8000, 0},
		{"invalid rate", false, 4, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := stereoWAV()
			binary.LittleEndian.PutUint32(in[24:], tt.rate)
			got, err := decodeAudio(t.Context(), bytes.NewReader(in), tt.separate, tt.limit)
			if tt.want == 0 {
				if !errors.Is(err, audio.ErrUnsupportedFormat) || got != nil {
					t.Fatalf("got %v, %v, want no samples and invalid audio", got, err)
				}
				return
			}
			if err != nil || len(got[0]) != tt.want {
				t.Fatalf("got %v, %v, want %d frames", got, err, tt.want)
			}
			if tt.separate && (len(got) != 2 || got[0][0] != 0.5 || got[1][0] != -0.5) {
				t.Errorf("got %v, want separate channels", got)
			}
			if !tt.separate && (len(got) != 1 || got[0][0] != 0 || got[0][tt.want-1] != 0.25) {
				t.Errorf("got %v, want downmix", got)
			}
		})
	}
}

func TestDecodeMalformed(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input []byte
	}{
		{"missing data", stereoWAV()[:36]},
		{"truncated data", stereoWAV()[:51]},
		{"oversize data", append(stereoWAV()[:40], 0xfe, 0xff, 0xff, 0x7f)},
		{"oversize fmt", append(stereoWAV()[:16], 0xff, 0xff, 0xff, 0xff)},
		{"oversize metadata", append(stereoWAV()[:12], "JUNK\xff\xff\xff\xff"...)},
		{"oversize ID3", []byte("ID3\x04\x00\x00\x7f\x7f\x7f\x7f")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Decode(t.Context(), bytes.NewReader(tt.input)); !errors.Is(err, audio.ErrUnsupportedFormat) {
				t.Errorf("got %v, want invalid audio", err)
			}
		})
	}
}

func TestDecodeReadErrors(t *testing.T) {
	for _, cause := range []error{io.ErrClosedPipe, context.Canceled, context.DeadlineExceeded} {
		r := io.MultiReader(bytes.NewReader(stereoWAV()[:48]), iotest.ErrReader(cause))
		if _, err := Decode(t.Context(), r); !errors.Is(err, cause) || errors.Is(err, audio.ErrUnsupportedFormat) {
			t.Errorf("got %v, want only source error %v", err, cause)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Decode(ctx, bytes.NewReader(stereoWAV())); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want cancellation", err)
	}
}

func TestDecodeCompressedLimits(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable for fixture encoding")
	}
	for _, format := range []string{"mp3", "flac", "ogg"} {
		t.Run(format, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo:d=1", "-f", format, "pipe:1")
			in, err := cmd.Output()
			if err != nil {
				t.Skipf("cannot encode fixture: %v", err)
			}
			got, err := Decode(t.Context(), bytes.NewReader(in))
			if err != nil || len(got) < 15000 {
				t.Fatalf("got %d samples, %v, want about 1s", len(got), err)
			}
			if _, err := decodeAudio(t.Context(), bytes.NewReader(in), false, len(got)); err != nil {
				t.Errorf("exact limit: %v", err)
			}
			if partial, err := decodeAudio(t.Context(), bytes.NewReader(in), false, len(got)-1); !errors.Is(err, audio.ErrUnsupportedFormat) || partial != nil || errors.Is(err, context.Canceled) {
				t.Errorf("over limit: got %d channels, %v, want invalid audio", len(partial), err)
			}
		})
	}
}
