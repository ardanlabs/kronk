package model

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/ardanlabs/bucky/pkg/audio"
	"github.com/hajimehoshi/go-mp3"
	"github.com/mewkiz/flac"
)

// Accumulate only target-rate samples. A whole-file decoder would expand
// compressed, high-rate, multichannel audio before we could check its size.
type sampleBuffer struct {
	rate       int
	frames     int64
	limit      int
	floatPCM   bool
	channels   [][]float32
	resamplers []*audio.Resampler
	last       []float32
}

func newSampleBuffer(rate, channels int, separate bool, limit int) (*sampleBuffer, error) {
	if rate <= 0 || channels <= 0 {
		return nil, errors.New("invalid sample rate or channel count")
	}
	if !separate {
		channels = 1
	}
	b := sampleBuffer{
		rate:       rate,
		limit:      limit / channels,
		channels:   make([][]float32, channels),
		resamplers: make([]*audio.Resampler, channels),
		last:       make([]float32, channels),
	}
	for i := range channels {
		b.resamplers[i] = audio.NewResampler(rate, audio.TargetSampleRate)
	}
	return &b, nil
}

func (b *sampleBuffer) outputFrames() int64 {
	return b.frames * audio.TargetSampleRate / int64(b.rate)
}

func (b *sampleBuffer) add(samples []float32, channels int) error {
	b.frames += int64(len(samples) / channels)
	// Check before Process allocates, especially for very low sample rates.
	if b.outputFrames() > int64(b.limit) {
		return errors.New("decoded audio exceeds sample limit")
	}
	// Float WAV can carry NaN or infinities, even in samples that would
	// disappear during downsampling. Finite values can overflow in a mix.
	if b.floatPCM && !finiteSamples(samples) {
		return errors.New("nonfinite WAV sample")
	}
	if len(b.channels) == 1 && channels > 1 {
		samples = audio.DownmixToMono(samples, channels)
		if b.floatPCM && !finiteSamples(samples) {
			return errors.New("nonfinite WAV downmix")
		}
		channels = 1
	}
	for i, ch := range audio.SplitChannels(samples, channels) {
		b.last[i] = ch[len(ch)-1]
		block := b.resamplers[i].Process(ch)
		if b.floatPCM && b.rate != audio.TargetSampleRate && !finiteSamples(block) {
			return errors.New("nonfinite resampled WAV sample")
		}
		remaining := b.limit - len(b.channels[i])
		b.channels[i] = append(b.channels[i], block[:min(len(block), remaining)]...)
	}
	return nil
}

func finiteSamples(samples []float32) bool {
	for _, sample := range samples {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
			return false
		}
	}
	return true
}

// The streaming interpolator waits for a following sample. At EOF match
// ResampleLinear's length and repeat the final sample for the last interval.
func (b *sampleBuffer) finish() [][]float32 {
	n := int(b.outputFrames())
	for i, ch := range b.channels {
		for len(ch) < n {
			ch = append(ch, b.last[i])
		}
		b.channels[i] = ch[:n]
	}
	return b.channels
}

// =============================================================================

// Read only the fixed fields of fmt and skip metadata without allocating
// declared chunk sizes. Feed the upstream PCM decoder small complete WAV
// blocks so it never allocates based on an unverified length.
func decodeWAV(r io.Reader, separate bool, limit int) ([][]float32, error) {
	var header [44]byte
	if _, err := io.ReadFull(r, header[:12]); err != nil {
		return nil, fmt.Errorf("WAV header: %w", err)
	}
	le := binary.LittleEndian
	var chunk [8]byte
	for {
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return nil, fmt.Errorf("missing WAV data: %w", err)
		}
		size := int64(le.Uint32(chunk[4:]))
		remaining := size + size%2
		switch string(chunk[:4]) {
		case "fmt ":
			if size < 16 {
				return nil, errors.New("short WAV format chunk")
			}
			copy(header[12:], "fmt ")
			le.PutUint32(header[16:], 16)
			if _, err := io.ReadFull(r, header[20:36]); err != nil {
				return nil, fmt.Errorf("WAV format: %w", err)
			}
			remaining -= 16
			if le.Uint16(header[20:]) == 0xfffe && size >= 40 {
				var extension [24]byte
				if _, err := io.ReadFull(r, extension[:]); err != nil {
					return nil, fmt.Errorf("WAV extension: %w", err)
				}
				copy(header[20:22], extension[8:10])
				remaining -= 24
			}
		case "data":
			copy(header[36:], "data")
			return decodeWAVData(r, header, size, separate, limit)
		}
		if _, err := io.CopyN(io.Discard, r, remaining); err != nil {
			return nil, fmt.Errorf("truncated WAV chunk: %w", err)
		}
	}
}

func decodeWAVData(r io.Reader, header [44]byte, size int64, separate bool, limit int) ([][]float32, error) {
	le := binary.LittleEndian
	channels := int(le.Uint16(header[22:]))
	rate := int(le.Uint32(header[24:]))
	bits := int(le.Uint16(header[34:]))
	frameBytes := int64(channels * (bits / 8))
	if bits%8 != 0 || bits > 32 || frameBytes == 0 || frameBytes > 65535 || size == 0 || size%frameBytes != 0 {
		return nil, errors.New("invalid WAV frame size or missing format")
	}
	b, err := newSampleBuffer(rate, channels, separate, limit)
	if err != nil {
		return nil, err
	}
	b.floatPCM = le.Uint16(header[20:]) == 3 // WAVE_FORMAT_IEEE_FLOAT
	var data [65536]byte
	block := int64(len(data)) / frameBytes * frameBytes
	var samples []float32
	for size > 0 {
		n := min(size, block)
		if _, err := io.ReadFull(r, data[:n]); err != nil {
			return nil, fmt.Errorf("truncated WAV data: %w", err)
		}
		le.PutUint32(header[4:], uint32(n+36))
		le.PutUint32(header[40:], uint32(n))
		blockReader := io.MultiReader(bytes.NewReader(header[:]), bytes.NewReader(data[:n]))
		samples, _, _, err = audio.DecodeWAVInto(samples, blockReader)
		if err != nil {
			return nil, err
		}
		if err := b.add(samples, channels); err != nil {
			return nil, err
		}
		size -= n
	}
	return b.finish(), nil
}

// =============================================================================

// peekMP3Mono leaves the next frame header for go-mp3. Between frames the
// decoder scans for sync, including past a padding byte in MPEG-2 streams.
func peekMP3Mono(r *bufio.Reader, first bool) (bool, error) {
	for {
		h, err := r.Peek(4)
		if err != nil {
			return false, err
		}
		version := h[1] >> 3 & 3
		bitrate := h[2] >> 4
		rate := h[2] >> 2 & 3
		emphasis := h[3] & 3
		if h[0] == 0xff && h[1]&0xe6 == 0xe2 && version != 1 && bitrate != 15 && rate != 3 && emphasis != 2 {
			if bitrate == 0 {
				return false, errors.New("unsupported free bitrate MP3")
			}
			return h[3]>>6 == 3, nil
		}
		if first {
			return false, errors.New("invalid MP3 frame header")
		}
		if _, err := r.Discard(1); err != nil {
			return false, err
		}
	}
}

func decodeMP3(r *bufio.Reader, separate bool, limit int) ([][]float32, error) {
	mono, err := peekMP3Mono(r, true)
	if err != nil {
		return nil, fmt.Errorf("MP3 header: %w", err)
	}

	d, err := mp3.NewDecoder(r)
	if err != nil {
		return nil, err
	}
	// go-mp3 duplicates mono into stereo PCM16. Feed both channels to
	// add, but downmix and budget them as one for a mono source.
	b, err := newSampleBuffer(d.SampleRate(), 2, separate && !mono, limit)
	if err != nil {
		return nil, err
	}
	// NewDecoder buffers the first frame. Each Read with room for 1152
	// stereo samples consumes one frame, leaving the next header at r.
	var buf [1152 * 4]byte
	for {
		n, err := d.Read(buf[:])
		if errors.Is(err, io.EOF) {
			return b.finish(), nil
		}
		if err != nil {
			return nil, err
		}
		if n%4 != 0 {
			return nil, errors.New("incomplete MP3 sample frame")
		}
		if separate && !mono && len(b.channels) == 1 {
			// A later stereo frame needs two complete timelines. Duplicate
			// the mono prefix and interpolation state only if both fit.
			b.limit = limit / 2
			if b.outputFrames() > int64(b.limit) {
				return nil, errors.New("decoded audio exceeds sample limit")
			}
			b.channels = append(b.channels, slices.Clone(b.channels[0]))
			b.resamplers = append(b.resamplers, new(*b.resamplers[0]))
			b.last = append(b.last, b.last[0])
		}
		if err := b.add(pcm16ToFloat32(buf[:n]), 2); err != nil {
			return nil, err
		}
		if separate && mono {
			mono, err = peekMP3Mono(r, false)
			if errors.Is(err, io.EOF) {
				return b.finish(), nil
			}
			if err != nil {
				return nil, err
			}
		}
	}
}

func decodeFLAC(r io.Reader, separate bool, limit int) ([][]float32, error) {
	s, err := flac.New(r)
	if err != nil {
		return nil, err
	}
	defer s.Close()
	if s.Info == nil || s.Info.BitsPerSample == 0 {
		return nil, errors.New("invalid FLAC stream info")
	}
	channels := int(s.Info.NChannels)
	b, err := newSampleBuffer(int(s.Info.SampleRate), channels, separate, limit)
	if err != nil {
		return nil, err
	}
	scale := float32(int64(1) << (s.Info.BitsPerSample - 1))
	for {
		frame, err := s.ParseNext()
		if errors.Is(err, io.EOF) {
			if want := s.Info.NSamples; want != 0 && uint64(b.frames) != want {
				return nil, fmt.Errorf("FLAC sample count: got %d, want %d", b.frames, want)
			}
			return b.finish(), nil
		}
		if err != nil {
			return nil, err
		}
		if len(frame.Subframes) != channels || len(frame.Subframes[0].Samples) == 0 {
			return nil, errors.New("invalid FLAC frame")
		}
		n := len(frame.Subframes[0].Samples)
		samples := make([]float32, n*channels)
		for c, sub := range frame.Subframes {
			if len(sub.Samples) != n {
				return nil, errors.New("inconsistent FLAC subframe lengths")
			}
			for i, v := range sub.Samples {
				samples[i*channels+c] = float32(v) / scale
			}
		}
		if err := b.add(samples, channels); err != nil {
			return nil, err
		}
	}
}
