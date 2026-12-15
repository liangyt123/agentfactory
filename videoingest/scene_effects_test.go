package videoingest

import (
	"strings"
	"testing"
)

func TestSceneEffectsCompilePriorMechanisms(t *testing.T) {
	p := EditingPlan{Frames: 120, Captions: []EditingCaption{{StartFrame: 0, EndFrame: 120, Text: "技术解释"}}}
	keys := []SceneKey{{At: 0, X: 90, RotateY: -45, Scale: 80, Opacity: 0, Ease: "none"}, {At: 15, Scale: 100, Opacity: 100, Ease: "power2.out"}, {At: 90, Z: 30, RotateX: 20, Scale: 110, Opacity: 100, Ease: "none"}}
	p.SceneProgram = &SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 120, Background: "#102030", BackdropBlur: 8, FlashFrames: 6,
		Presenter: SceneBox{X: 200, Y: 400, W: 300, H: 300, Radius: 150},
		Layers: []SceneLayer{{Kind: "plate", Color: "#aabbcc", Box: SceneBox{W: 320, H: 125}, End: 100, Keyframes: keys, Shadow: true},
			{Kind: "document", Color: "#102030", Text: "技术", Box: SceneBox{X: 100, Y: 300, W: 200, H: 140}, Delay: 30, Depth: 2}}}}}
	if err := p.SceneProgram.Validate(p); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	compileSceneProgram(&b, p)
	for _, fragment := range []string{"scene-backdrop", "data-has-audio=\"false\"", "scene-000-flash", "<polygon", "rotationY:-45", "rotationX:20", "tl.to(", "drop-shadow", "示意"} {
		if !strings.Contains(b.String(), fragment) {
			t.Fatal("missing compiled mechanism", fragment)
		}
	}
	p.SceneProgram.Scenes[0].Layers[0].Keyframes[1].Ease = "arbitrary-code"
	if p.SceneProgram.Validate(p) == nil {
		t.Fatal("unknown easing accepted")
	}
}

func TestTypedInfographicValidatesAndCompilesSafeSVG(t *testing.T) {
	plan := EditingPlan{Frames: 120, Captions: []EditingCaption{{StartFrame: 0, EndFrame: 120, Text: "芯片 <风险>流向市场"}}}
	graphic := &SceneGraphic{Elements: []SceneGraphicElement{
		{Kind: "rect", X: 40, Y: 80, Width: 300, Height: 220, Color: "#1D6973"},
		{Kind: "text", X: 60, Y: 110, Width: 260, Height: 100, Color: "#FFFFFF", FontSize: 32, Text: "芯片 <风险>"},
		{Kind: "arrow", X: 380, Y: 190, Width: 150, Color: "#E7B85C", StrokeWidth: 12},
		{Kind: "circle", X: 650, Y: 100, Width: 180, Height: 180, Color: "#D58C48"},
	}}
	plan.SceneProgram = &SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 120, Background: "#102030",
		Presenter: SceneBox{W: 720, H: 1280}, Layers: []SceneLayer{{Kind: "infographic", Color: "#102030", Box: SceneBox{X: 30, Y: 300, W: 660, H: 400}, Graphic: graphic}}}}}
	if err := plan.SceneProgram.Validate(plan); err != nil {
		t.Fatal("valid typed infographic rejected:", err)
	}
	var b strings.Builder
	compileSceneProgram(&b, plan)
	for _, fragment := range []string{`viewBox="0 0 1000 1000"`, "<rect", "<ellipse", `marker-end="url(#scene-arrow)"`, "芯片", "&lt;风险&gt;"} {
		if !strings.Contains(b.String(), fragment) {
			t.Fatalf("compiled infographic missing %q", fragment)
		}
	}
	if strings.Contains(b.String(), "<risk>") {
		t.Fatal("caption-bound SVG text was not escaped")
	}

	plan.SceneProgram.Scenes[0].Layers[0].Graphic.Elements[1].Text = "无来源结论"
	if plan.SceneProgram.Validate(plan) == nil {
		t.Fatal("ungrounded infographic text accepted")
	}
	plan.SceneProgram.Scenes[0].Layers[0].Graphic.Elements[1].Text = "芯片 <风险>"
	plan.SceneProgram.Scenes[0].Layers[0].Graphic.Elements[2].Kind = "script"
	if plan.SceneProgram.Validate(plan) == nil {
		t.Fatal("unknown SVG element accepted")
	}
}

func TestDuplicateFullCaptionReturnsActionableInfographicFeedback(t *testing.T) {
	plan := EditingPlan{Frames: 120, Captions: []EditingCaption{
		{StartFrame: 0, EndFrame: 30, Text: "这意味着什么"},
		{StartFrame: 30, EndFrame: 120, Text: "意味着储存行业的变化"},
	}}
	graphic := &SceneGraphic{Elements: []SceneGraphicElement{
		{Kind: "rect", X: 40, Y: 80, Width: 300, Height: 220, Color: "#1D6973"},
		{Kind: "text", X: 60, Y: 110, Width: 260, Height: 100, Color: "#FFFFFF", FontSize: 32, Text: "这意味着什么"},
	}}
	program := SceneProgram{Scenes: []Scene{{StartFrame: 0, EndFrame: 120, Background: "#102030",
		Presenter: SceneBox{W: 720, H: 1280},
		Layers:    []SceneLayer{{Kind: "infographic", Color: "#102030", Box: SceneBox{X: 30, Y: 300, W: 660, H: 400}, Graphic: graphic}}}}}
	err := program.Validate(plan)
	if err == nil {
		t.Fatal("complete caption duplication accepted")
	}
	for _, fragment := range []string{
		"scene 0 layer 0", "text element 1", "duplicates complete overlapping source caption",
		"这意味着什么", "start_frame=0,end_frame=30", "active_text_interval={start_frame:0,end_frame:120}",
		"strict shorter exact substring", "omit the text element", "remove the infographic",
	} {
		if !strings.Contains(err.Error(), fragment) {
			t.Fatalf("validation feedback %q does not identify %q", err, fragment)
		}
	}

	graphic.Elements[1].Text = "意味着"
	if err := program.Validate(plan); err != nil {
		t.Fatalf("strict caption excerpt rejected: %v", err)
	}

	graphic.Elements[1].Text = "无来源标签"
	err = program.Validate(plan)
	if err == nil || !strings.Contains(err.Error(), `text "无来源标签"`) ||
		!strings.Contains(err.Error(), `active_text_interval={start_frame:0,end_frame:120}`) ||
		!strings.Contains(err.Error(), `"start_frame":0`) || !strings.Contains(err.Error(), `"end_frame":30`) ||
		!strings.Contains(err.Error(), `"text":"这意味着什么"`) ||
		!strings.Contains(err.Error(), `"start_frame":30`) || !strings.Contains(err.Error(), `"end_frame":120`) ||
		!strings.Contains(err.Error(), `"text":"意味着储存行业的变化"`) {
		t.Fatalf("ungrounded text feedback omitted the candidate or its caption context: %v", err)
	}
}
