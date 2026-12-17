package productioncycle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJournalRecoversCommittedPhaseAndFencesAmbiguousEffect(t *testing.T) {
	dir := t.TempDir()
	identity := "run-1"
	j, err := OpenJournal(dir, identity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(dir, identity); err == nil {
		t.Fatal("concurrent writer admitted")
	}
	in := Report{Status: "awaiting_development"}
	out := Report{Status: "repair_required"}
	if cached, err := j.begin(0, in); err != nil || cached != nil {
		t.Fatal("initial phase did not start", err)
	}
	if err := j.complete(0, in, out); err != nil {
		t.Fatal(err)
	}
	if _, err := j.begin(1, out); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenJournal(dir, "another-run"); err == nil {
		t.Fatal("different run reused journal")
	}
	j, err = OpenJournal(dir, identity)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if cached, err := j.begin(0, in); err != nil || cached == nil || cached.Status != out.Status {
		t.Fatal("committed phase not recovered", err)
	}
	if _, err := j.begin(1, out); err == nil {
		t.Fatal("ambiguous external effect replayed")
	}
}

func TestJournalGenericStageRoundTripAndInputBinding(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(dir, map[string]string{"run": "generic"})
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	input := map[string]any{"source_sha256": strings.Repeat("a", 64), "implementation": "asr/v1"}
	if raw, cached, err := j.BeginStage("video.original-asr", input); err != nil || cached || len(raw) != 0 {
		t.Fatalf("unexpected first begin: %s %v %v", raw, cached, err)
	}
	want := map[string]string{"artifact": "sha256:abc", "status": "complete"}
	if err := j.CompleteStage("video.original-asr", input, want); err != nil {
		t.Fatal(err)
	}
	raw, cached, err := j.BeginStage("video.original-asr", input)
	if err != nil || !cached {
		t.Fatalf("committed stage not recovered: %v", err)
	}
	var got map[string]string
	if err := json.Unmarshal(raw, &got); err != nil || got["artifact"] != want["artifact"] {
		t.Fatalf("wrong stage output: %s %v", raw, err)
	}
	changed := map[string]any{"source_sha256": strings.Repeat("b", 64), "implementation": "asr/v1"}
	if _, _, err := j.BeginStage("video.original-asr", changed); err == nil {
		t.Fatal("accepted different input for a committed stage")
	}
	if err := j.CompleteStage("video.original-asr", input, want); err == nil {
		t.Fatal("accepted a second completion")
	}
}

func TestJournalGenericStageFencesExternalEffectAndAllowsExplicitReplaySafeRetry(t *testing.T) {
	dir := t.TempDir()
	input := map[string]string{"request": "same"}
	j, err := OpenJournal(dir, "run")
	if err != nil {
		t.Fatal(err)
	}
	if _, cached, err := j.BeginStage("agent.review", input); err != nil || cached {
		t.Fatalf("unexpected initial stage: %v %v", cached, err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	j, err = OpenJournal(dir, "run")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if _, _, err := j.BeginStage("agent.review", input); err == nil {
		t.Fatal("replayed ambiguous external effect")
	}
	if _, cached, err := j.BeginRetryableStage("agent.review", input); err != nil || cached {
		t.Fatalf("explicit replay-safe retry rejected: %v %v", cached, err)
	}
	if err := j.CompleteStage("agent.review", input, map[string]bool{"ok": true}); err != nil {
		t.Fatal(err)
	}
	if _, cached, err := j.BeginStage("agent.review", input); err != nil || !cached {
		t.Fatalf("retry result was not committed: %v %v", cached, err)
	}
}

func TestJournalGenericStageRejectsUnsafeNamesCorruptionAndOversize(t *testing.T) {
	dir := t.TempDir()
	j, err := OpenJournal(dir, "run")
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	for _, name := range []string{"", "../escape", "a/b", ".hidden", strings.Repeat("a", 97)} {
		if _, _, err := j.BeginStage(name, "input"); err == nil {
			t.Fatalf("accepted unsafe stage name %q", name)
		}
	}
	input := "corrupt"
	if _, _, err := j.BeginStage("safe", input); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "stage-safe")
	if err := os.WriteFile(base+".result.json", []byte(`{"input_sha256":"wrong","output":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := j.BeginStage("safe", input); err == nil {
		t.Fatal("accepted corrupt result")
	}
	input = "oversize"
	if _, _, err := j.BeginStage("large", input); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stage-large.result.json"), []byte(strings.Repeat("x", maxJournalRecord+1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := j.BeginStage("large", input); err == nil {
		t.Fatal("accepted oversized journal record")
	}
}

func TestJournalGenericStageRequiresOpenWriter(t *testing.T) {
	j, err := OpenJournal(t.TempDir(), "run")
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := j.BeginStage("closed", "input"); err == nil {
		t.Fatal("accepted stage on closed journal")
	}
	if err := j.CompleteStage("closed", "input", "output"); err == nil {
		t.Fatal("accepted completion on closed journal")
	}
}

func TestJournalNilStageIsNoop(t *testing.T) {
	var j *Journal
	if raw, cached, err := j.BeginStage("stage", "input"); err != nil || cached || len(raw) != 0 {
		t.Fatalf("nil journal begin: %s %v %v", raw, cached, err)
	}
	if err := j.CompleteStage("stage", "input", "output"); err != nil {
		t.Fatal(err)
	}
}
