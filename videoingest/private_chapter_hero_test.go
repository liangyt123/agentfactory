package videoingest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestPrivateChapterHeroRequiresExactHostRange(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Exact approved source claim")
	q.End = 100
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{Query: q}}, SceneImagesOnly: true,
		SceneProgram: &program, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker}
	p.PrivateImageRanges = []PrivateImageRange{{Asset: 1, Start: 25, End: 100, Hero: true}}
	image, presenter := PrivateChapterHeroBoxes()
	program.Scenes[1].Layers[0].Box, program.Scenes[1].Presenter = image, presenter
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	if !strings.Contains(b.String(), "left:24px;top:84px;width:672px;height:350px") ||
		!strings.Contains(b.String(), "left:243,top:468,width:234,height:416") {
		t.Fatal("renderer did not emit the trusted hero geometry")
	}
	if image.W*25 != image.H*48 || presenter.W*16 != presenter.H*9 || image.Y+image.H >= presenter.Y || presenter.Y+presenter.H > 900 {
		t.Fatal("hero geometry may distort the pixels or obscure the presenter or captions")
	}
	{
		p := p
		p.PrivateImageRanges = nil
		if program.Validate(p) == nil {
			t.Fatal("unapproved hero layout accepted")
		}
	}
	for _, m := range []PrivateImageRange{
		{Asset: 1, Start: 25, End: 100},
		{Asset: 1, Start: 26, End: 100, Hero: true},
		{Asset: 1, Start: 25, End: 101, Hero: true},
		{Asset: 2, Start: 25, End: 100, Hero: true},
	} {
		p := p
		p.PrivateImageRanges = []PrivateImageRange{m}
		if program.Validate(p) == nil {
			t.Fatalf("hero layout accepted mismatched range: %+v", m)
		}
	}
	program.Scenes[1].Layers[0].Box, program.Scenes[1].Presenter = PrivateScenePhotoBoxes()
	if program.Validate(p) == nil {
		t.Fatal("hero range accepted the generic photo box")
	}
	baseline, err := json.Marshal(PrivateImageRange{Asset: 1, Start: 25, End: 100})
	if err != nil || strings.Contains(string(baseline), "hero") {
		t.Fatalf("generic approved plans should retain original JSON: %s %v", baseline, err)
	}
}

func TestEditingAssetMeasurementsGroupActualCrops(t *testing.T) {
	oldImage, _ := PrivateScenePhotoBoxes()
	hero, _ := PrivateChapterHeroBoxes()
	program := SceneProgram{Scenes: []Scene{
		{StartFrame: 0, EndFrame: 25, Layers: []SceneLayer{{Kind: "image", Box: oldImage, Asset: 1, Delay: 1, End: 24}}},
		{StartFrame: 25, EndFrame: 100, Layers: []SceneLayer{{Kind: "image", Box: hero, Asset: 2}}},
		{StartFrame: 100, EndFrame: 110, Layers: []SceneLayer{{Kind: "image", Box: oldImage, Asset: 3}}},
	}}
	p := EditingPlan{SceneImagesOnly: true, SceneProgram: &program, Assets: []fineassets.Placement{{ID: "one"}, {ID: "two"}, {ID: "three"}}}
	groups, err := editingAssetMeasurementGroups(p)
	if err != nil || len(groups) != 2 {
		t.Fatalf("asset groups: %+v %v", groups, err)
	}
	if groups[0].crop != (editingAssetCrop{72, 650, 576, 300}) || len(groups[0].placements) != 2 ||
		groups[0].placements[0].Start != 1 || groups[0].placements[0].End != 24 ||
		groups[0].placements[1].ID != "three" || groups[1].crop != (editingAssetCrop{24, 84, 672, 350}) ||
		len(groups[1].placements) != 1 || groups[1].placements[0].ID != "two" || groups[1].placements[0].Start != 25 ||
		groups[1].placements[0].End != 100 {
		t.Fatalf("wrong time or crop: %+v", groups)
	}
}
