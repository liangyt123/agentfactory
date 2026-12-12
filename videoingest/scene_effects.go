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
	if entry != 0 || len(keys) < 2 || len(keys) > 12 || keys[0].At != 0 {
		return false
	}
	last := -1
	for _, k := range keys {
		if k.At <= last || int64(k.At) > frames || k.X < -1000 || k.X > 1000 || k.Y < -1280 || k.Y > 1280 ||
			k.Z < -400 || k.Z > 400 || k.RotateX < -180 || k.RotateX > 180 || k.RotateY < -180 || k.RotateY > 180 ||
			k.RotateZ < -360 || k.RotateZ > 360 || k.Scale < 10 || k.Scale > 250 || k.Opacity < 0 || k.Opacity > 100 {
			return false
		}
		switch k.Ease {
		case "none", "power2.out", "power2.inOut", "power3.out":
		default:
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

func compileSceneKeys(js *strings.Builder, id string, start int64, keys []SceneKey) {
	if len(keys) == 0 {
		return
	}
	fmt.Fprintf(js, "tl.set('#%s',{%s},%s);", id, scenePose(keys[0]), hfSeconds(start))
	for i, k := range keys[1:] {
		prev := keys[i]
		fmt.Fprintf(js, "tl.to('#%s',{%s,duration:%s,ease:'%s',overwrite:false},%s);", id, scenePose(k),
			hfSeconds(int64(k.At-prev.At)), k.Ease, hfSeconds(start+int64(prev.At)))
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
		fmt.Fprintf(js, "tl.set('#scene-backdrop',{opacity:%d,scale:1.12,filter:'blur(%dpx) brightness(0.48)'},%s);", opacity, s.BackdropBlur, hfSeconds(s.StartFrame))
	}
}

func compileSceneFlash(b, js *strings.Builder, i int, s Scene) {
	if s.FlashFrames == 0 {
		return
	}
	id := fmt.Sprintf("scene-%03d-flash", i)
	fmt.Fprintf(b, "<div id=\"%s\" class=\"clip\" style=\"left:0;top:0;width:720px;height:1280px;background:linear-gradient(110deg,transparent,#fff9,transparent);z-index:85\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"31\" data-layout-allow-overlap=\"true\"></div>", id, hfSeconds(s.StartFrame), hfSeconds(int64(s.FlashFrames)))
	fmt.Fprintf(js, "tl.fromTo('#%s',{x:-720,opacity:0.65},{x:720,opacity:0.1,duration:%s,ease:'none',immediateRender:false},%s);", id, hfSeconds(int64(s.FlashFrames)), hfSeconds(s.StartFrame))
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
	default:
		fmt.Fprintf(b, "color:%s;font-size:36px;font-weight:700;text-align:center;overflow-wrap:anywhere\">%s</div></div>", l.Color, html.EscapeString(l.Text))
	}
}
