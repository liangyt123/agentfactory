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

func TestSceneProgramRejectsCompleteCaptionAsVisualDuplicate(t *testing.T) {
	plan := EditingPlan{Frames: 120, Captions: []EditingCaption{{StartFrame: 0, EndFrame: 120, Text: "完整字幕文案"}}}
	program := SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 120, Background: "#102030",
		Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{Kind: "text", Box: SceneBox{X: 80, Y: 300, W: 560, H: 100}, Color: "#FFFFFF", Text: "完整字幕文案"}}}}}
	if err := program.Validate(plan); err == nil || !strings.Contains(err.Error(), "repeats a complete subtitle") {
		t.Fatalf("complete subtitle duplicate was not rejected: %v", err)
	}
	program.Scenes[0].Layers[0].Text = "字幕文案"
	if err := program.Validate(plan); err != nil {
		t.Fatalf("short source-grounded visual label was rejected: %v", err)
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

func TestSceneKeyframeContractMatchesValidator(t *testing.T) {
	contract := SceneGeometryContract().Keyframes
	if contract.MinCount != 2 || contract.MaxCount != 12 || contract.FirstFrame != 0 || !contract.EntryFramesMustBe0 {
		t.Fatalf("unexpected keyframe contract: %+v", contract)
	}
	valid := []SceneKey{
		{At: contract.FirstFrame, X: contract.MaxX, Y: -contract.MaxY, Z: contract.MaxZ, RotateZ: contract.MaxRotateZ, Scale: contract.MinScalePercent, Opacity: contract.MinOpacityPercent, Ease: contract.AllowedEase[0]},
		{At: 119, X: -contract.MaxX, Y: contract.MaxY, Z: -contract.MaxZ, RotateX: contract.MaxRotateX, RotateY: -contract.MaxRotateY, Scale: contract.MaxScalePercent, Opacity: contract.MaxOpacityPercent, Ease: contract.AllowedEase[len(contract.AllowedEase)-1]},
	}
	if !validSceneKeys(valid, 120, 0) {
		t.Fatal("boundary values from the published contract rejected")
	}
	if validSceneKeys(valid, 120, 20) {
		t.Fatal("keyframes with nonzero entry animation accepted")
	}
	valid[1].At = 121
	if validSceneKeys(valid, 120, 0) {
		t.Fatal("keyframe beyond duration accepted")
	}
	valid[1].At = 119
	valid[1].Ease = "linear"
	if validSceneKeys(valid, 120, 0) {
		t.Fatal("ease outside published contract accepted")
	}
}

func TestSceneProgramReportsLayerKeyframeViolationPrecisely(t *testing.T) {
	plan := EditingPlan{Frames: 120}
	scene := Scene{StartFrame: 0, EndFrame: 120, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{
		Kind: "shape", Box: SceneBox{W: 200, H: 100, Entry: 20}, Color: "#123456",
		Keyframes: []SceneKey{{At: 0, Scale: 100, Opacity: 100, Ease: "none"}, {At: 60, Scale: 120, Opacity: 100, Ease: "none"}},
	}}}
	err := (SceneProgram{Scenes: []Scene{scene}}).Validate(plan)
	if err == nil || !strings.Contains(err.Error(), "scene 0 layer 0 keyframes require box.entry_frames=0") || !strings.Contains(err.Error(), "got 20") {
		t.Fatalf("missing actionable keyframe diagnostic: %v", err)
	}
}

func TestSceneProgramReportsPresenterKeyframeEntryViolationPrecisely(t *testing.T) {
	plan := EditingPlan{Frames: 120}
	scene := Scene{StartFrame: 0, EndFrame: 120, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280, Entry: 20}, PresenterMotion: []SceneKey{
		{At: 0, Scale: 100, Opacity: 100, Ease: "none"},
		{At: 60, Scale: 110, Opacity: 100, Ease: "none"},
	}}
	err := (SceneProgram{Scenes: []Scene{scene}}).Validate(plan)
	if err == nil || !strings.Contains(err.Error(), "presenter_motion requires presenter.entry_frames=0") || !strings.Contains(err.Error(), "got 20") {
		t.Fatalf("missing actionable presenter keyframe diagnostic: %v", err)
	}
}

func TestSceneGeometryFailureIdentifiesInvalidLayer(t *testing.T) {
	p := EditingPlan{Frames: 90}
	scene := Scene{StartFrame: 0, EndFrame: 90, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{Kind: "text", Box: SceneBox{W: 200, H: 18}, Color: "#123456"}}}
	err := (SceneProgram{Scenes: []Scene{scene}}).Validate(p)
	if err == nil || !strings.Contains(err.Error(), "scene 0 layer 0") || !strings.Contains(err.Error(), "height=18") || !strings.Contains(err.Error(), "minimum is 20x20") {
		t.Fatal("missing actionable diagnostic", err)
	}
}

func TestSceneGeometryFailureReportsDerivedRadiusLimit(t *testing.T) {
	p := EditingPlan{Frames: 120}
	scene := Scene{StartFrame: 0, EndFrame: 120, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{
		Kind: "shape", Box: SceneBox{X: 20, Y: 20, W: 502, H: 488, Radius: 251}, Color: "#123456",
	}}}
	err := (SceneProgram{Scenes: []Scene{scene}}).Validate(p)
	if err == nil || !strings.Contains(err.Error(), "radius=251") || !strings.Contains(err.Error(), "max_radius=244") {
		t.Fatalf("missing derived radius limit in feedback: %v", err)
	}
}

func TestThinAccentBoxesAreAllowedOnlyForShapePrimitives(t *testing.T) {
	plan := EditingPlan{Frames: 120, Captions: []EditingCaption{{StartFrame: 0, EndFrame: 120, Text: "caption"}}}
	base := Scene{StartFrame: 0, EndFrame: 120, Background: "#123456", Presenter: SceneBox{W: 720, H: 1280}}
	line := SceneLayer{Kind: "shape", Box: SceneBox{X: 40, Y: 600, W: 552, H: 12, Radius: 6}, Color: "#abcdef"}
	base.Layers = []SceneLayer{line}
	if err := (SceneProgram{Scenes: []Scene{base}}).Validate(plan); err != nil {
		t.Fatalf("valid thin shape accent rejected: %v", err)
	}
	base.Layers[0].Kind = "beam"
	if err := (SceneProgram{Scenes: []Scene{base}}).Validate(plan); err != nil {
		t.Fatalf("valid thin beam accent rejected: %v", err)
	}
	base.Layers[0].Kind = "text"
	base.Layers[0].Text = "caption"
	if err := (SceneProgram{Scenes: []Scene{base}}).Validate(plan); err == nil || !strings.Contains(err.Error(), "minimum is 20x20") {
		t.Fatalf("thin text layer should fail with explicit minimum-size feedback: %v", err)
	}
	base.Layers[0] = line
	base.Layers[0].Box = SceneBox{X: 40, Y: 600, W: 18, H: 18, Radius: 9}
	if err := (SceneProgram{Scenes: []Scene{base}}).Validate(plan); err == nil {
		t.Fatal("small non-elongated shape accepted as an accent line")
	}
}
