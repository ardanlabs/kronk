package model

import (
	"fmt"
	"unsafe"

	"github.com/hybridgroup/yzma/pkg/llama"
)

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

	f.candidates = llama.TopKLogits(logits, f.k, f.candidates)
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
