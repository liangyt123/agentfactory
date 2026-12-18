package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestProductionCarryReplacesOnlyInteriorCutPoints(t *testing.T) {
	slots := []sceneSlot{{StartFrame: 0, EndFrame: 40}, {StartFrame: 40, EndFrame: 50}, {StartFrame: 50, EndFrame: 75}, {StartFrame: 75, EndFrame: 100}}
	cues := []videoingest.EditingCaption{{StartFrame: 5, EndFrame: 42, Text: "总额"}, {StartFrame: 50, EndFrame: 74, Text: "公众持有"}}
	w := []privateCarryWindow{{Asset: 1, Start: 26, End: 59, BaseEnd: 42}, {Asset: 2, Start: 59, End: 74, BaseEnd: 74}}
	got, reserved, ranges, err := reservePrivateCarry(slots, cues, w, nil)
	if err != nil || len(got) != 5 || len(reserved) != 2 || got[3].StartFrame != 74 || got[4].StartFrame != 75 {
		t.Fatalf("unexpected coverage: %#v %#v %v", got, reserved, err)
	}
	p := videoingest.EditingPlan{Frames: 100, Captions: cues, SceneImagesOnly: true, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker,
		PrivateImageRanges: ranges, Assets: []fineassets.Placement{{Query: fineassets.Query{Start: 5, End: 42, Text: "总额"}}, {Query: fineassets.Query{Start: 50, End: 74, Text: "公众持有"}}}}
	var program videoingest.SceneProgram
	for i, s := range got {
		if fixed, ok := reserved[i]; ok {
			program.Scenes = append(program.Scenes, fixed.Scene)
			continue
		}
		program.Scenes = append(program.Scenes, videoingest.Scene{StartFrame: s.StartFrame, EndFrame: s.EndFrame, Presenter: videoingest.FullScenePresenter(), Background: "#101722"})
	}
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	legacy := p
	legacy.PrivateImageRanges = nil
	if err := program.Validate(legacy); err == nil {
		t.Fatal("legacy plan permits unauthorized carry")
	}
	program.Scenes[2].Layers[0].Asset = 1
	if err := program.Validate(p); err == nil {
		t.Fatal("incorrect state passed the carry boundary")
	}
	w[1].Start = 58
	if _, _, _, err = reservePrivateCarry(slots, cues, w, nil); err == nil {
		t.Fatal("overlapping disclosures accepted")
	}
}
