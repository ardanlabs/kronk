package model

import (
	"fmt"
	"math"
	"unsafe"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// llama.cpp uses partial_sort for top-k up to this limit.
const maxPrefilterK = 128

// topKPrefilter holds scratch space for one request. Its zero value delegates
// sampling to llama.cpp without filtering.
type topKPrefilter struct {
	k          int
	nVocab     int
	candidates []llama.TokenData
}

func (f *topKPrefilter) sample(chain llama.Sampler, ctx llama.Context, row int32) (llama.Token, error) {
	if f.k == 0 {
		return llama.SamplerSample(chain, ctx, row), nil
	}

	logits, err := llama.GetLogitsIth(ctx, row, f.nVocab)
	if err != nil {
		return llama.TokenNull, fmt.Errorf("target logits row %d: %w", row, err)
	}
	if len(logits) == 0 {
		return llama.TokenNull, fmt.Errorf("target logits row %d unavailable", row)
	}

	f.candidates = topKLogits(logits, f.k, f.candidates)
	if len(f.candidates) == 0 {
		return llama.SamplerSample(chain, ctx, row), nil
	}

	data := llama.TokenDataArray{Data: &f.candidates[0], Size: uint64(len(f.candidates)), Selected: -1}
	llama.SamplerApply(chain, &data)
	if data.Selected < 0 || uint64(data.Selected) >= data.Size {
		return llama.TokenNull, fmt.Errorf("target sampler selected index %d from %d candidates", data.Selected, data.Size)
	}

	// XTC can advance Data, so Selected is relative to the returned slice.
	token := unsafe.Slice(data.Data, data.Size)[data.Selected].Id
	llama.SamplerAccept(chain, token)
	return token, nil
}

// topKLogits ports common_sampler_top_k_logits from llama.cpp b13801
// (common/sampling.cpp). Keep the first k tokens and every token that raises
// the running top k, in vocabulary order. Native top-k still resolves ties.
// Return nil to use the full vocabulary when the shortcut is unsafe.
func topKLogits(logits []float32, k int, dst []llama.TokenData) []llama.TokenData {
	if k < 1 || k > maxPrefilterK || k >= len(logits) {
		return nil
	}

	var top [maxPrefilterK]float32
	dst = dst[:0]
	insert := func(i int, v float32) {
		j := min(i, k-1)
		for j > 0 && top[j-1] < v {
			top[j] = top[j-1]
			j--
		}
		top[j] = v
		dst = append(dst, llama.TokenData{Id: llama.Token(i), Logit: v})
	}

	for i, v := range logits[:k] {
		if math.IsNaN(float64(v)) {
			return nil
		}
		insert(i, v)
	}

	// Skip blocks that cannot beat the threshold. max propagates NaNs so
	// the scalar loop still sees them, including in a partial final block.
	for i := k; i < len(logits); i += 8 {
		b := logits[i:min(i+8, len(logits))]
		if len(b) == 8 && max(b[0], b[1], b[2], b[3], b[4], b[5], b[6], b[7]) <= top[k-1] {
			continue
		}
		for j, v := range b {
			if v <= top[k-1] {
				continue
			}
			if math.IsNaN(float64(v)) {
				return nil
			}
			insert(i+j, v)
		}
	}

	return dst
}
