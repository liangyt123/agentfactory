package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRSIMetaEvolutionStepHarborMultiGenerationExternalEndToEnd(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 is not installed")
	}
	root := t.TempDir()
	out := filepath.Join(root, "rsi-meta-run")
	const generations = 2
	responseDone := make(chan error, 1)
	go func() {
		for generation := 1; generation <= generations; generation++ {
			dir := filepath.Join(out, "decisions", fmt.Sprintf("%06d-rsi_meta_evolution", generation))
			requestPath := filepath.Join(dir, "request.json")
			deadline := time.Now().Add(2 * time.Minute)
			var raw []byte
			for time.Now().Before(deadline) {
				var readErr error
				raw, readErr = readDecision(requestPath)
				if readErr == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if len(raw) == 0 {
				responseDone <- os.ErrDeadlineExceeded
				return
			}
			var request decisionRequest
			if err := decodeDecision(raw, &request); err != nil {
				responseDone <- err
				return
			}
			sourceRaw, err := readDecision(filepath.Join(out, fmt.Sprintf("request-%03d.json", generation)))
			if err != nil {
				responseDone <- err
				return
			}
			proposal := rsiMetaProposal{
				Schema:        "agentfactory.rsi-meta-agent-proposal/v1",
				RequestSHA256: digest(sourceRaw),
				Method:        rsiMetaMethod{Operators: []string{"local_mutation"}, Selection: "greedy", Radius: 1, BeamWidth: 1},
				Hypothesis:    "No-op control: source-only evidence does not justify changing the incumbent method.",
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
			if err := writeDecision(filepath.Join(dir, "response.json"), envelope); err != nil {
				responseDone <- err
				return
			}
		}
		responseDone <- nil
	}()
	if err := runRSIMetaEvolution([]string{
		"--output", out, "--python", python, "--decision-provider", "external",
		"--decision-wait", "1m", "--minutes", "10", "--generations", fmt.Sprint(generations),
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-responseDone; err != nil {
		t.Fatal(err)
	}
	for generation := 1; generation <= generations; generation++ {
		for _, name := range []string{
			fmt.Sprintf("request-%03d.json", generation),
			fmt.Sprintf("proposal-%03d.json", generation),
			fmt.Sprintf("history-%03d.json", generation),
			fmt.Sprintf("source-report-%03d.json", generation),
			filepath.Join("decisions", fmt.Sprintf("%06d-rsi_meta_evolution", generation), "accepted.json"),
		} {
			if _, err := os.Stat(filepath.Join(out, name)); err != nil {
				t.Fatalf("missing generation %d artifact %s: %v", generation, name, err)
			}
		}
	}
	for _, name := range []string{"history-final.json", "evaluation.json", "receipt.json"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Fatalf("missing final artifact %s: %v", name, err)
		}
	}
	info, err := os.Stat(out)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("experiment directory is not private: %v %v", info, err)
	}
	var evaluation struct {
		Schema                      string                     `json:"schema"`
		GenerationCount             int                        `json:"generation_count"`
		Rows                        []json.RawMessage          `json:"rows"`
		Paired                      map[string]json.RawMessage `json:"paired"`
		PromotionAllowed            bool                       `json:"promotion_allowed"`
		FinalTransferVisibleToModel bool                       `json:"final_transfer_visible_to_model"`
	}
	raw, err := readDecision(filepath.Join(out, "evaluation.json"))
	if err != nil || json.Unmarshal(raw, &evaluation) != nil {
		t.Fatalf("invalid final evaluation: %v", err)
	}
	if evaluation.Schema != "agentfactory.rsi-meta-multi-generation-evaluation/v1" ||
		evaluation.GenerationCount != generations || len(evaluation.Rows) != 96 ||
		len(evaluation.Paired) != generations || evaluation.PromotionAllowed || evaluation.FinalTransferVisibleToModel {
		t.Fatalf("multi-generation evaluation contract violated: %+v", evaluation)
	}
	var receipt struct {
		GenerationCount  int                       `json:"generation_count"`
		Generations      []rsiMetaGenerationRecord `json:"generations"`
		PromotionAllowed bool                      `json:"promotion_allowed"`
	}
	raw, err = readDecision(filepath.Join(out, "receipt.json"))
	if err != nil || json.Unmarshal(raw, &receipt) != nil ||
		receipt.GenerationCount != generations || len(receipt.Generations) != generations || receipt.PromotionAllowed {
		t.Fatalf("invalid multi-generation receipt: %+v %v", receipt, err)
	}
	for generation, record := range receipt.Generations {
		if record.Generation != generation+1 || record.Reviewer != "ci-test-harness" ||
			record.DecisionReceiptSHA == "" || record.SourceReportSHA256 == "" || len(record.SourcePerSeed) != 8 {
			t.Fatalf("generation decision receipt not bound: %+v", record)
		}
	}
}
