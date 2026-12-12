package videoingest

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// SceneProgram is a task-local declarative composition, not an admitted skill.
// It allows new arrangements of bounded primitives without executing model code.
type SceneProgram struct {
	Scenes []Scene `json:"scenes"`
}

type Scene struct {
	StartFrame      int64        `json:"start_frame"`
	EndFrame        int64        `json:"end_frame"`
	Presenter       SceneBox     `json:"presenter"`
	Background      string       `json:"background"`
	Layers          []SceneLayer `json:"layers"`
	BackdropBlur    int          `json:"backdrop_blur,omitempty"`
	FlashFrames     int          `json:"flash_frames,omitempty"`
	PresenterMotion []SceneKey   `json:"presenter_motion,omitempty"`
}

type SceneBox struct {
	X        int `json:"x"`
	Y        int `json:"y"`
	W        int `json:"width"`
	H        int `json:"height"`
	Radius   int `json:"radius"`
	Rotation int `json:"entry_rotation"`
	Entry    int `json:"entry_frames"`
}

type SceneLayer struct {
	Kind      string     `json:"kind"`
	Box       SceneBox   `json:"box"`
	Color     string     `json:"color"`
	Text      string     `json:"text"`
	Delay     int        `json:"delay_frames"`
	MoveX     int        `json:"entry_x"`
	MoveY     int        `json:"entry_y"`
	End       int        `json:"end_offset,omitempty"`
	Depth     int        `json:"depth,omitempty"`
	Shadow    bool       `json:"shadow,omitempty"`
	Asset     int        `json:"asset_index,omitempty"`
	Keyframes []SceneKey `json:"keyframes,omitempty"`
}

var sceneColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func validSceneBox(b SceneBox, height int, frames int64) bool {
	return b.X >= 0 && b.Y >= 0 && b.W >= 20 && b.H >= 20 &&
		b.W <= 720 && b.H <= height && b.X <= 720-b.W && b.Y <= height-b.H &&
		b.Radius >= 0 && b.Radius <= min(b.W, b.H)/2 &&
		b.Rotation >= -180 && b.Rotation <= 180 && b.Entry >= 0 &&
		b.Entry <= 30 && int64(b.Entry) < frames
}

func (p SceneProgram) Validate(plan EditingPlan) error {
	if len(p.Scenes) == 0 || len(p.Scenes) > 300 {
		return errors.New("invalid scene coverage")
	}
	var end int64
	for _, s := range p.Scenes {
		n := s.EndFrame - s.StartFrame
		if s.StartFrame != end || n <= 0 || n > 900 || s.EndFrame > plan.Frames ||
			!sceneColor.MatchString(s.Background) || !validSceneBox(s.Presenter, 1280, n) || len(s.Layers) > 12 ||
			s.BackdropBlur < 0 || s.BackdropBlur > 24 || s.FlashFrames < 0 || s.FlashFrames > 12 || int64(s.FlashFrames) >= n ||
			!validSceneKeys(s.PresenterMotion, n, s.Presenter.Entry) {
			return errors.New("invalid scene interval, geometry or background")
		}
		for _, l := range s.Layers {
			endOffset := sceneLayerEnd(l, n)
			if l.Delay < 0 || int64(l.Delay) >= n || endOffset <= int64(l.Delay) || endOffset > n ||
				!validSceneBox(l.Box, 1000, endOffset-int64(l.Delay)) || !validSceneKeys(l.Keyframes, endOffset-int64(l.Delay), l.Box.Entry) ||
				l.Depth < -15 || l.Depth > 30 ||
				!sceneColor.MatchString(l.Color) || l.MoveX < -720 || l.MoveX > 720 || l.MoveY < -1000 || l.MoveY > 1000 {
				return errors.New("invalid scene layer")
			}
			if l.Kind != "image" && l.Asset != 0 {
				return errors.New("asset index only valid for image layer")
			}
			switch l.Kind {
			case "shape", "plate", "beam":
				if l.Text != "" {
					return errors.New("shape cannot contain text")
				}
			case "image":
				if l.Text != "" || l.Asset < 1 || l.Asset > len(plan.Assets) {
					return errors.New("image must reference a staged source-bound asset")
				}
				a := plan.Assets[l.Asset-1]
				if s.StartFrame+int64(l.Delay) < a.Start || s.StartFrame+endOffset > a.End {
					return errors.New("image layer outside its approved placement interval")
				}
			case "text", "document":
				if !utf8.ValidString(l.Text) || strings.TrimSpace(l.Text) == "" || utf8.RuneCountInString(l.Text) > 28 ||
					strings.ContainsAny(l.Text, "\r\n") {
					return errors.New("invalid scene layer text")
				}
				found := false
				for _, c := range plan.Captions {
					if c.StartFrame < s.EndFrame && c.EndFrame > s.StartFrame && strings.Contains(c.Text, l.Text) {
						found = true
						break
					}
				}
				if !found {
					return errors.New("scene text must quote overlapping source captions")
				}
			default:
				return errors.New("unknown scene primitive")
			}
		}
		end = s.EndFrame
	}
	if end != plan.Frames {
		return errors.New("scene program must cover complete timeline")
	}
	return nil
}

// Keep a continuous presenter and its audio. Animate its containing box and
// independent timed foreground objects; the renderer owns the timeline clock.
func compileSceneProgram(b *strings.Builder, p EditingPlan) {
	var js strings.Builder
	js.WriteString("const tl=gsap.timeline({paused:true});")
	compileSceneBackdrop(b, &js, p)
	for i, s := range p.SceneProgram.Scenes {
		t := hfSeconds(s.StartFrame)
		box := s.Presenter
		fmt.Fprintf(&js, "tl.set('#root',{backgroundColor:'%s'},%s);tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,x:0,y:0,z:0,rotationX:0,rotationY:0,rotation:0,scale:1,opacity:1},%s);",
			s.Background, t, box.X, box.Y, box.W, box.H, box.Radius, t)
		if box.Entry > 0 {
			fmt.Fprintf(&js, "tl.fromTo('#presenter-wrap',{rotation:%d,scale:0.8},{rotation:0,scale:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
				box.Rotation, hfSeconds(int64(box.Entry)), t)
		}
		compileSceneKeys(&js, "presenter-wrap", s.StartFrame, s.PresenterMotion)
		compileSceneFlash(b, &js, i, s)
		for j, l := range s.Layers {
			id := fmt.Sprintf("scene-%03d-layer-%02d", i, j)
			start := s.StartFrame + int64(l.Delay)
			box := l.Box
			end := s.StartFrame + sceneLayerEnd(l, s.EndFrame-s.StartFrame)
			fmt.Fprintf(b, "<div id=\"%s\" class=\"clip\" style=\"left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:%d;perspective:800px\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"%d\" data-layout-allow-overlap=\"true\"><div id=\"%s-inner\" style=\"width:100%%;height:100%%;border-radius:%dpx;transform-origin:center;transform-style:preserve-3d;",
				id, box.X, box.Y, box.W, box.H, 20+l.Depth, hfSeconds(start), hfSeconds(end-start), j+5, id, box.Radius)
			compileSceneLayerBody(b, l)
			if box.Entry > 0 {
				fmt.Fprintf(&js, "tl.fromTo('#%s-inner',{x:%d,y:%d,rotation:%d,opacity:0},{x:0,y:0,rotation:0,opacity:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
					id, l.MoveX, l.MoveY, box.Rotation, hfSeconds(int64(box.Entry)), hfSeconds(start))
			}
			compileSceneKeys(&js, id+"-inner", start, l.Keyframes)
		}
	}
	fmt.Fprintf(b, "<script src=\"assets/gsap.min.js\"></script><script>window.__timelines=window.__timelines||{};%swindow.__timelines.root=tl;</script>", js.String())
}
