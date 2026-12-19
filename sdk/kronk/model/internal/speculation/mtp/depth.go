package mtp

// Keep recent rounds rather than lifetime rates so a change in the kind of
// output can retire old rejections even while drafting shorter prefixes.
type depthHistory struct {
	rounds [16]struct{ reached, accepted int }
	n      int
}

func (h *depthHistory) observe(result VerifyResult) {
	round := &h.rounds[h.n%len(h.rounds)]
	round.accepted = result.Accepted
	round.reached = result.Accepted
	if result.Complete && result.Accepted < result.Drafted {
		round.reached++
	}
	h.n++
}

// limit estimates the chance that each additional draft step emits a token.
// Start at the engine's budget and probe it once per window thereafter.
func (h *depthHistory) limit(budget, active int) int {
	if budget <= 1 || h.n < 8 || h.n%len(h.rounds) == 0 {
		return budget
	}

	// With peers, serial draft steps delay a shared target decode. Require
	// a higher expected yield before spending another step.
	minimum := 0.25
	if active > 1 {
		minimum = 0.35
	}

	yield, rate := 1.0, 1.0
	for pos := 1; pos <= budget; pos++ {
		var reached, accepted int
		for _, round := range h.rounds {
			if round.reached >= pos {
				reached++
			}
			if round.accepted >= pos {
				accepted++
			}
		}
		// Extrapolate the preceding conditional rate until this position
		// has enough observations of its own.
		if reached >= 4 {
			rate = float64(accepted) / float64(reached)
		}
		yield *= rate
		if yield < minimum {
			return max(1, pos-1)
		}
	}
	return budget
}
