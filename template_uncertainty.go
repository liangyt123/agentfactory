package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Keep semantic correction finite. Each call is itself durably recorded by
// externalMediaDecision and can be replayed by its exact request digest.
const maxTemplateSemanticCorrections = 2

type templateFindingReviewItem struct {
	Finding           int               `json:"finding_index"`
	Observation       string            `json:"source_observation"`
	Conclusion        string            `json:"candidate_conclusion"`
	AdditionalClaims  map[string]string `json:"additional_claims,omitempty"`
	Applicability     []string          `json:"applicability,omitempty"`
	Predictions       []string          `json:"predictions,omitempty"`
	Falsifiers        []string          `json:"falsifiers,omitempty"`
	Status            string            `json:"status"`
	UncertaintyReason string            `json:"uncertainty_reason,omitempty"`
	Evidence          map[string]any    `json:"bound_evidence"`
}

type templateFindingAssessment struct {
	Round              int    `json:"round"`
	Finding            int    `json:"finding_index"`
	Status             string `json:"reviewed_status"`
	ConclusionVerdict  string `json:"conclusion_verdict"`
	UncertaintyVerdict string `json:"uncertainty_verdict"`
	Reason             string `json:"reason"`
	Correction         string `json:"correction_request,omitempty"`
}

type templateFindingChoice struct {
	Finding            *int   `json:"finding_index"`
	ConclusionVerdict  string `json:"conclusion_verdict"`
	UncertaintyVerdict string `json:"uncertainty_verdict"`
	Reason             string `json:"reason"`
	Correction         string `json:"correction_request,omitempty"`
}

func bindTemplateFindingChoices(got []templateFindingChoice, round int, items []templateFindingReviewItem) ([]templateFindingAssessment, error) {
	statuses := make(map[int]string, len(items))
	for _, item := range items {
		statuses[item.Finding] = item.Status
	}
	out := make([]templateFindingAssessment, 0, len(got))
	for _, choice := range got {
		if choice.Finding == nil {
			return nil, errors.New("template review missing finding ID")
		}
		id := *choice.Finding
		out = append(out, templateFindingAssessment{Round: round, Finding: id, Status: statuses[id], ConclusionVerdict: choice.ConclusionVerdict,
			UncertaintyVerdict: choice.UncertaintyVerdict, Reason: choice.Reason, Correction: choice.Correction})
	}
	if err := validateTemplateReviewResponse(out, round, items); err != nil {
		return nil, err
	}
	return out, nil
}

type templateFindingReview struct {
	Round                    int    `json:"round"`
	Finding                  int    `json:"finding_index"`
	Status                   string `json:"reviewed_status"`
	DecisionID               string `json:"review_decision_id"`
	RequestSHA256            string `json:"review_request_sha256"`
	ResponseSHA256           string `json:"review_response_sha256"`
	Reviewer                 string `json:"reviewer_reported_by_host"`
	Replayed                 bool   `json:"review_replayed"`
	ConclusionVerdict        string `json:"conclusion_verdict"`
	UncertaintyVerdict       string `json:"uncertainty_verdict"`
	Reason                   string `json:"reason"`
	Correction               string `json:"correction_request,omitempty"`
	CorrectionID             string `json:"correction_decision_id,omitempty"`
	CorrectionRequestSHA256  string `json:"correction_request_sha256,omitempty"`
	CorrectionResponseSHA256 string `json:"correction_response_sha256,omitempty"`
	CorrectionReviewer       string `json:"correction_reviewer_reported_by_host,omitempty"`
	CorrectionReplayed       bool   `json:"correction_replayed,omitempty"`
}

type templateUncertaintyReview struct {
	Finding int    `json:"finding_index"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

func validateTemplateUncertaintyReviews(reviews []templateUncertaintyReview, expected []int) error {
	if len(reviews) != len(expected) {
		return errors.New("uncertainty review must cover each uncertain finding exactly once")
	}
	want := map[int]bool{}
	for _, index := range expected {
		if index < 0 || want[index] {
			return errors.New("invalid uncertain finding index")
		}
		want[index] = true
	}
	seen := map[int]bool{}
	for _, review := range reviews {
		if !want[review.Finding] || seen[review.Finding] || review.Verdict != "reasonable" ||
			strings.TrimSpace(review.Reason) == "" || len(review.Reason) > 800 {
			return errors.New("LLM did not justify the scoped uncertainty")
		}
		seen[review.Finding] = true
	}
	return nil
}

func validateTemplateFindingReviewHistory(history []templateFindingReview, findingStatuses []string) bool {
	findingCount := len(findingStatuses)
	if findingCount < 1 || findingCount > 32 || len(history) == 0 || len(history) > findingCount*(maxTemplateSemanticCorrections+1) {
		return false
	}
	byRound := map[int]map[int]templateFindingReview{}
	for _, review := range history {
		needsCorrection := review.ConclusionVerdict == "revise" || review.UncertaintyVerdict == "unreasonable"
		if review.Round < 1 || review.Round > maxTemplateSemanticCorrections+1 || review.Finding < 0 || review.Finding >= findingCount ||
			(review.Status != "reviewed" && review.Status != "uncertain") ||
			strings.TrimSpace(review.DecisionID) == "" || len(review.DecisionID) > 128 || !validDecisionSHA256(review.RequestSHA256) || !validDecisionSHA256(review.ResponseSHA256) || strings.TrimSpace(review.Reviewer) == "" || len(review.Reviewer) > 128 ||
			(review.ConclusionVerdict != "adequate" && review.ConclusionVerdict != "revise") ||
			(review.UncertaintyVerdict != "not_applicable" && review.UncertaintyVerdict != "reasonable" && review.UncertaintyVerdict != "unreasonable") ||
			strings.TrimSpace(review.Reason) == "" || len(review.Reason) > 800 ||
			needsCorrection != (strings.TrimSpace(review.Correction) != "") || needsCorrection != (review.CorrectionID != "") || len(review.Correction) > 1200 ||
			(review.CorrectionID == "") != (review.CorrectionRequestSHA256 == "" && review.CorrectionResponseSHA256 == "" && review.CorrectionReviewer == "") ||
			(review.CorrectionID != "" && (len(review.CorrectionID) > 128 || !validDecisionSHA256(review.CorrectionRequestSHA256) || !validDecisionSHA256(review.CorrectionResponseSHA256) || len(review.CorrectionReviewer) == 0 || len(review.CorrectionReviewer) > 128)) {
			return false
		}
		if byRound[review.Round] == nil {
			byRound[review.Round] = map[int]templateFindingReview{}
		}
		if _, exists := byRound[review.Round][review.Finding]; exists {
			return false
		}
		byRound[review.Round][review.Finding] = review
	}
	if len(byRound) == 0 {
		return false
	}
	last := len(byRound)
	for round := 1; round <= last; round++ {
		items, ok := byRound[round]
		if !ok || len(items) != findingCount {
			return false
		}
		accepted := 0
		var first templateFindingReview
		correctionReceipt := ""
		for _, review := range items {
			if first.DecisionID == "" {
				first = review
			} else if review.DecisionID != first.DecisionID || review.RequestSHA256 != first.RequestSHA256 ||
				review.ResponseSHA256 != first.ResponseSHA256 || review.Reviewer != first.Reviewer || review.Replayed != first.Replayed {
				return false
			}
			if review.CorrectionID != "" {
				if correctionReceipt == "" {
					correctionReceipt = review.CorrectionID + ":" + review.CorrectionRequestSHA256 + ":" + review.CorrectionResponseSHA256 + ":" + review.CorrectionReviewer
				} else if correctionReceipt != review.CorrectionID+":"+review.CorrectionRequestSHA256+":"+review.CorrectionResponseSHA256+":"+review.CorrectionReviewer {
					return false
				}
			}
			if (review.Status == "uncertain" && review.UncertaintyVerdict != "reasonable" && review.UncertaintyVerdict != "unreasonable") ||
				(review.Status == "reviewed" && review.UncertaintyVerdict != "not_applicable") {
				return false
			}
			if round == last && review.Status != findingStatuses[review.Finding] {
				return false
			}
			if review.ConclusionVerdict == "adequate" && review.UncertaintyVerdict != "unreasonable" {
				accepted++
			}
		}
		if round < last && accepted == findingCount {
			return false
		}
		if round == last && accepted != findingCount {
			return false
		}
	}
	return true
}

// reviewAndCorrectTemplateFindings runs a bounded semantic critique/correction
// loop. The host validates and persists complete LLM responses; it never edits
// candidate prose. Both reviewer and correction calls use the same source-bound
// media and exact per-finding evidence map.
func reviewAndCorrectTemplateFindings[T any](ctx context.Context, provider *decisionProvider, purpose, sourceSHA string,
	initial T, media []decisionMedia, describe func(T) []templateFindingReviewItem,
	validate func(T) error, correct func(T, []templateFindingAssessment, int) (T, externalDecisionReceipt, error)) (T, []templateFindingReview, []templateUncertaintyReview, error) {
	draft := initial
	var history []templateFindingReview
	items := describe(draft)
	if len(items) == 0 || len(items) > 32 || len(sourceSHA) != 64 {
		return draft, nil, nil, errors.New("invalid source-bound template draft")
	}
	if err := validate(draft); err != nil {
		return draft, nil, nil, err
	}
	for round := 1; round <= maxTemplateSemanticCorrections+1; round++ {
		items = describe(draft)
		if !validTemplateReviewItems(items) {
			return draft, history, nil, errors.New("template review draft has missing or invalid evidence binding")
		}
		requestData := map[string]any{"source_sha256": sourceSHA, "review_round": round, "findings": items}
		contract := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "template_finding_review",
			Constraints: map[string]any{"finding_indices": cueNumbers(0, len(items)), "conclusion_verdicts": []string{"adequate", "revise"},
				"uncertainty_verdicts": []string{"not_applicable", "reasonable", "unreasonable"}, "source_sha256": sourceSHA, "review_round": round}}
		spec, err := decisionInput(requestData, contract)
		if err != nil {
			return draft, history, nil, err
		}
		prompt := "Review every candidate finding against only its exact bound evidence. Each finding MUST contain a concrete, useful, source-specific candidate conclusion; it may be overfit to this one template, but cannot be empty, vague, or replaced by uncertainty. Check that the conclusion follows from the cited observation/evidence and that applicability is narrow enough. Set conclusion_verdict=adequate or revise. The host binds the supplied round and reviewed_status; do not return either field. If reviewed_status=uncertain, judge whether the stated evidence limitation is concrete and reasonable while preserving the conclusion; use uncertainty_verdict=reasonable or unreasonable. If reviewed_status=reviewed, use uncertainty_verdict=not_applicable. For every finding needing change, provide a precise correction_request tied to the evidence. Do not certify a law as true, reusable, or independently verified. Return the result as an array with exactly one review per finding, no reviews wrapper. Example: [{\"finding_index\":0,\"conclusion_verdict\":\"adequate\",\"uncertainty_verdict\":\"not_applicable\",\"reason\":\"Bound evidence supports the narrow claim.\"}]. Include correction_request when a finding needs changes. INPUT:\n" + string(spec)
		var reviewReceipt externalDecisionReceipt
		var reviewed []templateFindingAssessment
		_, err = externalMediaDecisionWithReceipt(ctx, provider, purpose+"-review", prompt, media, func(got []templateFindingChoice) error {
			reviewed, err = bindTemplateFindingChoices(got, round, items)
			return err
		}, &reviewReceipt, contract)
		if err != nil {
			return draft, history, nil, err
		}
		for _, assessment := range reviewed {
			history = append(history, templateFindingReview{Round: assessment.Round, Finding: assessment.Finding, Status: assessment.Status,
				DecisionID: reviewReceipt.ID, RequestSHA256: reviewReceipt.RequestSHA256, ResponseSHA256: reviewReceipt.ResponseSHA256,
				Reviewer: reviewReceipt.Reviewer, Replayed: reviewReceipt.Replayed, ConclusionVerdict: assessment.ConclusionVerdict,
				UncertaintyVerdict: assessment.UncertaintyVerdict, Reason: assessment.Reason, Correction: assessment.Correction})
		}
		allAccepted := true
		for _, assessment := range reviewed {
			if assessment.ConclusionVerdict != "adequate" || assessment.UncertaintyVerdict == "unreasonable" {
				allAccepted = false
			}
		}
		if allAccepted {
			uncertain := []templateUncertaintyReview{}
			for _, assessment := range reviewed {
				if assessment.Status == "uncertain" {
					uncertain = append(uncertain, templateUncertaintyReview{Finding: assessment.Finding, Verdict: "reasonable", Reason: assessment.Reason})
				}
			}
			return draft, history, uncertain, nil
		}
		if round > maxTemplateSemanticCorrections {
			var unresolved []string
			for _, review := range reviewed {
				if review.ConclusionVerdict != "adequate" || review.UncertaintyVerdict == "unreasonable" {
					unresolved = append(unresolved, fmt.Sprintf("finding %d: %s; correction: %s", review.Finding, review.Reason, review.Correction))
				}
			}
			return draft, history, nil, fmt.Errorf("template LLM correction budget exhausted with unresolved review findings: %s", truncateDecisionFeedback(strings.Join(unresolved, " | "), 2048))
		}
		var correctionReceipt externalDecisionReceipt
		draft, correctionReceipt, err = correct(draft, reviewed, round)
		if err != nil {
			return draft, history, nil, err
		}
		for i, assessment := range reviewed {
			if assessment.ConclusionVerdict == "revise" || assessment.UncertaintyVerdict == "unreasonable" {
				index := len(history) - len(reviewed) + i
				history[index].CorrectionID = correctionReceipt.ID
				history[index].CorrectionRequestSHA256 = correctionReceipt.RequestSHA256
				history[index].CorrectionResponseSHA256 = correctionReceipt.ResponseSHA256
				history[index].CorrectionReviewer = correctionReceipt.Reviewer
				history[index].CorrectionReplayed = correctionReceipt.Replayed
			}
		}
		if err := validate(draft); err != nil {
			return draft, history, nil, fmt.Errorf("LLM correction returned an invalid complete draft: %w", err)
		}
	}
	return draft, history, nil, errors.New("template LLM correction stopped unexpectedly")
}

func validTemplateReviewItems(items []templateFindingReviewItem) bool {
	if len(items) == 0 || len(items) > 32 {
		return false
	}
	seen := map[int]bool{}
	for _, item := range items {
		if item.Finding < 0 || item.Finding >= len(items) || seen[item.Finding] || strings.TrimSpace(item.Observation) == "" ||
			strings.TrimSpace(item.Conclusion) == "" || len(item.Conclusion) > 1200 || item.Evidence == nil ||
			(item.Status != "reviewed" && item.Status != "uncertain") ||
			(item.Status == "uncertain" && strings.TrimSpace(item.UncertaintyReason) == "") ||
			(item.Status == "reviewed" && strings.TrimSpace(item.UncertaintyReason) != "") {
			return false
		}
		seen[item.Finding] = true
	}
	return len(seen) == len(items)
}

func validateTemplateReviewResponse(reviews []templateFindingAssessment, round int, expected []templateFindingReviewItem) error {
	if len(reviews) != len(expected) {
		return errors.New("review must cover every finding exactly once")
	}
	want := map[int]templateFindingReviewItem{}
	for _, item := range expected {
		want[item.Finding] = item
	}
	seen := map[int]bool{}
	for _, review := range reviews {
		item, ok := want[review.Finding]
		if review.Round != round || !ok || review.Status != item.Status || seen[review.Finding] ||
			(review.ConclusionVerdict != "adequate" && review.ConclusionVerdict != "revise") ||
			(review.UncertaintyVerdict != "not_applicable" && review.UncertaintyVerdict != "reasonable" && review.UncertaintyVerdict != "unreasonable") ||
			strings.TrimSpace(review.Reason) == "" || len(review.Reason) > 800 || len(review.Correction) > 1200 ||
			((review.ConclusionVerdict == "revise" || review.UncertaintyVerdict == "unreasonable") && strings.TrimSpace(review.Correction) == "") ||
			(item.Status == "uncertain" && review.UncertaintyVerdict == "not_applicable") ||
			(item.Status == "reviewed" && review.UncertaintyVerdict != "not_applicable") ||
			(review.ConclusionVerdict == "adequate" && review.UncertaintyVerdict != "unreasonable" && strings.TrimSpace(review.Correction) != "") {
			return errors.New("invalid or incomplete finding review")
		}
		seen[review.Finding] = true
	}
	return nil
}

func encodeTemplateCorrection[T any](draft T, reviews []templateFindingAssessment) ([]byte, error) {
	return json.Marshal(map[string]any{"current_complete_draft": draft, "reviewer_critique": reviews})
}
