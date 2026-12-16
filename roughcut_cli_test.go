package main

import (
	"encoding/json"
	"flag"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestRoughCutPlanRetakeDefaults(t *testing.T) {
	tokens := []videoingest.CutToken{
		{Index: 0, Segment: 0, Text: "而是显示屏高端的", StartMS: 100, EndMS: 1600},
		{Index: 1, Segment: 1, Text: "而是高端显示屏", StartMS: 2100, EndMS: 3500},
		{Index: 2, Segment: 2, Text: "接下来讨论电池续航", StartMS: 3800, EndMS: 5400},
	}
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"review", nil, 1},
		{"legacy", []string{"-recall-retakes=false"}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("roughcut-plan", flag.ContinueOnError)
			p := roughCutPlanPolicy(fs)
			if err := fs.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			cs, err := videoingest.RoughCutCandidates(tokens, nil, *p, 6000)
			if err != nil {
				t.Fatal(err)
			}
			if len(cs) != tc.want {
				t.Fatalf("got %v, want %d candidates", cs, tc.want)
			}
			for _, c := range cs {
				if c.Kind != "retake" || len(c.Tokens) != 1 || c.Tokens[0] != 0 || len(c.Compare) != 1 || c.Compare[0] != 1 {
					t.Fatalf("wrong retake or comparison: %+v", c)
				}
			}
		})
	}
}

func TestRoughCutPlanSourceReviewBinding(t *testing.T) {
	base := fixtureSeamRef("a", "application/json")
	policy := roughCutPlanPolicy(flag.NewFlagSet("roughcut-plan", flag.ContinueOnError))
	plan := videoingest.RoughCutPlan{Policy: *policy, Tokens: []videoingest.CutToken{
		{Index: 0, Text: "first", StartMS: 100, EndMS: 700},
		{Index: 1, Text: "second", StartMS: 900, EndMS: 1600},
	}}
	review := sourceReviewEvidence{Base: base, ReviewedTokens: 2, Proposals: []videoingest.SourceRetakeProposal{
		{First: 0, Last: 0, CompareFirst: 1, CompareLast: 1, Earlier: "first", Later: "second", Reason: "restart"},
	}}
	check := func(want bool) {
		t.Helper()
		raw, err := json.Marshal(review)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodePlanSourceReview(raw, base, plan); (err == nil) != want {
			t.Fatalf("valid=%t, error=%v", want, err)
		}
		if _, err := decodePlanSourceReview(append(raw, []byte("{}")...), base, plan); err == nil {
			t.Fatal("accepted trailing JSON")
		}
	}
	check(true)
	review.Base.Size++
	check(false)
	review.Base = base
	review.ReviewedTokens--
	check(false)
	review.ReviewedTokens++
	review.ReusedFrom = &base
	check(false)
	review.ReusedFrom = nil
	review.Proposals[0].Earlier = "other"
	check(false)
	review.Proposals = nil
	check(false)
}
