package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// A single research assignment is one StepHarbor capability. FreeHand owns
// its inner loop in Docker/native mode; external mode consumes a file handoff.
func runFreeHandResearch(args []string) error {
	fs := flag.NewFlagSet("freehand-research", flag.ContinueOnError)
	python := fs.String("python", "", "absolute trusted Python executable")
	runner := fs.String("runner", "", "absolute trusted freehand_provider.py")
	request := fs.String("request", "", "operator-owned local request JSON")
	execute := fs.Bool("execute", false, "authorize local research or external evidence capture")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || !*execute || !filepath.IsAbs(*python) || !filepath.IsAbs(*runner) || !filepath.IsAbs(*request) {
		return errors.New("require -execute and absolute -python, -runner, -request")
	}
	in := []recipeField{contractField("request", "string")}
	out := []recipeField{contractField("receipt", "object")}
	verified := []recipeField{contractField("replay", "object")}
	plan := recipeProposal{Inputs: in, Steps: []recipeStep{{
		ID: "freehand", Owner: "plugin", Execution: "tool", CapabilityID: "freehand",
		Inputs: in, Outputs: out, Bindings: []recipeBinding{{Input: "request", Source: "request", Output: "request"}},
	}, {
		ID: "media_replay", Owner: "plugin", Execution: "tool", CapabilityID: "media_replay",
		Inputs: out, Outputs: verified, DependsOn: []string{"freehand"},
		Bindings: []recipeBinding{{Input: "receipt", Source: "step_output", StepID: "freehand", Output: "receipt"}},
	}}}
	handler := productionHandler{Descriptor: productionCapabilityDescriptor{
		Domain: "research", ID: "freehand", Version: "v1", Purpose: "Run selected research backend or consume external handoff", Inputs: in, Outputs: out,
	}, Execute: func(ctx context.Context, values productionValues) (productionValues, error) {
		var path string
		if json.Unmarshal(values["request"], &path) != nil || path != *request {
			return nil, errors.New("unexpected research request")
		}
		cmd := exec.CommandContext(ctx, *python, "-I", *runner, "--request", path)
		cmd.Stderr = os.Stderr
		// Give the trusted provider time to remove its container on cancellation.
		cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
		cmd.WaitDelay = 30 * time.Second
		raw, err := cmd.Output()
		var receipt struct {
			Schema           string `json:"schema"`
			Status           string `json:"status"`
			PromotionAllowed *bool  `json:"promotion_allowed"`
		}
		if len(raw) == 0 || len(raw) > 32<<10 || json.Unmarshal(raw, &receipt) != nil ||
			(receipt.Schema != "agentfactory.freehand-run/v1" && receipt.Schema != "agentfactory.research-run/v1") ||
			receipt.PromotionAllowed == nil || *receipt.PromotionAllowed {
			return nil, errors.New("invalid research receipt; inspect private output")
		}
		if err != nil || receipt.Status != "completed_candidate" {
			return nil, fmt.Errorf("Research backend did not complete a research candidate: %s", receipt.Status)
		}
		return productionValues{"receipt": json.RawMessage(raw)}, nil
	}}
	gate := productionHandler{Descriptor: productionCapabilityDescriptor{
		Domain: "research", ID: "media_replay", Version: "v1", Purpose: "Replay optional frozen media observations", Inputs: out, Outputs: verified,
	}, Execute: func(ctx context.Context, values productionValues) (productionValues, error) {
		var receipt struct {
			MediaVerification json.RawMessage `json:"media_verification"`
		}
		if err := json.Unmarshal(values["receipt"], &receipt); err != nil {
			return nil, err
		}
		if len(receipt.MediaVerification) == 0 {
			return productionValues{"replay": json.RawMessage(`{"status":"not_requested","promotion_allowed":false}`)}, nil
		}
		cmd := exec.CommandContext(ctx, *python, "-I", *runner, "--request", *request, "--verify-media")
		cmd.Stdin = bytes.NewReader(values["receipt"])
		cmd.Stderr = os.Stderr
		raw, err := cmd.Output()
		var result struct {
			Schema           string `json:"schema"`
			Status           string `json:"status"`
			SamplesVerified  int    `json:"samples_verified"`
			PromotionAllowed *bool  `json:"promotion_allowed"`
		}
		if err != nil || len(raw) == 0 || len(raw) > 32<<10 || json.Unmarshal(raw, &result) != nil ||
			result.Schema != "agentfactory.media-replay/v1" || result.Status != "observation_reproduced" ||
			result.SamplesVerified < 1 || result.SamplesVerified > 120 || result.PromotionAllowed == nil || *result.PromotionAllowed {
			return nil, errors.New("media evidence replay failed; inspect private output")
		}
		return productionValues{"replay": json.RawMessage(raw)}, nil
	}}
	// The provider enforces its own wall-clock limit and container cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Minute)
	defer cancel()
	raw, _ := json.Marshal(*request)
	results, _, err := executeBoundProduction(ctx, plan, "research", productionValues{"request": raw}, []productionHandler{handler, gate})
	if err != nil {
		return err
	}
	var result struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(results["media_replay"]["replay"], &result); err != nil {
		return err
	}
	if result.Status == "not_requested" {
		return json.NewEncoder(os.Stdout).Encode(results["freehand"]["receipt"])
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]json.RawMessage{
		"research": results["freehand"]["receipt"], "media_replay": results["media_replay"]["replay"],
	})
}
