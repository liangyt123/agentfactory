package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type templateCorrectionTestFinding struct {
	Text   string `json:"text"`
	Status string `json:"status"`
}

type templateCorrectionTestDraft struct {
	Findings []templateCorrectionTestFinding `json:"findings"`
}

func TestMotionResearchRequiresDefiniteConclusion(t *testing.T) {
	findings := make([]motionFinding, 6)
	for i := range findings {
		findings[i] = motionFinding{Sample: i, Motion: "Caption position changes between the sampled frames.", Status: "reviewed"}
	}
	if !validMotionFindings(findings, 6, false) {
		t.Fatal("source-bound visual conclusion without audio should validate")
	}
	findings[0].Sound = "Unavailable"
	if validMotionFindings(findings, 6, false) {
		t.Fatal("unavailable audio must not be replaced by a model assertion")
	}
	findings[0].Sound = ""
	findings[0].Status = "uncertain"
	findings[0].UncertaintyReason = "Only sampled frames were provided; movement between them is not visible."
	if !validMotionFindings(findings, 6, false) {
		t.Fatal("bounded uncertainty with a useful conclusion should pass response validation")
	}
	findings[0].UncertaintyReason = ""
	if validMotionFindings(findings, 6, false) {
		t.Fatal("uncertain motion result requires a specific reason")
	}
	findings[0].Status = "reviewed"
	findings[0].UncertaintyReason = ""
	if validMotionFindings(findings, 6, true) {
		t.Fatal("audio review without an audio conclusion must not pass")
	}
	for i := range findings {
		findings[i].Sound = "No music is audible in this interval."
	}
	if !validMotionFindings(findings, 6, true) {
		t.Fatal("complete synchronized audio conclusion should validate")
	}
}

func TestTemplateUncertaintyRequiresReasonablenessReview(t *testing.T) {
	expected := []int{1, 4}
	if err := validateTemplateUncertaintyReviews([]templateUncertaintyReview{
		{Finding: 1, Verdict: "reasonable", Reason: "Frames do not show the interval between samples."},
		{Finding: 4, Verdict: "reasonable", Reason: "Audio was not attached for this window."},
	}, expected); err != nil {
		t.Fatalf("complete reasonableness review: %v", err)
	}
	for _, reviews := range [][]templateUncertaintyReview{
		{{Finding: 1, Verdict: "reasonable", Reason: "Frames do not show the interval between samples."}},
		{{Finding: 1, Verdict: "reasonable", Reason: "Frames do not show the interval between samples."}, {Finding: 4, Verdict: "unreasonable", Reason: "The supplied audio makes this clear."}},
		{{Finding: 1, Verdict: "reasonable", Reason: "Frames do not show the interval between samples."}, {Finding: 1, Verdict: "reasonable", Reason: "duplicate"}},
	} {
		if err := validateTemplateUncertaintyReviews(reviews, expected); err == nil {
			t.Fatalf("invalid or rejected uncertainty review passed: %+v", reviews)
		}
	}
}

func TestTemplateFindingReviewHistoryRequiresCompleteCorrectionAndAcceptance(t *testing.T) {
	request1, response1 := strings.Repeat("a", 64), strings.Repeat("b", 64)
	request2, response2 := strings.Repeat("c", 64), strings.Repeat("d", 64)
	history := []templateFindingReview{
		{Round: 1, Finding: 0, Status: "uncertain", DecisionID: "000001-review", RequestSHA256: request1, ResponseSHA256: response1, Reviewer: "ACP", ConclusionVerdict: "revise", UncertaintyVerdict: "reasonable", Reason: "Conclusion is too broad for these frames.", Correction: "Narrow the conclusion to the sampled presenter segment.", CorrectionID: "000002-correction", CorrectionRequestSHA256: request2, CorrectionResponseSHA256: response2, CorrectionReviewer: "ACP"},
		{Round: 1, Finding: 1, Status: "reviewed", DecisionID: "000001-review", RequestSHA256: request1, ResponseSHA256: response1, Reviewer: "ACP", ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "The chart placement is visible."},
		{Round: 2, Finding: 0, Status: "reviewed", DecisionID: "000003-review", RequestSHA256: response2, ResponseSHA256: request2, Reviewer: "ACP", ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "The revised conclusion is bounded to the visible segment."},
		{Round: 2, Finding: 1, Status: "reviewed", DecisionID: "000003-review", RequestSHA256: response2, ResponseSHA256: request2, Reviewer: "ACP", ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "The chart placement is visible."},
	}
	if !validateTemplateFindingReviewHistory(history, []string{"reviewed", "reviewed"}) {
		t.Fatal("complete corrected and accepted history should validate")
	}
	if validateTemplateFindingReviewHistory(history[:3], []string{"reviewed", "reviewed"}) {
		t.Fatal("incomplete final review round must not validate")
	}
	wrongFinalScope := append([]templateFindingReview(nil), history...)
	wrongFinalScope[2].Status = "uncertain"
	wrongFinalScope[2].UncertaintyVerdict = "reasonable"
	if validateTemplateFindingReviewHistory(wrongFinalScope, []string{"reviewed", "reviewed"}) {
		t.Fatal("review history for a different final draft must not validate")
	}
}

func TestTemplateReviewRequiresAConclusionAndMatchingUncertaintyVerdict(t *testing.T) {
	items := []templateFindingReviewItem{{Finding: 0, Observation: "Visible subtitle band", Conclusion: "Keep key graphics above the subtitle band", Status: "uncertain", UncertaintyReason: "Only three nearby frames were sampled", Evidence: map[string]any{"sample_ids": []int{0, 1, 2}}}}
	valid := []templateFindingAssessment{{Round: 1, Finding: 0, Status: "uncertain", ConclusionVerdict: "adequate", UncertaintyVerdict: "reasonable", Reason: "Conclusion is specific and the sampling limit is concrete."}}
	if err := validateTemplateReviewResponse(valid, 1, items); err != nil {
		t.Fatalf("valid review: %v", err)
	}
	valid[0].UncertaintyVerdict = "not_applicable"
	if validateTemplateReviewResponse(valid, 1, items) == nil {
		t.Fatal("uncertain finding accepted without uncertainty judgment")
	}
	items[0].Conclusion = ""
	if validTemplateReviewItems(items) {
		t.Fatal("uncertain status must not replace a concrete conclusion")
	}
}

func TestTemplateSemanticRejectionUsesLLMCorrectionThenReReview(t *testing.T) {
	p, err := newDecisionProvider("external", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.bind(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	responses := []struct {
		id, result string
	}{
		{"000001-template-audit-review", `{"reviews":[{"round":1,"finding_index":0,"reviewed_status":"reviewed","conclusion_verdict":"revise","uncertainty_verdict":"not_applicable","reason":"The candidate is too broad for the cited frame.","correction_request":"Narrow it to the visible subtitle relationship."}]}`},
		{"000002-template-correction", `{"findings":[{"text":"In this template, key graphics remain above the subtitle band.","status":"reviewed"}]}`},
		{"000003-template-audit-review", `{"reviews":[{"round":2,"finding_index":0,"reviewed_status":"reviewed","conclusion_verdict":"adequate","uncertainty_verdict":"not_applicable","reason":"The revised conclusion is source-specific and bounded."}]}`},
	}
	host := make(chan error, 1)
	go func() {
		for _, item := range responses {
			dir := filepath.Join(p.root, item.id)
			deadline := time.Now().Add(3 * time.Second)
			var request []byte
			for time.Now().Before(deadline) {
				raw, readErr := os.ReadFile(filepath.Join(dir, "request.json"))
				if readErr == nil {
					request = raw
					break
				}
				if !errors.Is(readErr, os.ErrNotExist) {
					host <- readErr
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			if len(request) == 0 {
				host <- errors.New("expected correction-loop request was not published")
				return
			}
			envelope := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: digest(request), Reviewer: "test-llm", Result: json.RawMessage(item.result)}
			if err := writeDecision(filepath.Join(dir, "response.json"), envelope); err != nil {
				host <- err
				return
			}
		}
		host <- nil
	}()

	initial := templateCorrectionTestDraft{Findings: []templateCorrectionTestFinding{{Text: "Graphics always stay clear", Status: "reviewed"}}}
	describe := func(draft templateCorrectionTestDraft) []templateFindingReviewItem {
		items := make([]templateFindingReviewItem, len(draft.Findings))
		for i, finding := range draft.Findings {
			items[i] = templateFindingReviewItem{Finding: i, Observation: "A graphic appears above the subtitle band.", Conclusion: finding.Text,
				Status: finding.Status, Evidence: map[string]any{"sample_ids": []int{1}, "source_sha256": strings.Repeat("a", 64)}}
		}
		return items
	}
	validate := func(draft templateCorrectionTestDraft) error {
		if len(draft.Findings) != 1 || strings.TrimSpace(draft.Findings[0].Text) == "" || draft.Findings[0].Status != "reviewed" {
			return errors.New("invalid complete test draft")
		}
		return nil
	}
	correct := func(current templateCorrectionTestDraft, critique []templateFindingAssessment, round int) (templateCorrectionTestDraft, externalDecisionReceipt, error) {
		var receipt externalDecisionReceipt
		contract := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "template_correction", Constraints: map[string]any{"round": round}}
		prompt, _ := encodeTemplateCorrection(current, critique)
		type response struct {
			Findings []templateCorrectionTestFinding `json:"findings"`
		}
		got, err := externalMediaDecisionWithReceipt(context.Background(), p, "template-correction", string(prompt), nil,
			func(value response) error { return validate(templateCorrectionTestDraft{Findings: value.Findings}) }, &receipt, contract)
		return templateCorrectionTestDraft{Findings: got.Findings}, receipt, err
	}
	final, history, uncertainties, err := reviewAndCorrectTemplateFindings(context.Background(), p, "template-audit", strings.Repeat("a", 64), initial, nil, describe, validate, correct)
	if hostErr := <-host; hostErr != nil {
		t.Fatal(hostErr)
	}
	if err != nil || final.Findings[0].Text != "In this template, key graphics remain above the subtitle band." || len(history) != 2 || len(uncertainties) != 0 {
		t.Fatalf("LLM correction loop did not converge: final=%+v history=%+v uncertainty=%+v err=%v", final, history, uncertainties, err)
	}
	if !validateTemplateFindingReviewHistory(history, []string{"reviewed"}) || history[0].CorrectionID == "" || history[1].CorrectionID != "" {
		t.Fatalf("correction and review receipts were not linked: %+v", history)
	}
}
