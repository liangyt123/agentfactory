package productioncycle

import (
	"strings"
	"testing"
)

func TestCompareResearchTrials(t *testing.T) {
	d := func(c string) string { return strings.Repeat(c, 64) }
	s := ResearchTrialSpec{TaskID: "transfer", Seed: 1, TargetSHA: d("b"), EvaluatorSHA: d("c"), BudgetSHA: d("d")}
	spec := ResearchComparisonSpec{BaselineSHA: d("a"), CandidateSHA: d("f"), Trials: []ResearchTrialSpec{s}}
	base := ResearchTrial{ResearchTrialSpec: s, ResearcherSHA: d("a"), ReceiptSHA: d("e"), Status: "completed", Score: 200}
	child := base
	child.ResearcherSHA = d("f")
	child.ReceiptSHA = d("1")
	child.Score = 150
	out, err := CompareResearchTrials(spec, []ResearchTrial{base}, []ResearchTrial{child})
	if err != nil || out.Pairs != 1 || out.DeltaTotal != -50 {
		t.Fatalf("negative result must be preserved: %+v %v", out, err)
	}
	for name, change := range map[string]func(*ResearchTrial){
		"target":          func(x *ResearchTrial) { x.TargetSHA = d("0") },
		"evaluator":       func(x *ResearchTrial) { x.EvaluatorSHA = d("0") },
		"budget":          func(x *ResearchTrial) { x.BudgetSHA = d("0") },
		"seed":            func(x *ResearchTrial) { x.Seed++ },
		"task":            func(x *ResearchTrial) { x.TaskID = "other" },
		"infrastructure":  func(x *ResearchTrial) { x.Status = "infrastructure_error" },
		"receipt":         func(x *ResearchTrial) { x.ReceiptSHA = base.ReceiptSHA },
		"score":           func(x *ResearchTrial) { x.Score = -1 },
		"digest":          func(x *ResearchTrial) { x.ReceiptSHA = d("z") },
		"same researcher": func(x *ResearchTrial) { x.ResearcherSHA = base.ResearcherSHA },
	} {
		t.Run(name, func(t *testing.T) {
			bad := child
			change(&bad)
			if _, err := CompareResearchTrials(spec, []ResearchTrial{base}, []ResearchTrial{bad}); err == nil {
				t.Fatal("incomparable run accepted")
			}
		})
	}
	b2, c2 := base, child
	b2.Seed = 2
	c2.Seed = 2
	b2.ReceiptSHA = d("2")
	c2.ReceiptSHA = d("3")
	c2.Score = 500
	spec.Trials = append(spec.Trials, b2.ResearchTrialSpec)
	if _, err := CompareResearchTrials(spec, []ResearchTrial{base}, []ResearchTrial{child}); err == nil {
		t.Fatal("joint omission accepted")
	}
	if _, err := CompareResearchTrials(spec, []ResearchTrial{base, base}, []ResearchTrial{child, c2}); err == nil {
		t.Fatal("duplicate accepted")
	}
	out, err = CompareResearchTrials(spec, []ResearchTrial{base, b2}, []ResearchTrial{c2, child})
	if err != nil || out.Pairs != 2 || out.DeltaTotal != 250 {
		t.Fatalf("order-independent pairs: %+v %v", out, err)
	}
}
