package fallback

import (
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
)

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

// stateMachine classifies plain answers and the common reasoning wrapper.
type stateMachine struct {
	status  parsers.Channel
	pending string
	queue   []parsers.Result
	special map[string]bool
}

// ReasoningPrefixes lists assistant prefixes that open reasoning.
func (*stateMachine) ReasoningPrefixes() []string { return []string{thinkOpen} }

// ReasoningEndMarker returns the closer only while reasoning is open.
func (sm *stateMachine) ReasoningEndMarker() string {
	if sm.status == parsers.ChannelReasoning {
		return thinkClose
	}
	return ""
}

// Reset returns the state machine to answer mode.
func (sm *stateMachine) Reset() {
	*sm = stateMachine{status: parsers.ChannelAnswer, special: sm.special}
}

// SetTokenVocabulary records which reasoning markers require native controls.
func (sm *stateMachine) SetTokenVocabulary(isSpecial func(string) bool) {
	sm.special = map[string]bool{thinkOpen: isSpecial(thinkOpen), thinkClose: isSpecial(thinkClose)}
}

// Classify recognizes text markers and synthetic reasoning prefixes.
func (sm *stateMachine) Classify(content string) (parsers.Result, bool) {
	return sm.classify(content, []string{thinkOpen, thinkClose})
}

// ClassifyToken matches dedicated markers only as complete special tokens.
func (sm *stateMachine) ClassifyToken(content string, special bool) (parsers.Result, bool) {
	markers := make([]string, 0, 2)
	for _, marker := range [...]string{thinkOpen, thinkClose} {
		if !sm.special[marker] || special && content == marker {
			markers = append(markers, marker)
		}
	}
	return sm.classify(content, markers)
}

func (sm *stateMachine) classify(content string, markers []string) (parsers.Result, bool) {
	sm.pending += content
	for sm.pending != "" {
		at, marker := nextReasoningMarker(sm.pending, markers)
		if at >= 0 {
			sm.enqueue(sm.status, sm.pending[:at])
			sm.pending = sm.pending[at+len(marker):]
			if marker == thinkOpen {
				sm.status = parsers.ChannelReasoning
			} else {
				sm.status = parsers.ChannelAnswer
			}
			continue
		}

		keep := partialReasoningMarkerSuffix(sm.pending, markers)
		sm.enqueue(sm.status, sm.pending[:len(sm.pending)-keep])
		sm.pending = sm.pending[len(sm.pending)-keep:]
		break
	}

	return sm.dequeue(), false
}

func nextReasoningMarker(content string, markers []string) (int, string) {
	best := -1
	var marker string
	for _, candidate := range markers {
		if at := strings.Index(content, candidate); at >= 0 && (best == -1 || at < best) {
			best = at
			marker = candidate
		}
	}
	return best, marker
}

func partialReasoningMarkerSuffix(content string, markers []string) int {
	best := 0
	for _, marker := range markers {
		for size := 1; size < len(marker) && size <= len(content); size++ {
			if strings.HasSuffix(content, marker[:size]) {
				best = max(best, size)
			}
		}
	}
	return best
}

func (sm *stateMachine) enqueue(channel parsers.Channel, content string) {
	if content == "" {
		return
	}
	if len(sm.queue) > 0 && sm.queue[len(sm.queue)-1].Channel == channel {
		sm.queue[len(sm.queue)-1].Content += content
		return
	}
	sm.queue = append(sm.queue, parsers.Result{Channel: channel, Content: content})
}

func (sm *stateMachine) dequeue() parsers.Result {
	if len(sm.queue) == 0 {
		return parsers.Result{}
	}
	result := sm.queue[0]
	sm.queue = sm.queue[1:]
	return result
}

// Flush drains queued content and incomplete reasoning markers.
func (sm *stateMachine) Flush() parsers.Result {
	if len(sm.queue) > 0 {
		return sm.dequeue()
	}
	if sm.pending == "" {
		return parsers.Result{}
	}
	result := parsers.Result{Channel: sm.status, Content: sm.pending}
	sm.pending = ""
	return result
}
