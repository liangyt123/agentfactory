package videoingest

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestDocumentaryComparisonRequiresHostRange(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Compare the two approved sources")
	q.End = cues[0].EndFrame
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{Query: q}}, SceneImagesOnly: true,
		SceneProgram: &program, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker}
	html := func() string {
		var b strings.Builder
		compileSceneProgram(&b, p)
		return b.String()
	}
	if v := html(); strings.Contains(v, "资料对照") || strings.Contains(v, "示意图") {
		t.Fatal("generic photos must not be labeled as illustrations or proof")
	}
	p.Assets[0].Synthetic = true
	if v := html(); strings.Contains(v, "资料对照") || strings.Contains(v, "示意图") || !strings.Contains(v, `data-synthetic="true"`) {
		t.Fatal("the synthetic disclosure was lost or falsely became an evidence label")
	}
	p.Assets[0].Synthetic = false
	scene := &program.Scenes[1]
	scene.Layers[0].AssetRole = "documentary-comparison"
	if program.Validate(p) == nil {
		t.Fatal("a model-set AssetRole became proof")
	}
	scene.Layers[0].AssetRole = ""
	box, presenter := PrivateDocumentaryComparisonBoxes()
	scene.Presenter, scene.Layers[0].Box = presenter, box
	if program.Validate(p) == nil {
		t.Fatal("documentary geometry without the host-verified projection accepted")
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 600, 600)), nil); err != nil {
		t.Fatal(err)
	}
	doc := &PrivateChapterDocument{SHA256: fineassets.Digest(jpg.Bytes()), JPEG: jpg.Bytes()}
	p.PrivateImageRanges = []PrivateImageRange{{Asset: 1, Start: q.Start, End: q.End, Comparison: true, Document: doc}}
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	if box.W/2 < 290 || presenter.Y+presenter.H > box.Y-30 || box.Y+box.H > 950 {
		t.Fatal("phone geometry crowds the speaker or bottom captions")
	}
	if v := html(); strings.Count(v, "data-documentary-comparison") != 1 || strings.Contains(v, "示意图") || !strings.Contains(v, ">资料对照</span>") || strings.Contains(v, "opacity:0}") {
		t.Fatal("comparison label, presenter, or factual classification did not survive compilation")
	}
	groups, err := editingAssetMeasurementGroups(p)
	if err != nil || len(groups) != 1 || groups[0].placements[0].SHA != doc.SHA256 {
		t.Fatalf("appearance validation did not use the visible projection: %v", err)
	}
	p.PrivateImageRanges[0].Document.SHA256 = strings.Repeat("f", 64)
	if program.Validate(p) == nil {
		t.Fatal("accepted mismatched projected pixels")
	}
}
