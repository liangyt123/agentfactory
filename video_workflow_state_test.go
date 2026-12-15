package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestVideoWorkflowDatabaseFollowsResumeChain(t *testing.T) {
	first := t.TempDir()
	db, err := videoWorkflowDatabase(first, "")
	if err != nil {
		t.Fatal(err)
	}
	if db != filepath.Join(first, videoWorkflowDatabaseFile) {
		t.Fatalf("initial database path=%s", db)
	}
	second := t.TempDir()
	db, err = videoWorkflowDatabase(second, first)
	if err != nil {
		t.Fatal(err)
	}
	if db != filepath.Join(first, videoWorkflowDatabaseFile) {
		t.Fatalf("resumed database path=%s", db)
	}
	third := t.TempDir()
	db, err = videoWorkflowDatabase(third, second)
	if err != nil {
		t.Fatal(err)
	}
	if db != filepath.Join(first, videoWorkflowDatabaseFile) {
		t.Fatalf("transitive resume database path=%s", db)
	}
}

func TestVideoWorkflowDatabaseRejectsSymlinkStateRoot(t *testing.T) {
	root := t.TempDir()
	target := t.TempDir()
	link := filepath.Join(root, "resume-link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := videoWorkflowDatabase(t.TempDir(), link); err == nil {
		t.Fatal("symlinked resume root accepted")
	}
}

func TestVideoProductionRunIDBindsProposalInputsAndScope(t *testing.T) {
	proposal := recipeProposal{}
	request := productionValues{"x": json.RawMessage(`1`)}
	base, err := videoProductionRunID("test-run", proposal, request, map[string]string{"source": "a"})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := videoProductionRunID("test-run", proposal, productionValues{"x": json.RawMessage(`2`)}, map[string]string{"source": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if base == changed {
		t.Fatal("run identity did not change with request")
	}
	firstOutput, err := videoProductionRunID("test-run", proposal, request, map[string]string{"source": "a", "output_root": "/tmp/run-a"})
	if err != nil {
		t.Fatal(err)
	}
	secondOutput, err := videoProductionRunID("test-run", proposal, request, map[string]string{"source": "a", "output_root": "/tmp/run-b"})
	if err != nil {
		t.Fatal(err)
	}
	if firstOutput == secondOutput {
		t.Fatal("run identity did not change with output root")
	}
}
