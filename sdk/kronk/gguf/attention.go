package gguf

import "strings"

// AttentionFacts contains attention-specific metadata extracted from
// GGUF metadata.
type AttentionFacts struct {
	SlidingWindow               int64
	SlidingWindowLayers         int64
	FullAttentionLayers         int64
	RecurrentLayers             int64
	NextNPredictLayers          int64
	SharedKVLayers              int64
	LayerReuse                  []int64 `json:"-"` // Physical block for each appended cache slot with independent state.
	SWAPattern                  []bool
	RecurrentPattern            []bool
	HeadCountKV                 []int64
	FullHeadCountKV             int64
	SWAHeadCountKV              int64
	FullKeyLength               int64
	FullValueLength             int64
	SWAKeyLength                int64
	SWAValueLength              int64
	RecurrentStateBytes         int64
	RecurrentStateBytesByLayer  []int64
	RecurrentReplayBytesByLayer []int64
	IndexerKeyLength            int64 // Stored indexer key width, including raw and pooled keys.
	IndexerCompression          int64 // Tokens per scored pool.
	IndexerTopK                 int64 // Selected token budget.
	LogitSoftcapping            float64
	CompressRatios              []int64
	KVSources                   []int64
	IndexerSources              []int64
	CandidateSourceLayer        int64
	CandidateTopKBlocks         int64
	CandidateBlockSize          int64
	HyperConnections            int64
	QueryRank                   int64
	OutputRank                  int64
	OutputGroups                int64
	IndexerHeads                int64
	LayerEmbeddingLength        int64 // Width of each gathered per-layer embedding row.
	LayerEmbeddingRows          int64 // Total gathered per-layer embedding rows per token.
}

// ParseAttentionFacts extracts attention-specific metadata for the given
// architecture. blockCount is used to derive the full-attention layer
// count when the model carries a sliding window pattern.
func ParseAttentionFacts(metadata map[string]string, arch string, blockCount int64) AttentionFacts {
	var a AttentionFacts

	if v, err := ParseInt64(metadata, arch+".attention.sliding_window"); err == nil {
		a.SlidingWindow = v
	}

	key := arch + ".attention.sliding_window_pattern"
	a.SWAPattern = parseSWAPattern(metadata[key])
	if arch == "exaone4" {
		switch {
		case a.SlidingWindow <= 0:
			a.SWAPattern = nil
		case len(a.SWAPattern) == 0 && blockCount > 0 && blockCount <= maxLayers:
			// EXAONE4 defaults to every fourth layer full. Zero disables full layers.
			period, err := ParseInt64(metadata, key)
			if err != nil {
				period = 4
			}
			a.SWAPattern = make([]bool, blockCount)
			for i := range blockCount {
				a.SWAPattern[i] = period == 0 || (i+1)%period != 0
			}
		}
	}
	a.SlidingWindowLayers = countSWALayers(a.SWAPattern)
	if metadata[key] == "" && len(a.SWAPattern) == 0 && a.SlidingWindow > 0 {
		a.SlidingWindowLayers = blockCount
	}
	a.FullAttentionLayers = blockCount - a.SlidingWindowLayers
	a.SharedKVLayers, _ = ParseInt64(metadata, arch+".attention.shared_kv_layers")

	a.FullKeyLength, a.FullValueLength, _ = ResolveKVLengths(metadata, arch)
	a.SWAKeyLength, _ = ParseInt64(metadata, arch+".attention.key_length_swa")
	a.SWAValueLength, _ = ParseInt64(metadata, arch+".attention.value_length_swa")
	if a.SWAKeyLength == 0 {
		a.SWAKeyLength = a.FullKeyLength
	}
	if a.SWAValueLength == 0 {
		a.SWAValueLength = a.FullValueLength
	}

	a.HeadCountKV, _ = ParseInt64OrArray(metadata, arch+".attention.head_count_kv")
	a.FullHeadCountKV, a.SWAHeadCountKV = splitHeadCountKV(a.HeadCountKV, a.SWAPattern)

	if v, err := ParseFloat64(metadata, arch+".final_logit_softcapping"); err == nil {
		a.LogitSoftcapping = v
	}

	return a
}

func splitHeadCountKV(heads []int64, layers []bool) (int64, int64) {
	if len(heads) == 1 {
		return heads[0], heads[0]
	}

	if len(layers) != len(heads) {
		avg := average(heads)
		return avg, avg
	}

	var full, swa []int64
	for i, isSWA := range layers {
		if isSWA {
			swa = append(swa, heads[i])
		} else {
			full = append(full, heads[i])
		}
	}

	return average(full), average(swa)
}

func average(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	var sum int64
	for _, value := range values {
		sum += value
	}
	return sum / int64(len(values))
}

func parseSWAPattern(pattern string) []bool {
	trimmed := strings.Trim(strings.TrimSpace(pattern), "[]")
	fields := strings.FieldsFunc(trimmed, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	layers := make([]bool, 0, len(fields))
	for _, field := range fields {
		switch field {
		case "true":
			layers = append(layers, true)
		case "false":
			layers = append(layers, false)
		}
	}
	return layers
}

// CountSWALayers counts true values in a stringified bool array like
// "[true true true true true false true ...]".
func CountSWALayers(pattern string) int64 {
	return countSWALayers(parseSWAPattern(pattern))
}

func countSWALayers(layers []bool) int64 {
	var count int64
	for _, isSWA := range layers {
		if isSWA {
			count++
		}
	}

	return count
}
