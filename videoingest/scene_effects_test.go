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
