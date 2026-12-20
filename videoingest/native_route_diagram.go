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
// The composited planes share a world-space set, not independent panels.
type NativeRouteSpec struct {
	Schema     string            `json:"schema" yaml:"schema"`
	Roughcut   string            `json:"roughcut_sha256" yaml:"roughcut_sha256"`
	Family     string            `json:"family" yaml:"family"`
	Before     NativeRouteLabel  `json:"before" yaml:"before"`
	After      NativeRouteLabel  `json:"after" yaml:"after"`
	Inputs     [2]string         `json:"common_inputs" yaml:"common_inputs"`
	Section    string            `json:"section" yaml:"section"`
	Disclaimer string            `json:"disclaimer" yaml:"disclaimer"`
	Texture    RouteTexture      `json:"texture" yaml:"texture"`
	Photos     NativeRoutePhotos `json:"photos,omitzero" yaml:"photos,omitempty"`
	Motion     NativeRouteMotion `json:"footage,omitzero" yaml:"footage,omitempty"`
}

type RouteTexture struct {
	Hero       string `json:"hero" yaml:"hero"`
	Surface    string `json:"surface" yaml:"surface"`
	Foreground string `json:"foreground" yaml:"foreground"`
	Light      string `json:"light" yaml:"light"`
}

func (s NativeRouteSpec) hasPhotos() bool { return s.Texture == PhotographicExhibitTexture() }
func (s NativeRouteSpec) hasMotion() bool { return s.Texture == MotionExhibitTexture() }

func SchematicExhibitTexture() RouteTexture {
	return RouteTexture{
		Hero: "independent-key-lit-ceramic-exhibit", Surface: "open-ledge-and-visible-contact-shadow",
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
	Spec            NativeRouteSpec       `json:"spec"`
	Start           int64                 `json:"start_frame"`
	Switch          int64                 `json:"switch_frame"`
	End             int64                 `json:"end_exclusive"`
	Entry           int64                 `json:"route_entry_frames"`
	Palette         templaterules.Palette `json:"palette"`
	PhotoJPEG       string                `json:"photographic_projection_jpeg,omitempty"`
	Question        PresenterQuestion     `json:"word_bound_presenter_question,omitzero"`
	SharedApparatus bool                  `json:"witnessed_shared_apparatus,omitempty"`
}

func (s NativeRouteSpec) Validate() error {
	okText := func(x string, n int) bool { return evidenceText(x, n) && !strings.ContainsAny(x, "<>&") }
	if s.hasPhotos() {
		if err := s.Photos.validate(); err != nil {
			return err
		}
	} else if s.hasMotion() {
		if err := s.Motion.validate(); err != nil {
			return err
		}
	} else if s.Texture != SchematicExhibitTexture() {
		return errors.New("invalid route visual proof profile")
	}
	if (!s.hasPhotos() && s.Photos != (NativeRoutePhotos{})) || (!s.hasMotion() && s.Motion != (NativeRouteMotion{})) {
		return errors.New("mixed route visual proof profiles")
	}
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
	if d.SharedApparatus && (!d.Spec.hasMotion() || d.Switch-d.Start < 75) {
		return errors.New("shared apparatus needs both the approved motion plate and room for the physical cause")
	}
	if !d.Question.valid(p, d) {
		return errors.New("question priority is outside the authorized native scene or its exact spoken window")
	}
	if _, err := d.photoProjection(); err != nil {
		return err
	}
	_, err := d.motionProjection(p)
	return err
}

func validateNativeRouteDiagrams(p EditingPlan) error {
	motionScenes := 0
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
			if d.Spec.hasMotion() {
				motionScenes++
			}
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
	if motionScenes > 1 || (motionScenes == 1) != (p.NativeRouteMotionMP4 != "") {
		return errors.New("one reviewed real motion clip may support exactly one native route scene")
	}
	return nil
}

var nativeRouteLeft = SceneBox{X: 42, Y: 420, W: 324, H: 400}
var nativeRouteRight = SceneBox{X: 366, Y: 420, W: 312, H: 400}

const diagramRouteBefore = "#F1B668"

func diagramText(b *strings.Builder, x, y, size, weight int, color, text string) {
	fmt.Fprintf(b, `<text x="%d" y="%d" font-size="%d" font-weight="%d" fill="%s">%s</text>`, x, y, size, weight, color, html.EscapeString(text))
}

func routeSVGOpen(b *strings.Builder, box SceneBox) {
	fmt.Fprintf(b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="%d %d %d %d" font-family="Noto Sans CJK SC,sans-serif">`, box.W, box.H, box.X, box.Y, box.W, box.H)
}

func routeWorld() string {
	return `<defs>
<linearGradient id="air" x2="0" y2="1"><stop stop-color="#111922"/><stop offset=".55" stop-color="#273D46"/><stop offset="1" stop-color="#101820"/></linearGradient>
<radialGradient id="beam" cx=".33" cy=".52" r=".66"><stop stop-color="#DEC5A3" stop-opacity=".29"/><stop offset=".63" stop-color="#8CA4A9" stop-opacity=".11"/><stop offset="1" stop-color="#10212E" stop-opacity="0"/></radialGradient>
<radialGradient id="shelfGlow" cx=".34" cy=".14" r=".78"><stop stop-color="#717471"/><stop offset=".52" stop-color="#3D5156"/><stop offset="1" stop-color="#16232C"/></radialGradient>
<linearGradient id="shelfFront" x2="0" y2="1"><stop stop-color="#728486"/><stop offset=".12" stop-color="#384951"/><stop offset=".33" stop-color="#26343F"/><stop offset="1" stop-color="#131B25"/></linearGradient>
<linearGradient id="ceramic" x1=".02" y1="0" x2=".88" y2="1"><stop stop-color="#DADED1"/><stop offset=".15" stop-color="#909E9D"/><stop offset=".37" stop-color="#557278"/><stop offset=".80" stop-color="#253A44"/><stop offset="1" stop-color="#15222C"/></linearGradient>
<linearGradient id="inlay" x1="0" y1="0" x2="1" y2="1"><stop stop-color="#A9A481"/><stop offset=".32" stop-color="#554E3A"/><stop offset=".62" stop-color="#252C2E"/><stop offset="1" stop-color="#716140"/></linearGradient>
<linearGradient id="contact" x2="0" y2="1"><stop stop-color="#E1C190"/><stop offset=".35" stop-color="#B39562"/><stop offset=".68" stop-color="#77603E"/><stop offset="1" stop-color="#241D19"/></linearGradient>
<linearGradient id="labelSpace" x2="1" y2="0"><stop stop-color="#111921" stop-opacity=".82"/><stop offset="1" stop-color="#111921" stop-opacity=".70"/></linearGradient>
<pattern id="grain" width="17" height="17" patternUnits="userSpaceOnUse"><path d="M1 .5h8m2 4h5m-13 5h4m2 4h7" stroke="#B0BABC" opacity=".15"/><path d="M0 4.5h7m1 3h5m-10 5h3" stroke="#090C13" opacity=".28"/></pattern>
<filter id="far"><feGaussianBlur stdDeviation="6"/></filter><filter id="contactBlur"><feGaussianBlur stdDeviation="9"/></filter>
</defs>
<rect width="720" height="1280" fill="url(#air)"/>
<g filter="url(#far)">
<path d="M-20 148h154v479H-20zM618 87h111v540H618z" fill="#151F2A"/>
<path d="M31 164h52v457H31zm600-50h21v483h-21zm47-2h15v485h-15z" fill="#2B3C44"/>
<path d="M133 145h416v516H133z" fill="#293941"/>
<path d="M167 320h336v242H167z" fill="none" stroke="#45606A" stroke-width="8" opacity=".45"/>
<path d="M132 108h248l-29 19H152z" fill="#0D151E"/>
<ellipse cx="251" cy="127" rx="85" ry="11" fill="#DCC7A7" opacity=".74"/>
</g>
<path d="M180 138h142l296 505-727 3z" fill="url(#beam)"/>
<path d="M118 556h480l178 294H-55z" fill="url(#shelfGlow)"/>
<path d="M118 556h480l178 294H-55z" fill="url(#grain)" opacity=".66"/>
<path d="M113 564h487m-511 36h534m-566 54h596m-654 99h713" stroke="#889D9C" opacity=".19" fill="none"/>
<path d="M-35 831h788v86H-35z" fill="url(#shelfFront)"/>
<path d="M0 833h720m-720 10h720m-720 53h720" stroke="#AEB9B2" opacity=".43" fill="none"/>
<path d="M0 906h720v374H0z" fill="#17232F"/>
<path d="M0 932h720v348H0z" fill="url(#air)" opacity=".7"/>
<g filter="url(#far)">
<path d="M-52 871l114-38 73 44-33 119H-44z" fill="#0B121C"/>
<path d="M-21 860l78-21 65 37-52 38-100-18z" fill="#43514F"/>
<path d="M-9 872l58-14 46 15m-108 10l65-12 48 19" fill="none" stroke="#A4A596" opacity=".7" stroke-width="5"/>
<path d="M750 874l-99-26-55 53 37 91h120z" fill="#0D1521"/>
<path d="M728 887l-63-21-45 37 81 32 49-25" fill="none" stroke="#516164" opacity=".75" stroke-width="8"/>
</g>`
}

func (d NativeRouteDiagram) leftSVG() string {
	var b strings.Builder
	routeSVGOpen(&b, nativeRouteLeft)
	b.WriteString(routeWorld())
	b.WriteString(`
<ellipse cx="208" cy="766" rx="161" ry="47" fill="#0C1115" opacity=".87" filter="url(#contactBlur)"/>
<path d="M93 562l219 1 39 84-23 109-225 23-54-64z" fill="#0B151D" stroke="#263637" stroke-width="3"/>
<path d="M58 706l46 55 219-17 28-96v31l-23 77-225 23-54-64z" fill="#18232B" stroke="#6F7A74" stroke-width="2"/>
<path d="M92 537l213 5 44 107-27 91-215 24-55-63z" fill="url(#ceramic)" stroke="#AFB8AB" stroke-width="3"/>
<path d="M92 537l213 5 44 107-26 91-217 24-54-63z" fill="url(#grain)" opacity=".77"/>
<path d="M91 544l213 4 38 88M110 755l208-23 26-87" fill="none" stroke="#E0D4B4" stroke-width="3" opacity=".72"/>
<path d="M52 704l54 60v15l-54-64zM107 764l216-24 3 15-219 24z" fill="#0E151A"/>
<path d="M100 600l59-23 111 4 44 57-36 60-137 16-50-47z" fill="#15202A" stroke="#CFBA8C" stroke-width="3"/>
<path d="M119 604l42-20 107 4 38 50-31 52-133 14-43-39z" fill="url(#inlay)"/>
<path d="M128 610l36-17 99 4 30 43-23 42-119 12-37-34z" fill="#293C41" stroke="#778C83" stroke-width="2"/>
<path d="M176 605l76 4 23 31-14 31-105 12-27-27 11-34z" fill="#141F26" stroke="#3C5356" stroke-width="2"/>
<path d="M169 618h79m-92 10h101m-106 11h111m-114 11h114m-112 11h108m-100 11h91m-67-54v50m10-50v49m10-48v47m9-47v45m10-43v42m9-42v40m10-39v37" stroke="#9B9B70" stroke-width="1.6" opacity=".64"/>
<path d="M175 620l63 1 20 22-12 22-72 5-17-18z" fill="none" stroke="#C7B77B" stroke-width="1.4"/>
<path d="M91 557l18-3m173 4l19 1m3 159l17-2m-214 24l13 16" stroke="#D8CBC0" opacity=".7" stroke-width="4"/>
<path d="M316 569l14-4 9 18-14 5zm10 26l17-5 8 19-17 6zm11 27l17-4 8 20-17 5zm10 36l16 3-6 20-16-4zm-9 26l15 4-6 20-16-4zm-8 25l15 3-6 18-16-3z" fill="url(#contact)" stroke="#28251D"/>
<path d="M63 697l-20 7 13 18 21-7zm20 24l-17 9 16 16 16-8zm24 24l-10 11 16 14 13-10z" fill="url(#contact)" stroke="#29271D"/>
<path d="M355 625h11m-9 5h9m-11 6h11" stroke="#B3A47D" stroke-width="3" opacity=".88"/>
<path d="M53 516l89 0 22 45-15 28-87 0-17-24z" fill="#0D141B" opacity=".72"/>
<path d="M56 508h83l21 40-13 29H63l-18-22z" fill="url(#ceramic)" stroke="#AEBCB1" stroke-width="2"/>
<path d="M65 517h70l15 33-7 17H64l-12-16z" fill="#344C52" stroke="#7E948B"/>
<path d="M47 521l-11 3m10 7l-12 4m11 6l-11 3m11 6l-11 5m122-28l10-4m-6 14l11-3m-7 13l12-2" stroke="url(#contact)" stroke-width="4"/>
<path d="M71 529h52m-48 9h55m-47 11h46m-56 10h54" stroke="#A2A28E" opacity=".72" stroke-width="2"/>
<path d="M98 510l-16-33H49m192 239l35 52h75" fill="none" stroke="#C4CAC1" stroke-width="1.6" opacity=".72"/>
<circle cx="99" cy="509" r="3.5" fill="#E5D4A8"/><circle cx="238" cy="712" r="4" fill="#E5D4A8"/>`)
	diagramText(&b, 49, 466, 27, 680, d.Palette.Primary, d.Spec.Inputs[0])
	diagramText(&b, 197, 803, 28, 680, d.Palette.Primary, d.Spec.Inputs[1])
	b.WriteString("</svg>")
	return b.String()
}

func (d NativeRouteDiagram) rightSVG(after bool, step int64) string {
	var b strings.Builder
	routeSVGOpen(&b, nativeRouteRight)
	b.WriteString(routeWorld())
	label, color := d.Spec.Before, diagramRouteBefore
	lane := "M366 629h36q16 0 27-10l32-36q12-15 29-15h141"
	w, nodeY := 312, 568
	if after {
		label, color = d.Spec.After, d.Palette.Accent
		lane = "M366 629h52q17 0 29 12l49 33q11 8 23 8h113"
		nodeY = 682
		if step < d.Entry {
			w = int(312 * (step + 1) / (d.Entry + 1))
		}
	}
	fmt.Fprintf(&b, `<defs><clipPath id="path-reveal"><rect x="366" y="420" width="%d" height="400"/></clipPath></defs><path d="%s" fill="none" stroke="#1A2730" stroke-width="17" stroke-linejoin="round"/><path d="%s" fill="none" stroke="#ADB9AE" stroke-width="2" opacity=".42" transform="translate(0 8)"/><path d="%s" clip-path="url(#path-reveal)" fill="none" stroke="%s" stroke-width="7" stroke-linecap="round"/><circle cx="630" cy="%d" r="12" fill="#28343A" stroke="#BAC3B1" stroke-width="2"/><circle cx="630" cy="%[6]d" r="5" fill="%s"/>`, w, lane, lane, lane, color, nodeY, color)
	b.WriteString(`<path d="M383 453h279M383 476h12" stroke="#B6BDB0" opacity=".58"/><path d="M389 692h252l31 33v50H390z" fill="url(#labelSpace)"/><path d="M387 700v57" stroke="#B7A981" stroke-width="3"/>`)
	headingSize := min(32, 282/len([]rune(label.Heading)))
	diagramText(&b, 384, 471, headingSize, 705, d.Palette.Primary, label.Heading)
	focusSize := min(39, 277/len([]rune(label.Focus)))
	diagramText(&b, 405, 729, focusSize, 735, color, label.Focus)
	diagramText(&b, 405, 767, 25, 580, d.Palette.Body, label.Note)
	b.WriteString("</svg>")
	return b.String()
}

func (d NativeRouteDiagram) stageSVG() string {
	var b strings.Builder
	routeSVGOpen(&b, SceneBox{W: 720, H: 1280})
	b.WriteString(routeWorld())
	diagramText(&b, 159, 880, 24, 540, d.Palette.Body, d.Spec.Disclaimer)
	b.WriteString("</svg>")
	return b.String()
}

func compileNativeRouteDiagram(b, js *strings.Builder, d NativeRouteDiagram) {
	if d.Spec.hasMotion() {
		compileNativeRouteMotion(b, d, js)
		if d.SharedApparatus {
			compileNativeRouteApparatus(b, js, d)
		}
		return
	}
	if d.Spec.hasPhotos() {
		compileNativeRoutePhoto(b, d)
		return
	}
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
