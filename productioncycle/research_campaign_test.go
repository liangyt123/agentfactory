package productioncycle

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Uses the actual lower/upper-bound algorithm fixture, not a fake score.
// The evolution callback is deterministic; no external model is run here.
type campaignFixture struct {
	t           *testing.T
	tasks       map[ResearchTrialSpec]pilotTask
	calls       []string
	badRevision bool
	badReceipt  bool
}

func campaignFixtureHash(v any) string { d, _ := researchHash(v); return d }

func (f *campaignFixture) run(s ResearcherSnapshot, spec ResearchTrialSpec, source bool) (ResearchTrial, json.RawMessage) {
	f.t.Helper()
	task, ok := f.tasks[spec]
	if !ok {
		f.t.Fatal("unregistered task")
	}
	id, _ := s.Digest()
	initial, failures := pilotMeasure(task.Development, task.Upper, 0)
	order := []int{1, 2}
	if s.Method.ConfigurationSHA == campaignFixtureHash("combined") {
		order = []int{3, 1}
	}
	best, score := 0, initial
	for _, mask := range order {
		n, _ := pilotMeasure(task.Development, task.Upper, mask)
		if n > score {
			best, score = mask, n
		}
	}
	n := score
	if !source {
		n, _ = pilotMeasure(task.Holdout, task.Upper, best)
	}
	evidence, _ := json.Marshal(map[string]int{"initial": initial, "failures": failures, "selected": best, "development_score": score})
	return ResearchTrial{spec, id, campaignFixtureHash([]any{id, spec, best, n}), "completed", n * 1000000 / len(task.Development)}, evidence
}

func (f *campaignFixture) Source(_ context.Context, s ResearcherSnapshot, spec ResearchTrialSpec) (SourceObservation, error) {
	f.calls = append(f.calls, "source")
	r, e := f.run(s, spec, true)
	return SourceObservation{r, e}, nil
}

func (f *campaignFixture) Evolve(_ context.Context, s ResearcherSnapshot, evidence []SourceObservation) (ResearcherSnapshot, error) {
	f.calls = append(f.calls, "evolve")
	if len(evidence) != 1 || evidence[0].Trial.TaskID != "base" {
		return s, fmt.Errorf("unexpected evolution evidence")
	}
	var e map[string]int
	if json.Unmarshal(evidence[0].Development, &e) != nil || e["failures"] != 3 {
		return s, fmt.Errorf("missing paired failure signal")
	}
	// Deliberate fixture policy, not AI-generated. The candidate changes only
	// the search configuration, not the evaluator or target.
	s.ParentSHA, _ = s.Digest()
	s.Method.ConfigurationSHA = campaignFixtureHash("combined")
	if f.badRevision {
		s.ModelSHA = campaignFixtureHash("different model")
	}
	evidence[0].Development[0] = 'x' // callback must not mutate archived evidence
	return s, nil
}

func (f *campaignFixture) Transfer(_ context.Context, s ResearcherSnapshot, spec ResearchTrialSpec) (ResearchTrial, error) {
	f.calls = append(f.calls, "transfer")
	r, _ := f.run(s, spec, false)
	if f.badReceipt {
		r.BudgetSHA = campaignFixtureHash("changed")
	}
	return r, nil
}

func newCampaignFixture(t *testing.T) (ResearchCampaignSpec, *campaignFixture) {
	d := strings.Repeat("a", 64)
	base := ResearcherSnapshot{ModelSHA: d, AgentSHA: d, RecipeSHA: d, WorkflowSHA: d, ToolsSHA: d, PromptSHA: d, HookSHA: d, MemorySHA: d, ContextSHA: d, RuntimeSHA: d, Method: ResearchMethod{"search", d, campaignFixtureHash("single")}}
	a, b := pilotCases(1, false), pilotCases(1001, true)
	as := ResearchTrialSpec{"base", 1, campaignFixtureHash(a), d, d}
	bs := ResearchTrialSpec{"near", 1, campaignFixtureHash(b), d, d}
	s := ResearchCampaignSpec{base, ResearchSuiteSpec{[]ResearchTrialSpec{as}, []ResearchTrialSpec{bs}}, time.Now().UTC().Add(time.Minute), 3, 1}
	return s, &campaignFixture{t: t, tasks: map[ResearchTrialSpec]pilotTask{as: a, bs: b}}
}

func TestResearchCampaignPhases(t *testing.T) {
	for _, mode := range []string{"valid", "revision", "receipt"} {
		t.Run(mode, func(t *testing.T) {
			s, f := newCampaignFixture(t)
			f.badRevision = mode == "revision"
			f.badReceipt = mode == "receipt"
			bs, err := s.budget()
			if err != nil {
				t.Fatal(err)
			}
			b, err := OpenResearchBudget(t.TempDir(), bs)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			id, _ := s.Baseline.Digest()
			r := ResearchCampaignReport{Status: "prepared", BaselineSHA: id}
			for _, phase := range []string{"source", "evolve", "transfer"} {
				r, err = campaignPhase(context.Background(), s, f, b, r, phase)
				if err != nil {
					break
				}
			}
			if mode != "valid" {
				want := uint64(4)
				if mode == "receipt" {
					want = 7
				}
				if err == nil || r.Status != "incomplete" || r.ReservedUnits != want || r.Comparison != nil || r.PromotionAllowed {
					t.Fatalf("bad failure: %+v %v", r, err)
				}
				return
			}
			if err != nil || r.Status != "comparison_complete" || r.Comparison == nil || r.Comparison.DeltaTotal != 250000 || r.ReservedUnits != 10 || r.PromotionAllowed || !json.Valid(r.Source[0].Development) || strings.Join(f.calls, ",") != "source,evolve,transfer,transfer" {
				t.Fatalf("bad campaign: %+v %v calls=%v", r, err, f.calls)
			}
			t.Logf("algorithm transfer baseline=%d candidate=%d reserved=%d", r.Comparison.BaselineTotal, r.Comparison.CandidateTotal, r.ReservedUnits)
		})
	}
}
