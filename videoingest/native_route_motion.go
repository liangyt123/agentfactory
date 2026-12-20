package videoingest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
)

const (
	MaxNativeRouteMotionOriginal = 32 << 20
	MaxNativeRouteMotionClip     = 8 << 20
	NativeRouteMotionFilename    = "native-reviewed-motion.mp4"
)

// NativeRouteMotion is source evidence, not a model-authored video or an
// instruction to retrieve a URL. The linked page is used only for attribution.
type PresenterQuestion struct {
	Cue    int    `json:"cue"`
	Anchor string `json:"exact_question_words"`
	From   int64  `json:"soften_from_frame"`
	Onset  int64  `json:"question_word_onset_frame"`
	Until  int64  `json:"exit_frame_exclusive"`
}

func (q PresenterQuestion) Empty() bool { return q == (PresenterQuestion{}) }

func (q PresenterQuestion) valid(p EditingPlan, d NativeRouteDiagram) bool {
	if q.Empty() {
		return true
	}
	if !d.SharedApparatus || !d.Spec.hasMotion() || q.Cue < 1 || q.Cue >= len(p.Captions)-1 ||
		q.From <= d.Start || q.From > q.Onset-6 || q.Onset-q.From > 18 || q.Until-q.Onset < 24 ||
		q.Until-q.Onset > 120 || q.Until >= d.Switch || !evidenceText(q.Anchor, 24) {
		return false
	}
	c := p.Captions[q.Cue]
	return q.Onset >= c.StartFrame && q.Onset <= c.StartFrame+3 && q.Until == c.EndFrame &&
		q.Until == p.Captions[q.Cue+1].StartFrame && q.From >= p.Captions[q.Cue-1].EndFrame
}

type NativeRouteMotion struct {
	Original   NativeRoutePhotoFile `json:"original" yaml:"original"`
	Clip       NativeRoutePhotoFile `json:"clip" yaml:"clip"`
	Page       string               `json:"page" yaml:"page"`
	Title      string               `json:"title" yaml:"title"`
	Author     string               `json:"author" yaml:"author"`
	Credit     string               `json:"short_credit" yaml:"short_credit"`
	License    string               `json:"license" yaml:"license"`
	LicenseURL string               `json:"license_url" yaml:"license_url"`
	Use        string               `json:"use" yaml:"use"`
	Changes    string               `json:"changes" yaml:"changes"`
	Crop       [4]int               `json:"crop_xywh" yaml:"crop_xywh"`
	StartMS    int64                `json:"source_start_ms" yaml:"source_start_ms"`
	Frames     int64                `json:"prepared_frames" yaml:"prepared_frames"`
	Projection string               `json:"projection" yaml:"projection"`
}

func MotionExhibitTexture() RouteTexture {
	return RouteTexture{
		Hero: "licensed-motion-captured-repair-macro", Surface: "continuous-real-workbench",
		Foreground: "retained-physical-tool-occlusion", Light: "graded-original-capture",
	}
}

func (p NativeRouteMotion) validate() error {
	u, err := url.Parse(p.Page)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return errors.New("motion exhibit needs a traceable licensed original page")
	}
	if p.License != "Pexels-License" || p.LicenseURL != "https://www.pexels.com/license/" ||
		u.Hostname() != "www.pexels.com" || !strings.HasPrefix(u.Path, "/video/") ||
		!evidenceText(p.Title, 120) || !evidenceText(p.Author, 100) || !evidenceText(p.Credit, 24) ||
		!evidenceText(p.Changes, 190) || p.Use != "generic_circuit_repair_not_claimed_supplier" {
		return errors.New("motion exhibit lacks an allowed license, visible attribution or neutral repair role")
	}
	b := p.Crop
	if p.Projection != "fixed_portrait_1x_30fps_muted_real_capture" ||
		p.StartMS < 0 || p.StartMS > 1200000 || p.Frames < 48 || p.Frames > 450 ||
		b[0] < 0 || b[1] < 0 || b[2] < 360 || b[3] < 640 || b[2] > 4096 || b[3] > 4096 ||
		b[2]*16 != b[3]*9 || p.Original.SHA256 == p.Clip.SHA256 ||
		!routeVideoRef(p.Original, MaxNativeRouteMotionOriginal) || !routeVideoRef(p.Clip, MaxNativeRouteMotionClip) {
		return errors.New("motion exhibit requires the pinned 1x muted portrait derivative of an actual capture")
	}
	return nil
}

func routeVideoRef(ref NativeRoutePhotoFile, limit int64) bool {
	return ref.Ref().Validate() == nil && ref.MediaType == "video/mp4" && ref.Size > 0 && ref.Size <= limit
}

func (d NativeRouteDiagram) motionProjection(p EditingPlan) ([]byte, error) {
	if !d.Spec.hasMotion() {
		return nil, nil
	}
	if d.Spec.Motion.Frames != d.End-d.Start || len(p.NativeRouteMotionMP4) > base64.StdEncoding.EncodedLen(MaxNativeRouteMotionClip) {
		return nil, errors.New("motion exhibit derivative does not fit its approved spoken window")
	}
	r, err := base64.StdEncoding.Strict().DecodeString(p.NativeRouteMotionMP4)
	if err != nil || int64(len(r)) != d.Spec.Motion.Clip.Size || fineassets.Digest(r) != d.Spec.Motion.Clip.SHA256 {
		return nil, errors.New("motion exhibit derivative bytes differ from their approved pin")
	}
	return r, nil
}

var motionRouteOverlay = SceneBox{Y: 660, W: 720, H: 344}

func (d NativeRouteDiagram) motionOverlaySVG(after bool, step int64) string {
	var b strings.Builder
	routeSVGOpen(&b, motionRouteOverlay)
	b.WriteString(`<g paint-order="stroke" stroke="#13232B" stroke-width="2" stroke-linejoin="round">`)
	label, color := d.Spec.Before, diagramRouteBefore
	lane, nodeY, fy := "M118 790L231 787Q248 786 267 775L321 741Q336 732 359 734L632 756", 756, 804
	w := 546
	if after {
		label, color = d.Spec.After, d.Palette.Accent
		lane, nodeY, fy = "M118 790L220 787Q234 787 250 803L295 843Q308 855 333 856L632 873", 873, 925
		if step < d.Entry {
			w = int(546 * (step + 1) / (d.Entry + 1))
		}
	}
	fmt.Fprintf(&b, `<defs><clipPath id="live-route-reveal"><rect x="116" y="660" width="%d" height="344"/></clipPath></defs><path d="M38 679h29" stroke="%s" stroke-width="3"/><circle cx="118" cy="790" r="6" fill="#223138" stroke="#D0DFDB" stroke-width="2"/><path d="%s" stroke="#0C171B" stroke-width="10" fill="none" opacity=".77"/><path d="%s" stroke="%s" stroke-width="7" fill="none" opacity=".94" clip-path="url(#live-route-reveal)"/><circle cx="632" cy="%d" r="8" fill="#11272D" stroke="%s" stroke-width="3"/>`,
		w, color, lane, lane, color, nodeY, color)
	if d.SharedApparatus {
		// Keep the route-accent hue in the actual lane; the factual glyphs
		// need the template's primary ink on a controlled backing.
		fmt.Fprintf(&b, `<rect x="31" y="686" width="650" height="80" rx="12" fill="#13232B" fill-opacity=".94"/><rect x="412" y="%d" width="274" height="88" rx="13" fill="#13232B" fill-opacity=".95"/><rect x="30" y="906" width="371" height="87" rx="12" fill="#13232B" fill-opacity=".93"/><rect x="415" y="%d" width="3" height="54" fill="%s"/>`, fy-45, fy-36, color)
		color = d.Palette.Primary
	}
	diagramText(&b, 42, 720, 32, 720, "#F3F9FA", label.Heading)
	diagramText(&b, 42, 756, 24, 600, "#DFECEC", strings.Join(d.Spec.Inputs[:], " / "))
	diagramText(&b, 424, fy, 39, 750, color, label.Focus)
	diagramText(&b, 425, fy+32, 23, 650, "#DFECEC", label.Note)
	diagramText(&b, 42, 928, 21, 650, d.Palette.Body, "维修实拍示意 · 非所述厂商")
	diagramText(&b, 42, 957, 24, 650, d.Palette.Body, d.Spec.Motion.Credit)
	diagramText(&b, 42, 987, 21, 650, d.Palette.Body, "路线仅解释讲者观点")
	b.WriteString("</g></svg>")
	return b.String()
}

func compileNativeRouteMotion(b *strings.Builder, d NativeRouteDiagram, timeline ...*strings.Builder) {
	if q := d.Question; !q.Empty() && len(timeline) == 1 {
		// Reuse the native stock layer and its existing background. Only the
		// competing motion recedes; the presenter's camera and audio never pause.
		fmt.Fprintf(timeline[0], "tl.to('#native-route-motion',{opacity:0,duration:%s,ease:'none'},%s);tl.set('#native-route-motion',{opacity:1},%s);", hfSeconds(6), gsapFrameTime(q.From), gsapFrameTime(q.Until))
	}
	fmt.Fprintf(b, `<video id="native-route-motion" class="clip" src="assets/%s" muted playsinline preload="auto" data-has-audio="false" data-volume="0" data-start="%s" data-duration="%s" data-track-index="43" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:1;object-fit:cover"></video>`,
		NativeRouteMotionFilename, hfSeconds(d.Start), hfSeconds(d.End-d.Start))
	fmt.Fprintf(b, `<div id="native-route-motion-grade" class="clip" data-start="%s" data-duration="%s" data-track-index="44" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:1;pointer-events:none;background:linear-gradient(180deg,rgba(12,22,28,.04) 37%%,rgba(8,18,23,.28) 60%%,rgba(8,18,23,.60) 82%%,rgba(12,20,29,.75) 100%%)"></div>`,
		hfSeconds(d.Start), hfSeconds(d.End-d.Start))
	clip := func(id string, after bool, step, start, end int64) {
		fmt.Fprintf(b, `<img id="%s" class="clip" src="data:image/svg+xml;base64,%s" data-start="%s" data-duration="%s" data-track-index="45" data-layout-allow-overlap="true" style="left:0;top:%dpx;width:720px;height:%dpx;z-index:21" alt="">`,
			id, base64.StdEncoding.EncodeToString([]byte(d.motionOverlaySVG(after, step))), hfSeconds(start), hfSeconds(end-start), motionRouteOverlay.Y, motionRouteOverlay.H)
	}
	clip("native-route-before", false, 0, d.Start, d.Switch)
	for i := int64(0); i <= d.Entry; i++ {
		until := d.Switch + i + 1
		if i == d.Entry {
			until = d.End
		}
		clip(fmt.Sprintf("native-route-after-%d", i), true, i, d.Switch+i, until)
	}
}
