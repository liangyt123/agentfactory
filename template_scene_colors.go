package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"slices"
	"sort"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type sceneColorProbe struct {
	Role    string `json:"role"`
	Sample  int    `json:"sample_id"`
	Ink     [4]int `json:"foreground"`
	Control [4]int `json:"control"`
}

func sceneProbeBox(b [4]int) (image.Rectangle, bool) {
	x, y, w, h := b[0], b[1], b[2], b[3]
	return image.Rect(x, y, x+w, y+h), x >= 0 && y >= 0 && w >= 20 && h >= 12 && w <= 550 && h <= 350 && x <= 1000-w && y <= 1000-h
}
func validSceneColorProbe(p sceneColorProbe, f visualFinding) bool {
	if !slices.Contains(f.Samples, p.Sample) {
		return false
	}
	switch p.Role {
	case templaterules.PresenterEnvironment:
		if !slices.Contains(f.Applicability, "presenter-led") && !slices.Contains(f.Applicability, "presenter-with-graphics") {
			return false
		}
	case templaterules.RevealAccent, templaterules.EvidenceMain, templaterules.EvidenceSecondary:
		if !slices.Contains(f.Applicability, "presenter-with-graphics") && !slices.Contains(f.Applicability, "full-screen-graphic") && !slices.Contains(f.Applicability, "montage") {
			return false
		}
	default:
		return false
	}
	a, ok := sceneProbeBox(p.Ink)
	b, ok2 := sceneProbeBox(p.Control)
	return ok && ok2 && !a.Overlaps(b)
}

type sceneColor struct {
	h   int
	rgb [3]int
}

func sceneHue(c [3]int) (int, bool) {
	r, g, b := c[0], c[1], c[2]
	hi, lo := max(r, g, b), min(r, g, b)
	d := hi - lo
	if hi < 72 || d < 39 || d*100 < 28*hi {
		return 0, false
	}
	var h int
	switch hi {
	case r:
		h = 60 * (g - b) / d
	case g:
		h = 120 + 60*(b-r)/d
	case b:
		h = 240 + 60*(r-g)/d
	}
	return (h + 360) % 360, true
}
func hueGap(a, b int) int { d := max(a, b) - min(a, b); return min(d, 360-d) }
func sceneChroma(im image.Image, v [4]int) ([]sceneColor, int) {
	i, ok := sceneProbeBox(v)
	if !ok {
		return nil, 0
	}
	b := im.Bounds()
	i = image.Rect(b.Min.X+i.Min.X*b.Dx()/1000, b.Min.Y+i.Min.Y*b.Dy()/1000, b.Min.X+i.Max.X*b.Dx()/1000, b.Min.Y+i.Max.Y*b.Dy()/1000)
	var colors []sceneColor
	for y := i.Min.Y; y < i.Max.Y; y++ {
		for x := i.Min.X; x < i.Max.X; x++ {
			r, g, b, _ := im.At(x, y).RGBA()
			c := [3]int{int(r >> 8), int(g >> 8), int(b >> 8)}
			if h, ok := sceneHue(c); ok {
				colors = append(colors, sceneColor{h, c})
			}
		}
	}
	return colors, i.Dx() * i.Dy()
}
func sampleSceneColor(im image.Image, p sceneColorProbe) (sceneColor, bool) {
	fg, a := sceneChroma(im, p.Ink)
	ctrl, b := sceneChroma(im, p.Control)
	count := func(ff []sceneColor, h int) int {
		n := 0
		for _, c := range ff {
			if hueGap(h, c.h) <= 14 {
				n++
			}
		}
		return n
	}
	h, n := 0, 0
	for i := 0; i < 360; i += 5 {
		if t := count(fg, i); t > n {
			h, n = i, t
		}
	}
	if a < 48 || b < 48 || n < 16 || n*100 < 9*a || n*100 < 58*len(fg) || 3*count(ctrl, h)*a >= n*b {
		return sceneColor{}, false
	}
	var channels [3][]int
	for _, c := range fg {
		if hueGap(c.h, h) <= 14 {
			for i, v := range c.rgb {
				channels[i] = append(channels[i], v)
			}
		}
	}
	var c [3]int
	for i, ns := range channels {
		sort.Ints(ns)
		c[i] = ns[len(ns)/2]
	}
	h, ok := sceneHue(c)
	return sceneColor{h, c}, ok
}
func measuredSceneColors(ctx context.Context, store artifact.Store, p templateVisualStudy) (*templaterules.SceneColors, error) {
	result := new(templaterules.SceneColors)
	for _, role := range []string{templaterules.RevealAccent, templaterules.EvidenceMain, templaterules.EvidenceSecondary, templaterules.PresenterEnvironment} {
		type witness struct {
			still templateStill
			c     sceneColor
		}
		var ww []witness
		for _, f := range p.Findings {
			if f.Status != "reviewed" {
				continue
			}
			for _, x := range f.ColorProbes {
				if x.Role != role || !validSceneColorProbe(x, f) || x.Sample < 0 || x.Sample >= len(p.Stills) {
					continue
				}
				s := p.Stills[x.Sample]
				if slices.ContainsFunc(ww, func(w witness) bool { return w.still.Frame == s.Frame || w.still.Image.SHA256 == s.Image.SHA256 }) {
					continue
				}
				raw, e := readProductionBlob(ctx, store, s.Image, 640<<10)
				if e != nil {
					return nil, e
				}
				dim, e := jpeg.DecodeConfig(bytes.NewReader(raw))
				if e != nil || dim.Width < 64 || dim.Height < 64 || dim.Width > 1280 || dim.Height > 1280 {
					return nil, errors.New("invalid scene color still")
				}
				im, e := jpeg.Decode(bytes.NewReader(raw))
				if e != nil {
					return nil, e
				}
				if c, ok := sampleSceneColor(im, x); ok {
					ww = append(ww, witness{s, c})
				}
			}
		}
		if len(ww) < 2 {
			continue
		}
		good := true
		lo, hi := ww[0].still.Frame, ww[0].still.Frame
		var rgb [3]int
		for _, w := range ww {
			lo, hi = min(lo, w.still.Frame), max(hi, w.still.Frame)
			for _, x := range ww {
				good = good && hueGap(w.c.h, x.c.h) <= 24
			}
			for i, n := range w.c.rgb {
				rgb[i] += n
			}
		}
		if !good || hi-lo < 12 {
			continue
		}
		c := fmt.Sprintf("#%02X%02X%02X", rgb[0]/len(ww), rgb[1]/len(ww), rgb[2]/len(ww))
		switch role {
		case templaterules.RevealAccent:
			result.Reveal = c
		case templaterules.EvidenceMain:
			result.Evidence = c
		case templaterules.EvidenceSecondary:
			result.Secondary = c
		case templaterules.PresenterEnvironment:
			result.Environment = c
		}
	}
	return result, nil
}
func projectSceneColorStyle(ctx context.Context, store artifact.Store, p templateReference, cal *templaterules.Ref) (*templaterules.Style, error) {
	s, e := projectTemplateStyleWithMeasuredPalette(ctx, store, p)
	if cal == nil && (p.Visual == nil || !p.Visual.SceneColorStudy) {
		return s, e
	}
	if s == nil {
		s = new(templaterules.Style)
	}
	if cal != nil {
		s.SceneColors, e = replaySceneCalibration(ctx, store, p.Rhythm.SourceSHA, *cal)
	} else {
		if p.Visual.ReviewProtocol != "template-finding-review/v1" || p.Visual.SourceSHA != p.Rhythm.SourceSHA || !validTemplateVisualStudy(p.Visual) {
			return nil, errors.New("scene colors require reviewed source-bound stills")
		}
		s.SceneColors, e = measuredSceneColors(ctx, store, *p.Visual)
	}
	s.Palette = nil
	return s, e
}

// Curated auxiliary evidence is not a model review verdict. Its source hash,
// explicit scene ownership and pixels are replayed independently at freeze.
type sceneCalibrationSample struct {
	Frame   int64  `json:"source_frame_30fps"`
	Role    string `json:"role"`
	Ink     [4]int `json:"foreground"`
	Control [4]int `json:"control"`
}
type sceneCalibrationReceipt struct {
	Schema  string                   `json:"schema"`
	Source  string                   `json:"source_sha256"`
	Samples []sceneCalibrationSample `json:"samples"`
	Stills  []templateStill          `json:"stills"`
}

func registerSceneCalibration(ctx context.Context, store artifact.Store, sha, source, manifest string) (*templaterules.Ref, error) {
	var samples []sceneCalibrationSample
	if e := readNarrativeFile(manifest, 16<<10, &samples); e != nil {
		return nil, e
	}
	m, e := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if e != nil || m.SHA256 != sha || len(samples) < 2 || len(samples) > 20 {
		return nil, errors.New("scene color calibration needs the exact template and 2..20 samples")
	}
	r := sceneCalibrationReceipt{Schema: "agentfactory.scene-color-calibration/v1", Source: sha, Samples: samples}
	for _, s := range samples {
		if s.Frame < 0 || s.Frame >= m.DurationMS*30/1000 {
			return nil, errors.New("scene color probe outside reference")
		}
		raw, e := finevisual.SampleJPEG(ctx, source, s.Frame)
		if e != nil {
			return nil, e
		}
		ref, e := store.Put(ctx, bytes.NewReader(raw), "image/jpeg")
		if e != nil {
			return nil, e
		}
		r.Stills = append(r.Stills, templateStill{Frame: s.Frame, Image: ref})
	}
	if e = checkMediaDigest(source, sha); e != nil {
		return nil, e
	}
	p, e := saveJSON(ctx, store, r)
	if e != nil {
		return nil, e
	}
	t := narrativeRuleRef(p)
	return &t, nil
}
func replaySceneCalibration(ctx context.Context, store artifact.Store, sha string, ref templaterules.Ref) (*templaterules.SceneColors, error) {
	r, e := readPrivateCarryJSON[sceneCalibrationReceipt](ctx, store, narrativeArtifact(ref), 24<<10)
	if e != nil || r.Schema != "agentfactory.scene-color-calibration/v1" || r.Source != sha || len(r.Samples) != len(r.Stills) || len(r.Samples) < 2 || len(r.Samples) > 20 {
		return nil, errors.New("invalid source-bound scene color receipt")
	}
	p := templateVisualStudy{Stills: r.Stills}
	for i, s := range r.Samples {
		f := visualFinding{Status: "reviewed", Samples: []int{i}, Applicability: []string{"presenter-with-graphics"}}
		x := sceneColorProbe{Role: s.Role, Sample: i, Ink: s.Ink, Control: s.Control}
		if !validSceneColorProbe(x, f) || r.Stills[i].Frame != s.Frame || r.Stills[i].Image.MediaType != "image/jpeg" {
			return nil, errors.New("invalid calibrated scene-color probe")
		}
		f.ColorProbes = []sceneColorProbe{x}
		p.Findings = append(p.Findings, f)
	}
	c, e := measuredSceneColors(ctx, store, p)
	if e != nil {
		return nil, e
	}
	if c.Reveal == "" && c.Evidence == "" {
		return nil, errors.New("no witnessed rendering role")
	}
	c.Calibration = &ref
	return c, nil
}
