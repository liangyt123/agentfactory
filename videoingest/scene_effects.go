package videoingest

import (
	"fmt"
	"html"
	"strings"
)

// SceneKey is an absolute pose at a layer-relative frame. The trusted
// compiler interpolates poses on the existing HyperFrames timeline. No
// executable text, paths or CSS expressions are accepted from the planner.
type SceneKey struct {
	At      int    `json:"at"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Z       int    `json:"z"`
	RotateX int    `json:"rotate_x"`
	RotateY int    `json:"rotate_y"`
	RotateZ int    `json:"rotate_z"`
	Scale   int    `json:"scale_percent"`
	Opacity int    `json:"opacity_percent"`
	Ease    string `json:"ease"`
}

const sceneLayerEntryEase = "power2.out"

type sceneLayerPlayback struct {
	start, end, entry      int64
	fromX, fromY, rotation int
}

func playbackForLayer(s Scene, l SceneLayer) sceneLayerPlayback {
	return sceneLayerPlayback{
		start: s.StartFrame + int64(l.Delay), end: s.StartFrame + sceneLayerEnd(l, s.EndFrame-s.StartFrame),
		entry: int64(l.Box.Entry), fromX: l.MoveX, fromY: l.MoveY, rotation: l.Box.Rotation,
	}
}

func sceneLayerEnd(l SceneLayer, n int64) int64 {
	if l.End == 0 {
		return n
	}
	return int64(l.End)
}

func validSceneKeys(keys []SceneKey, frames int64, entry int) bool {
	if len(keys) == 0 {
		return true
	}
	limits := SceneGeometryContract().Keyframes
	if (limits.EntryFramesMustBe0 && entry != 0) || len(keys) < limits.MinCount || len(keys) > limits.MaxCount || keys[0].At != limits.FirstFrame {
		return false
	}
	last := -1
	for _, k := range keys {
		if k.At <= last || int64(k.At) > frames || k.X < -limits.MaxX || k.X > limits.MaxX || k.Y < -limits.MaxY || k.Y > limits.MaxY ||
			k.Z < -limits.MaxZ || k.Z > limits.MaxZ || k.RotateX < -limits.MaxRotateX || k.RotateX > limits.MaxRotateX ||
			k.RotateY < -limits.MaxRotateY || k.RotateY > limits.MaxRotateY || k.RotateZ < -limits.MaxRotateZ || k.RotateZ > limits.MaxRotateZ ||
			k.Scale < limits.MinScalePercent || k.Scale > limits.MaxScalePercent || k.Opacity < limits.MinOpacityPercent || k.Opacity > limits.MaxOpacityPercent {
			return false
		}
		allowedEase := false
		for _, ease := range limits.AllowedEase {
			if k.Ease == ease {
				allowedEase = true
				break
			}
		}
		if !allowedEase {
			return false
		}
		last = k.At
	}
	return true
}

func scenePose(k SceneKey) string {
	return fmt.Sprintf("x:%d,y:%d,z:%d,rotationX:%d,rotationY:%d,rotationZ:%d,scale:%.2f,opacity:%.2f,transformPerspective:800",
		k.X, k.Y, k.Z, k.RotateX, k.RotateY, k.RotateZ, float64(k.Scale)/100, float64(k.Opacity)/100)
}

// Floor authored GSAP positions to avoid firing one frame late after
// rounding. This does not change media durations or advance by a frame.
func gsapFrameTime(frame int64) string {
	micros := frame * 1_000_000 / 30
	return fmt.Sprintf("%d.%06d", micros/1_000_000, micros%1_000_000)
}

func compileSceneKeys(js *strings.Builder, id string, start int64, keys []SceneKey) {
	if len(keys) == 0 {
		return
	}
	fmt.Fprintf(js, "tl.set('#%s',{%s},%s);", id, scenePose(keys[0]), gsapFrameTime(start))
	for i, k := range keys[1:] {
		prev := keys[i]
		fmt.Fprintf(js, "tl.to('#%s',{%s,duration:%s,ease:'%s',overwrite:false},%s);", id, scenePose(k),
			hfSeconds(int64(k.At-prev.At)), k.Ease, gsapFrameTime(start+int64(prev.At)))
	}
}

func compileSceneBackdrop(b, js *strings.Builder, p EditingPlan) {
	needed := false
	for _, s := range p.SceneProgram.Scenes {
		needed = needed || s.BackdropBlur > 0
	}
	if !needed {
		return
	}
	// A single muted copy of the same continuous source, not a second
	// speech track. Its clock is the composition clock.
	fmt.Fprintf(b, "<video id=\"scene-backdrop\" class=\"clip\" src=\"assets/presenter.mp4\" muted playsinline data-has-audio=\"false\" data-volume=\"0\" data-start=\"0\" data-duration=\"%s\" data-track-index=\"30\" data-layout-allow-overlap=\"true\" style=\"left:0;top:0;width:720px;height:1280px;object-fit:cover;z-index:0;opacity:0\"></video>", hfSeconds(p.Frames))
	for _, s := range p.SceneProgram.Scenes {
		opacity := 0
		if s.BackdropBlur > 0 {
			opacity = 1
		}
		fmt.Fprintf(js, "tl.set('#scene-backdrop',{opacity:%d,scale:1.12,filter:'blur(%dpx) brightness(0.48)'},%s);", opacity, s.BackdropBlur, gsapFrameTime(s.StartFrame))
	}
}

func compileSceneFlash(b, js *strings.Builder, i int, s Scene) {
	if s.FlashFrames == 0 {
		return
	}
	id := fmt.Sprintf("scene-%03d-flash", i)
	fmt.Fprintf(b, "<div id=\"%s\" class=\"clip\" style=\"left:0;top:0;width:720px;height:1280px;background:linear-gradient(110deg,transparent,#fff9,transparent);z-index:85\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"31\" data-layout-allow-overlap=\"true\"></div>", id, hfSeconds(s.StartFrame), hfSeconds(int64(s.FlashFrames)))
	fmt.Fprintf(js, "tl.fromTo('#%s',{x:-720,opacity:0.65},{x:720,opacity:0.1,duration:%s,ease:'none',immediateRender:false},%s);", id, hfSeconds(int64(s.FlashFrames)), gsapFrameTime(s.StartFrame))
}

func compileSceneLayerBody(b *strings.Builder, l SceneLayer) {
	if l.Shadow {
		b.WriteString("filter:drop-shadow(0 12px 8px #0009);")
	}
	switch l.Kind {
	case "shape":
		fmt.Fprintf(b, "background:%s\"></div></div>", l.Color)
	case "beam":
		fmt.Fprintf(b, "background:linear-gradient(110deg,transparent,%s,transparent);filter:blur(2px)\"></div></div>", l.Color)
	case "plate":
		// Generic isometric plate, not a vendor or technical design.
		fmt.Fprintf(b, "\"><svg viewBox=\"0 0 320 125\" width=\"100%%\" height=\"100%%\"><polygon points=\"4,62 218,9 316,51 102,104\" fill=\"%s\" stroke=\"#b4cdd3\"/><polygon points=\"4,62 102,104 102,117 4,75\" fill=\"#263e42\"/><polygon points=\"102,104 316,51 316,64 102,117\" fill=\"#263a49\"/></svg><small style=\"position:absolute;right:2px;bottom:0;color:white;background:#101722;font-size:20px\">示意图</small></div></div>", l.Color)
	case "document":
		fmt.Fprintf(b, "background:#f1f5f9;color:%s;padding:16px;box-sizing:border-box;font-size:28px;font-weight:700;border:2px solid #9ca3af;overflow:hidden\"><div>%s</div><div style=\"height:4px;background:#9ca3af;margin-top:12px\"></div><div style=\"height:4px;background:#cbd5e1;margin-top:10px;width:70%%\"></div><small style=\"font-size:20px\">示意</small></div></div>", l.Color, html.EscapeString(l.Text))
	case "image":
		fmt.Fprintf(b, "overflow:hidden\"><img src=\"assets/%s\" style=\"width:100%%;height:100%%;object-fit:cover\" alt=\"示意图\"><small style=\"position:absolute;bottom:2px;right:4px;background:#101722;color:white\">示意图</small></div></div>", editingAssetFilename(l.Asset-1))
	case "infographic":
		viewport := "0 0 1000 1000"
		if l.AssetRole == "subject-evidence" {
			viewport = "90 230 820 570"
		}
		fmt.Fprintf(b, `overflow:hidden"><svg viewBox="%s" width="100%%" height="100%%" role="img"><defs><marker id="scene-arrow" markerWidth="12" markerHeight="12" refX="10" refY="6" orient="auto"><path d="M0,0 L12,6 L0,12 z" fill="context-stroke"/></marker></defs>`, viewport)
		for _, e := range l.Graphic.Elements {
			stroke := "none"
			if e.Stroke != "" {
				stroke = e.Stroke
			}
			switch e.Kind {
			case "rect":
				fmt.Fprintf(b, "<rect x=\"%d\" y=\"%d\" width=\"%d\" height=\"%d\" fill=\"%s\" stroke=\"%s\" stroke-width=\"%d\" rx=\"18\"/>", e.X, e.Y, e.Width, e.Height, e.Color, stroke, e.StrokeWidth)
			case "circle":
				fmt.Fprintf(b, "<ellipse cx=\"%d\" cy=\"%d\" rx=\"%d\" ry=\"%d\" fill=\"%s\" stroke=\"%s\" stroke-width=\"%d\"/>", e.X+e.Width/2, e.Y+e.Height/2, e.Width/2, e.Height/2, e.Color, stroke, e.StrokeWidth)
			case "line", "arrow":
				marker := ""
				if e.Kind == "arrow" {
					marker = " marker-end=\"url(#scene-arrow)\""
				}
				fmt.Fprintf(b, "<line x1=\"%d\" y1=\"%d\" x2=\"%d\" y2=\"%d\" stroke=\"%s\" stroke-width=\"%d\" stroke-linecap=\"round\"%s/>", e.X, e.Y, e.X+e.Width, e.Y+e.Height, e.Color, e.StrokeWidth, marker)
			case "text":
				fmt.Fprintf(b, "<text x=\"%d\" y=\"%d\" text-anchor=\"middle\" dominant-baseline=\"middle\" fill=\"%s\" font-size=\"%d\" font-weight=\"700\" font-family=\"AFCaption,sans-serif\">%s</text>", e.X+e.Width/2, e.Y+e.Height/2, e.Color, e.FontSize, html.EscapeString(e.Text))
			}
		}
		b.WriteString("</svg>")
		if l.AssetRole == "subject-evidence" {
			b.WriteString(`<small style="position:absolute;right:4px;bottom:0;color:white;background:#101722;font-size:20px">示意图</small>`)
		}
		b.WriteString("</div></div>")
	default:
		fmt.Fprintf(b, "color:%s;font-size:36px;font-weight:700;text-align:center;overflow-wrap:anywhere\">%s</div></div>", l.Color, html.EscapeString(l.Text))
	}
}
