package main

import (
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
// the inner agent loop, tool choices, and its session; do not duplicate it.
func runFreeHandResearch(args []string) error {
	fs := flag.NewFlagSet("freehand-research", flag.ContinueOnError)
	python := fs.String("python", "", "absolute trusted Python executable")
	runner := fs.String("runner", "", "absolute trusted freehand_provider.py")
	request := fs.String("request", "", "operator-owned local request JSON")
	execute := fs.Bool("execute", false, "authorize isolated local research")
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
	plan := recipeProposal{Inputs: in, Steps: []recipeStep{{
		ID: "freehand", Owner: "plugin", Execution: "tool", CapabilityID: "freehand",
		Inputs: in, Outputs: out, Bindings: []recipeBinding{{Input: "request", Source: "request", Output: "request"}},
	}}}
	handler := productionHandler{Descriptor: productionCapabilityDescriptor{
		Domain: "research", ID: "freehand", Version: "v1", Purpose: "Run pinned external FreeHand research", Inputs: in, Outputs: out,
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
			receipt.Schema != "agentfactory.freehand-run/v1" || receipt.PromotionAllowed == nil || *receipt.PromotionAllowed {
			return nil, errors.New("invalid research receipt; inspect private output")
		}
		if err != nil || receipt.Status != "completed_candidate" {
			return nil, fmt.Errorf("FreeHand did not complete a research candidate: %s", receipt.Status)
		}
		return productionValues{"receipt": json.RawMessage(raw)}, nil
	}}
	// The provider enforces its own wall-clock limit and container cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Minute)
	defer cancel()
	raw, _ := json.Marshal(*request)
	results, _, err := executeBoundProduction(ctx, plan, "research", productionValues{"request": raw}, []productionHandler{handler})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(results["freehand"]["receipt"])
}
