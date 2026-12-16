package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type projectedIssue struct {
	First int    `json:"source_first"`
	Last  int    `json:"source_last"`
	Quote string `json:"quote"`
	Why   string `json:"why"`
}
type projectedReviewFeedback struct {
	Issues []projectedIssue           `json:"issues"`
	Prior  []videoingest.CutCandidate `json:"prior_approved"`
}

func (f projectedReviewFeedback) forWindow(start, end int) projectedReviewFeedback {
	out := projectedReviewFeedback{Issues: []projectedIssue{}, Prior: []videoingest.CutCandidate{}}
	for _, issue := range f.Issues {
		if issue.First < end+180 && issue.Last >= max(0, start-180) {
			out.Issues = append(out.Issues, issue)
		}
	}
	for _, c := range f.Prior {
		if len(c.Tokens) > 0 && c.Tokens[0] >= start && c.Tokens[0] < end {
			out.Prior = append(out.Prior, c)
		}
	}
	return out
}

type projectedReviewAttempt struct {
	Plan     artifact.Ref `json:"plan"`
	Approval artifact.Ref `json:"approval"`
	Audit    retakeAudit  `json:"audit"`
}

// Construct the expected retained ledger using the actual EDL's audio clock.
// This is a planning check only. Actual-output ASR and seams remain mandatory.
func projectedRetakeTokens(plan videoingest.RoughCutPlan, approval videoingest.CutApproval) ([]videoingest.CutToken, []int, error) {
	edl, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
	if err != nil {
		return nil, nil, err
	}
	deleted := map[int]bool{}
	for _, i := range edl.DeletedWords {
		deleted[i] = true
	}
	out := []videoingest.CutToken{}
	original := []int{}
	j := 0
	for i, t := range plan.Tokens {
		if deleted[i] {
			continue
		}
		found := false
		for j < len(edl.Keep) {
			a, b, ok := edl.Keep[j].MapSourceRange(t.StartMS, t.EndMS)
			if ok {
				t.StartMS, t.EndMS = a, b
				found = true
				break
			}
			j++
		}
		if !found {
			return nil, nil, errors.New("projected retained word lacks audio span")
		}
		if len(out) > 0 && t.StartMS < out[len(out)-1].EndMS {
			return nil, nil, errors.New("projected word order overlaps")
		}
		original = append(original, i)
		t.Index = len(out)
		out = append(out, t)
	}
	return out, original, nil
}

func projectedFeedback(plan videoingest.RoughCutPlan, approval videoingest.CutApproval, tokens []videoingest.CutToken, original []int, audit retakeAudit, segments []retakeSegment) (projectedReviewFeedback, error) {
	var f projectedReviewFeedback
	if len(tokens) != len(original) || validateRetakeAudit(audit, segments) != nil {
		return f, errors.New("invalid projected feedback")
	}
	type bounds struct{ First, Last int }
	groups := []bounds{}
	for i, t := range tokens {
		if i == 0 || t.Segment != tokens[i-1].Segment {
			groups = append(groups, bounds{original[i], original[i]})
		} else {
			groups[len(groups)-1].Last = original[i]
		}
	}
	if len(groups) != len(segments) {
		return f, errors.New("projected segment mapping mismatch")
	}
	for _, issue := range audit.Issues {
		f.Issues = append(f.Issues, projectedIssue{groups[issue.First].First, groups[issue.Last].Last, issue.Quote, issue.Why})
	}
	ids := map[string]bool{}
	for _, id := range approval.IDs {
		ids[id] = true
	}
	for _, c := range plan.Candidates {
		if ids[c.ID] && len(c.Tokens) > 0 {
			f.Prior = append(f.Prior, c)
		}
	}
	return f, nil
}

// Replan at most twice BEFORE invoking the expensive renderer. Revisions
// return to the original ledger, not to the original finite recall list.
func preflightRoughcut(ctx context.Context, store artifact.Store, p *decisionProvider, source, root string, tools videoingest.FFmpegToolchain, plan videoingest.RoughCutPlan, planRef artifact.Ref, approval videoingest.CutApproval) (videoingest.RoughCutPlan, artifact.Ref, videoingest.CutApproval, error) {
	attempts := []projectedReviewAttempt{}
	for round := 0; round <= 2; round++ {
		tokens, original, err := projectedRetakeTokens(plan, approval)
		if err != nil {
			return plan, planRef, approval, err
		}
		approvalRef, err := saveJSON(ctx, store, approval)
		if err != nil {
			return plan, planRef, approval, err
		}
		audit, segments, err := auditAutoRetakes(ctx, p, "roughcut-projected-audit", tokens)
		if err != nil {
			return plan, planRef, approval, err
		}
		attempts = append(attempts, projectedReviewAttempt{Plan: planRef, Approval: approvalRef, Audit: audit})
		if err := writeLocalVideoJSON(filepath.Join(root, "roughcut-projected-review.json"), attempts); err != nil {
			return plan, planRef, approval, err
		}
		if audit.Status == "clean" {
			return plan, planRef, approval, nil
		}
		if audit.Status != "repair" || round == 2 || plan.SourceReview == nil || plan.SeamReview != nil {
			return plan, planRef, approval, fmt.Errorf("projected speech audit blocked render: %s", audit.Status)
		}
		feedback, err := projectedFeedback(plan, approval, tokens, original, audit, segments)
		if err != nil {
			return plan, planRef, approval, err
		}
		previous, err := artifact.ReadJSON[sourceReviewEvidence](ctx, store, *plan.SourceReview, maxArtifact)
		if err != nil {
			return plan, planRef, approval, err
		}
		base, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, previous.Base, maxArtifact)
		if err != nil || base.SourceReview != nil || base.Source != plan.Source || base.Transcript != plan.Transcript || !sameRecipeJSON(base.Tokens, plan.Tokens) {
			return plan, planRef, approval, errors.New("projected repair lost original ledger")
		}
		next, nextRef, err := reviewOriginalSpeech(ctx, store, p, source, tools, base, previous.Base, feedback)
		if err != nil {
			return plan, planRef, approval, err
		}
		evidence, err := artifact.ReadJSON[sourceReviewEvidence](ctx, store, *next.SourceReview, maxArtifact)
		if err != nil {
			return plan, planRef, approval, err
		}
		nextApproval, _, err := initialSourceApproval(next, nextRef, len(evidence.Proposals))
		if err != nil {
			return plan, planRef, approval, err
		}
		oldEDL, _ := videoingest.BuildRoughCutEDL(plan, approval.IDs)
		newEDL, _ := videoingest.BuildRoughCutEDL(next, nextApproval.IDs)
		if sameRecipeJSON(oldEDL, newEDL) {
			return plan, planRef, approval, errors.New("projected repair did not change EDL; no render attempted")
		}
		plan, planRef, approval = next, nextRef, nextApproval
	}
	return plan, planRef, approval, errors.New("projected review budget exhausted")
}
