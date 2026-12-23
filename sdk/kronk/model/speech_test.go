package model

import (
	"encoding/binary"
	"errors"
	"testing"
)

func TestSpeechReferenceChunks(t *testing.T) {
	// One sample of 8 kHz mono PCM16. Keep the RIFF length correct even
	// when an inner chunk is malformed so each case reaches the chunk walk.
	pcm := func(channels, alignment uint16) string {
		order := binary.LittleEndian
		b := order.AppendUint32([]byte("fmt "), 16)
		b = order.AppendUint16(b, 1)
		b = order.AppendUint16(b, channels)
		b = order.AppendUint32(b, 8000)
		b = order.AppendUint32(b, 16000)
		b = order.AppendUint16(b, alignment)
		return string(order.AppendUint16(b, 16))
	}
	format := pcm(1, 2)
	const data = "data\x02\x00\x00\x00\x01\x00"
	const junk = "JUNK\x03\x00\x00\x00abc"
	for _, tc := range []struct {
		name   string
		chunks string
		want   error
	}{
		{"plain", format + data, nil},
		{"padded metadata", format + junk + "\x00" + data, nil},
		{"missing padding", format + data + junk, ErrInvalidRequest},
		{"truncated header", format + data + "JUNK", ErrInvalidRequest},
		{"oversized chunk", format + data + "JUNK\xff\xff\xff\xff", ErrInvalidRequest},
		{"duplicate format", format + format + data, ErrInvalidRequest},
		{"duplicate data", format + data + data, ErrInvalidRequest},
		{"odd PCM size", format + "data\x01\x00\x00\x00x\x00", ErrInvalidRequest},
		{"stereo", pcm(2, 2) + data, ErrInvalidRequest},
		{"bad alignment", pcm(1, 4) + data, ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wav := []byte("RIFF\x00\x00\x00\x00WAVE" + tc.chunks)
			binary.LittleEndian.PutUint32(wav[4:8], uint32(len(wav)-8))
			if err := validateSpeechReference(SpeechReference{Audio: wav}); !errors.Is(err, tc.want) {
				t.Errorf("validateSpeechReference: got %v, want %v", err, tc.want)
			}
		})
	}
}
