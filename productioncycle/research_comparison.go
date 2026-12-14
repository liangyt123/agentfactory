package productioncycle

import "fmt"

// ResearchTrialSpec is a trusted campaign's frozen comparison condition.
type ResearchTrialSpec struct {
	TaskID       string
	Seed         uint64
	TargetSHA    string
	EvaluatorSHA string
	BudgetSHA    string
}

type ResearchComparisonSpec struct {
	BaselineSHA  string
	CandidateSHA string
	Trials       []ResearchTrialSpec
}

// ResearchTrial is a trusted evaluator's normalized observation. The caller
// must authenticate receipts and enforce isolation and actual budget use.
type ResearchTrial struct {
	ResearchTrialSpec
	ResearcherSHA string
	ReceiptSHA    string
	Status        string
	Score         int // higher is better, normalized to [0, 1000000]
}

// ResearchComparison is diagnostic only, never a promotion decision.
type ResearchComparison struct {
	Pairs          int
	BaselineTotal  int64
	CandidateTotal int64
	DeltaTotal     int64
}

func researchDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func validResearchTrialSpec(s ResearchTrialSpec) bool {
	return s.TaskID != "" && researchDigest(s.TargetSHA) && researchDigest(s.EvaluatorSHA) && researchDigest(s.BudgetSHA)
}

// CompareResearchTrials checks both arms against the frozen expected trial
// set, rejecting omissions, duplicate receipts and changed conditions. It
// does not select a researcher, infer statistical significance or run jobs.
func CompareResearchTrials(spec ResearchComparisonSpec, baseline, candidate []ResearchTrial) (ResearchComparison, error) {
	var out ResearchComparison
	if len(spec.Trials) == 0 || len(spec.Trials) > 256 || len(baseline) != len(spec.Trials) || len(candidate) != len(spec.Trials) {
		return out, fmt.Errorf("invalid research trial count")
	}
	if !researchDigest(spec.BaselineSHA) || !researchDigest(spec.CandidateSHA) || spec.BaselineSHA == spec.CandidateSHA {
		return out, fmt.Errorf("invalid researcher revisions")
	}
	type key struct {
		task string
		seed uint64
	}
	expected := make(map[key]ResearchTrialSpec, len(spec.Trials))
	for _, s := range spec.Trials {
		k := key{s.TaskID, s.Seed}
		if _, ok := expected[k]; ok || !validResearchTrialSpec(s) {
			return out, fmt.Errorf("invalid or duplicate trial specification")
		}
		expected[k] = s
	}
	receipts := make(map[string]bool, 2*len(spec.Trials))
	sum := func(trials []ResearchTrial, researcher string) (int64, error) {
		seen := make(map[key]bool, len(trials))
		var total int64
		for _, t := range trials {
			k := key{t.TaskID, t.Seed}
			s, ok := expected[k]
			if !ok || seen[k] || t.ResearchTrialSpec != s || t.ResearcherSHA != researcher || !researchDigest(t.ReceiptSHA) || receipts[t.ReceiptSHA] || t.Status != "completed" || t.Score < 0 || t.Score > 1000000 {
				return 0, fmt.Errorf("invalid or unmatched research trial")
			}
			seen[k] = true
			receipts[t.ReceiptSHA] = true
			total += int64(t.Score)
		}
		return total, nil
	}
	b, err := sum(baseline, spec.BaselineSHA)
	if err != nil {
		return out, err
	}
	c, err := sum(candidate, spec.CandidateSHA)
	if err != nil {
		return out, err
	}
	return ResearchComparison{Pairs: len(spec.Trials), BaselineTotal: b, CandidateTotal: c, DeltaTotal: c - b}, nil
}
