package model

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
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

func TestDecodeFloatWAV(t *testing.T) {
	for _, tt := range []struct {
		name              string
		channels          uint16
		a, b              float32
		invalid, overflow bool
	}{
		{"finite", 1, 0.5, -0.25, false, false},
		{"NaN", 1, 0, float32(math.NaN()), true, false},
		{"positive infinity", 1, float32(math.Inf(1)), 0, true, false},
		{"negative infinity", 2, 0, float32(math.Inf(-1)), true, false},
		{"downmix overflow", 2, math.MaxFloat32, math.MaxFloat32, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := stereoWAV()
			le := binary.LittleEndian
			le.PutUint16(in[20:], 3) // IEEE float
			le.PutUint16(in[22:], tt.channels)
			le.PutUint32(in[28:], 16000*4*uint32(tt.channels))
			le.PutUint16(in[32:], 4*tt.channels)
			le.PutUint16(in[34:], 32)
			le.PutUint32(in[44:], math.Float32bits(tt.a))
			le.PutUint32(in[48:], math.Float32bits(tt.b))

			mono, err := Decode(t.Context(), bytes.NewReader(in))
			if tt.invalid || tt.overflow {
				if mono != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
					t.Errorf("Decode: got %v, %v, want invalid audio without samples", mono, err)
				}
			} else if err != nil || len(mono) != 2 || mono[0] != tt.a || mono[1] != tt.b {
				t.Errorf("Decode: got %v, %v, want original samples", mono, err)
			}
			channels, err := DecodeChannels(t.Context(), bytes.NewReader(in))
			if tt.invalid {
				if channels != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
					t.Errorf("DecodeChannels: got %v, %v, want invalid audio without samples", channels, err)
				}
			} else if err != nil || len(channels) != int(tt.channels) || channels[0][0] != tt.a {
				t.Errorf("DecodeChannels: got %v, %v, want original channels", channels, err)
			}
		})
	}
}

func TestDecodeFLACFrameCount(t *testing.T) {
	// Two 1024-sample frames of stereo silence at 44.1 kHz. Each encoded
	// frame occupies 14 bytes. STREAMINFO reports 2048 source samples.
	in, err := hex.DecodeString("664c6143000000220400040000000e00000e0ac442f0000008000829f717" +
		"40aab1ab98b33eae21dee1228400000e0600000066666d70656700000000" +
		"fff8a91800070000000000007646fff8a9180100000000000000e133")
	if err != nil {
		t.Fatal(err)
	}
	channels, err := DecodeChannels(t.Context(), bytes.NewReader(in))
	if err != nil || len(channels) != 2 || len(channels[0]) != 2048*16000/44100 {
		t.Fatalf("intact: got %d channels, %v, want both resampled channels", len(channels), err)
	}
	in = in[:len(in)-14]
	if got, err := Decode(t.Context(), bytes.NewReader(in)); got != nil || !errors.Is(err, audio.ErrUnsupportedFormat) {
		t.Errorf("truncated: got %d samples, %v, want invalid audio without samples", len(got), err)
	}
	in[24] = 0 // Set the only nonzero byte of the sample count to zero (unknown).
	if got, err := Decode(t.Context(), bytes.NewReader(in)); err != nil || len(got) != 1024*16000/44100 {
		t.Errorf("unknown length: got %d samples, %v, want one resampled frame", len(got), err)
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
