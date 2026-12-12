package main

import (
	"strings"
	"testing"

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
