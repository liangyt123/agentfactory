package videoingest

import (
	"bytes"
	"errors"
	"fmt"
	"image/jpeg"
	"strings"
)

// Only the first ready photo supplies the ambient light color. We never
// generate a new product picture, cut an object out of its proof, or use
// the second state before speech reaches it.
type PhotoStage struct {
	Physical   bool   `json:"physical_set,omitempty"`
	Spatial    bool   `json:"spatial_layout,omitempty"`
	FirstAsset int    `json:"first_asset"`
	Treatment  string `json:"treatment"`
	Light      string `json:"material_edge_color"`
	Base       string `json:"rule_background"`
}

func MaterialEdgeColor(data []byte) (string, error) {
	im, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	b := im.Bounds()
	if b.Dx() < 4 || b.Dy() < 4 {
		return "", errors.New("empty material")
	}
	var rgb [3]uint64
	var n uint64
	for i := range 20 {
		x, y := b.Min.X+b.Dx()*(2*i+1)/40, b.Min.Y+b.Dy()*(2*i+1)/40
		for _, xy := range [][2]int{{x, b.Min.Y}, {x, b.Max.Y - 1}, {b.Min.X, y}, {b.Max.X - 1, y}} {
			a, c, d, _ := im.At(xy[0], xy[1]).RGBA()
			rgb[0] += uint64(a >> 8)
			rgb[1] += uint64(c >> 8)
			rgb[2] += uint64(d >> 8)
			n++
		}
	}
	return fmt.Sprintf("#%02x%02x%02x", rgb[0]/n, rgb[1]/n, rgb[2]/n), nil
}

// Production layout variants, not measurements of a particular template.
// Keep complete source proportions (48:25); at phone size the exhibit
// spans the full phone width. Attribution and captions keep their own slots.
func (s PhotoStage) Boxes() (image, presenter SceneBox) {
	image = SceneBox{X: 24, Y: 504, W: 672, H: 350}
	x, y := 244, 72
	if s.Physical {
		image = SceneBox{X: 72, Y: 452, W: 576, H: 300}
		x, y = 184, 54
	} else if s.Spatial {
		image = SceneBox{X: 0, Y: 488, W: 720, H: 375}
		x = 184
	}
	if s.Treatment == "subject_takeover" {
		return image, FullScenePresenter()
	}
	return image, SceneBox{X: x, Y: y, W: 352, H: 352, Radius: 176}
}

func validatePhotoStages(p EditingPlan) error {
	var prev PrivateImageRange
	for i, r := range p.PrivateImageRanges {
		if r.Matte != nil && (r.Stage == nil || !r.Stage.Physical) {
			return errors.New("photo mask is not a verified physical comparison")
		}
		if r.Stage != nil {
			s := r.Stage
			if r.Photo == nil || s.FirstAsset <= 0 || s.FirstAsset > len(p.Assets) ||
				(s.Treatment != "circle_and_subject" && s.Treatment != "subject_takeover") || !sceneColor.MatchString(s.Base) {
				return errors.New("invalid comparison stage or undeclared photo")
			}
			if s.Physical && (!s.Spatial || r.Matte == nil || r.Asset < 1 || r.Asset > len(p.Assets) || r.Matte.Validate(p.Assets[r.Asset-1], *r.Photo) != nil) {
				return errors.New("physical comparison requires both exact source-bound outlines")
			}
			light, err := MaterialEdgeColor(p.Assets[s.FirstAsset-1].JPEG)
			if err != nil || light != s.Light {
				return errors.New("comparison light is not bound to the first authorized material")
			}
			if r.Asset == s.FirstAsset {
				if r.Focus != nil || i+1 >= len(p.PrivateImageRanges) || p.PrivateImageRanges[i+1].Stage == nil || *p.PrivateImageRanges[i+1].Stage != *s {
					return errors.New("comparison stage needs a following spoken change")
				}
			} else if r.Focus == nil || prev.Stage == nil || *prev.Stage != *s || prev.End != r.Start {
				return errors.New("comparison cannot reset the stage at the reveal")
			}
		}
		prev = r
	}
	return nil
}

func compilePhotoStages(b *strings.Builder, p EditingPlan) {
	for i, r := range p.PrivateImageRanges {
		if r.Stage == nil {
			continue
		}
		if r.Stage.Spatial && !r.Stage.Physical {
			// Use only the current approved image as a soft light spill, not
			// as a new or manipulated factual subject. Its sharp image and
			// attribution remain separately locked and measured above it.
			fmt.Fprintf(b, `<div id="material-light-%d" class="clip" aria-hidden="true" data-start="%s" data-duration="%s" data-track-index="38" data-layout-allow-overlap="true" style="left:0;top:365px;width:720px;height:651px;z-index:8;overflow:hidden;mask-image:linear-gradient(transparent,#000 22%%,#000 80%%,transparent)"><img alt="" src="assets/%s" style="position:absolute;left:-32px;top:-42px;width:784px;height:735px;object-fit:cover;filter:blur(26px) brightness(.72) saturate(.58)"></div>`, r.Asset, hfSeconds(r.Start), hfSeconds(r.End-r.Start), editingAssetFilename(r.Asset-1))
		}
		if r.Stage.FirstAsset != r.Asset {
			continue
		}
		end := r.End
		for _, next := range p.PrivateImageRanges[i+1:] {
			if next.Stage == nil || *next.Stage != *r.Stage || next.Start != end {
				break
			}
			end = next.End
		}
		if r.Stage.Physical {
			compilePhysicalPhotoSet(b, r.Asset, r.Start, end, r.Stage.Base)
			continue
		}
		// A single continuous material-colored field, not two rectangular
		// plate transitions. The actual factual image stays opaque and uncropped.
		fmt.Fprintf(b, `<div id="material-set-%d" class="clip" aria-hidden="true" data-start="%s" data-duration="%s" data-track-index="36" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:1;background:radial-gradient(ellipse 105%% 48%% at 50%% 55%%,%s 12%%,%s 96%%)"></div>`, r.Asset, hfSeconds(r.Start), hfSeconds(end-r.Start), r.Stage.Light, r.Stage.Base)
	}
}

func compilePhysicalPhotoSet(b *strings.Builder, asset int, start, end int64, base string) {
	fmt.Fprintf(b, `<div id="physical-set-%d" class="clip" aria-hidden="true" data-physical-photo-set="true" data-start="%s" data-duration="%s" data-track-index="36" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:2;background:radial-gradient(ellipse at 50%% 35%%,#233945,%s 74%%)"><svg viewBox="0 0 720 1280" width="720" height="1280"><path d="M0 743H720V1082H0z" fill="#0C1922"/><path d="M0 797h720M0 851h720M0 930h720M0 1020h720M230 743L0 1040M300 743L214 1040M420 743l98 297m30-297 172 250" fill="none" stroke="#21404B" opacity=".72"/><path d="M70 754l82-103h475l28 103-30 58H110z" fill="#142A34" stroke="#35535C" stroke-width="2"/><path d="M70 754h585l-30 58H110z" fill="#0C1F2A" stroke="#354B57" stroke-width="2"/><path d="M105 796h526" stroke="#284751" stroke-width="3"/><path d="M97 470h526" stroke="%s" stroke-width="8"/></svg></div>`,
		asset, hfSeconds(start), hfSeconds(end-start), base, matteStageRail)
}
