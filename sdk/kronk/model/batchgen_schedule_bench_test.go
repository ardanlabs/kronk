package model

import (
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/speculation"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// BenchmarkPrefillOwnership compares CPU staging and the number of trays
// until a short prompt behind a long prompt can sample. No native decode.
func BenchmarkPrefillOwnership(b *testing.B) {
	for _, policy := range []string{"rotate-on-completion", "round-robin"} {
		b.Run(policy, func(b *testing.B) {
			const size = 512
			cfg := Config{nBatch: size, PtrPrefillBatchSize: new(size)}
			e := batchEngine{model: &Model{cfg: cfg}, batch: &extendedBatch{capacity: size}}
			e.speculation = speculation.NewDisabled(&e)
			prompts := [][]llama.Token{make([]llama.Token, 8192), make([]llama.Token, 128), make([]llama.Token, 2048)}
			for i := range prompts {
				e.slots = append(e.slots, &slot{id: i, active: true, job: &chatJob{ctx: b.Context()}, seqIDs: []llama.SeqId{llama.SeqId(i)}})
			}
			var shortTray, totalTrays int
			b.ReportAllocs()
			for b.Loop() {
				e.prefillNext = 0
				for i, s := range e.slots {
					s.prefillTokens, s.nPrefilled, s.nPast = prompts[i], 0, 0
				}
				remaining := len(prompts)
				for tray := 1; remaining > 0; tray++ {
					e.batch.clear()
					var p batchPrefill
					e.stageTextPrefill(&p, false)
					if len(e.stagedText) == 0 {
						b.Fatal("no prefill progress")
					}
					e.prefillNext = p.next
					for _, progress := range e.stagedText {
						s := progress.slot
						s.nPrefilled, s.nPast = progress.nextPrefilled, progress.nextPast
						if policy == "round-robin" {
							e.prefillNext = (s.id + 1) % len(prompts)
						}
						if !progress.complete {
							continue
						}
						s.prefillTokens = nil
						remaining--
						if s.id == 1 {
							shortTray = tray
						}
					}
					totalTrays = tray
				}
			}
			b.ReportMetric(float64(shortTray), "trays/short-prompt")
			b.ReportMetric(float64(totalTrays), "trays/op")
		})
	}
}
