package videoingest

import "testing"

func TestSourceReviewCanProposeWholeAbandonedTakes(t *testing.T) {
	p := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{DurationMS: 5000}, Tokens: []CutToken{
		{Text: "先看旧句", StartMS: 0, EndMS: 1000},
		{Text: "又一次重录", StartMS: 1000, EndMS: 2000},
		{Text: "完整的正确表述", StartMS: 3000, EndMS: 4000},
	}}
	proposal := SourceRetakeProposal{First: 0, Last: 1, CompareFirst: 2, CompareLast: 2, Earlier: "先看旧句又一次重录", Later: "完整的正确表述", Reason: "abandoned takes"}
	cs, err := SourceReviewCandidates(p, []SourceRetakeProposal{proposal})
	if err != nil || len(cs) != 1 || len(cs[0].Tokens) != 2 {
		t.Fatal(cs, err)
	}
	p.Candidates = cs
	if _, err := BuildRoughCutEDL(p, []string{cs[0].ID}); err == nil {
		// EDL's 25% limit is still authoritative, even for a valid proposal.
		t.Fatal("excessive deletion passed")
	}
	proposal.Earlier = "invented"
	if _, err := SourceReviewCandidates(p, []SourceRetakeProposal{proposal}); err == nil {
		t.Fatal("unbound quote accepted")
	}
}
