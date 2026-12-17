package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestUsedSceneMechanismsDerivedFromPlan(t *testing.T) {
	p := videoingest.SceneProgram{Scenes: []videoingest.Scene{{BackdropBlur: 8, FlashFrames: 6,
		Presenter: videoingest.SceneBox{W: 300, H: 300, Radius: 150},
		Layers:    []videoingest.SceneLayer{{Kind: "plate", Keyframes: []videoingest.SceneKey{{RotateY: 25}}}}}}}
	want := []string{"circular_presenter", "blurred_backdrop", "flash_transition", "layer_plate", "object_keyframes", "perspective_motion"}
	if !sameRecipeJSON(usedSceneMechanisms(p), want) {
		t.Fatal(usedSceneMechanisms(p))
	}
}

func TestSceneWikiRejectsPromotionClaim(t *testing.T) {
	e := sceneExperience()[0]
	text := e["status"] + ": " + e["mechanism"]
	c := sceneWikiContext{Schema: "agentfactory.video-production-context/v1", UpstreamRevision: "1d562f932f65a7fe7ecfc40f946ad97b4b4dc866",
		Entries: []sceneWikiEntry{{SkillID: "experience_" + e["id"], Overview: text, Recipe: text, Status: "reference_only", Source: "registry_metadata"}}}
	if !c.valid() {
		t.Fatal("expected reference")
	}
	c.Entries[0].PromotionAllowed = true
	if c.valid() {
		t.Fatal("unverified promotion accepted")
	}
}

func TestUsedSceneMechanismsRecordsTypedInfographic(t *testing.T) {
	program := videoingest.SceneProgram{Scenes: []videoingest.Scene{{
		Presenter: videoingest.SceneBox{W: 720, H: 1280},
		Layers:    []videoingest.SceneLayer{{Kind: "infographic"}},
	}}}
	got := usedSceneMechanisms(program)
	if !sameRecipeJSON(got, []string{"layer_infographic"}) {
		t.Fatalf("expected the typed infographic mechanism, got %v", got)
	}
}

func TestLearningWikiAcceptsOnlyPinnedReferenceHints(t *testing.T) {
	ctx := context.Background()
	st, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	e := sceneExperience()[0]
	txt := e["status"] + ": " + e["mechanism"]
	good := sceneWikiContext{Schema: "agentfactory.video-production-context/v1", UpstreamRevision: "1d562f932f65a7fe7ecfc40f946ad97b4b4dc866", Entries: []sceneWikiEntry{{SkillID: "experience_" + e["id"], Overview: txt, Recipe: txt, Status: "reference_only", Source: "registry_metadata"}}}
	r, err := saveJSON(ctx, st, good)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := readLearningWiki(ctx, st, &r); err != nil || !sameRecipeJSON(got, &good) {
		t.Fatalf("pinned hint failed: %+v %v", got, err)
	}
	missing := r
	missing.SHA256 = strings.Repeat("c", 64)
	if _, err = readLearningWiki(ctx, st, &missing); err == nil {
		t.Fatal("missing pinned hint accepted")
	}
	good.Entries[0].PromotionAllowed = true
	r, err = saveJSON(ctx, st, good)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readLearningWiki(ctx, st, &r); err == nil {
		t.Fatal("promoted historical hint accepted")
	}
}
