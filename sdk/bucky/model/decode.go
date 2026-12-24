package model

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"

	"github.com/ardanlabs/bucky/pkg/audio"
	"github.com/ardanlabs/kronk/sdk/tools/ffmpeg"
)

// A full 25 MiB upload of 8-bit mono PCM at the target rate fits. This
// bounds the resulting float32 audio to 100 MiB across all channels.
const maxDecodedSamples = 25 << 20

var loadFFmpeg = sync.OnceValues(func() (*ffmpeg.FFmpeg, error) {
	return ffmpeg.New("")
})

// Decode reads WAV, MP3 and FLAC in process and uses ffmpeg for other
// formats. It returns at most 26,214,400 samples of 16 kHz mono float32
// PCM. Malformed and oversized audio wrap audio.ErrUnsupportedFormat.
func Decode(ctx context.Context, r io.Reader) ([]float32, error) {
	channels, err := decodeAudio(ctx, r, false, maxDecodedSamples)
	if err != nil {
		return nil, err
	}
	return channels[0], nil
}

// DecodeChannels preserves source channels for WAV, MP3 and FLAC. Other
// formats are downmixed to mono by ffmpeg. Decode's 16 kHz sample limit
// applies to the sum of the returned channels.
func DecodeChannels(ctx context.Context, r io.Reader) ([][]float32, error) {
	return decodeAudio(ctx, r, true, maxDecodedSamples)
}

// Keep source errors separate from decoder failures. A codec may replace
// a read error with its own format error or even report a clean EOF.
type audioSource struct {
	ctx context.Context
	r   io.Reader
	err error
}

func (s *audioSource) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.err = err
	}
	return n, err
}

func decodeAudio(ctx context.Context, input io.Reader, separate bool, limit int) ([][]float32, error) {
	src := audioSource{ctx: ctx, r: input}
	r := bufio.NewReader(&src)
	head, err := peekAudioHeader(r)

	var channels [][]float32
	var fallback bool
	switch {
	case err != nil:
		err = fmt.Errorf("sniff: %w", err)
	case len(head) == 0:
		err = errors.New("empty audio")
	case bytes.HasPrefix(head, []byte("RIFF")) && (len(head) < 12 || string(head[8:]) == "WAVE"):
		channels, err = decodeWAV(r, separate, limit)
	case bytes.HasPrefix(head, []byte("fLaC")):
		channels, err = decodeFLAC(r, separate, limit)
	case len(head) >= 2 && head[0] == 0xff && head[1]&0xe6 == 0xe2:
		// Require both the MPEG sync and Layer III (01). ADTS AAC shares
		// the sync bits but has layer 00 and must go through ffmpeg.
		channels, err = decodeMP3(r, separate, limit)
	default:
		fallback = true
		channels, err = transcode(ctx, r, limit)
	}

	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case src.err != nil:
		return nil, fmt.Errorf("read audio: %w", src.err)
	case fallback && err != nil:
		// transcode distinguishes process failures from bad media.
		return nil, err
	case err != nil:
		return nil, fmt.Errorf("%w: %w", audio.ErrUnsupportedFormat, err)
	case len(channels) == 0 || len(channels[0]) == 0:
		return nil, fmt.Errorf("%w: no audio samples", audio.ErrUnsupportedFormat)
	}
	return channels, nil
}

// ID3v2 can precede both MP3 and AAC. Discard tags before identifying the
// codec, without allocating the tag size declared by the input.
func peekAudioHeader(r *bufio.Reader) ([]byte, error) {
	for {
		h, err := r.Peek(12)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		if !bytes.HasPrefix(h, []byte("ID3")) {
			return h, nil
		}
		if len(h) < 10 {
			return nil, errors.New("truncated ID3 header")
		}
		size := 0
		for _, v := range h[6:10] {
			if v > 127 {
				return nil, errors.New("invalid ID3 size")
			}
			size = size<<7 | int(v)
		}
		if h[3] == 4 && h[5]&0x10 != 0 {
			size += 10 // ID3v2.4 excludes the optional footer from its size.
		}
		if _, err := r.Discard(10 + size); err != nil {
			return nil, fmt.Errorf("truncated ID3 tag: %w", err)
		}
	}
}

// =============================================================================

// Stop ffmpeg on the first excess byte. Cmd.Run can report the process
// exit instead of a stdout write error, so check overflow independently.
type pcmOutput struct {
	buf       bytes.Buffer
	remaining int
	cancel    context.CancelFunc
	overflow  bool
}

func (p *pcmOutput) Write(data []byte) (int, error) {
	if len(data) > p.remaining {
		p.overflow = true
		p.cancel()
		return 0, errors.New("decoded audio exceeds sample limit")
	}
	p.remaining -= len(data)
	return p.buf.Write(data)
}

func transcode(ctx context.Context, r io.Reader, limit int) ([][]float32, error) {
	bin, err := loadFFmpeg()
	if err != nil {
		// Preserve both sentinels for callers without ffmpeg installed.
		return nil, fmt.Errorf("%w: %w", audio.ErrUnsupportedFormat, err)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	out := pcmOutput{remaining: limit * 2, cancel: cancel}
	err = bin.ToPCM16(ctx, &out, r)
	if out.overflow {
		return nil, fmt.Errorf("%w: decoded audio exceeds sample limit", audio.ErrUnsupportedFormat)
	}
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.Exited() {
			return nil, fmt.Errorf("%w: %w", audio.ErrUnsupportedFormat, err)
		}
		return nil, err
	}
	if out.buf.Len()%2 != 0 {
		return nil, errors.New("incomplete PCM16 sample")
	}
	return [][]float32{pcm16ToFloat32(out.buf.Bytes())}, nil
}

func pcm16ToFloat32(raw []byte) []float32 {
	n := len(raw) / 2
	out := make([]float32, n)
	for i := range n {
		s := int16(binary.LittleEndian.Uint16(raw[i*2:]))
		out[i] = float32(s) / 32768.0
	}
	return out
}
