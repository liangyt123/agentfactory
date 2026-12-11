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
	"strings"
	"time"

	"github.com/liangyt123/stepharbor"
	"github.com/liangyt123/stepharbor/plugins/codec/record"
	"github.com/liangyt123/stepharbor/plugins/storage/memory"
	"github.com/liangyt123/stepharbor/plugins/workflow"
	"github.com/liangyt123/stepharbor/src/dag"
	"github.com/liangyt123/stepharbor/src/worker"
)

type result struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Log    string `json:"log"`
}

func run(ctx context.Context, game, output string, captureOnly bool, codeBase string, resume bool) (err error) {
	game, err = filepath.Abs(game)
	if err != nil {
		return err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	codeStatus := "pending"
	var static result
	if resume {
		raw, e := os.ReadFile(filepath.Join(output, "report.json"))
		if e != nil {
			return e
		}
		var previous runReport
		if e = json.Unmarshal(raw, &previous); e != nil {
			return e
		}
		if previous.CodeReview != "pass" && previous.CodeReview != "not_required" {
			return errors.New("code review must pass before resuming")
		}
		if previous.VisualReview != "pending" || len(previous.Checks) != 6 {
			return errors.New("run is not awaiting test execution")
		}
		for _, check := range previous.Checks {
			if check.Name == "static" && check.Status == "passed" {
				static = check
				continue
			}
			if check.Status != "not_run" {
				return errors.New("run has already started or completed")
			}
		}
		meta, _, e := loadCodeContext(output)
		if e != nil {
			return e
		}
		head, e := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
		if e != nil {
			return e
		}
		if strings.TrimSpace(string(head)) != meta.Head {
			return errors.New("HEAD changed since code review")
		}
		if meta.DirtyTracked || meta.UntrackedSources {
			return errors.New("captured run had uncommitted tracked changes; review a committed revision")
		}
		if e = exec.CommandContext(ctx, "git", append([]string{"diff", "--quiet", "HEAD", "--"}, mainFlowPaths...)...).Run(); e != nil {
			return errors.New("tracked files changed since code review")
		}
		untracked, e := untrackedSources(ctx)
		if e != nil {
			return e
		}
		if untracked {
			return errors.New("untracked source files exist outside the reviewed commit")
		}
		if static.Status != "passed" {
			return errors.New("static checks must pass before resuming")
		}
		codeStatus = previous.CodeReview
	} else {
		if err = os.Mkdir(output, 0755); err != nil {
			return fmt.Errorf("create new run directory: %w", err)
		}
		if err = codeSnapshot(ctx, output, codeBase); err != nil {
			return err
		}
		static, err = staticReview(ctx, output)
		if err != nil {
			return err
		}
		if static.Status != "passed" {
			return errors.New("static checks failed; inspect static.log")
		}
	}

	checks := map[string][]string{
		"models":    {"--test", "tests/runtime-state.test.mjs", "tests/stream-region.test.mjs", "tests/quest-model.test.mjs", "tests/chapter-story.test.mjs", "tests/combat-model.test.mjs", "tests/world.test.cjs"},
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
	// Assessment nodes depend on captured main-flow evidence and never rerun it.
	err = registry.Register(workflow.Capability{Name: "game.assess", Version: "1", Description: "Assess scoped gameplay and journey evidence", InputSchema: json.RawMessage(`{"type":"object","required":["name"]}`),
		Validate: func(raw json.RawMessage) error {
			var v struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(raw, &v) != nil || (v.Name != "experience" && v.Name != "journey") {
				return errors.New("unknown assessment")
			}
			return nil
		},
		Execute: func(ctx context.Context, raw json.RawMessage, parents []dag.Parent[workflow.Result]) (json.RawMessage, error) {
			var in struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &in); err != nil {
				return nil, err
			}
			checks := map[string]string{}
			for _, parent := range parents {
				var value result
				if json.Unmarshal(parent.Value.Output, &value) == nil {
					checks[value.Name] = value.Status
				}
			}
			if in.Name == "experience" {
				return json.Marshal(readExperience(output))
			}
			report, err := journeyArtifact(output, checks)
			if err != nil {
				return nil, err
			}
			status := "incomplete"
			for _, stage := range report.Stages {
				if stage.Status == "failed" {
					status = "failed"
					break
				}
			}
			return json.Marshal(result{Name: "journey", Status: status, Log: filepath.Join(output, "journey.json")})
		}})
	if err != nil {
		return err
	}
	app, err := stepharbor.Open(ctx, stepharbor.Config{Storage: memory.Storage(), RecordCodec: record.RecordOptions{}, ConfigureWorker: func(_ stepharbor.WorkerInfo, cfg *worker.Config) error { cfg.Timeout = 6 * time.Minute; return nil }})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Close()) }()
	binding, err := workflow.BindDAG(app, record.RecordOptions{}, "game-test", "1", dag.Limits{MaxNodes: 5, MaxParallel: 1}, registry)
	if err != nil {
		return err
	}
	definition := workflow.Definition{ID: "game-test", Version: "1"}
	for _, name := range []string{"models", "interface", "combat"} {
		input, _ := json.Marshal(map[string]string{"name": name})
		definition.Nodes = append(definition.Nodes, workflow.Node{ID: name, Capability: "game.check", CapabilityVersion: "1", Input: input})
	}
	for _, spec := range []struct {
		name string
		deps []string
	}{{"experience", []string{"combat"}}, {"journey", []string{"interface", "combat", "experience"}}} {
		input, _ := json.Marshal(map[string]string{"name": spec.name})
		definition.Nodes = append(definition.Nodes, workflow.Node{ID: spec.name, Capability: "game.assess", CapabilityVersion: "1", Input: input, DependsOn: spec.deps})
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
	results := []result{static}
	failed, pending := false, false
	for _, name := range []string{"models", "interface", "combat", "experience", "journey"} {
		value, ok := graph.Values[name]
		if !ok {
			results = append(results, result{Name: name, Status: "incomplete", Log: filepath.Join(output, name+".log")})
			pending = true
			continue
		}
		var r result
		if err = json.Unmarshal(value.Output, &r); err != nil {
			return err
		}
		results = append(results, r)
		failed = failed || r.Status == "failed"
		pending = pending || (r.Status != "passed" && r.Status != "failed")
	}
	if err = markWorktreeChanges(ctx, output); err != nil {
		return err
	}
	report := runReport{Checks: results, VisualReview: "pending", CodeReview: codeStatus, Overall: "incomplete"}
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
- Gameplay: consult experience.json and compare the before/after combat frames. Assess whether movement, spacing, timing and feedback are legible; distinguish an active real-time simulation from what the player can perceive. Look for evidence of area transitions, distinct terrain and exploration incentives. Mark unvisited areas, missing traversal and untested gameplay as unknown. Screenshots or tile counts alone cannot prove gameplay depth or engagement.

Record the screenshot, location, observed problem, player impact, severity and uncertainty. Aesthetic assessments are judgments; do not claim a visual pass without reviewing every image. Automated layout checks cannot establish visual quality.
`
	if err = os.WriteFile(filepath.Join(output, "visual-review.md"), []byte(reviewGuide), 0644); err != nil {
		return err
	}
	fmt.Println(string(data))
	if failed {
		return errors.New("one or more checks failed")
	}
	if pending {
		return errors.New("one or more checks or journey reviews are incomplete")
	}
	if captureOnly {
		return nil
	}
	return errors.New("journey and visual review pending")
}
func main() {
	codeBase := flag.String("code-base", "HEAD^", "base revision for code review")
	game := flag.String("game", "examples/shanhai-wendao", "game directory")
	output := flag.String("output", "game-test-output", "new output directory or existing run for review")
	prepare := flag.Bool("prepare", false, "prepare code review before executing tests")
	resume := flag.Bool("resume", false, "run tests after a passing code review")
	previous := flag.String("previous-review", "", "prior visual review for incremental MCP review")
	previousJourney := flag.String("previous-journey-review", "", "prior journey review for identical-evidence reuse")
	captureOnly := flag.Bool("capture-only", false, "exit successfully when automated checks pass; visual review remains pending")
	mcpMode := flag.Bool("mcp", false, "serve visual review tools over stdio for an existing run")
	review := flag.String("review", "", "JSON visual review to attach to an existing run")
	flag.Parse()
	if *prepare || (!*mcpMode && *review == "" && !*resume && !*captureOnly) {
		if err := prepareReview(context.Background(), *output, *codeBase); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *mcpMode {
		if err := serveReview(context.Background(), *output, *previous, *previousJourney); err != nil {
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
	if err := run(context.Background(), *game, *output, *captureOnly, *codeBase, *resume); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
