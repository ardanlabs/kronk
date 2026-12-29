package dflash2

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	yzmaspec "github.com/hybridgroup/yzma/exp/speculative"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// LoadRequest borrows target handles and delegates file/placement policy to the
// model layer. Load owns a returned companion model, including partial cleanup.
type LoadRequest struct {
	TargetContext  llama.Context
	TargetModel    llama.Model
	TargetParams   llama.ContextParams
	TargetMetadata map[string]string
	DraftMetadata  map[string]string
	DraftTensors   []gguf.TensorInfo
	NDraft         int
	LoadCompanion  func() (llama.Model, error)
}

// Load creates the selector companion's independent context and KV owner.
// Native loading validates the remaining graph tensors before context creation.
func Load(req LoadRequest) (_ *Resources, err error) {
	if req.TargetContext == 0 || req.TargetModel == 0 || req.LoadCompanion == nil {
		return nil, fmt.Errorf("DFlash2 load: missing target handles or companion loader")
	}
	limit, err := ProposalLimit(req.TargetMetadata, req.DraftMetadata, req.DraftTensors, req.NDraft)
	if err != nil {
		return nil, err
	}
	params, err := contextParams(req.TargetParams, req.TargetContext, uint32(limit+1))
	if err != nil {
		return nil, err
	}
	if !yzmaspec.Available() {
		return nil, fmt.Errorf("DFlash2 load: NextN APIs unavailable; check the llama library and Yzma versions")
	}
	r := Resources{target: req.TargetContext}
	loaded := false
	defer func() {
		if !loaded {
			err = errors.Join(err, r.Free())
		}
	}()
	r.Model, err = req.LoadCompanion()
	if err != nil {
		return nil, err
	}
	if r.Model == 0 || llama.ModelDFlashVariant(r.Model) != llama.DFlashVariantDFlash2 {
		return nil, fmt.Errorf("DFlash2 load: native draft variant is not DFlash2")
	}
	r.width = int(llama.ModelNEmbd(req.TargetModel))
	layers := llama.ModelTargetLayerIDs(r.Model)
	if r.width <= 0 || int(llama.ModelNEmbd(r.Model)) != r.width || len(layers) == 0 {
		return nil, fmt.Errorf("DFlash2 load: incompatible native embedding widths or missing extraction layers")
	}
	metadataLayers, err := gguf.ParseInt64OrArray(req.DraftMetadata, "dflash.target_layers")
	if err != nil || len(layers) != len(metadataLayers) {
		return nil, fmt.Errorf("DFlash2 load: native extraction layers differ from metadata")
	}
	for i, layer := range layers {
		if int64(layer) != metadataLayers[i] || layer < 0 || layer > llama.ModelNLayer(req.TargetModel) {
			return nil, fmt.Errorf("DFlash2 load: invalid native extraction layer %d", layer)
		}
	}
	if err := r.loadVocab(req); err != nil {
		return nil, err
	}
	topK, err := gguf.ParseInt64(req.DraftMetadata, "dflash.selector_top_k")
	if err != nil || int64(llama.ModelDFlashSelectorTopK(r.Model)) != topK || topK > int64(r.nVocab) {
		return nil, fmt.Errorf("DFlash2 load: invalid native selector candidate count")
	}
	r.proposals, r.topK = limit, int(topK)
	r.Context, err = llama.InitFromModel(r.Model, params)
	if err != nil {
		return nil, fmt.Errorf("DFlash2 context: %w", err)
	}
	r.chunk = min(int(llama.NUBatch(r.Context)), int(llama.NBatch(r.Context)))
	r.nCtxSeq = int(llama.NCtxSeq(r.Context))
	if r.chunk < limit+1 {
		return nil, fmt.Errorf("DFlash2 context: physical batch %d cannot hold a %d-row proposal block", r.chunk, limit+1)
	}
	r.Memory, err = llama.GetMemory(r.Context)
	if err != nil {
		return nil, fmt.Errorf("DFlash2 memory: %w", err)
	}
	if err := llama.MemoryClear(r.Memory, true); err != nil {
		return nil, fmt.Errorf("DFlash2 clear memory: %w", err)
	}
	llama.SetCausalAttn(r.Context, false)
	// Selector output is indexed by every batch row, not logits-flagged rows.
	yzmaspec.SetEmbeddingsNextN(r.Context, true, false)
	r.batch, err = llama.BatchExtInit(r.Context)
	if err != nil {
		return nil, fmt.Errorf("DFlash2 injection batch: %w", err)
	}
	r.targetBatch = int(llama.NBatch(req.TargetContext))
	r.sequences = make([]sequence, int(llama.NSeqMax(r.Context)))
	r.blocks = make([]Proposal, len(r.sequences))
	r.weights = make([]float64, r.topK)
	for _, layer := range layers {
		if err := llama.SetEmbeddingsLayerInp(r.target, uint32(layer), true); err != nil {
			return nil, fmt.Errorf("DFlash2 register target layer %d: %w", layer, err)
		}
		r.layers = append(r.layers, layer)
	}
	// Native rows concatenate layers in ascending order. ProposalLimit
	// rejects duplicates, but the host path also supports unordered IDs.
	if slices.IsSorted(r.layers) && os.Getenv("LLAMA_DFLASH_DEV") != "0" {
		llama.SetEmbeddingsLayerInpDev(r.target, true)
		r.deviceRows = llama.SupportsEmbdRow(r.Context)
		if !r.deviceRows {
			llama.SetEmbeddingsLayerInpDev(r.target, false)
		}
	}
	if !r.deviceRows {
		r.features = make([]float32, r.targetBatch*r.width*len(layers))
	}
	loaded = true
	return &r, nil
}

func contextParams(target llama.ContextParams, targetCtx llama.Context, block uint32) (llama.ContextParams, error) {
	if target.NSeqMax == 0 || target.NBatch < target.NSeqMax || target.NBatch < block || block < 2 {
		return llama.ContextParams{}, fmt.Errorf("DFlash2 context: invalid sequence or proposal batch capacity")
	}
	params := target
	params.CtxType = llama.ContextTypeDefault
	params.CtxOther = targetCtx
	params.NRsSeq = 0
	// Noncausal proposal blocks must never be split across microbatches.
	params.NUbatch = min(params.NBatch, max(params.NUbatch, block))
	params.NOutputsMax = uint32(min(uint64(target.NBatch), uint64(block)*uint64(target.NSeqMax)))
	params.NOutputsMaxPerSeq = block
	params.Embeddings = 0
	params.Samplers, params.NSamplers = 0, 0
	params.MoeCacheSize = 0
	params.MoeCacheHostSize = 0
	return params, nil
}

func (r *Resources) loadVocab(req LoadRequest) error {
	target, draft := llama.ModelGetVocab(req.TargetModel), llama.ModelGetVocab(r.Model)
	n := llama.VocabNTokens(target)
	if n <= 0 || llama.VocabNTokens(draft) != n {
		return fmt.Errorf("DFlash2 load: target/sidecar public vocabulary sizes differ")
	}
	mask := llama.VocabMASK(draft)
	metadataMask, err := gguf.ParseInt64(req.DraftMetadata, "tokenizer.ggml.mask_token_id")
	if err != nil || mask < 0 || int32(mask) >= n || int64(mask) != metadataMask {
		return fmt.Errorf("DFlash2 load: mask token %d differs from metadata or lies outside vocabulary", mask)
	}
	rank, err := gguf.ParseInt64(req.DraftMetadata, "dflash.selector_rank")
	if err != nil {
		return err
	}
	for _, tensor := range req.DraftTensors {
		if tensor.Name == "selector_predecessor.weight" || tensor.Name == "selector_successor.weight" {
			if !tensor.MatchesShape(rank, int64(n)) {
				return fmt.Errorf("DFlash2 load: selector codebook %q does not cover public vocabulary", tensor.Name)
			}
		}
	}
	for token := range n {
		if llama.VocabGetText(target, llama.Token(token)) != llama.VocabGetText(draft, llama.Token(token)) {
			return fmt.Errorf("DFlash2 load: public vocabulary token %d differs from target", token)
		}
		// The target decides which tokens terminate verification.
		if llama.VocabIsEOG(target, llama.Token(token)) {
			r.eog = append(r.eog, llama.Token(token))
		}
	}
	r.nVocab, r.mask = n, mask
	return nil
}
