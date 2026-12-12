package videoingest

import (
	"errors"
	"fmt"
	"html"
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
	StartFrame int64        `json:"start_frame"`
	EndFrame   int64        `json:"end_frame"`
	Presenter  SceneBox     `json:"presenter"`
	Background string       `json:"background"`
	Layers     []SceneLayer `json:"layers"`
}

type SceneBox struct {
	X         int `json:"x"`
	Y         int `json:"y"`
	W         int `json:"width"`
	H         int `json:"height"`
	Radius    int `json:"radius"`
	Rotation  int `json:"entry_rotation"`
	Entry     int `json:"entry_frames"`
}

type SceneLayer struct {
	Kind  string   `json:"kind"`
	Box   SceneBox `json:"box"`
	Color string   `json:"color"`
	Text  string   `json:"text"`
	Delay int      `json:"delay_frames"`
	MoveX int      `json:"entry_x"`
	MoveY int      `json:"entry_y"`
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
			!sceneColor.MatchString(s.Background) || !validSceneBox(s.Presenter, 1280, n) || len(s.Layers) > 6 {
			return errors.New("invalid scene interval, geometry or background")
		}
		for _, l := range s.Layers {
			if l.Delay < 0 || int64(l.Delay) >= n || !validSceneBox(l.Box, 1000, n-int64(l.Delay)) ||
				!sceneColor.MatchString(l.Color) || l.MoveX < -720 || l.MoveX > 720 || l.MoveY < -1000 || l.MoveY > 1000 {
				return errors.New("invalid scene layer")
			}
			switch l.Kind {
			case "shape":
				if l.Text != "" {
					return errors.New("shape cannot contain text")
				}
			case "text":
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
	for i, s := range p.SceneProgram.Scenes {
		t, d := hfSeconds(s.StartFrame), hfSeconds(s.EndFrame-s.StartFrame)
		box := s.Presenter
		fmt.Fprintf(&js, "tl.set('#root',{backgroundColor:'%s'},%s);tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,rotation:0,scale:1},%s);",
			s.Background, t, box.X, box.Y, box.W, box.H, box.Radius, t)
		if box.Entry > 0 {
			fmt.Fprintf(&js, "tl.fromTo('#presenter-wrap',{rotation:%d,scale:0.8},{rotation:0,scale:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
				box.Rotation, hfSeconds(int64(box.Entry)), t)
		}
		_ = d
		for j, l := range s.Layers {
			id := fmt.Sprintf("scene-%03d-layer-%02d", i, j)
			start := s.StartFrame + int64(l.Delay)
			box := l.Box
			fmt.Fprintf(b, "<div id=\"%s\" class=\"clip\" style=\"left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:2\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"%d\" data-layout-allow-overlap=\"true\"><div id=\"%s-inner\" style=\"width:100%%;height:100%%;border-radius:%dpx;",
				id, box.X, box.Y, box.W, box.H, hfSeconds(start), hfSeconds(s.EndFrame-start), j+5, id, box.Radius)
			if l.Kind == "shape" {
				fmt.Fprintf(b, "background:%s\"></div></div>", l.Color)
			} else {
				fmt.Fprintf(b, "color:%s;font-size:36px;font-weight:700;text-align:center;overflow-wrap:anywhere\">%s</div></div>", l.Color, html.EscapeString(l.Text))
			}
			if box.Entry > 0 {
				fmt.Fprintf(&js, "tl.fromTo('#%s-inner',{x:%d,y:%d,rotation:%d,opacity:0},{x:0,y:0,rotation:0,opacity:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
					id, l.MoveX, l.MoveY, box.Rotation, hfSeconds(int64(box.Entry)), hfSeconds(start))
			}
		}
	}
	fmt.Fprintf(b, "<script src=\"assets/gsap.min.js\"></script><script>window.__timelines=window.__timelines||{};%swindow.__timelines.root=tl;</script>", js.String())
}
