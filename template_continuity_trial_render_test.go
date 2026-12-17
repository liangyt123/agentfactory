package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func continuityTrialFixture() (videoingest.EditingPlan, []privateCarryWindow) {
	firstSHA := strings.Repeat("a", 64)
	secondSHA := strings.Repeat("b", 64)
	firstCue := videoingest.EditingCaption{StartFrame: 10, EndFrame: 30, Text: "This is the known base."}
	secondCue := videoingest.EditingCaption{StartFrame: 34, EndFrame: 65, Text: "Now classify the same subject."}
	image, presenter := videoingest.PrivateScenePhotoBoxes()
	plain := func(a, b int64) videoingest.Scene {
		return videoingest.Scene{StartFrame: a, EndFrame: b, Presenter: videoingest.FullScenePresenter(), Background: "#101722", Layers: []videoingest.SceneLayer{}}
	}
	carry := func(a, b int64, asset int) videoingest.Scene {
		return videoingest.Scene{StartFrame: a, EndFrame: b, Presenter: presenter, Background: "#101722",
			Layers: []videoingest.SceneLayer{{Kind: "image", Box: image, Color: "#FFFFFF", Asset: asset}}}
	}
	p := videoingest.EditingPlan{
		Frames: 80, SceneImagesOnly: true, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker,
		Captions: []videoingest.EditingCaption{firstCue, secondCue},
		Assets: []fineassets.Placement{
			{Query: fineassets.Query{Start: 10, End: 30, Text: firstCue.Text}, ID: "base", SHA: firstSHA},
			{Query: fineassets.Query{Start: 34, End: 65, Text: secondCue.Text}, ID: "peer", SHA: secondSHA},
		},
		SceneProgram:       &videoingest.SceneProgram{Scenes: []videoingest.Scene{plain(0, 15), carry(15, 40, 1), carry(40, 65, 2), plain(65, 80)}},
		PrivateImageRanges: []videoingest.PrivateImageRange{{Asset: 1, Start: 15, End: 40}, {Asset: 2, Start: 40, End: 65}},
	}
	return p, []privateCarryWindow{
		{Family: "same", Asset: 1, AssetSHA: firstSHA, Cue: 0, Start: 15, BaseEnd: 30, End: 40},
		{Family: "same", Asset: 2, AssetSHA: secondSHA, Cue: 1, Start: 40, BaseEnd: 65, End: 65},
	}
}

func TestContinuityTrialProjectionChangesOnlyApprovedHold(t *testing.T) {
	p, ws := continuityTrialFixture()
	b, windowsB, err := projectContinuityTrial(p, ws, true)
	if err != nil || !sameRecipeJSON(p, b) || windowsB[0].RenderedEnd != 40 {
		t.Fatalf("treatment must replay exact carry: %+v %v", windowsB, err)
	}
	a, windowsA, err := projectContinuityTrial(p, ws, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SceneProgram.Validate(a); err != nil {
		t.Fatalf("baseline renderer input invalid: %v", err)
	}
	if err := b.SceneProgram.Validate(b); err != nil {
		t.Fatalf("treatment renderer input invalid: %v", err)
	}
	if !sameRecipeJSON(a.Captions, b.Captions) || !sameRecipeJSON(a.Assets, b.Assets) || a.Frames != b.Frames {
		t.Fatal("baseline changed immutable caption, asset or frame inputs")
	}
	got := a.SceneProgram.Scenes[1]
	if !got.PrivatePresenterDuringVisual || got.StartFrame != 15 || got.EndFrame != 40 ||
		got.Layers[0].End != 15 || got.Layers[0].Asset != 1 || windowsA[0].RenderedEnd != 30 ||
		p.SceneProgram.Scenes[1].Layers[0].End != 0 {
		t.Fatalf("baseline should restore the presenter only for [30,40), without mutating input: %+v", got)
	}
	for _, i := range []int{0, 2, 3} {
		if !sameRecipeJSON(a.SceneProgram.Scenes[i], b.SceneProgram.Scenes[i]) {
			t.Fatalf("unrelated scene %d differs", i)
		}
	}
	for _, mutate := range []func([]privateCarryWindow){
		func(x []privateCarryWindow) { x[0].BaseEnd++ },
		func(x []privateCarryWindow) { x[0].AssetSHA = x[1].AssetSHA },
		func(x []privateCarryWindow) { x[1].Family = "other" },
	} {
		perturbed := append([]privateCarryWindow(nil), ws...)
		mutate(perturbed)
		if _, _, err := projectContinuityTrial(p, perturbed, true); err == nil {
			t.Fatal("accepted changed authorization")
		}
	}
}

func TestContinuityTrialActivationRejectsConfounds(t *testing.T) {
	base := templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 90, Unknown: []string{"continuity", "transition"}}
	if active, err := continuityTrialActivation(base, base); active || err != nil {
		t.Fatalf("baseline: %v %v", active, err)
	}
	trial := base
	trial.Unknown = []string{"transition"}
	trial.Details = []templaterules.Detail{{Attribute: "continuity", Value: continuityTrialEffect, Stills: []int{1, 4, 7}}}
	if active, err := continuityTrialActivation(base, trial); !active || err != nil {
		t.Fatalf("treatment: %v %v", active, err)
	}
	trial.MedianShotFrames++
	if _, err := continuityTrialActivation(base, trial); err == nil {
		t.Fatal("accepted unrelated cadence change")
	}
	trial = base
	trial.Unknown = []string{"transition"}
	if _, err := continuityTrialActivation(base, trial); err == nil {
		t.Fatal("control removed unrelated rule records")
	}
}
