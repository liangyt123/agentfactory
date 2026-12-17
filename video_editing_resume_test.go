package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestDirectorSkillResumeRequiresExactCompletedRule(t *testing.T) {
	ref := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 100, MediaType: "application/json"}
	profile := artifact.Ref{SHA256: strings.Repeat("b", 64), Size: 110, MediaType: "application/json"}
	sha := strings.Repeat("c", 64)
	current := ruleEvidence{Profile: profile, Selection: templaterules.Resolved{Version: templaterules.Version{TemplateSHA256: sha}}}
	root := t.TempDir()
	if err := writeVideoTemplateCheckpoint(root, "profile", sha, profile); err != nil {
		t.Fatal(err)
	}
	r := videoResumeSelection{Root: root, TemplateProfile: filepath.Join(root, videoResumeTemplateProfileFile)}
	if err := validateDirectorResumeRule(r, ref, current); err == nil {
		t.Fatal("missing exact rule pointer was accepted")
	}
	if err := writeLocalVideoJSON(filepath.Join(root, "run.json"), localVideoRun{TemplateRule: &ref}); err != nil {
		t.Fatal(err)
	}
	if err := validateDirectorResumeRule(r, ref, current); err != nil {
		t.Fatal("successful backward-compatible rule pointer was rejected", err)
	}
	pointer := filepath.Join(root, videoResumeFixedRuleFile)
	if err := writeDecision(pointer, ref); err != nil {
		t.Fatal(err)
	}
	if err := validateDirectorResumeRule(r, ref, current); err != nil {
		t.Fatal("early pinned rule rejected", err)
	}
	wrong := ref
	wrong.SHA256 = strings.Repeat("d", 64)
	if err := validateDirectorResumeRule(r, wrong, current); err == nil {
		t.Fatal("allowed different rule ref with the same analysis")
	}
	distinct := current
	distinct.Profile = wrong
	if err := validateDirectorResumeRule(r, ref, distinct); err == nil {
		t.Fatal("allowed different analysis")
	}
	distinct = current
	distinct.Selection.TemplateSHA256 = wrong.SHA256
	if err := validateDirectorResumeRule(r, ref, distinct); err == nil {
		t.Fatal("allowed different private reference")
	}
	if err := os.WriteFile(pointer, []byte("malformed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateDirectorResumeRule(r, ref, current); err == nil {
		t.Fatal("malformed exact checkpoint fell back to report")
	}
}

func TestEditingResumeKeepsTheDirectorPolicyAndPrivateAssetBoundary(t *testing.T) {
	current := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 100, MediaType: "application/json"}
	alternative := artifact.Ref{SHA256: strings.Repeat("b", 64), Size: 100, MediaType: "application/json"}
	prior := hfPlanRecord{DirectorPolicy: audienceSkillStoryboardPolicy, TemplateRule: &current}
	resources := productionResources{TemplateRule: &current}
	if err := checkEditingResumeSkillPolicy(resources, prior, false); err == nil {
		t.Fatal("director checkpoint accepted without director skill")
	}
	for _, c := range []*fineAssetConfig{nil, {Library: alternative, SceneOnly: true}} {
		resources.FineAssets = c
		if err := checkEditingResumeSkillPolicy(resources, prior, true); err != nil {
			t.Fatal("same-rule director checkpoint refused", err)
		}
	}
	for _, altered := range []hfPlanRecord{
		{DirectorPolicy: ""},
		{DirectorPolicy: "unknown", TemplateRule: &current},
		{DirectorPolicy: audienceSkillStoryboardPolicy, TemplateRule: &alternative},
		{DirectorPolicy: audienceSkillStoryboardPolicy, TemplateRule: &current, ReplicaApproval: &alternative},
	} {
		if err := checkEditingResumeSkillPolicy(resources, altered, true); err == nil {
			t.Fatal("mixed rule or style checkpoint accepted", altered.DirectorPolicy)
		}
	}
	resources.FineAssets = &fineAssetConfig{Library: alternative, Generate: true}
	if err := checkEditingResumeSkillPolicy(resources, prior, true); err == nil {
		t.Fatal("allowed background generation during an approved private library swap")
	}
}

func TestDirectorSkillResumeRejectsCaptionBypassBeforeOpeningTools(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{videoResumeIdentityFile, videoResumeTemplateProfileFile, videoResumeRoughFile, videoResumeFinePlanFile} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	common := []string{"-director-skill", "-template-rule", "test@1", "-template-rule-db", "missing-private-db", "-source", "unused.mp4", "-output", filepath.Join(dir, "new"), "-model-dir", "unused", "-hf-entry", "/unused", "-execute", "-cuts", "autonomous", "-resume-from", dir}
	for _, mode := range []string{"-skip-caption-audio-review", "-allow-unverified-asr-candidate"} {
		err := runVideoProduce(append(append([]string(nil), common...), mode))
		if err == nil || !strings.Contains(err.Error(), "publication gates cannot be skipped") {
			t.Fatal(mode, err)
		}
	}
	err := runVideoProduce(common)
	if err == nil || strings.Contains(err.Error(), "publication gates cannot be skipped") || strings.Contains(err.Error(), "requires fresh fixed-rule scene planning") {
		t.Fatal("valid exact resume shape did not reach artifact verification", err)
	}
}
