package ffmpeg

import (
	"bytes"
	"testing"
)

func TestStderrTail(t *testing.T) {
	var tail stderrTail
	var all []byte
	for _, p := range [][]byte{[]byte("start"), bytes.Repeat([]byte("x"), stderrTailBytes+1), []byte("end")} {
		n, err := tail.Write(p)
		if err != nil || n != len(p) {
			t.Fatalf("write: got %d, %v, want %d, nil", n, err, len(p))
		}
		all = append(all, p...)
		want := all[max(0, len(all)-stderrTailBytes):]
		if !bytes.Equal(tail, want) {
			t.Fatalf("stderr tail: got %d bytes, want final %d bytes", len(tail), len(want))
		}
	}
}
