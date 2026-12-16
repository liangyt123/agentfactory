package videoingest

import (
	"fmt"
	"strings"
)

type PresenterContinuity struct {
	Frames int      `json:"frames"`
	From   SceneBox `json:"from"`
}

func FullScenePresenter() SceneBox {
	l := SceneGeometryContract()
	return SceneBox{W: l.CanvasWidth, H: l.CanvasHeight}
}
func circularScenePresenter(b SceneBox) bool {
	return b.W >= 420 && b.W == b.H && b.Radius == b.W/2 && b.Entry == 0 && b.Rotation == 0
}
func presenterContinuityValid(s Scene, previous *Scene) bool {
	// Each transition refers to the preceding compiled endpoint, never a
	// second clip; forbids pose overlap and alternate blurred presenter.
	c := s.PresenterContinuity
	if c == nil {
		return true
	}
	if previous == nil || c.Frames < 4 || c.Frames > 12 || int64(c.Frames) >= s.EndFrame-s.StartFrame ||
		c.From != previous.Presenter || previous.BackdropBlur != 0 || s.BackdropBlur != 0 ||
		len(previous.PresenterMotion) != 0 || len(s.PresenterMotion) != 0 || s.Presenter.Entry != 0 || c.From.Entry != 0 || s.FlashFrames != 0 {
		return false
	}
	full := FullScenePresenter()
	return c.From == full && circularScenePresenter(s.Presenter) || s.Presenter == full && circularScenePresenter(c.From)
}

// A square inset shows the entire target picture inside its inscribed square
// rather than assuming a face location or cropping an unknown forehead/chin.
// Animate the same owned video and mask, never crossfade two people.
func compilePresenterFit(js *strings.Builder, b SceneBox, t string) {
	if circularScenePresenter(b) {
		fmt.Fprintf(js, "tl.set('#presenter-wrap',{backgroundColor:'#243344'},%s);", t)
		fmt.Fprintf(js, "tl.set('#presenter',{left:'15%%',top:'15%%',width:'70%%',height:'70%%',objectFit:'contain'},%s);", t)
	} else {
		fmt.Fprintf(js, "tl.set('#presenter-wrap',{backgroundColor:'transparent'},%s);", t)
		fmt.Fprintf(js, "tl.set('#presenter',{left:'0%%',top:'0%%',width:'100%%',height:'100%%',objectFit:'cover'},%s);", t)
	}
}
func compilePresenterContinuity(js *strings.Builder, s Scene) {
	c := s.PresenterContinuity
	t := gsapFrameTime(s.StartFrame)
	if c == nil {
		compilePresenterFit(js, s.Presenter, t)
		return
	}
	// Bake a short, deterministic smoothstep onto the exact frame clock.
	// HyperFrames disallows layout-property tweens (subframe seek and snapping).
	// The bounded frame table has no model-authored code or timing.
	for i := 0; i <= c.Frames; i++ {
		x := float64(i) / float64(c.Frames)
		x = x * x * (3 - 2*x)
		f := func(a, b int) float64 { return float64(a) + (float64(b-a) * x) }
		t := gsapFrameTime(s.StartFrame + int64(i))
		fc := x
		if circularScenePresenter(c.From) {
			fc = 1 - x
		}
		fmt.Fprintf(js, "tl.set('#presenter-wrap',{backgroundColor:'rgba(36,51,68,%.4f)'},%s);", fc, t)
		fmt.Fprintf(js, "tl.set('#presenter-wrap',{left:%.4f,top:%.4f,width:%.4f,height:%.4f,borderRadius:%.4f,x:0,y:0,z:0,rotationX:0,rotationY:0,rotation:0,scale:1,opacity:1},%s);", f(c.From.X, s.Presenter.X), f(c.From.Y, s.Presenter.Y), f(c.From.W, s.Presenter.W), f(c.From.H, s.Presenter.H), f(c.From.Radius, s.Presenter.Radius), t)
		inset := 0.0
		// Endpoint is exactly the same 15% letter-safe inset as a static circle.
		if circularScenePresenter(c.From) {
			inset = 15 * (1 - x)
		} else {
			inset = 15 * x
		}
		fmt.Fprintf(js, "tl.set('#presenter',{left:'%.4f%%',top:'%.4f%%',width:'%.4f%%',height:'%.4f%%',objectFit:'contain'},%s);", inset, inset, 100-2*inset, 100-2*inset, t)
	}
}
