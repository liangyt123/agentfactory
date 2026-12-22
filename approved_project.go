package main

import (
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/liangyt123/agentfactory/videoingest"
	"os"
	"os/exec"
	"time"
)

//go:embed tools/video/approved/render.py
var approvedWorker string

func runApprovedProject(args []string) error {
	fs := flag.NewFlagSet("approved-project", flag.ContinueOnError)
	manifest := fs.String("project", "", "trusted JSON timeline")
	pin := fs.String("sha256", "", "approved timeline digest")
	source := fs.String("source", "", "original video")
	output := fs.String("output", "", "fresh directory")
	preview := fs.Int("preview-start", -1, "first frame of a 4s sample")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if b, err := hex.DecodeString(*pin); err != nil || len(b) != 32 || *manifest == "" || *source == "" || *output == "" || *preview < -1 || fs.NArg() != 0 {
		return fmt.Errorf("require -project -sha256 -source -output and optional -preview-start frame")
	}
	if err := os.Mkdir(*output, 0700); err != nil {
		return err
	}
	return approvedStages(context.Background(), *pin, func(ctx context.Context, stage string) error {
		cmd := exec.CommandContext(ctx, "python3", "-c", approvedWorker, stage, *manifest, *pin, *source, *output, fmt.Sprint(*preview))
		cmd.Env = append(os.Environ(), "AF_OVERLAY_POLICY="+videoingest.OverlayPolicyJSON())
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		return cmd.Run()
	})
}
func approvedStages(ctx context.Context, pin string, run func(context.Context, string) error) error {
	return videoStages(ctx, pin, []string{"validate", "render", "verify"}, run)
}
func videoStages(ctx context.Context, pin string, stages []string, run func(context.Context, string) error) error {
	fields := []recipeField{{Name: "digest", Type: "string", Required: true, Description: "Approved project SHA-256"}}
	recipe := recipeProposal{Inputs: fields}
	binding := recipeBinding{Input: "digest", Source: "request", Output: "digest"}
	var handlers []productionHandler
	for _, stage := range stages {
		id := "approved-" + stage
		recipe.Steps = append(recipe.Steps, recipeStep{ID: id, Owner: "plugin", Execution: "tool", CapabilityID: id, Inputs: fields, Outputs: fields, Bindings: []recipeBinding{binding}})
		if binding.StepID != "" {
			recipe.Steps[len(recipe.Steps)-1].DependsOn = []string{binding.StepID}
		}
		handlers = append(handlers, productionHandler{Descriptor: productionCapabilityDescriptor{ID: id, Domain: "video", Version: "v1", Inputs: fields, Outputs: fields}, Execute: func(ctx context.Context, in productionValues) (productionValues, error) {
			if err := run(ctx, stage); err != nil {
				return nil, fmt.Errorf("%s: %w", stage, err)
			}
			return productionValues{"digest": in["digest"]}, nil
		}})
		binding = recipeBinding{Input: "digest", Source: "step_output", StepID: id, Output: "digest"}
	}
	raw, _ := json.Marshal(pin)
	_, _, err := executeBoundProductionParallel(ctx, recipe, "video", productionValues{"digest": raw}, handlers, 30*time.Minute, 1)
	return err
}
