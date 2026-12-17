package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestLocalVideoGraphBindsExistingCapabilities(t *testing.T) {
	catalog := applicationProductionCatalog(nil, productionResources{Source: "source.mp4", OutputRoot: "outputs", ASRPython: "python", ASRModel: "model", HFExecutable: "node"})
	p, err := localVideoGraph(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 5 {
		t.Fatal("missing production stages")
	}
	if _, err := bindProductionHandlers(p, "video", catalog); err != nil {
		t.Fatal(err)
	}
	if _, err := localVideoGraph(applicationProductionCatalog(nil, productionResources{})); err == nil {
		t.Fatal("graph formed without authorized providers")
	}
}

func TestLocalPauseApprovalNeverDeletesContent(t *testing.T) {
	p := videoingest.RoughCutPlan{SchemaVersion: "agentfactory.roughcut-plan/v1", Source: videoingest.Source{DurationMS: 10000},
		Tokens: []videoingest.CutToken{{Index: 0, Text: "first", StartMS: 100, EndMS: 1000}, {Index: 1, Text: "second", StartMS: 5000, EndMS: 6000}},
		Candidates: []videoingest.CutCandidate{
			{ID: "valid", Kind: "pause", Range: videoingest.CutRange{StartMS: 2000, EndMS: 3000}},
			{ID: "too-long", Kind: "pause", Range: videoingest.CutRange{StartMS: 1100, EndMS: 4900}},
			{ID: "clipped", Kind: "pause", Range: videoingest.CutRange{StartMS: 500, EndMS: 1500}},
			{ID: "retake", Kind: "retake", Range: videoingest.CutRange{StartMS: 100, EndMS: 1000}, Tokens: []int{0}, Compare: []int{1}},
		}}
	ref := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 1, MediaType: "application/json"}
	approved, skipped, err := localPauseApproval(p, ref)
	if err != nil || len(approved.IDs) != 1 || approved.IDs[0] != "valid" || len(skipped) != 2 {
		t.Fatal(approved, skipped, err)
	}
}

func TestFixedDirectorGraphRequiresParagraphNode(t *testing.T) {
	provider, err := newDecisionProvider("external", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	provider.directorSkill = true
	rule := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 10, MediaType: "application/json"}
	catalog := applicationProductionCatalog(nil, productionResources{
		Source: "unused.mp4", OutputRoot: t.TempDir(), ASRPython: "python3", ASRModel: "/tmp/model", HFExecutable: "/tmp/node",
		TemplateModel: provider, TemplateRule: &rule,
	})
	for _, graph := range []func([]productionHandler) (recipeProposal, error){localVideoGraph, localVideoFineGraph} {
		p, err := graph(catalog)
		if err != nil {
			t.Fatal(err)
		}
		var chain []string
		for _, step := range p.Steps {
			if step.ID == "captions" || step.ID == "paragraph" || step.ID == "editing" || step.ID == "render" {
				chain = append(chain, step.ID)
			}
		}
		if strings.Join(chain, "/") != "captions/paragraph/editing/render" {
			t.Fatal("missing mandatory production stage", chain)
		}
		if _, err := bindProductionHandlers(p, "video", catalog); err != nil {
			t.Fatal(err)
		}
		for _, step := range p.Steps {
			if step.ID == "editing" && (len(step.Bindings) != 1 || step.Bindings[0].StepID != "paragraph" || step.Bindings[0].Input != "paragraph_plan") {
				t.Fatal("editing can bypass paragraph node", step)
			}
		}
	}
	if _, err := storyboardFromParagraph(context.Background(), nil, hfPlanRecord{}, productionResources{}); err == nil || !strings.Contains(err.Error(), "paragraph node") {
		t.Fatal("missing stage output did not fail before storyboard", err)
	}
}
