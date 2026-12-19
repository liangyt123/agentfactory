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
	Texture    RouteTexture     `json:"texture" yaml:"texture"`
}

type RouteTexture struct {
	Hero       string `json:"hero" yaml:"hero"`
	Surface    string `json:"surface" yaml:"surface"`
	Foreground string `json:"foreground" yaml:"foreground"`
	Light      string `json:"light" yaml:"light"`
}

func SchematicExhibitTexture() RouteTexture {
	return RouteTexture{
		Hero: "schematic-mounted-ceramic-modules", Surface: "beveled-deck-on-shared-bench",
		Foreground: "soft-foreground-occlusion", Light: "fixed-overhead-key",
	}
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
	if s.Schema != nativeRouteSchema || s.Texture != SchematicExhibitTexture() || !nativeRouteSHA.MatchString(s.Roughcut) ||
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
	fmt.Fprintf(b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %[1]d %[2]d" font-family="Noto Sans CJK SC,sans-serif"><defs><linearGradient id="deck" x2="0" y2="1"><stop stop-color="#253741"/><stop offset=".53" stop-color="%s"/><stop offset="1" stop-color="#18262E"/></linearGradient><linearGradient id="porcelain" x2="0" y2="1"><stop stop-color="#8C9AA0"/><stop offset=".13" stop-color="#52646D"/><stop offset=".44" stop-color="#344751"/><stop offset="1" stop-color="#293940"/></linearGradient><linearGradient id="pin"><stop stop-color="#514637"/><stop offset=".47" stop-color="#DFCAA0"/><stop offset="1" stop-color="#645747"/></linearGradient><pattern id="textile" width="8" height="8" patternUnits="userSpaceOnUse"><path d="M0 1h8M1 5h6" stroke="#A2B4BA" opacity=".075"/><path d="M0 3h8" stroke="#03080D" opacity=".20"/></pattern></defs><rect width="100%%" height="100%%" fill="url(#deck)"/><rect width="100%%" height="100%%" fill="url(#textile)"/>`, w, h, color)
}

func (d NativeRouteDiagram) leftSVG() string {
	var b strings.Builder
	diagramSVGFrame(&b, nativeRouteLeft.W, nativeRouteLeft.H, "#102A33")
	b.WriteString(`<path d="M0 366h324m0 8H0" fill="none" stroke="#415965" stroke-width="2"/><path d="M176 115h49l39 78-39 80h-49m88-80h60" fill="none" stroke="#0C141B" stroke-width="15" stroke-linejoin="round"/><path d="M176 113h49l39 78-39 80h-49m88-80h60" fill="none" stroke="#8EABA8" stroke-width="4" stroke-linejoin="round"/><path d="M265 186h59" stroke="#B1C3BE" stroke-width="2" opacity=".4"/><path d="M277 146v94m13-82v70m13-55v40" stroke="#577D89" stroke-width="3"/><path d="M278 147v22m13-14v14m13-3v10" stroke="#A1B0B9" stroke-width="2"/>`)
	for i, input := range d.Spec.Inputs {
		y := 73 + 162*i
		fmt.Fprintf(&b, `<g transform="translate(20 %d)"><path d="M-4 20L12 13H159L171 26V85L161 99H16L0 86z" fill="#0A0E15" opacity=".7"/><path d="M-13 24h29m-29 16h29m-29 16h29m-29 16h29m142-48h29m-29 16h29m-29 16h29m-29 16h29" stroke="url(#pin)" stroke-width="6"/><path d="M0 9L10 0H158L172 14V85L162 95H9L0 84z" fill="#162029" stroke="#080E16" stroke-width="2"/><path d="M3 7L13 0H158L171 13V72L159 83H11L3 72z" fill="url(#porcelain)" stroke="#B9C5C8" stroke-width="2"/><path d="M10 14H159M15 75h140" stroke="#C6D5D6" opacity=".4"/><path d="M130 16h23m-9-4v14m-5-3h15" stroke="#B6D8D6" opacity=".35"/><circle cx="17" cy="15" r="4" fill="#273942" stroke="#C5C3A2"/>`, y)
		diagramText(&b, 21, 50, 27, 690, d.Palette.Primary, input)
		b.WriteString("</g>")
	}
	b.WriteString("</svg>")
	return b.String()
}

func (d NativeRouteDiagram) rightSVG(after bool, step int64) string {
	var b strings.Builder
	diagramSVGFrame(&b, nativeRouteRight.W, nativeRouteRight.H, "#102A33")
	b.WriteString(`<path d="M0 366h312M0 374h312" fill="none" stroke="#415965" stroke-width="2"/><path d="M8 12l284 0 15 17v56l-14 12H9L0 85V27z" fill="#121E27" stroke="#84999D" stroke-width="2"/><path d="M10 15h278M9 90h281" stroke="#4B646C" stroke-width="2"/><path d="M4 267l285 0 15 17v68l-13 8H11L4 347z" fill="#132028" stroke="#607B80" stroke-width="2"/><path d="M15 272h274m-272 82h268" stroke="#334F58" stroke-width="2"/><path d="M2 186h62l17 9h40" fill="none" stroke="#9DAFB3" opacity=".14" stroke-width="5"/><circle cx="20" cy="25" r="3" fill="#768D95"/><circle cx="291" cy="84" r="3" fill="#7D9295"/>`)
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
	fmt.Fprintf(&b, `<defs><clipPath id="path-reveal"><rect width="%d" height="400"/></clipPath></defs><path d="%s" fill="none" stroke="#0B161D" stroke-width="19" stroke-linecap="round"/><path d="%s" fill="none" stroke="#6B7D84" stroke-width="13" stroke-linecap="round" opacity=".58"/><path d="%s" clip-path="url(#path-reveal)" fill="none" stroke="%s" stroke-width="8" stroke-linecap="round"/><circle cx="283" cy="%d" r="15" fill="#142027" stroke="#A6BEC1" stroke-width="2"/><circle cx="283" cy="%[6]d" r="9" fill="#172E37" stroke="%s" stroke-width="4"/>`, w, lane, lane, lane, color, nodeY+15, color)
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

func (d NativeRouteDiagram) stageSVG() string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 720 1280" width="720" height="1280" font-family="Noto Sans CJK SC,sans-serif"><defs><radialGradient id="stage-ambient" cx=".5" cy=".43" r=".71"><stop stop-color="#27404B"/><stop offset="1" stop-color="#101722"/></radialGradient><radialGradient id="stage-light"><stop stop-color="#B1D8D7" stop-opacity=".36"/><stop offset=".48" stop-color="#6C9AA9" stop-opacity=".16"/><stop offset="1" stop-color="#42566E" stop-opacity="0"/></radialGradient><linearGradient id="bench" x2="0" y2="1"><stop stop-color="#111B24"/><stop offset=".12" stop-color="#3B484D"/><stop offset=".29" stop-color="#223239"/><stop offset="1" stop-color="#111C26"/></linearGradient><linearGradient id="bevel" x2="0" y2="1"><stop stop-color="#91A6AA"/><stop offset=".16" stop-color="#465E68"/><stop offset=".49" stop-color="#243740"/><stop offset="1" stop-color="#17212B"/></linearGradient><filter id="distance-blur"><feGaussianBlur stdDeviation="9"/></filter><filter id="footprint"><feGaussianBlur stdDeviation="15"/></filter></defs><rect width="720" height="1280" fill="url(#stage-ambient)"/><g opacity=".67" filter="url(#distance-blur)"><path d="M-60 71h190v760H-60zM592 68h174v751H592z" fill="#131E2A"/><path d="M5 114h38v610H5zm59 0h14v552H64zm570 0h54v590h-54zm72 21h23v542h-23z" fill="#344855"/><path d="M172 120h376L669 770H73z" fill="#253744"/><path d="M277 54h166l22 38H252z" fill="#17212B"/><ellipse cx="360" cy="100" rx="100" ry="22" fill="#9ABCB8" opacity=".58"/></g><path d="M248 116H470L720 794H0z" fill="url(#stage-light)"/><path d="M0 670h720v353H0z" fill="url(#bench)"/><path d="M0 801h720M0 923h720M47 670l-116 340m646-340 127 340" stroke="#293D45" opacity=".74" fill="none"/><ellipse cx="365" cy="850" rx="357" ry="71" fill="#070D14" opacity=".88" filter="url(#footprint)"/><path d="M36 399h648l22 398-45 103H51L9 806z" fill="#121B25"/><path d="M41 398h638l18 394-37 86H54l-36-80z" fill="url(#bevel)" stroke="#ADBDC3" stroke-width="2"/><path d="M41 408h638l10 392-45 38H76l-45-42z" fill="#304750" stroke="#657D85" stroke-width="3"/><path d="M34 809l42 32h568l47-34-24 76-27 26H73l-28-27z" fill="url(#bevel)" stroke="#667C83" stroke-width="2"/><path d="M70 871h581m-574 26h565" stroke="#C1CAC4" opacity=".42" fill="none"/><path d="M51 410h614m-618 419h618" stroke="#ACC0BD" opacity=".7" fill="none"/><g fill="#738A94" stroke="#17212B"><circle cx="53" cy="408" r="6"/><circle cx="664" cy="411" r="6"/><circle cx="56" cy="823" r="6"/><circle cx="662" cy="824" r="6"/></g><g filter="url(#distance-blur)" opacity=".87"><path d="M-18 985l107-66 133 41v130H-18z" fill="#090F1A"/><path d="M741 971l-91-58-91 45 6 128h176z" fill="#0B1420"/><path d="M-15 979l104-49 114 34m542 8-94-47-74 32" fill="none" stroke="#557078" stroke-width="5" opacity=".63"/></g>`)
	diagramText(&b, 53, 379, 35, 700, d.Palette.Primary, d.Spec.Section)
	diagramText(&b, 45, 885, 24, 540, d.Palette.Body, d.Spec.Disclaimer)
	b.WriteString("</svg>")
	return b.String()
}

func compileNativeRouteDiagram(b *strings.Builder, d NativeRouteDiagram) {
	fmt.Fprintf(b, `<div id="native-route-stage" class="clip" data-start="%s" data-duration="%s" data-track-index="43" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:1">%s</div>`,
		hfSeconds(d.Start), hfSeconds(d.End-d.Start), d.stageSVG())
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
