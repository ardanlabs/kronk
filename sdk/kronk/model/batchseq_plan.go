package model

import (
	"fmt"
	"slices"

	"github.com/hybridgroup/yzma/pkg/llama"
)

type batchSeqItem struct {
	index      int
	tokens     []llama.Token
	dimensions int // Optional embedding prefix to retain from the native output.
}

type batchSeqScheduledEntry struct {
	job        *batchSeqJob
	itemOffset int
	item       batchSeqItem
}

type batchSeqJobFailure struct {
	job *batchSeqJob
	err error
}

type batchSeqSchedule struct {
	entries     []batchSeqScheduledEntry
	done        []*batchSeqJob
	failed      []batchSeqJobFailure
	nTokens     int
	outputWidth int
}

// scheduleBatchSeq selects complete items from active requests in round-robin
// order. Jobs that still have work return in the order they should be
// considered for the next native batch.
func scheduleBatchSeq(jobs []*batchSeqJob, maxSequences, maxTokens int) (batchSeqSchedule, []*batchSeqJob, error) {
	if maxSequences <= 0 {
		return batchSeqSchedule{}, nil, fmt.Errorf("schedule-batchseq: sequence limit must be positive")
	}
	if maxTokens <= 0 {
		return batchSeqSchedule{}, nil, fmt.Errorf("schedule-batchseq: token limit must be positive")
	}
	if len(jobs) == 0 {
		return batchSeqSchedule{}, nil, nil
	}

	schedule := batchSeqSchedule{
		entries:     make([]batchSeqScheduledEntry, 0, maxSequences),
		outputWidth: jobs[0].outputWidth,
	}
	// A skipped item cannot fit later in this batch. Reserve its place
	// ahead of jobs that got a turn, while still filling the remaining space.
	pending := slices.Clone(jobs)
	next := jobs[:0]

	for len(pending) > 0 && len(schedule.entries) < maxSequences {
		job := pending[0]
		pending[0] = nil
		pending = pending[1:]

		if job.next >= len(job.items) {
			schedule.done = append(schedule.done, job)
			continue
		}

		if job.outputWidth != schedule.outputWidth {
			next = append(next, job)
			continue
		}

		item := job.items[job.next]
		switch {
		case len(item.tokens) == 0:
			schedule.failed = append(schedule.failed, batchSeqJobFailure{
				job: job,
				err: fmt.Errorf("schedule-batchseq: item[%d] has no tokens", item.index),
			})
			continue

		case len(item.tokens) > maxTokens:
			schedule.failed = append(schedule.failed, batchSeqJobFailure{
				job: job,
				err: fmt.Errorf("schedule-batchseq: item[%d] has %d tokens but limit is %d", item.index, len(item.tokens), maxTokens),
			})
			continue

		case schedule.nTokens+len(item.tokens) > maxTokens:
			next = append(next, job)
			continue
		}

		schedule.entries = append(schedule.entries, batchSeqScheduledEntry{
			job:        job,
			itemOffset: job.next,
			item:       item,
		})
		schedule.nTokens += len(item.tokens)
		job.next++

		if job.next == len(job.items) {
			schedule.done = append(schedule.done, job)
		} else {
			pending = append(pending, job)
		}
	}

	next = append(next, pending...)
	clear(jobs[len(next):])
	return schedule, next, nil
}
