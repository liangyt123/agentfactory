package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodeReviewPreservesPendingAndRejectsStaleDiff(t *testing.T) {
	dir := t.TempDir()
	diff := []byte("diff --git a/a.js b/a.js\n+broken\n")
	hash := sha256.Sum256(diff)
	meta := codeContext{Base: "base", Head: "head", DiffSHA256: hex.EncodeToString(hash[:])}
	raw, _ := json.Marshal(meta)
	for name, data := range map[string][]byte{"code-context.json": raw, "code-diff.patch": diff, "report.json": []byte(`{"checks":[{"name":"models","status":"passed"}],"visual_review":"pending","code_review":"pending","overall":"incomplete"}`)} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	review := codeReview{Reviewer: "test", DiffSHA256: meta.DiffSHA256, Verdict: "pass", Summary: "reviewed"}
	overall, err := submitCodeReview(dir, review)
	if err != nil || overall != "incomplete" {
		t.Fatalf("unexpected status %q: %v", overall, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "code-diff.patch"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = submitCodeReview(dir, review); err == nil {
		t.Fatal("accepted modified diff")
	}
}

func TestPrepareCodeReviewBeforeTests(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.test")
	if err := os.MkdirAll(filepath.Join(repo, "examples", "shanhai-wendao"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "examples", "game-test-platform"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module example.test/fixture\n\ngo 1.25.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "examples", "game-test-platform", "main.go"), []byte("package main\n\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(repo, "examples", "shanhai-wendao", "game.js")
	if err := os.WriteFile(file, []byte("const score = 1;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "base")
	if err := os.WriteFile(file, []byte("const score = 2;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "change")
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	output := filepath.Join(t.TempDir(), "run")
	if err = prepareReview(context.Background(), output, "HEAD^"); err != nil {
		t.Fatal(err)
	}
	meta, _, err := loadCodeContext(output)
	if err != nil {
		t.Fatal(err)
	}
	if meta.DirtyTracked {
		t.Fatal("clean fixture reported dirty")
	}
	finding := codeFinding{File: "examples/shanhai-wendao/game.js", Line: 1, Severity: "medium", Problem: "example defect", Evidence: "const score = 2;", Impact: "incorrect score"}
	if err := validateCodeFinding(context.Background(), meta, finding); err != nil {
		t.Fatalf("valid evidence rejected: %v", err)
	}
	finding.Evidence = "fabricated"
	if err := validateCodeFinding(context.Background(), meta, finding); err == nil {
		t.Fatal("fabricated evidence accepted")
	}
	if _, err := submitCodeReview(output, codeReview{Reviewer: "test", DiffSHA256: meta.DiffSHA256, Verdict: "fail", Summary: "reviewed", Findings: []codeFinding{finding}}); err == nil {
		t.Fatal("submitted fabricated evidence")
	}
	pendingRaw, err := os.ReadFile(filepath.Join(output, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pending runReport
	if err := json.Unmarshal(pendingRaw, &pending); err != nil || pending.CodeReview != "pending" {
		t.Fatalf("invalid evidence changed review state: %+v %v", pending, err)
	}
	finding.Evidence = "const score = 1;"
	finding.Side = "base"
	if err := validateCodeFinding(context.Background(), meta, finding); err != nil {
		t.Fatalf("valid base evidence rejected: %v", err)
	}
	overall, err := submitCodeReview(output, codeReview{Reviewer: "test", DiffSHA256: meta.DiffSHA256, Verdict: "pass", Summary: "reviewed"})
	if err != nil || overall != "incomplete" {
		t.Fatalf("review: %s %v", overall, err)
	}
	report, err := os.ReadFile(filepath.Join(output, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state runReport
	if err = json.Unmarshal(report, &state); err != nil {
		t.Fatal(err)
	}
	if state.CodeReview != "pass" || state.Checks[0].Status != "passed" || state.Checks[1].Status != "not_run" {
		t.Fatalf("unexpected state: %+v", state)
	}
	unchanged := filepath.Join(t.TempDir(), "unchanged")
	if err = prepareReview(context.Background(), unchanged, "HEAD"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(unchanged, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	if state.CodeReview != "not_required" {
		t.Fatalf("empty change needs no review: %+v", state)
	}
	if err = os.WriteFile(filepath.Join(repo, "examples", "shanhai-wendao", "world.js"), []byte("const x = 1;\n"), 0600); err != nil {
		t.Fatal(err)
	}
	untracked, err := untrackedSources(context.Background())
	if err != nil || !untracked {
		t.Fatalf("untracked source missed: %v %v", untracked, err)
	}
}

func TestStaticReviewRejectsInvalidJavaScript(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = repo
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	git("init", "-q")
	if err := os.MkdirAll(filepath.Join(repo, "examples", "shanhai-wendao"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "examples", "game-test-platform"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"go.mod": "module example.test/static\n\ngo 1.25.0\n", "examples/game-test-platform/main.go": "package main\n\nfunc main() {}\n", "examples/shanhai-wendao/game.js": "const = ;\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", ".")
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	r, err := staticReview(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "failed" {
		t.Fatalf("invalid JavaScript accepted: %+v", r)
	}
}

func TestCodeSnapshotLimitsReviewToMainFlow(t *testing.T) {
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = repo
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	git("init", "-q")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.test")
	if err := os.MkdirAll(filepath.Join(repo, "examples", "shanhai-wendao"), 0755); err != nil {
		t.Fatal(err)
	}
	game := filepath.Join(repo, "examples", "shanhai-wendao", "game.js")
	other := filepath.Join(repo, "unrelated.go")
	if err := os.WriteFile(game, []byte("// game old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("// unrelated old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "base")
	if err := os.WriteFile(game, []byte("// game new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("// unrelated new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-qm", "both")
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(repo); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(old)
	out := t.TempDir()
	if err = codeSnapshot(context.Background(), out, "HEAD^"); err != nil {
		t.Fatal(err)
	}
	meta, diff, err := loadCodeContext(out)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Scope != "shanhai-main-flow-v1" || !strings.Contains(string(diff), "game new") || strings.Contains(string(diff), "unrelated new") {
		t.Fatalf("unexpected scope %s: %s", meta.Scope, diff)
	}
}

func TestOverallStatusRequiresEveryCheck(t *testing.T) {
	complete := runReport{VisualReview: "reviewed", CodeReview: "pass", Checks: []result{{Name: "static", Status: "passed"}, {Name: "models", Status: "passed"}, {Name: "interface", Status: "passed"}, {Name: "combat", Status: "passed"}, {Name: "experience", Status: "passed"}, {Name: "journey", Status: "passed"}}}
	if got := overallStatus(complete, false); got != "passed" {
		t.Fatalf("complete: %s", got)
	}
	incomplete := complete
	incomplete.Checks = append([]result(nil), complete.Checks[:3]...)
	if got := overallStatus(incomplete, false); got != "incomplete" {
		t.Fatalf("missing: %s", got)
	}
	failed := complete
	failed.Checks = []result{{Name: "static", Status: "not_run"}, {Name: "combat", Status: "failed"}}
	if got := overallStatus(failed, false); got != "failed" {
		t.Fatalf("failure hidden by incomplete: %s", got)
	}
	if got := overallStatus(complete, true); got != "incomplete" {
		t.Fatalf("dirty worktree: %s", got)
	}
}

func TestLegacyVisualFailureCannotBecomePassing(t *testing.T) {
	dir := t.TempDir()
	diff := []byte("example diff")
	sum := sha256.Sum256(diff)
	meta := codeContext{Base: "base", Head: "head", DiffSHA256: hex.EncodeToString(sum[:])}
	metaJSON, _ := json.Marshal(meta)
	report := runReport{Checks: []result{{Name: "static", Status: "passed"}, {Name: "models", Status: "passed"}, {Name: "interface", Status: "passed"}, {Name: "combat", Status: "passed"}, {Name: "experience", Status: "passed"}, {Name: "journey", Status: "passed"}}, VisualReview: "reviewed", CodeReview: "pending", Overall: "failed"}
	reportJSON, _ := json.Marshal(report)
	for name, body := range map[string][]byte{"code-context.json": metaJSON, "code-diff.patch": diff, "report.json": reportJSON} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	png := []byte("\x89PNG\r\n\x1a\nexample")
	digest := sha256.Sum256(png)
	visual := visualReview{Reviewer: "test"}
	for i, name := range screenNames() {
		if err := os.WriteFile(filepath.Join(dir, name), png, 0600); err != nil {
			t.Fatal(err)
		}
		verdict := "pass"
		if i == 0 {
			verdict = "fail"
		}
		visual.Screens = append(visual.Screens, visualScreen{Screenshot: name, SHA256: hex.EncodeToString(digest[:]), Verdict: verdict, Observation: "reviewed"})
	}
	raw, _ := json.Marshal(visual)
	if err := os.WriteFile(filepath.Join(dir, "visual-review.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	overall, err := submitCodeReview(dir, codeReview{Reviewer: "test", DiffSHA256: meta.DiffSHA256, Verdict: "pass", Summary: "reviewed"})
	if err != nil || overall != "failed" {
		t.Fatalf("legacy visual failure was lost: %q %v", overall, err)
	}
}
