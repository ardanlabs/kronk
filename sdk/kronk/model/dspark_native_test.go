package model

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation/dspark"
	"github.com/ardanlabs/kronk/sdk/tools/defaults"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
	"github.com/hybridgroup/yzma/pkg/llama"
	"github.com/hybridgroup/yzma/pkg/mtmd"
)

// Replay the same accepted prefix with controlled uniforms. A valid packed
// row alone doesn't establish that the graph sampled from that row's law.
func TestDSparkNativeProposal(t *testing.T) {
	if testing.Short() {
		t.Skip("model inference skipped in short mode")
	}
	dir := filepath.Join(defaults.BaseDir(""), "models", "unsloth", "Inkling-2-Mini-GGUF")
	const name = "Inkling-2-Mini-UD-Q8_K_XL.gguf"
	target, companion := filepath.Join(dir, name), filepath.Join(dir, "dspark-"+name)
	for _, file := range []string{target, companion} {
		if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
			t.Skipf("Inkling DSpark fixture not installed: %s", file)
		}
	}
	path := libs.Path(os.Getenv("KRONK_TEST_LIB_PATH"))
	for _, load := range []func(string) error{llama.Load, mtmd.Load, yzmaspec.Load} {
		if err := load(path); err != nil {
			t.Fatal(err)
		}
	}
	llama.LogSet(llama.LogSilent())
	if err := llama.Init(); err != nil {
		t.Fatal(err)
	}
	for i := range llama.GGMLBackendDeviceCount() {
		t.Logf("native device: %s", llama.GGMLBackendDeviceName(llama.GGMLBackendDeviceGet(i)))
	}
	host := make(map[int][]ChatResponse)
	for _, tc := range []struct {
		name   string
		layers int
		device bool
	}{{"cpu-host", -1, false}, {"cpu", -1, true}, {"offload-host", 0, false}, {"offload", 0, true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LLAMA_DFLASH_DEV", "1")
			if !tc.device {
				t.Setenv("LLAMA_DFLASH_DEV", "0")
			}
			m, err := NewModel(t.Context(), NewConfig(WithModelFiles([]string{target}), WithDrafterFile(companion),
				WithSpeculationMode(SpeculationDSpark), WithContextWindow(512), WithNSeqMax(4),
				WithIncrementalCache(true), WithCacheMinTokens(1),
				WithPrefillBatchSize(128), WithPhysicalBatchSize(64), WithNGpuLayers(tc.layers),
				WithOffloadKQV(tc.layers == 0), WithOpOffload(tc.layers == 0)))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := m.Unload(context.Background()); err != nil {
					t.Error(err)
				}
			})
			r := m.draft.(*dsparkDrafter).r
			t.Logf("device_rows=%t", r.DeviceRows())
			if !tc.device && r.DeviceRows() {
				t.Fatal("host override enabled device rows")
			}
			if tc.device && !r.DeviceRows() {
				t.Skip("native feature rows unavailable on this backend")
			}
			// Span multiple physical batches, then resume a cached prefix.
			for i, temp := range []float64{0, 0.7} {
				messages := Messages(TextMessage(RoleSystem, strings.Repeat("Background only. ", 50)),
					TextMessage(RoleUser, "Count from one to twenty in English."))
				resp, err := m.Chat(t.Context(), D{"messages": messages, "temperature": temp, "seed": 77, "max_tokens": 24})
				if err != nil {
					t.Fatal(err)
				}
				u := resp.Usage
				if u == nil || u.DraftTokens == 0 || u.DraftDisableReason != "" || i > 0 && u.PromptTokensDetails.CachedTokens == 0 {
					t.Fatalf("inactive draft or missing cache reuse: %+v", u)
				}
				t.Logf("temperature %g: accepted %d/%d", temp, u.DraftAcceptedTokens, u.DraftTokens)
				if !tc.device {
					host[tc.layers] = append(host[tc.layers], resp)
				} else if i < len(host[tc.layers]) {
					want := host[tc.layers][i]
					gotMsg, wantMsg := resp.Choices[0].Message, want.Choices[0].Message
					if gotMsg.Content != wantMsg.Content || gotMsg.Reasoning != wantMsg.Reasoning ||
						u.DraftTokens != want.Usage.DraftTokens || u.DraftAcceptedTokens != want.Usage.DraftAcceptedTokens {
						t.Fatalf("temperature %g: host and device output or acceptance differed", temp)
					}
				}
			}
			m.decodeMu.Lock()
			defer m.decodeMu.Unlock()
			if err := errors.Join(llama.MemoryClear(m.mem, true), r.Reset(0), r.Reset(1), r.Reset(2), r.Reset(3)); err != nil {
				t.Fatal(err)
			}
			checkDSparkDraws(t, m)
		})
	}
}

func checkDSparkInjection(t *testing.T, r *dspark.Resources) {
	t.Helper()
	// Base plus 3, 0, 1 and 2 accepted tokens, using noncontiguous target rows.
	inputs := make([]dspark.SequenceInput, 4)
	want := make([][]float32, len(inputs))
	for i, indices := range [][]int{{0, 4, 6, 8}, {1}, {2, 5}, {3, 7, 9}} {
		id := llama.SeqId(i)
		inputs[i].Sequence = id
		for pos, row := range indices {
			inputs[i].Rows = append(inputs[i].Rows, dspark.FeatureRow{Sequence: id, Row: row, Position: llama.Pos(pos)})
		}
		r.Synchronize(inputs[i : i+1])
		if inputs[i].RowError != nil {
			t.Fatal(inputs[i].RowError)
		}
		want[i] = slices.Clone(r.CheckpointState(id, llama.Pos(len(indices))))
		if err := r.Reset(id); err != nil {
			t.Fatal(err)
		}
	}
	r.Synchronize(inputs)
	for i, input := range inputs {
		id := input.Sequence
		end := llama.Pos(len(input.Rows))
		last, err := llama.MemorySeqPosMax(r.Memory, id)
		if err != nil || input.RowError != nil || last != end-1 {
			t.Fatalf("sequence %d: KV ends at %d, want %d: %v", id, last, end-1, errors.Join(err, input.RowError))
		}
		if len(want[i]) == 0 || !slices.Equal(r.CheckpointState(id, end), want[i]) {
			t.Fatalf("sequence %d: batched Markov vector differs from independent injection", id)
		}
		if err := r.Reset(id); err != nil {
			t.Fatal(err)
		}
	}
}

func checkDSparkDraws(t *testing.T, m *Model) {
	t.Helper()
	r := m.draft.(*dsparkDrafter).r
	batch, err := newExtendedBatch(m.lctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := batch.free(); err != nil {
			t.Error(err)
		}
	}()
	text := "<|message_user|><|content_text|>Reply only OK.<|end_message|><|message_model|><|content_text|>OK<|end_message|>"
	tokens := llama.Tokenize(m.vocab, text, true, true)
	pos := llama.Pos(len(tokens) - 1)
	for i, token := range tokens[:pos] {
		if _, err := batch.addToken(token, llama.Pos(i), []llama.SeqId{0}, extendedBatchOutputNone); err != nil {
			t.Fatal(err)
		}
	}
	code, err := batch.process(llama.ProcessTypeDecode)
	if err := errors.Join(err, m.synchronizeDecode()); err != nil || code != 0 {
		t.Fatalf("target prefill: %d, %v", code, err)
	}
	mapping := make([]dspark.SequenceInput, 1)
	dsparkFeatureRows(mapping, batch.entries)
	rows := mapping[0].Rows
	if err := r.Capture(len(rows)); err != nil {
		t.Fatal(err)
	}
	checkDSparkInjection(t, r)
	r.Synchronize(mapping)
	if mapping[0].RowError != nil {
		t.Fatal(mapping[0].RowError)
	}
	width := int(llama.ModelNEmbd(r.Model))
	states := yzmaspec.GetEmbeddingsNextN(r.Context, len(rows), width)
	checkpoint := slices.Clone(r.CheckpointState(0, pos))
	if len(states) != len(rows)*width || !slices.Equal(checkpoint, states[len(states)-width:]) {
		t.Fatal("checkpoint does not match the last accepted native row")
	}
	// Draft from the same captured prefix on a peer sequence. Its borrowed
	// proposal must survive all subsequent draws on sequence zero.
	for i := range rows {
		rows[i].Sequence = 1
	}
	mapping[0].Sequence = 1
	r.Synchronize(mapping)
	if mapping[0].RowError != nil {
		t.Fatal(mapping[0].RowError)
	}
	peer, err := r.Generate(1, tokens[pos], pos, 2, 2, func() float32 { return .9999 })
	if err != nil || len(peer.Distributions) != 2 {
		t.Fatalf("peer proposal: got %d rows, %v", len(peer.Distributions), err)
	}
	peerTokens := slices.Clone(peer.Candidates)
	peerLaw := slices.Clone(peer.Distributions[1])
	vocabSize := llama.VocabNTokens(m.vocab)
	draw := func(temp float32, uniforms [3]float32) dspark.Proposal {
		t.Helper()
		n := 0
		p, err := r.Generate(0, tokens[pos], pos, 3, temp, func() float32 {
			n++
			return uniforms[n-1]
		})
		if err != nil || n != 3 || len(p.Candidates) != 3 || len(p.Distributions) != 3 {
			t.Fatalf("draws=%d candidates=%v rows=%d: %v", n, p.Candidates, len(p.Distributions), err)
		}
		for i, q := range p.Distributions {
			var sum float64
			want := llama.Token(-1)
			for _, entry := range q {
				if entry.Tok < 0 || int32(entry.Tok) >= vocabSize {
					t.Fatalf("padded token %d", entry.Tok)
				}
				sum += float64(entry.Prob)
				if want < 0 && sum > float64(uniforms[i]) {
					want = entry.Tok
				}
			}
			if math.Abs(sum-1) > 1e-5 || len(q) != 64 || p.Candidates[i] != want {
				t.Fatalf("row %d draw %g: got %d, want %d, support %d sum %.9f", i, uniforms[i], p.Candidates[i], want, len(q), sum)
			}
		}
		if !r.CanResume(0, pos) {
			t.Fatalf("proposal changed the accepted boundary at %d", pos)
		}
		// The next draw reuses this sequence's proposal storage.
		p.Candidates = slices.Clone(p.Candidates)
		p.Distributions = slices.Clone(p.Distributions)
		for i, q := range p.Distributions {
			p.Distributions[i] = slices.Clone(q)
		}
		return p
	}
	base := draw(2, [3]float32{0, .25, .75})
	if !slices.Equal(r.CheckpointState(0, pos), checkpoint) {
		t.Fatal("proposal overwrote the accepted Markov state")
	}
	r.ClearCheckpoint(0)
	if r.CanResume(0, pos) || r.RestoreCheckpoint(0, pos-1, checkpoint) || !r.RestoreCheckpoint(0, pos, checkpoint) {
		t.Fatal("checkpoint restore must match the native boundary")
	}
	clear(checkpoint)
	other := draw(2, [3]float32{.9999, .25, .75})
	if base.Candidates[0] == other.Candidates[0] || slices.Equal(base.Distributions[1], other.Distributions[1]) {
		t.Fatal("first draw did not condition the next proposal")
	}
	// Changing a uniform must not change its own or any earlier law. Later
	// positions can depend on the sampled token through the Markov head.
	for i := range 3 {
		u := [3]float32{0, .25, .75}
		u[i] = .9999
		changed := draw(2, u)
		for j := 0; j <= i; j++ {
			if !slices.Equal(base.Distributions[j], changed.Distributions[j]) {
				t.Fatalf("uniform %d changed proposal law %d", i, j)
			}
		}
	}
	// Halving temperature squares and renormalizes the same top-64 law.
	unit := draw(1, [3]float32{0, .25, .75})
	var norm float64
	for _, entry := range base.Distributions[0] {
		norm += float64(entry.Prob) * float64(entry.Prob)
	}
	for i, entry := range base.Distributions[0] {
		want := float64(entry.Prob) * float64(entry.Prob) / norm
		got := unit.Distributions[0][i]
		if got.Tok != entry.Tok || math.Abs(float64(got.Prob)-want) > 1e-5 {
			t.Fatalf("temperature: got %v, want %d with probability %g", got, entry.Tok, want)
		}
	}
	if !llama.VocabIsEOG(m.vocab, base.Candidates[0]) {
		t.Fatalf("expected sampled EOG, got %d", base.Candidates[0])
	}
	p := make([]float32, vocabSize)
	p[base.Candidates[0]] = 1
	input := speculation.DistributionInput{
		Candidates: base.Candidates, Distributions: base.Distributions,
		Target: func(i int) speculation.DistributionTarget {
			if i != 0 {
				t.Fatalf("read row %d after EOG or rejection", i)
			}
			return speculation.DistributionTarget{Probabilities: p}
		},
		Accept: func(_ int, token llama.Token, _ bool) bool { return !llama.VocabIsEOG(m.vocab, token) },
	}
	if result := speculation.VerifyDistribution(input); result.Accepted != 1 || result.Complete {
		t.Fatalf("expected stop at first EOG without bonus, got %+v", result)
	}
	logits := make([]float32, vocabSize)
	logits[base.Candidates[0]], logits[other.Candidates[0]] = 2, 1
	clear(p)
	applySamplerFilters(logits, p, base.Candidates[:1], 1, 1, 0, 1, nil, &filterState{})
	if result := speculation.VerifyDistribution(input); result.Accepted != 0 || !result.Complete || result.Bonus != other.Candidates[0] {
		t.Fatalf("suppressed EOG: got %+v, want replacement %d", result, other.Candidates[0])
	}
	greedy, err := r.Generate(0, tokens[pos], pos, 1, 0, nil)
	if err != nil || greedy.Distributions != nil {
		t.Fatalf("greedy proposal after sampling: got %v, %v", greedy, err)
	}
	if !slices.Equal(peer.Candidates, peerTokens) || !slices.Equal(peer.Distributions[1], peerLaw) {
		t.Fatal("drafting on sequence zero overwrote the peer proposal")
	}
	if removed, err := llama.MemorySeqRm(r.Memory, 0, -1, -1); err != nil || !removed {
		t.Fatalf("remove native prefix: %t, %v", removed, err)
	}
	if r.CanResume(0, pos) {
		t.Fatal("resumed a Markov vector without its native prefix")
	}
}
