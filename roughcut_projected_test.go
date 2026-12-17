package main

import (
	"reflect"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestProjectedAuditMapsRetainedWordsBackToOriginal(t *testing.T) {
	p := videoingest.RoughCutPlan{SchemaVersion: "agentfactory.roughcut-plan/v1", Source: videoingest.Source{DurationMS: 20000}, Tokens: []videoingest.CutToken{
		{Index: 0, Segment: 0, Text: "first", StartMS: 1000, EndMS: 2000},
		{Index: 1, Segment: 0, Text: "abandoned", StartMS: 2000, EndMS: 3000},
		{Index: 2, Segment: 1, Text: "correct", StartMS: 5000, EndMS: 6000},
		{Index: 3, Segment: 2, Text: "final", StartMS: 6500, EndMS: 7000},
	}, Candidates: []videoingest.CutCandidate{{ID: "retake", Kind: "retake", Range: videoingest.CutRange{StartMS: 2000, EndMS: 3000}, Tokens: []int{1}, Compare: []int{2}}}}
	a := videoingest.CutApproval{IDs: []string{"retake"}}
	tokens, ids, err := projectedRetakeTokens(p, a)
	if err != nil || !reflect.DeepEqual(ids, []int{0, 2, 3}) || tokens[1].Index != 1 || tokens[1].StartMS != 4000 {
		t.Fatal(tokens, ids, err)
	}
	segs := autoRetakeSegments(tokens)
	f, err := projectedFeedback(p, a, tokens, ids, retakeAudit{Status: "repair", Issues: []retakeIssue{{First: 1, Last: 1, Quote: "correct", Why: "example residual"}}}, segs)
	if err != nil || len(f.Issues) != 1 || f.Issues[0].First != 2 || f.Issues[0].Last != 2 || len(f.Prior) != 1 {
		t.Fatal(f, err)
	}
}
