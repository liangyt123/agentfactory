package videoingest

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestFullGraphicUsesSameImageAndOnlyHidesPresenterPicture(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Exactly approved source claim")
	q.End = 100
	photo := chapterDocumentTestJPEG(t, 576, 300)
	r := PrivateImageRange{Asset: 1, Start: 25, End: 100, FullGraphic: true}
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{ID: "photo", Query: q, SHA: fineassets.Digest(photo), JPEG: photo}},
		SceneImagesOnly: true, SceneProgram: &program, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker, PrivateImageRanges: []PrivateImageRange{r}}
	box := PrivateFullGraphicBox()
	if box.W*300 != box.H*576 || box.W <= 576 || box.X*2+box.W != 720 || box.Y+box.H > SceneGeometryContract().LayerMaxY {
		t.Fatal("takeover does not preserve whole image in the safe band")
	}
	program.Scenes[1].Layers[0].Box, program.Scenes[1].Presenter = box, FullScenePresenter()
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	h := b.String()
	hide := "tl.set('#presenter-wrap',{opacity:0}," + gsapFrameTime(25)
	restore := "scale:1,opacity:1}," + gsapFrameTime(100)
	if strings.Count(h, "assets/illustration-001.jpg") != 1 || strings.Contains(h, "assets/chapter-document") ||
		!strings.Contains(h, "left:24px;top:464px;width:672px;height:350px") ||
		strings.Index(h, hide) < 0 || strings.Index(h, restore) <= strings.Index(h, hide) {
		t.Fatalf("different image, geometry, or presenter timing: %s", h)
	}
	g, err := editingAssetMeasurementGroups(p)
	if err != nil || len(g) != 1 || g[0].crop != (editingAssetCrop{box.X, box.Y, box.W, box.H}) || len(g[0].placements) != 1 || g[0].placements[0].SHA != p.Assets[0].SHA {
		t.Fatalf("measurement differs from the source-bound image: %+v %v", g, err)
	}
	for _, bad := range []PrivateImageRange{
		{Asset: 1, Start: 25, End: 100}, {Asset: 1, Start: 26, End: 100, FullGraphic: true}, {Asset: 1, Start: 25, End: 100, Hero: true, FullGraphic: true},
	} {
		p.PrivateImageRanges = []PrivateImageRange{bad}
		if program.Validate(p) == nil {
			t.Fatalf("unapproved graphics override accepted: %+v", bad)
		}
	}
}
