package model

import (
	"fmt"
	"strings"
	"testing"
)

func TestVocabEOGAfterPendingStop(t *testing.T) {
	withCleanRegistry(t)
	for _, stream := range []bool{false, true} {
		for _, tc := range []struct {
			stops       []string
			input, want string
		}{
			{nil, "S", "S"},
			{[]string{"STOP"}, "S", "S"},
			{[]string{"STOP"}, "STOP", ""},
		} {
			sm := selectParser(Fingerprint{Architecture: "inkling2"}).NewStateMachine()
			classifyPiece(sm, "<|content_text|>", true)
			ch := make(chan ChatResponse, 2)
			s := slot{stateMachine: sm, job: &chatJob{ctx: t.Context(), ch: ch, params: Params{Stream: stream}}}
			e := batchEngine{model: &Model{log: noopLog}}
			s.stopGate = newStopGate(tc.stops)
			piece := stopPiece{content: tc.input}
			accountStopPiece(&s, piece)
			pieces := []stopPiece{piece}
			var matched bool
			if s.stopGate != nil {
				pieces, matched = s.stopGate.feed(piece)
			}
			if outcome := e.processStopPieces(&s, pieces); outcome.err != nil || outcome.parserEOG {
				t.Fatalf("processing %q: %+v", tc.input, outcome)
			}
			if !matched {
				if err := e.consumeVocabEOG(&s, sm.(VocabEOGConsumer), "<|content_model_end_sampling|>"); err != nil {
					t.Fatal(err)
				}
			}
			if err := e.flushSlotOutput(&s, &Usage{}); err != nil {
				t.Fatal(err)
			}
			if s.finalContent.String() != tc.want || s.completionTokens != 1 || s.finalTooling.Len() != 0 {
				t.Errorf("%q stream=%t: got %q, %d tokens, tooling %q, want %q once", tc.input, stream, s.finalContent.String(), s.completionTokens, s.finalTooling.String(), tc.want)
			}
			if stream && tc.want != "" {
				if len(ch) != 1 || (<-ch).Choices[0].Delta.Content != tc.want {
					t.Errorf("%q: want one delta with %q", tc.input, tc.want)
				}
			} else if len(ch) != 0 {
				t.Errorf("%q: got unexpected delta", tc.input)
			}
		}
	}
}

func TestMuseStopInsideSeparator(t *testing.T) {
	p := selectDefaultParser(Fingerprint{Architecture: "muse-glimmer"})
	e := batchEngine{model: &Model{parser: p, log: noopLog}}
	for _, tc := range []struct {
		header  string
		special bool
		answer  string
		tool    string
	}{
		{" to=self", true, "", ""},
		{" to=geo.lookup", true, "", "<|start|>assistant to=geo.lookup"},
		{" to=self", false, " to=self<|mes", ""},
		{"literal ", false, "literal <|mes", ""},
	} {
		s := slot{
			stateMachine: p.NewStateMachine(), stopGate: newStopGate([]string{"sage|>"}),
			job: &chatJob{ctx: t.Context(), ch: make(chan ChatResponse, 4), params: Params{Stream: true}},
		}
		for _, piece := range []stopPiece{{content: tc.header}, {content: "<|message|>", special: tc.special}} {
			accountStopPiece(&s, piece)
			pieces, matched := s.stopGate.feed(piece)
			if out := e.processStopPieces(&s, pieces); out.err != nil || out.parserEOG {
				t.Fatalf("processing %q: %+v", piece.content, out)
			}
			if matched {
				s.stopSource = "request-stop"
				break
			}
		}
		if s.stopSource != "request-stop" {
			t.Fatal("request stop did not match")
		}
		if err := e.flushSlotOutput(&s, &Usage{}); err != nil {
			t.Fatal(err)
		}
		if s.finalContent.String() != tc.answer || s.finalTooling.String() != tc.tool || s.finalReasoning.Len() != 0 {
			t.Errorf("%q special=%t: got answer %q, tool %q, reasoning %q, want answer %q, tool %q only", tc.header, tc.special, s.finalContent.String(), s.finalTooling.String(), s.finalReasoning.String(), tc.answer, tc.tool)
		}
		if tc.tool != "" {
			calls := p.ToolCall(t.Context(), nil, s.finalTooling.String())
			if len(calls) != 1 || calls[0].Status != 2 || calls[0].Raw != tc.tool {
				t.Errorf("got %+v, want one failed call for %q", calls, tc.tool)
			}
		}
	}
}

func BenchmarkStopGatePartialPrefix(b *testing.B) {
	for _, n := range []int{1024, 2048, 4096} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			stops := []string{strings.Repeat("a", n) + "b"}
			b.ReportAllocs()
			for b.Loop() {
				gate := newStopGate(stops)
				for range n {
					gate.feed(stopPiece{content: "a"})
				}
				if len(gate.flush()) != n {
					b.Fatal("lost pending prefix")
				}
			}
		})
	}
}

func TestStopGate(t *testing.T) {
	tests := []struct {
		name        string
		stops       []string
		pieces      []string
		want        []string
		wantMatch   bool
		wantPending string
	}{
		{name: "cross-piece match", stops: []string{"STOP"}, pieces: []string{"hello ST", "OP later"}, want: []string{"hello "}, wantMatch: true},
		{name: "false prefix preserves pieces", stops: []string{"STOP"}, pieces: []string{"hello ST", "X"}, want: []string{"hello ST", "X"}},
		{name: "match truncates piece", stops: []string{"STOP"}, pieces: []string{"hello STOP later"}, want: []string{"hello "}, wantMatch: true},
		{name: "causal completion beats earlier start", stops: []string{"abcde", "bc"}, pieces: []string{"abc"}, want: []string{"a"}, wantMatch: true},
		{name: "request order tie", stops: []string{"abc", "bc"}, pieces: []string{"abc"}, wantMatch: true},
		{name: "shorter tie first", stops: []string{"bc", "abc"}, pieces: []string{"a", "b", "c"}, want: []string{"a"}, wantMatch: true},
		{name: "repeated prefix fallback", stops: []string{"ababac"}, pieces: []string{"xaba", "ba", "ba", "c"}, want: []string{"xab"}, wantMatch: true},
		{name: "ambiguous suffix", stops: []string{"STOP"}, pieces: []string{"hello", " ST"}, want: []string{"hello"}, wantPending: " ST"},
		{name: "single byte stop", stops: []string{"X"}, pieces: []string{"beforeXafter"}, want: []string{"before"}, wantMatch: true},
		{name: "multibyte stop", stops: []string{"🌍END"}, pieces: []string{"hello 🌍", "END later"}, want: []string{"hello "}, wantMatch: true},
		{name: "multicodepoint stop", stops: []string{"終わり"}, pieces: []string{"text 終", "わ", "り later"}, want: []string{"text "}, wantMatch: true},
		{name: "exact codepoints do not normalize", stops: []string{"é"}, pieces: []string{"cafe", "\u0301"}, want: []string{"cafe", "\u0301"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gate := newStopGate(tt.stops)
			var got []string
			matched := false
			for _, content := range tt.pieces {
				emitted, match := gate.feed(stopPiece{content: content})
				for _, piece := range emitted {
					got = append(got, piece.content)
				}
				if match {
					matched = true
					break
				}
			}
			if !matched && tt.wantPending == "" {
				for _, piece := range gate.flush() {
					got = append(got, piece.content)
				}
			}
			if strings.Join(got, "") != strings.Join(tt.want, "") {
				t.Errorf("content: got %q, want %q", got, tt.want)
			}
			if matched != tt.wantMatch {
				t.Errorf("matched: got %t, want %t", matched, tt.wantMatch)
			}
			if tt.wantPending != "" {
				var pending strings.Builder
				for _, piece := range gate.flush() {
					pending.WriteString(piece.content)
				}
				if pending.String() != tt.wantPending {
					t.Errorf("pending: got %q, want %q", pending.String(), tt.wantPending)
				}
			}
		})
	}
}

func TestStopGateMatchesCodepointSplitAcrossUTF8Bytes(t *testing.T) {
	world := []byte("🌍")
	chunks := [][]byte{
		append([]byte("hello "), world[:2]...),
		append(append([]byte{}, world[2:]...), 'E'),
		[]byte("ND later"),
	}

	gate := newStopGate([]string{"🌍END"})
	var utf8Buf []byte
	var output strings.Builder
	matched := false
	for _, chunk := range chunks {
		utf8Buf = append(utf8Buf, chunk...)
		complete, remainder := extractCompleteUTF8(utf8Buf)
		content := string(complete)
		utf8Buf = append(utf8Buf[:0], remainder...)
		if content == "" {
			continue
		}

		emitted, match := gate.feed(stopPiece{content: content})
		for _, piece := range emitted {
			output.WriteString(piece.content)
		}
		if match {
			matched = true
			break
		}
	}

	if !matched {
		t.Fatal("matched: got false, want true")
	}
	if got, want := output.String(), "hello "; got != want {
		t.Errorf("content: got %q, want %q", got, want)
	}
	if len(utf8Buf) != 0 {
		t.Errorf("UTF-8 remainder: got %v, want empty", utf8Buf)
	}
}

func TestStopGateOmitsLogprobForTruncatedPiece(t *testing.T) {
	logprob := &ContentLogprob{}
	gate := newStopGate([]string{"STOP"})
	emitted, matched := gate.feed(stopPiece{content: "visibleSTOP", logprob: logprob})
	if !matched {
		t.Fatal("matched: got false, want true")
	}
	if len(emitted) != 1 || emitted[0].content != "visible" {
		t.Fatalf("emitted: got %+v, want visible", emitted)
	}
	if emitted[0].logprob != nil {
		t.Error("logprob: got entry, want nil for truncated piece")
	}
}

func TestStopGateUnicodeOverlapFlushAndBounds(t *testing.T) {
	gate := newStopGate([]string{"🌍END", "END"})
	inputs := []string{"hello 🌍", "E", "X", " and ", "END"}
	var output strings.Builder
	for _, input := range inputs {
		emitted, matched := gate.feed(stopPiece{content: input})
		for _, piece := range emitted {
			output.WriteString(piece.content)
		}
		if len(gate.pending) > len("🌍END") {
			t.Fatalf("pending pieces: got %d, want at most %d", len(gate.pending), len("🌍END"))
		}
		if matched {
			break
		}
	}
	if got, want := output.String(), "hello 🌍EX and "; got != want {
		t.Errorf("content: got %q, want %q", got, want)
	}

	gate = newStopGate([]string{"STOP"})
	var natural strings.Builder
	for _, input := range []string{"natural ", "ST", "ream"} {
		emitted, matched := gate.feed(stopPiece{content: input})
		if matched {
			t.Fatal("matched: got true, want false")
		}
		for _, piece := range emitted {
			natural.WriteString(piece.content)
		}
	}
	for _, piece := range gate.flush() {
		natural.WriteString(piece.content)
	}
	if got, want := natural.String(), "natural STream"; got != want {
		t.Errorf("natural flush: got %q, want %q", got, want)
	}
}

func TestStopGateRemovedPieceLogprobs(t *testing.T) {
	first := &ContentLogprob{Token: "first"}
	second := &ContentLogprob{Token: "second"}
	gate := newStopGate([]string{"STOP"})

	if emitted, matched := gate.feed(stopPiece{content: "ST", logprob: first}); matched || len(emitted) != 0 {
		t.Fatalf("first feed: got emitted=%v matched=%t, want pending", emitted, matched)
	}
	emitted, matched := gate.feed(stopPiece{content: "OP", logprob: second})
	if !matched || len(emitted) != 0 {
		t.Fatalf("fully removed: got emitted=%v matched=%t, want no emitted pieces and match", emitted, matched)
	}

	gate = newStopGate([]string{"STOP"})
	emitted, matched = gate.feed(stopPiece{content: "visibleSTOP", logprob: first})
	if !matched || len(emitted) != 1 || emitted[0].content != "visible" || emitted[0].logprob != nil {
		t.Fatalf("partially removed: got emitted=%+v matched=%t, want visible without logprob", emitted, matched)
	}
}

func TestAppendStopPieceLogprobsPreservesUTF8Tokens(t *testing.T) {
	first := &ContentLogprob{Token: "first"}
	second := &ContentLogprob{Token: "second"}
	s := slot{job: &chatJob{}}

	index := appendStopPieceLogprobs(&s, stopPiece{
		logprob:      second,
		utf8Logprobs: []*ContentLogprob{first},
	})
	if index != 1 {
		t.Fatalf("index: got %d, want 1", index)
	}
	if len(s.logprobsData) != 2 {
		t.Fatalf("logprobs: got %d, want 2", len(s.logprobsData))
	}
	if s.logprobsData[0].Token != "first" || s.logprobsData[1].Token != "second" {
		t.Errorf("tokens: got %q, %q, want first, second", s.logprobsData[0].Token, s.logprobsData[1].Token)
	}
}

func TestStreamedPieceLogprobs(t *testing.T) {
	ch := make(chan ChatResponse, 1)
	s := slot{job: &chatJob{ctx: t.Context(), ch: ch, params: Params{Stream: true, Logprobs: true}}, completionFlag: 1}
	e := batchEngine{model: &Model{log: noopLog}}
	for i := range 1024 {
		piece := stopPiece{
			content:      "é",
			utf8Logprobs: []*ContentLogprob{{Bytes: []byte{0xc3}}},
			logprob:      &ContentLogprob{Bytes: []byte{0xa9}, TopLogprobs: []TopLogprob{{Token: "other"}}},
		}
		s.currentLogprob = piece.logprob
		index := appendStopPieceLogprobs(&s, piece)
		if err := e.retainAndStreamResult(&s, Result{Channel: ChannelAnswer, Content: piece.content}, i+1, piece.logprob, index); err != nil {
			t.Fatal(err)
		}
		resp := <-ch
		lp := resp.Choices[0].Logprobs.Content
		if len(lp) != 1 || string(lp[0].Bytes) != "\xa9" || len(lp[0].TopLogprobs) != 1 || lp[0].TopLogprobs[0].Token != "other" {
			t.Fatalf("delta %d: unexpected logprobs %+v", i, lp)
		}
	}
	if len(s.logprobsData) != 0 {
		t.Errorf("stream retained %d token logprobs", len(s.logprobsData))
	}
	if err := e.retainAndStreamResult(&s, Result{Channel: ChannelAnswer, Content: "\n"}, 1025, s.currentLogprob, -1); err != nil {
		t.Fatal(err)
	}
	if s.currentLogprob != nil || len(ch) != 0 {
		t.Error("skipped newline retained or emitted its logprob")
	}
}

func TestStopPieceAccounting(t *testing.T) {
	s := slot{reasonTokens: 2, completionTokens: 3, specCoveredTotal: 1}
	piece := stopPiece{provisionalReason: true, speculative: true}

	accountStopPiece(&s, piece)
	if s.reasonTokens != 3 || s.completionTokens != 3 || s.specCoveredTotal != 2 {
		t.Fatalf("provisional: got reason=%d completion=%d covered=%d, want 3, 3, 2", s.reasonTokens, s.completionTokens, s.specCoveredTotal)
	}
	s.reasonFlag = 0
	reconcileStopPiece(&s, piece)
	if s.reasonTokens != 2 || s.completionTokens != 4 || s.specCoveredTotal != 2 {
		t.Fatalf("reconciled: got reason=%d completion=%d covered=%d, want 2, 4, 2", s.reasonTokens, s.completionTokens, s.specCoveredTotal)
	}
	unaccountStopPiece(&s, stopPiece{speculative: true})
	if s.reasonTokens != 2 || s.completionTokens != 3 || s.specCoveredTotal != 1 {
		t.Fatalf("parser EOG undo: got reason=%d completion=%d covered=%d, want 2, 3, 1", s.reasonTokens, s.completionTokens, s.specCoveredTotal)
	}
}

func TestStopGateReconcilesDiscardedPiecesAfterChannelTransition(t *testing.T) {
	gate := newStopGate([]string{"STOP"})
	s := slot{}
	first := stopPiece{content: "<think>S"}
	second := stopPiece{content: "TOP"}

	accountStopPiece(&s, first)
	if emitted, matched := gate.feed(first); matched || len(emitted) != 0 {
		t.Fatalf("first feed: got emitted=%v matched=%t, want pending", emitted, matched)
	}
	accountStopPiece(&s, second)
	emitted, matched := gate.feed(second)
	if !matched || len(emitted) != 1 || emitted[0].content != "<think>" {
		t.Fatalf("second feed: got emitted=%v matched=%t, want <think> and match", emitted, matched)
	}

	s.reasonFlag = 1
	reconcileStopPiece(&s, emitted[0])
	for _, piece := range gate.takeDiscarded() {
		reconcileStopPiece(&s, piece)
	}
	if s.reasonTokens != 2 || s.completionTokens != 0 {
		t.Errorf("tokens: got reasoning=%d completion=%d, want 2, 0", s.reasonTokens, s.completionTokens)
	}
}
