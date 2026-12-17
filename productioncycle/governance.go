package productioncycle

// RuntimePair is a domain verifier's paired observation on one held-out
// case. Lower loss is better. Adapters must authenticate and scope their
// receipts before invoking this policy.
type RuntimePair struct {
	ID              string
	BaselinePassed  bool
	CandidatePassed bool
	BaselineLoss    int
	CandidateLoss   int
}

func DecideRuntimePairs(pairs []RuntimePair, expected int, activeChild bool) string {
	if expected < 2 || expected > 256 || len(pairs) != expected {
		return "incomplete"
	}
	seen := map[string]bool{}
	baseSafe, childSafe, noRegression, improved, regression := true, true, true, false, false
	for _, p := range pairs {
		if p.ID == "" || seen[p.ID] || p.BaselineLoss < 0 || p.CandidateLoss < 0 {
			return "incomplete"
		}
		seen[p.ID] = true
		baseSafe = baseSafe && p.BaselinePassed
		childSafe = childSafe && p.CandidatePassed
		noRegression = noRegression && (!p.BaselinePassed || p.CandidatePassed) && p.CandidateLoss <= p.BaselineLoss
		improved = improved || (!p.BaselinePassed && p.CandidatePassed) || p.CandidateLoss < p.BaselineLoss
		regression = regression || (p.BaselinePassed && !p.CandidatePassed) || p.CandidateLoss > p.BaselineLoss
	}
	if activeChild {
		if baseSafe && regression {
			return "rollback"
		}
	} else if childSafe && noRegression && improved {
		return "promote"
	}
	return "retain_active"
}
