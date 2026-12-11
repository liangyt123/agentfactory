package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLIForTest(t *testing.T, args ...string) (string, error) {
	t.Helper()
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = write
	runErr := runArgs(args)
	_ = write.Close()
	os.Stdout = previous
	output, readErr := io.ReadAll(read)
	_ = read.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	return string(output), runErr
}

func TestCLIInventoryAndLearningPlanCommandsAreReachable(t *testing.T) {
	source := filepath.Join(t.TempDir(), "tutorial.md")
	if err := os.WriteFile(source, []byte("# Movement\nEight directions are supported.\n"), 0600); err != nil {
		t.Fatal(err)
	}

	inventoryOutput, err := runCLIForTest(t, "-doc", source)
	if err != nil || !strings.Contains(inventoryOutput, "\"objects\"") {
		t.Fatalf("inventory command failed: output=%s err=%v", inventoryOutput, err)
	}

	planOutput, err := runCLIForTest(t, "-doc", source, "-learn-plan")
	if err != nil || !strings.Contains(planOutput, "\"minimum_model_calls\"") {
		t.Fatalf("learning plan command failed: output=%s err=%v", planOutput, err)
	}
}

func TestCLIVideoIngestionRoutesAndRejectsMixedCommands(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.mp4")
	_, err := runCLIForTest(t, "-ingest-video", missing, "-artifacts", filepath.Join(t.TempDir(), "artifacts"))
	if err == nil || !strings.Contains(err.Error(), "missing.mp4") {
		t.Fatalf("video ingestion did not route to the local media input: %v", err)
	}
	if _, err := runCLIForTest(t, "-ingest-video", missing, "-learn-plan"); err == nil ||
		!strings.Contains(err.Error(), "choose exactly one command") {
		t.Fatalf("video ingestion and learning commands were allowed to overlap: %v", err)
	}
}

func TestCLIVideoReportRequiresLearningExecution(t *testing.T) {
	if _, err := runCLIForTest(t, "-video-report", "video-ref.json"); err == nil ||
		!strings.Contains(err.Error(), "command flag is missing") {
		t.Fatalf("video report was accepted without a learning command: %v", err)
	}
	source := filepath.Join(t.TempDir(), "tutorial.md")
	if err := os.WriteFile(source, []byte("# Movement\nEight directions are supported.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	refPath := filepath.Join(t.TempDir(), "video-ref.json")
	refJSON := "{\"sha256\":\"" + strings.Repeat("a", 64) + "\",\"size\":1}"
	if err := os.WriteFile(refPath, []byte(refJSON), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCLIForTest(t, "-doc", source, "-learn-plan", "-video-report", refPath); err == nil ||
		!strings.Contains(err.Error(), "planning does not inspect video evidence") {
		t.Fatalf("planning misleadingly accepted a video report: %v", err)
	}
}

func TestCLIRejectsAmbiguousOrIncompleteCommandSelection(t *testing.T) {
	if _, err := runCLIForTest(t, "-learn-plan", "-research-from", "learning-ref.json"); err == nil ||
		!strings.Contains(err.Error(), "choose exactly one command") {
		t.Fatalf("ambiguous commands were not rejected: %v", err)
	}

	if _, err := runCLIForTest(t, "-production-from-recipe", "recipe-ref.json", "-production-request", "request.md"); err == nil ||
		!strings.Contains(err.Error(), "choose exactly one of -production-plan or -produce") {
		t.Fatalf("production without an explicit plan/execute mode was not rejected: %v", err)
	}

	if _, err := runCLIForTest(t, "-recipe-previous", "recipe-ref.json"); err == nil ||
		!strings.Contains(err.Error(), "command flag is missing") {
		t.Fatalf("orphan Recipe modifier was not rejected: %v", err)
	}
}

func TestCLIResearchCommandRoutesWithoutBuildingSourceInventory(t *testing.T) {
	_, err := runCLIForTest(t, "-research-from", filepath.Join(t.TempDir(), "missing-learning-ref.json"))
	if err == nil || !strings.Contains(err.Error(), "missing-learning-ref.json") {
		t.Fatalf("research command did not route to its artifact input: %v", err)
	}
}
