package videoingest

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"net/url"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const MaxNativeRoutePhotoOriginal = 24 << 20
const MaxNativeRoutePhotoProjection = 256 << 10

type NativeRoutePhotoFile struct {
	SHA256    string `json:"sha256" yaml:"sha256"`
	Size      int64  `json:"size" yaml:"size"`
	MediaType string `json:"media_type" yaml:"media_type"`
}

func (r NativeRoutePhotoFile) Ref() artifact.Ref {
	return artifact.Ref{SHA256: r.SHA256, Size: r.Size, MediaType: r.MediaType}
}

type NativeRoutePhotoSource struct {
	Original    NativeRoutePhotoFile `json:"original" yaml:"original"`
	Page        string               `json:"page" yaml:"page"`
	Title       string               `json:"title" yaml:"title"`
	Author      string               `json:"author" yaml:"author"`
	ShortCredit string               `json:"short_credit" yaml:"short_credit"`
	License     string               `json:"license" yaml:"license"`
	LicenseURL  string               `json:"license_url" yaml:"license_url"`
	Changes     string               `json:"changes" yaml:"changes"`
	Crop        [4]int               `json:"crop_xywh" yaml:"crop_xywh"`
	Use         string               `json:"use" yaml:"use"`
}

type NativeRoutePhotos struct {
	Hero       NativeRoutePhotoSource `json:"hero" yaml:"hero"`
	Context    NativeRoutePhotoSource `json:"context" yaml:"context"`
	Projection NativeRoutePhotoFile   `json:"projection" yaml:"projection"`
}

func PhotographicExhibitTexture() RouteTexture {
	return RouteTexture{Hero: "licensed-real-macro", Surface: "same-macro-contact-and-holder",
		Foreground: "retained-optical-macro-depth", Light: "real-context-graded-behind-hero"}
}

func routePhotoRef(ref NativeRoutePhotoFile, limit int64) bool {
	return ref.Ref().Validate() == nil && ref.MediaType == "image/jpeg" && ref.Size > 0 && ref.Size <= limit
}

func (p NativeRoutePhotos) validate() error {
	if !routePhotoRef(p.Projection, MaxNativeRoutePhotoProjection) ||
		p.Hero.Original.SHA256 == p.Context.Original.SHA256 {
		return errors.New("photo exhibit requires separate source originals and a pinned JPEG projection")
	}
	for i, s := range []NativeRoutePhotoSource{p.Hero, p.Context} {
		required := [2]string{"real_macro_illustration", "generic_context_not_the_claimed_facility"}
		licenses := map[string]string{
			"CC0-1.0":   "https://creativecommons.org/publicdomain/zero/1.0/",
			"CC-BY-2.0": "https://creativecommons.org/licenses/by/2.0/",
			"CC-BY-3.0": "https://creativecommons.org/licenses/by/3.0/",
			"CC-BY-4.0": "https://creativecommons.org/licenses/by/4.0/",
		}
		u, err := url.Parse(s.Page)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
			!routePhotoRef(s.Original, MaxNativeRoutePhotoOriginal) || s.Original.SHA256 == p.Projection.SHA256 ||
			!evidenceText(s.Title, 120) || !evidenceText(s.Author, 100) || !evidenceText(s.ShortCredit, 24) ||
			!evidenceText(s.Changes, 190) || s.Use != required[i] || s.LicenseURL == "" ||
			s.LicenseURL != licenses[s.License] || s.Crop[0] < 0 || s.Crop[1] < 0 ||
			s.Crop[2] < 300 || s.Crop[3] < 300 || s.Crop[2] > 12000 || s.Crop[3] > 12000 {
			return errors.New("photo exhibit is missing traceable crop, illustrative-only role or allowed source license")
		}
	}
	return nil
}

func (s NativeRoutePhotoSource) ValidateOriginal(raw []byte) error {
	cc, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || int64(len(raw)) != s.Original.Size || fineassets.Digest(raw) != s.Original.SHA256 ||
		s.Crop[0] > cc.Width-s.Crop[2] || s.Crop[1] > cc.Height-s.Crop[3] {
		return errors.New("photo exhibit original bytes or reviewed crop do not match")
	}
	return nil
}

func (d NativeRouteDiagram) photoProjection() ([]byte, error) {
	if !d.Spec.hasPhotos() {
		if d.PhotoJPEG != "" {
			return nil, errors.New("unexpected photographic backdrop outside the approved route photo profile")
		}
		return nil, nil
	}
	if len(d.PhotoJPEG) > base64.StdEncoding.EncodedLen(MaxNativeRoutePhotoProjection) {
		return nil, errors.New("authored photograph projection exceeds its derivative budget")
	}
	r, err := base64.StdEncoding.Strict().DecodeString(d.PhotoJPEG)
	if err != nil || int64(len(r)) != d.Spec.Photos.Projection.Size || fineassets.Digest(r) != d.Spec.Photos.Projection.SHA256 {
		return nil, errors.New("photo exhibit rendered derivative does not match the approved pin")
	}
	cc, err := jpeg.DecodeConfig(bytes.NewReader(r))
	if err != nil || cc.Width != 720 || cc.Height != 1280 {
		return nil, errors.New("photo exhibit derivative needs the exact 720x1280 viewport")
	}
	return r, nil
}

var routePhotoOverlay = SceneBox{Y: 748, W: 720, H: 260}

func (d NativeRouteDiagram) photoOverlaySVG(after bool, step int64, includePhoto bool) string {
	var b strings.Builder
	routeSVGOpen(&b, routePhotoOverlay)
	if includePhoto {
		fmt.Fprintf(&b, `<image href="data:image/jpeg;base64,%s" width="720" height="1280"/>`, d.PhotoJPEG)
	}
	b.WriteString(`<g transform="translate(0 748)"><path d="M36 40H675" stroke="#6A7D83" opacity=".40"/><path d="M61 75h15m-15 66h15m136-66h43l29 33m-72 33h43l29-33" fill="none" stroke="#858C80" stroke-width="2"/>`)
	label, color := d.Spec.Before, diagramRouteBefore
	lane, nodeY := "M284 108h60q12 0 22-8l33-20q9-6 21-6h223", 74
	w := 365
	if after {
		label, color = d.Spec.After, d.Palette.Accent
		lane, nodeY = "M284 108h52q12 0 22 9l36 21q12 7 25 7h224", 145
		if step < d.Entry {
			w = int(365 * (step + 1) / (d.Entry + 1))
		}
	}
	fmt.Fprintf(&b, `<defs><clipPath id="photo-route-reveal"><rect x="284" width="%d" height="260"/></clipPath></defs><path d="%s" fill="none" stroke="#415351" stroke-width="5"/><path d="%s" stroke="%s" fill="none" stroke-width="7" clip-path="url(#photo-route-reveal)" stroke-linecap="round"/><circle cx="641" cy="%d" r="5" fill="#10232B" stroke="%s" stroke-width="3"/>`,
		w, lane, lane, color, nodeY, color)
	diagramText(&b, 37, 24, 26, 670, "#F0F4F4", label.Heading)
	diagramText(&b, 58, 98, 28, 680, d.Palette.Body, d.Spec.Inputs[0])
	diagramText(&b, 58, 161, 28, 680, d.Palette.Body, d.Spec.Inputs[1])
	diagramText(&b, 389, 186, 39, 730, color, label.Focus)
	diagramText(&b, 390, 218, 24, 565, d.Palette.Body, label.Note)
	diagramText(&b, 37, 217, 21, 510, d.Palette.Body, "实拍拼合 · 非厂商现场")
	diagramText(&b, 37, 244, 20, 510, d.Palette.Body, d.Spec.Disclaimer)
	diagramText(&b, 390, 249, 24, 650, d.Palette.Body, d.Spec.Photos.Hero.ShortCredit+" / "+d.Spec.Photos.Context.ShortCredit)
	b.WriteString("</g></svg>")
	return b.String()
}

func compileNativeRoutePhoto(b *strings.Builder, d NativeRouteDiagram) {
	fmt.Fprintf(b, `<img id="native-route-stage" class="clip" src="data:image/jpeg;base64,%s" data-start="%s" data-duration="%s" data-track-index="43" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:1">`,
		d.PhotoJPEG, hfSeconds(d.Start), hfSeconds(d.End-d.Start))
	clip := func(id string, after bool, step, start, end int64) {
		fmt.Fprintf(b, `<img id="%s" class="clip" aria-hidden="true" src="data:image/svg+xml;base64,%s" data-layout-allow-overlap="true" data-start="%s" data-duration="%s" data-track-index="45" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:21">`,
			id, base64.StdEncoding.EncodeToString([]byte(d.photoOverlaySVG(after, step, false))), hfSeconds(start), hfSeconds(end-start),
			routePhotoOverlay.X, routePhotoOverlay.Y, routePhotoOverlay.W, routePhotoOverlay.H)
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
