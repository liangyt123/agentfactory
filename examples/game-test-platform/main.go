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
	"time"

	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
)

type result struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Log    string `json:"log"`
}

func run(ctx context.Context, game, output string, captureOnly bool) (err error) {
	game, err = filepath.Abs(game)
	if err != nil {
		return err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	if err = os.Mkdir(output, 0755); err != nil {
		return fmt.Errorf("create new run directory: %w", err)
	}
	checks := map[string][]string{
		"models":    {"--test", "tests/runtime-state.test.mjs", "tests/inventory.test.mjs", "tests/crafting.test.mjs", "tests/combat-model.test.mjs", "tests/quest-model.test.mjs", "tests/progression.test.mjs", "tests/world.test.cjs"},
		"interface": {"tests/platform-ui.mjs"},
		"combat":    {"tests/menu-flow.mjs"},
	}
	registry := workflow.NewRegistry()
	err = registry.Register(workflow.Capability{Name: "game.check", Version: "1", Description: "Run a registered game check", InputSchema: json.RawMessage(`{"type":"object","required":["name"]}`),
		Validate: func(raw json.RawMessage) error {
			var v struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(raw, &v) != nil || checks[v.Name] == nil {
				return errors.New("unknown check")
			}
			return nil
		},
		Execute: func(ctx context.Context, raw json.RawMessage, _ []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			var input struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &input); err != nil {
				return nil, err
			}
			logPath := filepath.Join(output, input.Name+".log")
			log, err := os.Create(logPath)
			if err != nil {
				return nil, err
			}
			defer log.Close()
			taskCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(taskCtx, "node", checks[input.Name]...)
			cmd.Dir = game
			cmd.Env = append(os.Environ(), "GAMECHECK_OUTPUT="+output)
			cmd.Stdout = log
			cmd.Stderr = log
			e := cmd.Run()
			status := "passed"
			if e != nil {
				status = "failed"
				fmt.Fprintln(log, e)
			}
			if taskCtx.Err() != nil {
				status = "failed"
				fmt.Fprintln(log, taskCtx.Err())
			}
			return json.Marshal(result{input.Name, status, logPath})
		}})
	if err != nil {
		return err
	}
	app, err := stepharbor.Open(ctx, stepharbor.Config{Storage: memory.Storage(), RecordCodec: record.RecordOptions{}})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Close()) }()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "game-test", "1", dag.Limits{MaxNodes: 3, MaxParallel: 1}, registry)
	if err != nil {
		return err
	}
	definition := workflow.Definition{ID: "game-test", Version: "1"}
	for _, name := range []string{"models", "interface", "combat"} {
		input, _ := json.Marshal(map[string]string{"name": name})
		definition.Nodes = append(definition.Nodes, workflow.Node{ID: name, Capability: "game.check", CapabilityVersion: "1", Input: input})
	}
	compiled, err := binding.Compile(definition)
	if err != nil {
		return err
	}
	if err = app.Start(ctx); err != nil {
		return err
	}
	graph, err := binding.Handle.Run(ctx, "game-test-run", compiled.Nodes)
	if err != nil {
		return err
	}
	results := make([]result, 0, 3)
	failed := false
	for _, name := range []string{"models", "interface", "combat"} {
		value, ok := graph.Values[name]
		if !ok {
			results = append(results, result{Name: name, Status: "incomplete", Log: filepath.Join(output, name+".log")})
			failed = true
			continue
		}
		var r result
		if err = json.Unmarshal(value.Output, &r); err != nil {
			return err
		}
		results = append(results, r)
		failed = failed || r.Status != "passed"
	}
	report := struct {
		Checks       []result `json:"checks"`
		VisualReview string   `json:"visual_review"`
		Overall      string   `json:"overall"`
	}{results, "pending", "incomplete"}
	if failed {
		report.Overall = "failed"
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(output, "report.json"), append(data, '\n'), 0644); err != nil {
		return err
	}
	reviewGuide := `# Visual review required

Review all listed screenshots after loading completes. Include the battle encounter and sampled attack frames; sampled frames do not establish animation smoothness or timing. For each screen, inspect:

- Hierarchy and composition: title, controls and game scene should form a clear focal order.
- Artwork: portraits, sprites and backgrounds should render completely without unintended clipping, fragments or distortions.
- Layering: gameplay, menus, text and controls should not overlap in a way that obscures meaning or interaction.
- Legibility: inspect text contrast, size, spacing and visual noise at the actual viewport size.
- Consistency: check visual style, proportions, spacing and color across screens.
- Product experience: assess environment composition, spatial density, landmarks, variety, exploration cues and visible points of interest. Give concrete recommendations and explain player impact.
- Gameplay depth: identify what the captured evidence shows and what remains unknown. Screenshots alone cannot prove the amount of gameplay content or its engagement.

Record the screenshot, location, observed problem, player impact, severity and uncertainty. Aesthetic assessments are judgments; do not claim a visual pass without reviewing every image. Automated layout checks cannot establish visual quality.
`
	if err = os.WriteFile(filepath.Join(output, "visual-review.md"), []byte(reviewGuide), 0644); err != nil {
		return err
	}
	fmt.Println(string(data))
	if failed {
		return errors.New("one or more checks failed")
	}
	if captureOnly {
		return nil
	}
	return errors.New("visual review pending")
}
func main() {
	game := flag.String("game", "examples/shanhai-wendao", "game directory")
	output := flag.String("output", "game-test-output", "new output directory or existing run for review")
	previous := flag.String("previous-review", "", "prior visual review for incremental MCP review")
	captureOnly := flag.Bool("capture-only", false, "exit successfully when automated checks pass; visual review remains pending")
	mcpMode := flag.Bool("mcp", false, "serve visual review tools over stdio for an existing run")
	review := flag.String("review", "", "JSON visual review to attach to an existing run")
	flag.Parse()
	if *mcpMode {
		if err := serveReview(context.Background(), *output, *previous); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *review != "" {
		if err := attachReview(*output, *review); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(context.Background(), *game, *output, *captureOnly); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
