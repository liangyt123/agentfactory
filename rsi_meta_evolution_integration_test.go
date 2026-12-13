package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRSIMetaEvolutionStepHarborExternalEndToEnd(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	root := t.TempDir()
	out := filepath.Join(root, "rsi-meta-run")
	responseDone := make(chan error, 1)
	go func() {
		requestPath := filepath.Join(out, "decisions", "000001-rsi_meta_evolution", "request.json")
		deadline := time.Now().Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			raw, readErr := readDecision(requestPath)
			if readErr != nil {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			var request decisionRequest
			if err := decodeDecision(raw, &request); err != nil {
				responseDone <- err
				return
			}
			sourceRaw, err := readDecision(filepath.Join(out, "request.json"))
			if err != nil {
				responseDone <- err
				return
			}
			proposal := rsiMetaProposal{
				Schema:        "agentfactory.rsi-meta-agent-proposal/v1",
				RequestSHA256: digest(sourceRaw),
				Method:        rsiMetaMethod{Operators: []string{"local_mutation"}, Selection: "greedy", Radius: 1, BeamWidth: 1},
				Hypothesis:    "No-op control: the calibration evidence does not justify changing the researcher method.",
			}
			result, err := json.Marshal(proposal)
			if err != nil {
				responseDone <- err
				return
			}
			envelope := decisionResponse{
				Schema:        "agentfactory.external-decision-response/v1",
				RequestSHA256: digest(raw),
				Reviewer:      "ci-test-harness",
				Result:        result,
			}
			responseDone <- writeDecision(filepath.Join(filepath.Dir(requestPath), "response.json"), envelope)
			return
		}
		responseDone <- os.ErrDeadlineExceeded
	}()
	if err := runRSIMetaEvolution([]string{
		"--output", out, "--python", python, "--decision-provider", "external",
		"--decision-wait", "1m", "--minutes", "10",
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-responseDone; err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"request.json", "proposal.json", "evaluation.json", "receipt.json",
		filepath.Join("decisions", "000001-rsi_meta_evolution", "accepted.json")} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
	info, err := os.Stat(out)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("experiment directory is not private: %v %v", info, err)
	}
	var evaluation struct {
		MethodChanged    bool `json:"method_changed"`
		PromotionAllowed bool `json:"promotion_allowed"`
	}
	raw, err := readDecision(filepath.Join(out, "evaluation.json"))
	if err != nil || json.Unmarshal(raw, &evaluation) != nil {
		t.Fatalf("invalid evaluation: %v", err)
	}
	if evaluation.MethodChanged || evaluation.PromotionAllowed {
		t.Fatalf("no-op or promotion gate violated: %+v", evaluation)
	}
	var accepted struct {
		RequestSHA256  string `json:"request_sha256"`
		ResponseSHA256 string `json:"response_sha256"`
		Reviewer       string `json:"reviewer"`
		Scope          string `json:"scope"`
	}
	raw, err = readDecision(filepath.Join(out, "decisions", "000001-rsi_meta_evolution", "accepted.json"))
	if err != nil || decodeDecision(raw, &accepted) != nil || accepted.Reviewer != "ci-test-harness" || accepted.Scope == "" {
		t.Fatalf("external decision receipt missing: %+v %v", accepted, err)
	}
	var campaignReceipt struct {
		Reviewer           string `json:"reviewer"`
		DecisionReceiptSHA string `json:"decision_receipt_sha256"`
		PromotionAllowed   bool   `json:"promotion_allowed"`
	}
	raw, err = readDecision(filepath.Join(out, "receipt.json"))
	if err != nil || json.Unmarshal(raw, &campaignReceipt) != nil ||
		campaignReceipt.Reviewer != "ci-test-harness" || campaignReceipt.DecisionReceiptSHA == "" || campaignReceipt.PromotionAllowed {
		t.Fatalf("campaign did not bind external reviewer receipt: %+v %v", campaignReceipt, err)
	}
}
