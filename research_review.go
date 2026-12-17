package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const maxReviewCalls = 200

type externalExcerpt struct {
	Index int    `json:"index"`
	Text  string `json:"text"`
}

type evidenceReviewInput struct {
	Gap      knowledgeGap      `json:"gap"`
	Original []Object          `json:"original"`
	External []externalExcerpt `json:"external"`
}

type externalCitation struct {
	Index int    `json:"index" schema:"required"`
	Quote string `json:"quote" schema:"required"`
}

type evidenceAssessment struct {
	Status   string             `json:"status" schema:"required"`
	Answer   string             `json:"answer"`
	Reason   string             `json:"reason" schema:"required"`
	External []externalCitation `json:"external"`
	Original []Evidence         `json:"original"`
}

type reviewedGap struct {
	ID          string               `json:"id"`
	Status      string               `json:"status"`
	Response    *artifact.Ref        `json:"response,omitempty"`
	Assessments []evidenceAssessment `json:"assessments,omitempty"`
}

type evidenceReviewReport struct {
	Research      artifact.Ref   `json:"research"`
	Model         string         `json:"model"`
	Calls         int            `json:"model_calls"`
	Status        string         `json:"status"`
	Items         []reviewedGap  `json:"items"`
	LocalReview   []artifact.Ref `json:"local_review_required,omitempty"`
	LocalUnknowns []artifact.Ref `json:"local_unknowns,omitempty"`
}

type evidenceReviewer func(context.Context, string, evidenceReviewInput) (evidenceAssessment, error)

// Only actual textual MCP content is considered here. Other content remains
// in the immutable response and requires separate inspection.
func externalExcerpts(raw json.RawMessage) ([]externalExcerpt, error) {
	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if json.Unmarshal(raw, &result) != nil || result.IsError {
		return nil, errors.New("invalid MCP response for review")
	}
	var out []externalExcerpt
	for i, c := range result.Content {
		if c.Type == "text" && strings.TrimSpace(c.Text) != "" {
			out = append(out, externalExcerpt{i + 1, c.Text})
		}
	}
	return out, nil
}

func validateEvidenceAssessment(input evidenceReviewInput, a evidenceAssessment) error {
	if strings.TrimSpace(a.Reason) == "" || len(a.Reason) > 1024 || len(a.Answer) > 2048 || len(a.External) > 32 || len(a.Original) > 32 {
		return errors.New("invalid assessment bounds")
	}
	switch a.Status {
	case "supports_candidate":
		if strings.TrimSpace(a.Answer) == "" || len(a.External) == 0 {
			return errors.New("candidate answer requires external citations")
		}
	case "insufficient", "conflict":
		if a.Answer != "" {
			return errors.New("unresolved assessment cannot propose an answer")
		}
	default:
		return errors.New("invalid assessment status")
	}
	external := map[int]string{}
	for _, e := range input.External {
		external[e.Index] = e.Text
	}
	original := map[string]string{}
	for _, o := range input.Original {
		original[o.ID] = o.Text
	}
	for _, e := range a.External {
		if text, ok := external[e.Index]; !ok || strings.TrimSpace(e.Quote) == "" || !strings.Contains(text, e.Quote) {
			return errors.New("invalid external citation")
		}
	}
	for _, e := range a.Original {
		if text, ok := original[e.ObjectID]; !ok || strings.TrimSpace(e.Quote) == "" || !strings.Contains(text, e.Quote) {
			return errors.New("invalid original citation")
		}
	}
	return nil
}

// Agreement is a proposal, not verified truth. Conflicts take precedence.
func assessmentStatus(a, b evidenceAssessment) string {
	if a.Status == "conflict" || b.Status == "conflict" {
		return "conflict"
	}
	if a.Status == "supports_candidate" && b.Status == "supports_candidate" && strings.TrimSpace(a.Answer) == strings.TrimSpace(b.Answer) {
		return "candidate_only"
	}
	return "unresolved"
}

func reviewResearch(ctx context.Context, store artifact.Store, ref artifact.Ref, modelName string, budget int, review evidenceReviewer) (evidenceReviewReport, error) {
	out := evidenceReviewReport{Research: ref, Model: modelName, Status: "unverified", Items: []reviewedGap{}, LocalReview: []artifact.Ref{}, LocalUnknowns: []artifact.Ref{}}
	report, err := artifact.ReadJSON[researchReport](ctx, store, ref, maxArtifact)
	if err != nil {
		return out, err
	}
	stored, err := artifact.ReadJSON[researchPlan](ctx, store, report.Plan, maxArtifact)
	if err != nil {
		return out, err
	}
	plan, err := collectResearchPlan(ctx, store, stored.Learning)
	if err != nil {
		return out, err
	}
	encoded, err := json.Marshal(plan)
	if err != nil || digest(encoded) != report.Plan.SHA256 || int64(len(encoded)) != report.Plan.Size {
		return out, errors.New("research plan does not match original learning receipts")
	}
	hasLocalReview := len(plan.LocalReview) > 0 || len(plan.LocalUnknowns) > 0
	expectedStatus := "no_researchable_gaps"
	if len(plan.Items) > 0 {
		expectedStatus = "external_unverified"
		if hasLocalReview {
			expectedStatus = "external_unverified_with_local_review"
		}
	} else if hasLocalReview {
		expectedStatus = "local_review_required"
	}
	if report.Status != expectedStatus || len(report.Results) > min(maxResearchCalls, len(plan.Items)) ||
		report.Pending != len(plan.Items)-len(report.Results) {
		return out, errors.New("invalid research report coverage")
	}
	out.LocalReview = append(out.LocalReview, plan.LocalReview...)
	out.LocalUnknowns = append(out.LocalUnknowns, plan.LocalUnknowns...)
	if len(plan.Items) == 0 {
		out.Status = expectedStatus
		return out, nil
	}
	if budget < 2 || budget > maxReviewCalls || modelName == "" || review == nil {
		return out, errors.New("review requires a model and 2..200 call budget")
	}
	if hasLocalReview {
		out.Status = "unverified_with_local_review"
	}
	for i, r := range report.Results {
		if r.ID != plan.Items[i].ID || (r.Status != "failed" && r.Status != "external_unverified") || (r.Status == "external_unverified") != (r.Response != nil) {
			return out, errors.New("invalid research result identity or state")
		}
	}
	learning, err := artifact.ReadJSON[learningReport](ctx, store, plan.Learning, maxArtifact)
	if err != nil {
		return out, err
	}
	inv, err := artifact.ReadJSON[Inventory](ctx, store, learning.Inventory, maxArtifact)
	if err != nil {
		return out, err
	}
	objects := map[string]Object{}
	for _, o := range inv.Objects {
		objects[o.ID] = o
	}
	for i, item := range plan.Items {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		r := reviewedGap{ID: item.ID, Status: "research_pending"}
		if i < len(report.Results) {
			result := report.Results[i]
			r.Response = result.Response
			r.Status = "research_failed"
			if result.Response != nil {
				r.Status = "review_pending"
				if out.Calls+2 <= budget {
					raw, e := artifact.ReadJSON[json.RawMessage](ctx, store, *result.Response, maxResearchResult)
					if e != nil {
						return out, e
					}
					excerpts, e := externalExcerpts(raw)
					if e != nil {
						return out, e
					}
					input := evidenceReviewInput{Gap: item.Gap, External: excerpts}
					for _, id := range item.Gap.Objects {
						input.Original = append(input.Original, objects[id])
					}
					payload, e := json.Marshal(input)
					if e != nil {
						return out, e
					}
					r.Status = "context_unresolved"
					if len(excerpts) > 0 && len(payload) <= maxReconciliationBytes {
						for _, role := range []string{"support", "challenge"} {
							out.Calls++
							a, e := review(ctx, role, input)
							if e != nil || validateEvidenceAssessment(input, a) != nil {
								break
							}
							r.Assessments = append(r.Assessments, a)
						}
						r.Status = "review_failed"
						if len(r.Assessments) == 2 {
							r.Status = assessmentStatus(r.Assessments[0], r.Assessments[1])
						}
					}
				}
			}
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}
