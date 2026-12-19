package videoingest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
)

const nativeRouteSchema = "agentfactory.native-route/v1"

var nativeRouteSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NativeRouteSpec is an explicitly reviewed transcription of evidenced visual
// roles, not OCR or a generator of new claims. Both original illustrations
// remain pinned in the asset ledger and are not displayed as flat cards.
type NativeRouteSpec struct {
	Schema     string           `json:"schema" yaml:"schema"`
	Roughcut   string           `json:"roughcut_sha256" yaml:"roughcut_sha256"`
	Family     string           `json:"family" yaml:"family"`
	Before     NativeRouteLabel `json:"before" yaml:"before"`
	After      NativeRouteLabel `json:"after" yaml:"after"`
	Inputs     [2]string        `json:"common_inputs" yaml:"common_inputs"`
	Section    string           `json:"section" yaml:"section"`
	Disclaimer string           `json:"disclaimer" yaml:"disclaimer"`
}

type NativeRouteLabel struct {
	ImageSHA string `json:"source_illustration_sha256" yaml:"source_illustration_sha256"`
	Heading  string `json:"heading" yaml:"heading"`
	Focus    string `json:"focus" yaml:"focus"`
	Note     string `json:"note" yaml:"note"`
}

type NativeRouteDiagram struct {
	Spec    NativeRouteSpec       `json:"spec"`
	Start   int64                 `json:"start_frame"`
	Switch  int64                 `json:"switch_frame"`
	End     int64                 `json:"end_exclusive"`
	Entry   int64                 `json:"route_entry_frames"`
	Palette templaterules.Palette `json:"palette"`
}

func (s NativeRouteSpec) Validate() error {
	okText := func(x string, n int) bool { return evidenceText(x, n) && !strings.ContainsAny(x, "<>&") }
	if s.Schema != nativeRouteSchema || !nativeRouteSHA.MatchString(s.Roughcut) ||
		!evidenceText(s.Family, 48) || !okText(s.Section, 12) || !okText(s.Disclaimer, 28) ||
		s.Inputs[0] == s.Inputs[1] || !okText(s.Inputs[0], 8) || !okText(s.Inputs[1], 8) ||
		s.Before.ImageSHA == s.After.ImageSHA || s.Before.Heading == s.After.Heading || s.Before.Focus == s.After.Focus {
		return errors.New("invalid independent two-state diagram evidence")
	}
	for _, x := range []NativeRouteLabel{s.Before, s.After} {
		if !nativeRouteSHA.MatchString(x.ImageSHA) || !okText(x.Heading, 17) || !okText(x.Focus, 10) || !okText(x.Note, 14) {
			return errors.New("native diagram copy is not bound to both reviewed illustrations")
		}
	}
	return nil
}

func (d NativeRouteDiagram) valid(p EditingPlan) error {
	if d.Spec.Validate() != nil || d.Spec.Roughcut != p.SourceSHA256 || !d.Palette.Safe() ||
		d.Start < 1 || d.Switch <= d.Start || d.Entry < 2 || d.Entry > 12 || d.End-d.Switch < d.Entry+24 || p.Frames <= d.End {
		return errors.New("native diagram needs exact bounded spoken states and a clear following frame")
	}
	return nil
}

func validateNativeRouteDiagrams(p EditingPlan) error {
	for i, r := range p.PrivateImageRanges {
		if r.NativeRoute == nil {
			continue
		}
		d := *r.NativeRoute
		if err := d.valid(p); err != nil {
			return err
		}
		if r.Asset < 1 || r.Asset > len(p.Assets) || r.ExhibitGroup != d.Spec.Family || !r.CenteredExhibit || !r.ExhibitInset ||
			r.Focus != nil || r.Matte != nil || r.Photo != nil || !p.Assets[r.Asset-1].Synthetic {
			return errors.New("native route lost the required grounded illustration role")
		}
		asset := p.Assets[r.Asset-1].SHA
		if r.Start == d.Start {
			if r.ExhibitTiming == nil || r.End != d.Switch || asset != d.Spec.Before.ImageSHA ||
				i+1 >= len(p.PrivateImageRanges) || p.PrivateImageRanges[i+1].NativeRoute == nil ||
				*p.PrivateImageRanges[i+1].NativeRoute != d || p.PrivateImageRanges[i+1].Start != r.End {
				return errors.New("native route cannot reset the shared scene before its supported transition")
			}
		} else if r.Start != d.Switch || r.End != d.End || asset != d.Spec.After.ImageSHA || i == 0 ||
			r.ExhibitTiming != nil || p.PrivateImageRanges[i-1].NativeRoute == nil || *p.PrivateImageRanges[i-1].NativeRoute != d {
			return errors.New("native route is not bound to the exact second approved state")
		}
	}
	return nil
}

var nativeRouteLeft = SceneBox{X: 42, Y: 420, W: 324, H: 400}
var nativeRouteRight = SceneBox{X: 366, Y: 420, W: 312, H: 400}

const diagramRouteBefore = "#F1B668"

func diagramText(b *strings.Builder, x, y, size, weight int, color, text string) {
	fmt.Fprintf(b, `<text x="%d" y="%d" font-size="%d" font-weight="%d" fill="%s">%s</text>`, x, y, size, weight, color, html.EscapeString(text))
}

func diagramSVGFrame(b *strings.Builder, w, h int, color string) {
	fmt.Fprintf(b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %[1]d %[2]d" font-family="Noto Sans CJK SC,sans-serif"><rect width="100%%" height="100%%" fill="%s"/>`, w, h, color)
}

func (d NativeRouteDiagram) leftSVG() string {
	var b strings.Builder
	diagramSVGFrame(&b, nativeRouteLeft.W, nativeRouteLeft.H, "#102A33")
	b.WriteString(`<path d="M0 365h324M0 374h324M324 193h-70" fill="none" stroke="#2D515D" stroke-width="2"/><path d="M180 115h45l39 78-39 80h-45M265 193h59" fill="none" stroke="#73B2AF" stroke-width="5"/><path d="M275 146v94m14-82v70m14-55v40" stroke="#55A5A1" stroke-width="3"/>`)
	for i, input := range d.Spec.Inputs {
		y := 73 + 162*i
		fmt.Fprintf(&b, `<path d="M14 %[1]dv57m-8-45h14m-14 16h14m-14 16h14m-14 16h14m171-57v57m-7-45h14m-14 16h14m-14 16h14m-14 16h14" fill="none" stroke="#578E90" stroke-width="2"/><rect x="21" y="%[1]d" width="157" height="76" rx="8" fill="#173A42" stroke="#7ECFC1" stroke-width="3"/><path d="M33 %[2]dh130" stroke="#477C7F" stroke-width="2"/>`, y, y+64)
		diagramText(&b, 35, y+46, 27, 680, d.Palette.Primary, input)
	}
	b.WriteString("</svg>")
	return b.String()
}

func (d NativeRouteDiagram) rightSVG(after bool, step int64) string {
	var b strings.Builder
	diagramSVGFrame(&b, nativeRouteRight.W, nativeRouteRight.H, "#102A33")
	b.WriteString(`<path d="M0 365h312M0 374h312" fill="none" stroke="#2D515D" stroke-width="2"/>`)
	label, color, lane := d.Spec.Before, diagramRouteBefore, "M0 193H49Q65 193 75 176L110 134H282"
	w := 312
	nodeY := 119
	if after {
		label, color, lane = d.Spec.After, d.Palette.Accent, "M0 193H69Q83 193 95 209L126 248H284"
		nodeY = 233
		if step < d.Entry {
			w = int(312 * (step + 1) / (d.Entry + 1))
		}
	}
	// A real route geometry change, not an accent below an old card. The
	// same native board clips the live path's visible extent for each frame.
	fmt.Fprintf(&b, `<defs><clipPath id="path-reveal"><rect width="%d" height="400"/></clipPath></defs><path d="%s" clip-path="url(#path-reveal)" fill="none" stroke="%s" stroke-width="8" stroke-linecap="round"/><circle cx="283" cy="%d" r="11" fill="#102A33" stroke="%s" stroke-width="4"/>`, w, lane, color, nodeY+15, color)
	for i := 0; i < 3; i++ {
		fmt.Fprintf(&b, `<path d="M%d %dh7" stroke="#2D515D" stroke-width="2"/>`, 250+13*i, 337)
	}
	headingSize := min(34, 282/len([]rune(label.Heading)))
	diagramText(&b, 14, 56, headingSize, 720, d.Palette.Primary, label.Heading)
	focusSize := min(37, 277/len([]rune(label.Focus)))
	diagramText(&b, 14, 309, focusSize, 715, color, label.Focus)
	diagramText(&b, 15, 344, 23, 570, d.Palette.Body, label.Note)
	b.WriteString("</svg>")
	return b.String()
}

func compileNativeRouteDiagram(b *strings.Builder, d NativeRouteDiagram) {
	fmt.Fprintf(b, `<div id="native-route-stage" class="clip" data-start="%s" data-duration="%s" data-track-index="43" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:1;background:radial-gradient(ellipse at 50%% 43%%,#27404B,#101722 71%%)"><svg viewBox="0 0 720 1280" width="720" height="1280" font-family="Noto Sans CJK SC,sans-serif"><path d="M0 843h720v169H0z" fill="#121E2B"/><path d="M40 400h640v432H40z" fill="#102A33" stroke="#517579" stroke-width="2"/><path d="M40 832h640l34 61H6z" fill="#133441" stroke="#41636A" stroke-width="2"/><path d="M6 893h708l-22 30H29z" fill="#111F30"/><path d="M28 923h664M0 957h720M164 923l-78 74m470-74 78 74" stroke="#274451" fill="none"/><path d="M58 385h604M58 392h604" stroke="#405861" fill="none"/>`, hfSeconds(d.Start), hfSeconds(d.End-d.Start))
	diagramText(b, 53, 379, 35, 700, d.Palette.Primary, d.Spec.Section)
	diagramText(b, 45, 885, 24, 540, d.Palette.Body, d.Spec.Disclaimer)
	b.WriteString("</svg></div>")
	clip := func(id, svg string, box SceneBox, start, end int64, track int) {
		fmt.Fprintf(b, `<img id="%s" class="clip" aria-hidden="true" src="data:image/svg+xml;base64,%s" data-layout-allow-overlap="true" data-start="%s" data-duration="%s" data-track-index="%d" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:21">`,
			id, base64.StdEncoding.EncodeToString([]byte(svg)), hfSeconds(start), hfSeconds(end-start), track, box.X, box.Y, box.W, box.H)
	}
	clip("native-route-common", d.leftSVG(), nativeRouteLeft, d.Start, d.End, 44)
	clip("native-route-before", d.rightSVG(false, 0), nativeRouteRight, d.Start, d.Switch, 45)
	for i := int64(0); i <= d.Entry; i++ {
		until := d.Switch + i + 1
		if i == d.Entry {
			until = d.End
		}
		clip(fmt.Sprintf("native-route-after-%d", i), d.rightSVG(true, i), nativeRouteRight, d.Switch+i, until, 45)
	}
}
