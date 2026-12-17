package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestVideoSkillFeedbackDispatchCallsTrustedWorkerAndNeverPromotes(t *testing.T) {
	root := t.TempDir()
	run := testSkillFailureRun()
	writeRejectedSkillGate(t, root, "editorial-diagram-author", "diagram line too short")
	if err := videoSkillFailureHook(root, &run, "exact Skill baseline", errors.New("quality rejected")); err != nil {
		t.Fatal(err)
	}
	if err := saveVideoSkillBaseline(root, "exact Skill baseline"); err != nil {
		t.Fatal(err)
	}
	if err := saveVideoSkillBaseline(root, "replacement"); err == nil {
		t.Fatal("overwrote pinned Skill baseline")
	}
	if status, err := dispatchVideoSkillFeedback(root, "", "", nil); err != nil || status != "awaiting_provider" {
		t.Fatalf("no provider: %s %v", status, err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	entry := filepath.Join(t.TempDir(), "fixture.py")
	fixture := `import hashlib, pathlib, sys
assert sys.argv[1] == 'recover-production'
args = dict(zip(sys.argv[2::2], sys.argv[3::2]))
assert args['--provider'] == 'external'
assert hashlib.sha256(pathlib.Path(args['--required']).read_bytes()).hexdigest() == args['--required-sha256']
assert pathlib.Path(args['--skill']).read_text() == 'exact Skill baseline'
print('{"status":"waiting_for_host"}')
sys.exit(75)
`
	if err := os.WriteFile(entry, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	if status, err := dispatchVideoSkillFeedback(root, python, entry, nil); err != nil || status != "waiting_for_host" {
		t.Fatalf("host handoff: %s %v", status, err)
	}
	if err := os.WriteFile(entry, []byte(`print('{"status":"promoted"}')`), 0600); err != nil {
		t.Fatal(err)
	}
	if status, err := dispatchVideoSkillFeedback(root, python, entry, nil); err == nil || status != "feedback_blocked" {
		t.Fatalf("worker promoted an unverified Skill: %s %v", status, err)
	}
}

func TestVideoSkillFeedbackBridgeDispatchesOnlyOneBoundRequest(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}
	root := t.TempDir()
	run := testSkillFailureRun()
	writeRejectedSkillGate(t, root, "editorial-diagram-author", "diagram line too short")
	if err := videoSkillFailureHook(root, &run, "baseline", errors.New("quality rejected")); err != nil {
		t.Fatal(err)
	}
	if err := saveVideoSkillBaseline(root, "baseline"); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(t.TempDir(), "fixture.py")
	fixture := `import hashlib,json,pathlib,sys
a=dict(zip(sys.argv[2::2], sys.argv[3::2]))
d=pathlib.Path(a["--private-output"])/a["--required-sha256"]/"reflection"
d.mkdir(parents=True,exist_ok=True)
p=d/"request.json"
if (d/"response.json").exists():
    print('{"status":"awaiting_independent_media"}')
else:
    p.write_text(json.dumps({"schema":"agentfactory.external-decision-request/v1","id":"reflection","purpose":"skillopt-editorial-reflection","prompt":"only sanitized evidence"}))
    print(json.dumps(dict(status="waiting_for_host",request_sha256=hashlib.sha256(p.read_bytes()).hexdigest())))
sys.exit(75)
`
	if err := os.WriteFile(entry, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	bridge := &decisionBridge{
		slots: make(chan struct{}, 1),
		text: func(_ context.Context, path, requestSHA string) (json.RawMessage, error) {
			calls++
			raw, err := readDecision(path)
			if err != nil || digest(raw) != requestSHA || filepath.Base(filepath.Dir(path)) != "reflection" {
				return nil, errors.New("invalid test dispatch")
			}
			return []byte(`{"reviewer":"fixture"}`), nil
		},
	}
	for i := 0; i < 2; i++ {
		if status, err := dispatchVideoSkillFeedback(root, python, entry, bridge); err != nil || status != "awaiting_independent_media" {
			t.Fatalf("feedback worker failed: %s %v", status, err)
		}
	}
	if calls != 1 {
		t.Fatalf("expected one checked provider call, got %d", calls)
	}
}
