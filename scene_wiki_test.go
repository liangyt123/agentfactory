package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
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
