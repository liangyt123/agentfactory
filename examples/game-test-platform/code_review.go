package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type codeContext struct {
	Scope            string `json:"scope"`
	Base             string `json:"base"`
	Head             string `json:"head"`
	DiffSHA256       string `json:"diff_sha256"`
	DirtyTracked     bool   `json:"dirty_tracked"`
	UntrackedSources bool   `json:"untracked_sources"`
}
type codeFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Severity string `json:"severity"`
	Problem  string `json:"problem"`
	Evidence string `json:"evidence"`
	Impact   string `json:"impact"`
}
type codeReview struct {
	Reviewer   string        `json:"reviewer"`
	DiffSHA256 string        `json:"diff_sha256"`
	Verdict    string        `json:"verdict"`
	Summary    string        `json:"summary"`
	Findings   []codeFinding `json:"findings"`
}

type runReport struct {
	Checks       []result `json:"checks"`
	VisualReview string   `json:"visual_review"`
	CodeReview   string   `json:"code_review,omitempty"`
	Overall      string   `json:"overall"`
}

// mainFlowPaths is the explicitly selected game workflow and its test adapter.
// Whole-repository review must be requested separately.
var mainFlowPaths = []string{
	"go.mod", "go.sum", ".github/workflows/game-smoke.yml", ".github/workflows/ci.yml", ".github/workflows/stepharbor-consumer.yml", "examples/game-test-platform",
	"examples/shanhai-wendao/index.html", "examples/shanhai-wendao/style.css", "examples/shanhai-wendao/assets",
	"examples/shanhai-wendao/game.js", "examples/shanhai-wendao/world.js", "examples/shanhai-wendao/scene-assets.mjs",
	"examples/shanhai-wendao/runtime-state.mjs", "examples/shanhai-wendao/quest-model.mjs", "examples/shanhai-wendao/chapter-story.mjs",
	"examples/shanhai-wendao/combat-model.mjs", "examples/shanhai-wendao/inventory.mjs", "examples/shanhai-wendao/progression.mjs",
	"examples/shanhai-wendao/crafting.mjs", "examples/shanhai-wendao/techniques.mjs", "examples/shanhai-wendao/meditation.mjs", "examples/shanhai-wendao/breakthrough.mjs",
	"examples/shanhai-wendao/tests/runtime-state.test.mjs", "examples/shanhai-wendao/tests/quest-model.test.mjs", "examples/shanhai-wendao/tests/chapter-story.test.mjs",
	"examples/shanhai-wendao/tests/combat-model.test.mjs", "examples/shanhai-wendao/tests/world.test.cjs", "examples/shanhai-wendao/tests/menu-flow.mjs", "examples/shanhai-wendao/tests/platform-ui.mjs",
}

func codeSnapshot(ctx context.Context, dir, base string) error {
	git := func(args ...string) ([]byte, error) { c := exec.CommandContext(ctx, "git", args...); return c.Output() }
	head, err := git("rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return fmt.Errorf("resolve HEAD: %w", err)
	}
	previous, err := git("rev-parse", "--verify", "--end-of-options", base+"^{commit}")
	if err != nil {
		return fmt.Errorf("resolve review base: %w", err)
	}
	headSHA, baseSHA := strings.TrimSpace(string(head)), strings.TrimSpace(string(previous))
	diffArgs := append([]string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", baseSHA, headSHA, "--"}, mainFlowPaths...)
	diff, err := git(diffArgs...)
	if err != nil {
		return fmt.Errorf("capture code diff: %w", err)
	}
	if len(diff) > 4<<20 {
		return errors.New("code diff exceeds 4 MiB; select a smaller review scope")
	}
	sum := sha256.Sum256(diff)
	dirtyCommand := exec.CommandContext(ctx, "git", append([]string{"diff", "--quiet", "HEAD", "--"}, mainFlowPaths...)...)
	dirtyErr := dirtyCommand.Run()
	dirty := false
	if dirtyErr != nil {
		var exit *exec.ExitError
		if !errors.As(dirtyErr, &exit) || exit.ExitCode() != 1 {
			return fmt.Errorf("check worktree: %w", dirtyErr)
		}
		dirty = true
	}
	untracked, err := untrackedSources(ctx)
	if err != nil {
		return err
	}
	meta := codeContext{Scope: "shanhai-main-flow-v1", Base: baseSHA, Head: headSHA, DiffSHA256: hex.EncodeToString(sum[:]), DirtyTracked: dirty, UntrackedSources: untracked}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "code-diff.patch"), diff, 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "code-context.json"), append(raw, '\n'), 0644)
}

// Capture the fact that the checked-out code changed while tests ran, so a
// clean commit review cannot certify evidence from a different worktree.
func untrackedSources(ctx context.Context) (bool, error) {
	args := append([]string{"ls-files", "--others", "--exclude-standard", "-z", "--"}, mainFlowPaths...)
	cmd := exec.CommandContext(ctx, "git", args...)
	out, err := cmd.Output()
	if err != nil {
		return false, err
	}
	return len(out) != 0, nil
}
func markWorktreeChanges(ctx context.Context, dir string) error {
	meta, _, err := loadCodeContext(dir)
	if err != nil {
		return err
	}
	head, err := exec.CommandContext(ctx, "git", "rev-parse", "HEAD").Output()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"diff", "--quiet", "HEAD", "--"}, mainFlowPaths...)...)
	diffErr := cmd.Run()
	if diffErr != nil {
		var exit *exec.ExitError
		if !errors.As(diffErr, &exit) || exit.ExitCode() != 1 {
			return diffErr
		}
	}
	untracked, err := untrackedSources(ctx)
	if err != nil {
		return err
	}
	meta.UntrackedSources = meta.UntrackedSources || untracked
	if strings.TrimSpace(string(head)) != meta.Head || diffErr != nil {
		meta.DirtyTracked = true
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "code-context.json"), append(data, '\n'), 0644)
}
func loadCodeContext(dir string) (codeContext, []byte, error) {
	var meta codeContext
	raw, err := os.ReadFile(filepath.Join(dir, "code-context.json"))
	if err != nil {
		return meta, nil, err
	}
	if err = json.Unmarshal(raw, &meta); err != nil {
		return meta, nil, err
	}
	diff, err := os.ReadFile(filepath.Join(dir, "code-diff.patch"))
	if err != nil {
		return meta, nil, err
	}
	if len(diff) > 4<<20 {
		return meta, nil, errors.New("code diff exceeds limit")
	}
	sum := sha256.Sum256(diff)
	if meta.DiffSHA256 != hex.EncodeToString(sum[:]) {
		return meta, nil, errors.New("code diff hash mismatch")
	}
	return meta, diff, nil
}
func submitCodeReview(dir string, review codeReview) (string, error) {
	meta, _, err := loadCodeContext(dir)
	if err != nil {
		return "", err
	}
	if review.DiffSHA256 != meta.DiffSHA256 || strings.TrimSpace(review.Reviewer) == "" || strings.TrimSpace(review.Summary) == "" {
		return "", errors.New("reviewer, matching diff hash and summary are required")
	}
	if review.Verdict != "pass" && review.Verdict != "fail" && review.Verdict != "uncertain" {
		return "", errors.New("invalid code review verdict")
	}
	if review.Verdict == "fail" && len(review.Findings) == 0 {
		return "", errors.New("failed review requires findings")
	}
	if review.Verdict == "pass" && len(review.Findings) > 0 {
		return "", errors.New("passing review cannot contain unresolved findings")
	}
	for _, f := range review.Findings {
		if f.Line < 1 || strings.TrimSpace(f.File) == "" || strings.TrimSpace(f.Severity) == "" || strings.TrimSpace(f.Problem) == "" || strings.TrimSpace(f.Evidence) == "" || strings.TrimSpace(f.Impact) == "" {
			return "", errors.New("finding requires file, line, severity, problem, evidence and impact")
		}
	}
	path := filepath.Join(dir, "report.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var report runReport
	if err = json.Unmarshal(raw, &report); err != nil {
		return "", err
	}
	if report.Checks == nil {
		return "", errors.New("invalid check report")
	}
	if report.CodeReview == "" {
		return "", errors.New("run has no code review stage")
	}
	report.CodeReview = review.Verdict
	report.Overall = "incomplete"
	if review.Verdict == "fail" || report.VisualReview == "failed" {
		report.Overall = "failed"
	} else if review.Verdict == "pass" && report.VisualReview == "reviewed" {
		report.Overall = "passed"
	}
	if (meta.DirtyTracked || meta.UntrackedSources) && report.Overall == "passed" {
		report.Overall = "incomplete"
	}
	for _, check := range report.Checks {
		if check.Status == "failed" {
			report.Overall = "failed"
		} else if check.Status != "passed" && report.Overall == "passed" {
			report.Overall = "incomplete"
		}
	}
	data, err := json.MarshalIndent(review, "", "  ")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "code-review.json"), append(data, '\n'), 0644); err != nil {
		return "", err
	}
	data, err = json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(path, append(data, '\n'), 0644); err != nil {
		return "", err
	}
	return report.Overall, nil
}

func prepareReview(ctx context.Context, output, base string) error {
	if err := os.Mkdir(output, 0755); err != nil {
		return fmt.Errorf("create new run directory: %w", err)
	}
	if err := codeSnapshot(ctx, output, base); err != nil {
		return err
	}
	static, err := staticReview(ctx, output)
	if err != nil {
		return err
	}
	codeStatus := "pending"
	meta, diff, err := loadCodeContext(output)
	if err != nil {
		return err
	}
	if len(diff) == 0 && !meta.DirtyTracked && !meta.UntrackedSources {
		codeStatus = "not_required"
	}
	report := runReport{Checks: []result{static, {Name: "models", Status: "not_run"}, {Name: "interface", Status: "not_run"}, {Name: "combat", Status: "not_run"}}, VisualReview: "pending", CodeReview: codeStatus, Overall: "incomplete"}
	if static.Status != "passed" {
		report.Overall = "failed"
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(output, "report.json"), append(data, '\n'), 0644); err != nil {
		return err
	}
	if static.Status != "passed" {
		return errors.New("static checks failed; inspect static.log")
	}
	if codeStatus == "not_required" {
		fmt.Println("Static checks passed; no committed changes to review. Resume to run tests.")
	} else {
		fmt.Println("Static checks passed. Review the captured diff through MCP before running tests.")
	}
	return nil
}
