package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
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

func TestVideoTemplatePlanningIdentityBindsResourceInputs(t *testing.T) {
	db := filepath.Join(t.TempDir(), videoWorkflowDatabaseFile)
	ref := &artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 4, MediaType: "application/json"}
	resources := []productionResources{
		{},
		{FineAssets: &fineAssetConfig{Generate: true}},
		{FineAssets: &fineAssetConfig{Generate: true, Motion: true}},
		{FineAssets: &fineAssetConfig{Library: *ref}},
		{CaptionPreflight: ref},
		{CaptionPreflight: ref, CaptionResolution: ref},
		{ASRModel: "alt-model"},
		{ASRPython: "alt-python"},
		{TemplateModel: &decisionProvider{bridge: &decisionBridge{configDigest: "a"}}},
		{TemplateModel: &decisionProvider{bridge: &decisionBridge{configDigest: "b"}}},
	}
	seen := map[string]int{}
	for i, res := range resources {
		got, err := videoTemplatePlanningRunID(db, recipeProposal{}, productionValues{}, nil, res)
		if err != nil {
			t.Fatal(err)
		}
		if j, ok := seen[got]; ok {
			t.Errorf("different planning resources %d and %d have identical run ID", j, i)
		}
		seen[got] = i
	}
}

func TestVideoWorkflowDatabaseRejectsAmbiguousLegacyLedger(t *testing.T) {
	previous := t.TempDir()
	legacy := videoWorkflowState{Schema: "agentfactory.video-step-harbor-state/v1", Root: previous}
	if err := writeLocalVideoJSON(filepath.Join(previous, videoWorkflowStateFile), legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(previous, videoWorkflowDatabaseFile), []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := videoWorkflowDatabase(t.TempDir(), previous); err == nil {
		t.Fatal("legacy ledger without explicit planning options was automatically reopened")
	}
}

func TestVideoWorkflowDatabaseSurvivesFailureBeforeChildState(t *testing.T) {
	original, child := t.TempDir(), t.TempDir()
	db, err := videoWorkflowDatabase(original, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range []struct{ root, parent string }{{original, ""}, {child, original}} {
		marker := videoResumeIdentity{Schema: "agentfactory.video-resume/v1", SourceSHA256: strings.Repeat("a", 64), Language: "zh", ResumedFrom: &run.parent}
		if err := writeLocalVideoJSON(filepath.Join(run.root, videoResumeIdentityFile), marker); err != nil {
			t.Fatal(err)
		}
	}
	got, err := videoWorkflowDatabase(t.TempDir(), child)
	if err != nil || got != db {
		t.Fatalf("lost the durable owner through an interrupted child: %s, %v", got, err)
	}
}

func TestVideoTemplateSkillDoesNotReuseDefaultPlanningIdentity(t *testing.T) {
	db := filepath.Join(t.TempDir(), videoWorkflowDatabaseFile)
	ref := &artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 4, MediaType: "application/json"}
	scope := map[string]any{"template_rule": ref}
	identify := func(useSkill bool) string {
		t.Helper()
		id, err := videoTemplatePlanningRunID(db, recipeProposal{}, nil, scope, productionResources{
			TemplateRule: ref, TemplateModel: &decisionProvider{kind: "external", directorSkill: useSkill},
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ordinary, scoped := identify(false), identify(true)
	if ordinary == scoped || ordinary != identify(false) || scoped != identify(true) {
		t.Fatal("director Skill must have a stable planning identity distinct from the fixed-rule default")
	}
}
