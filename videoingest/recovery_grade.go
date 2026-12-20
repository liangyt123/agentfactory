package videoingest

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
)

// PresenterGrade is a bounded track in the original normalized 180x320
// camera, not the subsequently zoomed picture. Lighting corrections never
// replace the playing video, its scene geometry, the caption track or audio.
type PresenterGrade struct {
	SourceSHA string              `json:"source_sha256"`
	Start     int64               `json:"start_frame"`
	End       int64               `json:"end_frame_exclusive"`
	Reviewed  int64               `json:"reviewed_source_frame"`
	Forehead  gradeRegion         `json:"forehead"`
	Cheek     gradeRegion         `json:"cheek"`
	Backdrop  gradeRegion         `json:"warm_backdrop"`
	Keys      []PresenterGradeKey `json:"source_translation"`
}

// Camera coordinates are normalized to 180×320. Values are center x/y and radius x/y.
type gradeRegion [4]int

type PresenterGradeKey struct {
	Frame int64 `json:"frame"`
	DX    int   `json:"dx"`
	DY    int   `json:"dy"`
}

func (g PresenterGrade) Validate() error {
	if len(g.SourceSHA) != 64 || strings.Trim(g.SourceSHA, "0123456789abcdef") != "" ||
		g.Start < 1 || g.End-g.Start < 22 || g.End-g.Start > 200 || g.Reviewed < g.Start || g.Reviewed >= g.End ||
		len(g.Keys) != int(g.End-g.Start) || !g.Forehead.valid(22, 22, 13, 10) || !g.Cheek.valid(22, 22, 13, 10) || !g.Backdrop.valid(42, 40, 0, 0) {
		return errors.New("invalid bounded local exposure track")
	}
	for i, k := range g.Keys {
		if k.Frame != g.Start+int64(i) || magnitude(k.DX) > 13 || magnitude(k.DY) > 10 ||
			i > 0 && (magnitude(k.DX-g.Keys[i-1].DX) > 2 || magnitude(k.DY-g.Keys[i-1].DY) > 2) {
			return errors.New("local exposure track is out of order, unsafe or flickering")
		}
	}
	return nil
}

func magnitude(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (r gradeRegion) valid(maxW, maxH, dx, dy int) bool {
	return r[2] >= 4 && r[2] <= maxW && r[3] >= 4 && r[3] <= maxH && r[0]-r[2]-dx >= 0 && r[0]+r[2]+dx <= 180 && r[1]-r[3]-dy >= 0 && r[1]+r[3]+dy <= 320
}

func (g PresenterGrade) validateFor(p EditingPlan) error {
	if g.SourceSHA != p.SourceSHA256 || p.SceneProgram == nil {
		return errors.New("local grade must bind the same source and native presenter track")
	}
	for _, r := range p.RhetoricalPresentation {
		if r.PresenterOnly && g.Start >= r.Exclusion && g.End <= r.Exit {
			return g.Validate()
		}
	}
	return errors.New("local grade cannot extend outside the witnessed presenter-only action")
}

func PresenterGradeBlend(g PresenterGrade, n int64) float64 {
	if n < g.Start || n >= g.End {
		return 0
	}
	return float64(min(int64(8), min(n-g.Start, g.End-n))) / 8
}

func gradeEllipse(x, y, cx, cy, rx, ry float64) float64 {
	r := math.Sqrt(math.Pow((x-cx)/rx, 2) + math.Pow((y-cy)/ry, 2))
	t := min(1., max(0., (1-r)/.45))
	return t * t * (3 - 2*t)
}

// PresenterGradeWeights is also used to predict the regions in the rendered
// raster. Returned weights refer to the unzoomed source camera.
func (g PresenterGrade) weights(x, y float64, k PresenterGradeKey) (skin, red float64) {
	value := func(r gradeRegion, dx, dy int) float64 {
		return gradeEllipse(x-float64(dx), y-float64(dy), float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3]))
	}
	return max(value(g.Forehead, k.DX, k.DY), .67*value(g.Cheek, k.DX, k.DY)), value(g.Backdrop, 0, 0)
}

// PresenterGradeValue follows the same small sRGB curve as the browser.
func PresenterGradeValue(v float64) float64 {
	x := v / 255
	table := [5]float64{0, .25, .5, .71, .93}
	i := min(3, int(x*4))
	f := x*4 - float64(i)
	return 255 * ((1-f)*table[i] + f*table[i+1])
}

func (g PresenterGrade) gradePNG(red bool) (encoded string, region [4]int, err error) {
	a, cheek := g.Forehead, g.Cheek
	if red {
		a, cheek = g.Backdrop, g.Backdrop
	}
	x, y := min(a[0]-a[2], cheek[0]-cheek[2]), min(a[1]-a[3], cheek[1]-cheek[3])
	w, h := max(a[0]+a[2], cheek[0]+cheek[2])-x+1, max(a[1]+a[3], cheek[1]+cheek[3])-y+1
	region = [4]int{x, y, w, h}
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			s, r := g.weights(float64(x+i), float64(y+j), PresenterGradeKey{})
			if red {
				s = r
			}
			m.SetNRGBA(i, j, color.NRGBA{255, 255, 255, uint8(math.Round(s * 255))})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		return "", region, err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), region, nil
}

// CompilePresenterGrade adds a single 0×0 SVG filter on the existing video
// element. Its embedded opacity-only masks are host-generated, never model
// markup. Separate channels keep the backdrop warm without dimming the room.
func CompilePresenterGrade(p PresenterGrade) (markup, timeline string, err error) {
	if err = p.Validate(); err != nil {
		return
	}
	skin, sr, e := p.gradePNG(false)
	if e != nil {
		return "", "", e
	}
	red, rr, e := p.gradePNG(true)
	if e != nil {
		return "", "", e
	}
	var b, j strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="0" height="0" aria-hidden="true" style="position:absolute;width:0;height:0"><defs><filter id="presenter-local-grade" x="0" y="0" width="1" height="1" primitiveUnits="objectBoundingBox" color-interpolation-filters="sRGB">
<feComponentTransfer in="SourceGraphic" result="glare"><feFuncR type="table" tableValues="0 .25 .50 .71 .93"/><feFuncG type="table" tableValues="0 .25 .50 .71 .93"/><feFuncB type="table" tableValues="0 .25 .50 .71 .93"/></feComponentTransfer>
<feImage id="grade-skin-mask" href="%s" x="%.8f" y="%.8f" width="%.8f" height="%.8f" preserveAspectRatio="none" result="skinMask"/>
<feComponentTransfer in="skinMask" result="skinAlpha"><feFuncA id="grade-skin-amount" type="linear" slope="0"/></feComponentTransfer>
<feComposite in="glare" in2="skinAlpha" operator="in" result="localSkin"/><feComposite in="localSkin" in2="SourceGraphic" operator="over" result="newSkin"/>
<feColorMatrix in="SourceGraphic" type="matrix" values=".91 0 0 0 0  0 1 0 0 0  0 0 1 0 0  0 0 0 1 0" result="redReduced"/>
<feImage href="%s" x="%.8f" y="%.8f" width="%.8f" height="%.8f" preserveAspectRatio="none" result="redMask"/>
<feComponentTransfer in="redMask" result="redAlpha"><feFuncA id="grade-red-amount" type="linear" slope="0"/></feComponentTransfer>
<feComposite in="redReduced" in2="redAlpha" operator="in" result="localRed"/><feComposite in="localRed" in2="newSkin" operator="over"/>
</filter></defs></svg>`, skin, float64(sr[0])/180, float64(sr[1])/320, float64(sr[2])/180, float64(sr[3])/320,
		red, float64(rr[0])/180, float64(rr[1])/320, float64(rr[2])/180, float64(rr[3])/320)
	fmt.Fprintf(&j, `tl.set('#presenter',{filter:'url(#presenter-local-grade)'},%s);tl.set('#presenter',{filter:'none'},%s);`, gsapFrameTime(p.Start), gsapFrameTime(p.End))
	for i, k := range p.Keys {
		fade := PresenterGradeBlend(p, k.Frame)
		if i == 0 || fade != PresenterGradeBlend(p, k.Frame-1) {
			fmt.Fprintf(&j, `tl.set('#grade-skin-amount,#grade-red-amount',{attr:{slope:%.6f}},%s);`, fade, gsapFrameTime(k.Frame))
		}
		if i == 0 || k.DX != p.Keys[i-1].DX || k.DY != p.Keys[i-1].DY {
			fmt.Fprintf(&j, `tl.set('#grade-skin-mask',{attr:{x:%.8f,y:%.8f}},%s);`, float64(sr[0]+k.DX)/180, float64(sr[1]+k.DY)/320, gsapFrameTime(k.Frame))
		}
	}
	return b.String(), j.String(), nil
}
