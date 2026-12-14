package videoingest

import (
	"strings"
	"testing"
)

func TestSceneProgramRequiresFullCoverageAndBoundText(t *testing.T) {
	p := EditingPlan{Frames: 120, Captions: []EditingCaption{{StartFrame: 0, EndFrame: 120, Text: "技术解释"}}}
	program := SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 120, Background: "#102030",
		Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{Kind: "text", Box: SceneBox{W: 400, H: 100, Entry: 6}, Color: "#ffffff", Text: "技术"}}}}}
	if err := program.Validate(p); err != nil {
		t.Fatal(err)
	}
	program.Scenes[0].EndFrame = 119
	if program.Validate(p) == nil {
		t.Fatal("timeline gap accepted")
	}
	program.Scenes[0].EndFrame = 120
	program.Scenes[0].Layers[0].Text = "invented"
	if program.Validate(p) == nil {
		t.Fatal("unsupported caption text accepted")
	}
	program.Scenes[0].Layers[0].Text = "技术"
	p.SceneProgram = &program
	var b strings.Builder
	compileSceneProgram(&b, p)
	if !strings.Contains(b.String(), "gsap.timeline({paused:true})") || !strings.Contains(b.String(), "data-track-index=\"5\"") {
		t.Fatal("missing timeline or independent layer")
	}
}

func TestSceneGeometryContractMatchesValidator(t *testing.T) {
	limits := SceneGeometryContract()
	valid := SceneBox{W: limits.MinBoxSize, H: limits.MinBoxSize}
	if !validSceneBox(valid, limits.LayerMaxY, 60) {
		t.Fatal("minimum valid box rejected")
	}
	invalid := valid
	invalid.H = limits.MinBoxSize - 1
	if validSceneBox(invalid, limits.LayerMaxY, 60) {
		t.Fatal("box below advertised minimum accepted")
	}
	valid.X = limits.CanvasWidth - valid.W
	if !validSceneBox(valid, limits.LayerMaxY, 60) {
		t.Fatal("edge placement rejected")
	}
	valid.X++
	if validSceneBox(valid, limits.LayerMaxY, 60) {
		t.Fatal("box beyond advertised canvas accepted")
	}
}

func TestSceneGeometryFailureIdentifiesInvalidLayer(t *testing.T) {
	p := EditingPlan{Frames: 90}
	scene := Scene{StartFrame: 0, EndFrame: 90, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{Kind: "shape", Box: SceneBox{W: 200, H: 18}, Color: "#123456"}}}
	err := (SceneProgram{Scenes: []Scene{scene}}).Validate(p)
	if err == nil || !strings.Contains(err.Error(), "scene 0 layer 0") || !strings.Contains(err.Error(), "height=18") || !strings.Contains(err.Error(), "min_size=20") {
		t.Fatal("missing actionable diagnostic", err)
	}
}
