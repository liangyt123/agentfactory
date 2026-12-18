package videoingest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestPrivateExhibitInsetsHaveContinuousEvidenceAndOnePresenter(t *testing.T) {
	program, cues, q := privateScenePhotoFixture("Exactly approved source claim")
	q.End = 100
	photo := chapterDocumentTestJPEG(t, 576, 300)
	r := PrivateImageRange{Asset: 1, Start: 25, End: 100, ExhibitInset: true, ExhibitTiming: &PrivateExhibitTiming{Dwell: 18, Enter: 7, Stable: 50}}
	p := EditingPlan{Frames: 120, Captions: cues, Assets: []fineassets.Placement{{ID: "photo", Query: q, SHA: fineassets.Digest(photo), JPEG: photo}},
		SceneImagesOnly: true, SceneProgram: &program, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker, PrivateImageRanges: []PrivateImageRange{r}}
	box, presenter := PrivateExhibitInsetBoxes(false)
	program.Scenes[1].Layers[0].Box, program.Scenes[1].Presenter = box, presenter
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	if presenter.X+presenter.W > 720 || presenter.H != presenter.W || presenter.Y+presenter.H >= box.Y || box.Y+box.H > SceneGeometryContract().LayerMaxY {
		t.Fatal("presenter and evidence do not have separate safe areas")
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	h := b.String()
	hide := "tl.set('#presenter-wrap',{opacity:0,backgroundColor:'#101722'}," + gsapFrameTime(25)
	fade := "tl.to('#presenter-wrap',{x:0,duration:0.233333,ease:'power2.out'}," + gsapFrameTime(43)
	restore := "scale:1,opacity:1}," + gsapFrameTime(100)
	if strings.Count(h, "assets/illustration-001.jpg") != 2 || strings.Contains(h, "assets/chapter-document") ||
		!strings.Contains(h, `data-duration="2.500000"`) || strings.Index(h, hide) < 0 ||
		strings.Index(h, fade) <= strings.Index(h, hide) || strings.Index(h, restore) <= strings.Index(h, fade) {
		t.Fatalf("exhibit lifetime or single presenter timing differs: %s", h)
	}
	g, err := editingAssetMeasurementGroups(p)
	if err != nil || len(g) != 1 || g[0].crop != (editingAssetCrop{box.X, box.Y, box.W, box.H}) ||
		len(g[0].placements) != 1 || g[0].placements[0].SHA != p.Assets[0].SHA {
		t.Fatalf("must measure clean approved exhibit, not its backdrop: %+v %v", g, err)
	}
	for _, bad := range []PrivateImageRange{
		{Asset: 1, Start: 25, End: 100},
		{Asset: 1, Start: 25, End: 100, ExhibitInset: true, FullGraphic: true},
		{Asset: 1, Start: 24, End: 100, ExhibitInset: true},
		{Asset: 1, Start: 25, End: 50, ExhibitInset: true},
	} {
		p.PrivateImageRanges = []PrivateImageRange{bad}
		if program.Validate(p) == nil {
			t.Fatalf("unapproved or unreadable exhibit placement accepted: %+v", bad)
		}
	}
}

// A 17-frame measured exit consists of a 6-frame foreground clearance
// followed by an 11-frame presenter reveal on the same backdrop.
func TestMeasuredExhibitDissolveClearsCardBeforeFullPresenter(t *testing.T) {
	var img, js strings.Builder
	compilePrivateExhibitInset(&img, &js, PrivateImageRange{
		Asset: 1, Start: 25, End: 99, ExhibitInset: true,
		ExhibitTiming: &PrivateExhibitTiming{Dwell: 11, Enter: 4, Stable: 42, Exit: 17},
	}, 5)
	body := js.String()
	out := fmt.Sprintf("tl.to(['#scene-005-layer-00','#presenter-wrap'],{opacity:0,duration:0.200000,ease:'none'},%s);", gsapFrameTime(82))
	zero := fmt.Sprintf("borderRadius:0,opacity:0},%s);", gsapFrameTime(88))
	in := fmt.Sprintf("tl.to('#presenter-wrap',{opacity:1,duration:0.366667,ease:'none'},%s);", gsapFrameTime(88))
	if strings.Index(body, out) < 0 || strings.Index(body, zero) <= strings.Index(body, out) || strings.Index(body, in) <= strings.Index(body, zero) ||
		strings.Contains(body, "zIndex:11") || !strings.Contains(img.String(), `data-duration="2.466667"`) {
		t.Fatalf("exhibit crossfade must never superimpose its card over the full presenter: %s", body)
	}
}

func TestMeasuredExhibitProgressionKeepsOneBackdropAndEntrance(t *testing.T) {
	ranges := []PrivateImageRange{
		{Asset: 1, Start: 10, End: 40, ExhibitInset: true, ExhibitGroup: "logic", ExhibitTiming: &PrivateExhibitTiming{Dwell: 31, Enter: 4, Stable: 25}},
		{Asset: 2, Start: 40, End: 70, ExhibitInset: true, ExhibitGroup: "logic"},
	}
	image, presenter := PrivateExhibitInsetBoxes(false)
	scene := func(a, b int64, i int) Scene {
		return Scene{StartFrame: a, EndFrame: b, Presenter: presenter, Background: "#101722", Layers: []SceneLayer{{Kind: "image", Box: image, Asset: i}}}
	}
	program := &SceneProgram{Scenes: []Scene{scene(10, 40, 1), scene(40, 70, 2)}}
	p := EditingPlan{SceneProgram: program, PrivateImageRanges: ranges, Assets: []fineassets.Placement{{Synthetic: true}, {Synthetic: true}}}
	if err := validateExhibitProgressions(p); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	html := b.String()
	if strings.Count(html, "exhibit-backdrop") != 1 || !strings.Contains(html, `data-duration="2.000000" data-track-index="32"`) ||
		strings.Count(html, "opacity:1,x:720") != 1 || !strings.Contains(html, "opacity:1,x:720},"+gsapFrameTime(41)) {
		t.Fatal("the next state must neither replace the first backdrop nor restart the presenter entrance")
	}
	p.PrivateImageRanges[1].Start++
	if validateExhibitProgressions(p) == nil {
		t.Fatal("transition may not span a gap or unrelated scene")
	}
	p.PrivateImageRanges[1].Start--
	p.PrivateImageRanges[1].ExhibitTiming = p.PrivateImageRanges[0].ExhibitTiming
	if validateExhibitProgressions(p) == nil {
		t.Fatal("a second intro within the same progression was accepted")
	}
	p.PrivateImageRanges[1].ExhibitTiming = nil
	p.Assets[1].Synthetic = false
	if validateExhibitProgressions(p) == nil {
		t.Fatal("source document or stock media misclassified as the continuation")
	}
}
