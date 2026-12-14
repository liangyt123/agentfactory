package productioncycle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// ResearchMethod binds a declarative, allowlisted policy and its implementation.
// The trusted adapter must resolve both digests before execution.
type ResearchMethod struct {
	Kind, ImplementationSHA, ConfigurationSHA string
}

// ResearcherSnapshot references existing assets rather than copying them.
// Empty optional assets must be represented by a digest of an empty manifest.
type ResearcherSnapshot struct {
	ParentSHA, ModelSHA, AgentSHA, RecipeSHA, WorkflowSHA           string
	ToolsSHA, PromptSHA, HookSHA, MemorySHA, ContextSHA, RuntimeSHA string
	Method                                                          ResearchMethod
}

func researchHash(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

func (s ResearcherSnapshot) Digest() (string, error) {
	if s.ParentSHA != "" && !researchDigest(s.ParentSHA) {
		return "", fmt.Errorf("invalid researcher parent")
	}
	for _, d := range []string{s.ModelSHA, s.AgentSHA, s.RecipeSHA, s.WorkflowSHA, s.ToolsSHA, s.PromptSHA, s.HookSHA, s.MemorySHA, s.ContextSHA, s.RuntimeSHA, s.Method.ImplementationSHA, s.Method.ConfigurationSHA} {
		if !researchDigest(d) {
			return "", fmt.Errorf("invalid researcher component")
		}
	}
	if s.Method.Kind == "" {
		return "", fmt.Errorf("missing method kind")
	}
	return researchHash(s)
}

// CheckMethodRevision isolates method effects: no hidden model, memory or
// other component changes. Trusted execution must verify actual asset bytes.
func CheckMethodRevision(parent, child ResearcherSnapshot) error {
	p, err := parent.Digest()
	if err != nil {
		return err
	}
	if _, err := child.Digest(); err != nil {
		return err
	}
	if child.ParentSHA != p || child.Method == parent.Method {
		return fmt.Errorf("invalid method lineage")
	}
	child.ParentSHA, child.Method = parent.ParentSHA, parent.Method
	if child != parent {
		return fmt.Errorf("non-method researcher component changed")
	}
	return nil
}

// ResearchSuiteSpec identifies source and transfer trials before evolution.
// Digests are identity checks, not proof that datasets are semantically disjoint.
type ResearchSuiteSpec struct {
	Source, Transfer []ResearchTrialSpec
}

func (s ResearchSuiteSpec) Validate() error {
	if len(s.Source) == 0 || len(s.Transfer) == 0 || len(s.Source) > 256 || len(s.Transfer) > 256 {
		return fmt.Errorf("invalid source/transfer suite size")
	}
	ids, targets := map[string]bool{}, map[string]bool{}
	type trialKey struct {
		task string
		seed uint64
	}
	seen := map[trialKey]bool{}
	for _, t := range s.Source {
		k := trialKey{t.TaskID, t.Seed}
		if seen[k] || !validResearchTrialSpec(t) {
			return fmt.Errorf("invalid source trial")
		}
		seen[k] = true
		ids[t.TaskID], targets[t.TargetSHA] = true, true
	}
	for _, t := range s.Transfer {
		k := trialKey{t.TaskID, t.Seed}
		if seen[k] || !validResearchTrialSpec(t) || ids[t.TaskID] || targets[t.TargetSHA] {
			return fmt.Errorf("invalid or overlapping transfer trial")
		}
		seen[k] = true
	}
	return nil
}

// MetaComparisonSpec describes four frozen researcher identities and a common
// evaluation set. Evolution budget identity is separate from research budget.
type MetaComparisonSpec struct {
	ControlBefore, ControlAfter, EvolvedBefore, EvolvedAfter string
	ControlEvolutionBudgetSHA, EvolvedEvolutionBudgetSHA     string
	Trials                                                   []ResearchTrialSpec
}

type MetaComparison struct {
	Control, Evolved ResearchComparison
	DeltaTotal       int64
	Monotonic        bool
}

// CompareMetaTrials is a diagnostic difference-in-differences, not a claim
// of causal RSI. Campaigns must establish actual independent evolution,
// comparable budgets, holdout isolation, repeatability and uncertainty.
func CompareMetaTrials(s MetaComparisonSpec, cb, ca, eb, ea []ResearchTrial) (MetaComparison, error) {
	var out MetaComparison
	if !researchDigest(s.ControlEvolutionBudgetSHA) || s.ControlEvolutionBudgetSHA != s.EvolvedEvolutionBudgetSHA {
		return out, fmt.Errorf("incomparable evolution budgets")
	}
	versions := map[string]bool{}
	for _, v := range []string{s.ControlBefore, s.ControlAfter, s.EvolvedBefore, s.EvolvedAfter} {
		if !researchDigest(v) || versions[v] {
			return out, fmt.Errorf("invalid or duplicate branch version")
		}
		versions[v] = true
	}
	receipts := map[string]bool{}
	for _, arm := range [][]ResearchTrial{cb, ca, eb, ea} {
		for _, t := range arm {
			if receipts[t.ReceiptSHA] {
				return out, fmt.Errorf("reused branch receipt")
			}
			receipts[t.ReceiptSHA] = true
		}
	}
	c, err := CompareResearchTrials(ResearchComparisonSpec{s.ControlBefore, s.ControlAfter, s.Trials}, cb, ca)
	if err != nil {
		return out, err
	}
	e, err := CompareResearchTrials(ResearchComparisonSpec{s.EvolvedBefore, s.EvolvedAfter, s.Trials}, eb, ea)
	if err != nil {
		return out, err
	}
	return MetaComparison{Control: c, Evolved: e, DeltaTotal: e.DeltaTotal - c.DeltaTotal, Monotonic: e.CandidateTotal > e.BaselineTotal && e.BaselineTotal > c.BaselineTotal}, nil
}

// CompareMethodCandidates compares each candidate against the same frozen
// baseline and conditions. It preserves every result without choosing a winner.
func CompareMethodCandidates(baselineSHA string, trials []ResearchTrialSpec, baseline []ResearchTrial, candidates map[string][]ResearchTrial) (map[string]ResearchComparison, error) {
	if len(candidates) < 2 || len(candidates) > 32 {
		return nil, fmt.Errorf("invalid method competition size")
	}
	out := make(map[string]ResearchComparison, len(candidates))
	receipts := map[string]bool{}
	for sha, rows := range candidates {
		for _, r := range rows {
			if receipts[r.ReceiptSHA] {
				return nil, fmt.Errorf("reused candidate receipt")
			}
			receipts[r.ReceiptSHA] = true
		}
		v, err := CompareResearchTrials(ResearchComparisonSpec{baselineSHA, sha, trials}, baseline, rows)
		if err != nil {
			return nil, err
		}
		out[sha] = v
	}
	return out, nil
}
