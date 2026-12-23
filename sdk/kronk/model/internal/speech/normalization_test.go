package speech

import (
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speech/normalization"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

func TestKokoroSpeechTokenLimit(t *testing.T) {
	// Pass pre-normalized text through so the test controls the mapped runes.
	r, err := normalization.New(`{{ messages[0].content }}`, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	k := Kokoro{renderer: r, tokens: map[rune]bool{'ɑ': true}}
	p := Prompt{Voice: "af_heart", Text: strings.Repeat("ɑ", 510) + "#"}
	var input mtmd.HelperGenAudioInput
	if n, err := k.Prepare(t.Context(), 0, p, &input); err != nil || n != 510 {
		t.Fatalf("mapped tokens: got %d, %v, want 510, nil", n, err)
	}
	p.Text += "ɑ"
	if _, err := k.Prepare(t.Context(), 0, p, &input); err == nil {
		t.Error("accepted 511 mapped tokens")
	}
}

func TestTinyVocaSpeechSymbolLimit(t *testing.T) {
	r, err := normalization.New(`<bos> <pad> AH1 <eos> <bos> {{ messages[0].content }} <eos>`, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	v := TinyVoca{renderer: r}
	p := Prompt{Voice: "M2", Text: strings.Repeat("EH1 ", 508)}
	var input mtmd.HelperGenAudioInput
	if n, err := v.Prepare(t.Context(), 0, p, &input); err != nil || n != 509 {
		t.Fatalf("symbols across sentences: got %d, %v, want 509, nil", n, err)
	}
	p.Text += "T"
	if _, err := v.Prepare(t.Context(), 0, p, &input); err == nil {
		t.Error("accepted 510 symbols across sentences")
	}
}

func TestTinyVocaSpeechUnknownWordLimit(t *testing.T) {
	r, err := normalization.New(`{{ tts_g2p(messages[0].content) }} <eos>`, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	word := strings.Repeat("é", 256)
	v := TinyVoca{renderer: r, g2p: func(got string) (string, error) {
		if got != word {
			t.Errorf("pronunciation received %d bytes, want only the 512-byte word", len(got))
		}
		return "EH1", nil
	}}
	p := Prompt{Voice: "M2", Text: word}
	var input mtmd.HelperGenAudioInput
	if n, err := v.Prepare(t.Context(), 0, p, &input); err != nil || n != 1 {
		t.Fatalf("512-byte word: got %d, %v, want 1, nil", n, err)
	}
	p.Text += "x"
	if _, err := v.Prepare(t.Context(), 0, p, &input); err == nil {
		t.Error("accepted 513-byte word")
	}
}
