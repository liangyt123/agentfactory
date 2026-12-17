package main

import (
	"context"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestInitialSourceApprovalPrefersWholeRestart(t *testing.T) {
	p := videoingest.RoughCutPlan{SchemaVersion: "agentfactory.roughcut-plan/v1", Source: videoingest.Source{DurationMS: 20000},
		Tokens: []videoingest.CutToken{
			{Text: "a", StartMS: 1000, EndMS: 2000},
			{Text: "b", StartMS: 2000, EndMS: 3000},
			{Text: "correct", StartMS: 5000, EndMS: 6000},
		},
		Candidates: []videoingest.CutCandidate{
			{ID: "short", Kind: "retake", Range: videoingest.CutRange{StartMS: 1000, EndMS: 2000}, Tokens: []int{0}, Compare: []int{1}},
			{ID: "whole", Kind: "retake", Range: videoingest.CutRange{StartMS: 1000, EndMS: 3000}, Tokens: []int{0, 1}, Compare: []int{2}},
		}}
	a, blocked, err := initialSourceApproval(p, artifact.Ref{}, 2)
	if err != nil || len(a.IDs) != 1 || a.IDs[0] != "whole" || len(blocked) != 1 || blocked[0].ID != "short" {
		t.Fatal(a, blocked, err)
	}
}

func TestReuseSourceReviewRejectsChangedLedger(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	base := videoingest.RoughCutPlan{Source: videoingest.Source{DurationMS: 3000}, Tokens: []videoingest.CutToken{{Text: "first", StartMS: 0, EndMS: 1000}, {Text: "second", StartMS: 1500, EndMS: 2000}}}
	ref, err := saveJSON(ctx, store, base)
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := saveJSON(ctx, store, sourceReviewEvidence{Base: ref, ReviewedTokens: len(base.Tokens), Proposals: []videoingest.SourceRetakeProposal{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadReusableSourceReview(ctx, store, base, evidence); err != nil {
		t.Fatal(err)
	}
	base.Tokens[0].EndMS++
	if _, err := loadReusableSourceReview(ctx, store, base, evidence); err == nil {
		t.Fatal("changed ledger accepted")
	}
}
