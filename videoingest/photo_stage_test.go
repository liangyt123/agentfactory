package videoingest

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestSpokenContrastSharesOneSetWithoutCroppingOrRepeatingThePresenter(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 48, 25))
	for y := range 25 {
		for x := range 48 {
			im.Set(x, y, color.RGBA{R: 35, G: 67, B: 116, A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	light, err := MaterialEdgeColor(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	stage := &PhotoStage{FirstAsset: 1, Treatment: "circle_and_subject", Light: light, Base: "#20232A"}
	p := EditingPlan{Assets: []fineassets.Placement{{JPEG: b.Bytes()}, {JPEG: b.Bytes()}}, PrivateImageRanges: []PrivateImageRange{
		{Asset: 1, Start: 0, End: 60, Photo: &LicensedPhoto{}, Stage: stage},
		{Asset: 2, Start: 60, End: 150, Photo: &LicensedPhoto{}, Stage: stage, Focus: &SemanticFocus{}},
	}}
	if err := validatePhotoStages(p); err != nil {
		t.Fatal(err)
	}
	box, speaker := stage.Boxes()
	if speaker.W != speaker.H || 2*speaker.Radius != speaker.W || speaker.W < 300 || speaker.Y+speaker.H > box.Y ||
		box.W*25 != box.H*48 || box.W < 600 || box.Y+box.H+100 > 1000 {
		t.Fatalf("visually disjoint stage or unsafe source/credit/caption geometry: %+v %+v", box, speaker)
	}
	var html strings.Builder
	compilePhotoStages(&html, p)
	if strings.Count(html.String(), "material-set-") != 1 || !strings.Contains(html.String(), hfSeconds(150)) || strings.Contains(html.String(), ".jpg") {
		t.Fatalf("set resets on swap, copies licensed backplate or has wrong duration: %s", &html)
	}
	bad := *stage
	bad.Light = "#ffffff"
	p.PrivateImageRanges[1].Stage = &bad
	if err := validatePhotoStages(p); err == nil {
		t.Fatal("changed backdrop during the comparison passed")
	}
	p.PrivateImageRanges[1].Stage = stage
	p.PrivateImageRanges[1].Start++
	if err := validatePhotoStages(p); err == nil {
		t.Fatal("a hidden gap was treated as the same stage")
	}
}

func TestComparisonPresenterFitDoesNotInheritAnUnrelatedInset(t *testing.T) {
	stage := &PhotoStage{FirstAsset: 1, Treatment: "circle_and_subject", Light: "#335577", Base: "#101722"}
	box, circle := stage.Boxes()
	p := EditingPlan{Assets: []fineassets.Placement{{}}, PrivateImageRanges: []PrivateImageRange{{Asset: 1, Start: 0, End: 60, Stage: stage, Photo: &LicensedPhoto{}}},
		SceneProgram: &SceneProgram{Scenes: []Scene{
			{StartFrame: 0, EndFrame: 60, Presenter: circle, Layers: []SceneLayer{{Kind: "image", Asset: 1, Box: box}}},
			{StartFrame: 60, EndFrame: 90, Presenter: FullScenePresenter(), StylePresenterFit: true},
		}}}
	var html strings.Builder
	compileSceneProgram(&html, p)
	s := html.String()
	if !strings.Contains(s, "objectFit:'cover',objectPosition:'50% 48%'") || strings.Contains(s, "width:'70%',height:'70%',objectFit:'contain'") || !strings.Contains(s, "objectPosition:'50% 50%'") {
		t.Fatal("another scene overrode the comparison's full-bleed presenter or its framing leaked into the host return")
	}
}

func TestSpatialPhotoStageUsesOnlyTheCurrentVerifiedPhotoAsSoftLight(t *testing.T) {
	s := &PhotoStage{FirstAsset: 1, Treatment: "circle_and_subject", Light: "#82909C", Base: "#101722", Spatial: true}
	image, presenter := s.Boxes()
	if image.X != 0 || image.W != 720 || image.W*25 != image.H*48 || presenter.X*2+presenter.W != 720 {
		t.Fatalf("comparison must use one complete centered plane: %v %v", image, presenter)
	}
	p := EditingPlan{PrivateImageRanges: []PrivateImageRange{
		{Asset: 1, Start: 31, End: 61, Stage: s},
		{Asset: 2, Start: 61, End: 100, Stage: s},
	}}
	var html strings.Builder
	compilePhotoStages(&html, p)
	e := html.String()
	if strings.Count(e, "material-set-") != 1 || strings.Count(e, "material-light-") != 2 ||
		!strings.Contains(e, "assets/illustration-001.jpg") || !strings.Contains(e, "assets/illustration-002.jpg") ||
		!strings.Contains(e, "data-start=\""+hfSeconds(61)+"\" data-duration=\""+hfSeconds(39)+"\"") {
		t.Fatal("light changed base, lost the approved local source, or showed later material early")
	}
}
