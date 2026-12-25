package videoingest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
)

// Host-generated focus at a spoken change of exhibit state. It is separate
// from source artwork, the licensed-photo attribution and the subtitle track.
type SemanticFocus struct {
	WitnessedAccent bool `json:"witnessed_accent,omitempty"`
	Integrated      bool `json:"integrated_photo_edge,omitempty"`

	MaterialOnly bool `json:"material_only,omitempty"`

	Palette templaterules.Palette `json:"template_palette"`

	Before string `json:"before_spoken"`
	After  string `json:"after_spoken"`
	Start  int64  `json:"word_onset"`
	Enter  int64  `json:"entry_frames"`
	Hold   int64  `json:"min_readable_frames"`
}

func FocusLabelsFit(a, b string) bool {
	visible := func(s string) bool {
		if !utf8.ValidString(s) || strings.TrimSpace(s) != s || utf8.RuneCountInString(s) < 2 {
			return false
		}
		width := 0
		for _, r := range s {
			switch {
			case unicode.Is(unicode.Latin, r), unicode.IsDigit(r), r == ' ':
				width += 2
			case unicode.IsLetter(r):
				width += 3
			default:
				return false
			}
		}
		return width <= 15
	}
	return a != b && visible(a) && visible(b)
}

func validateSemanticFocus(p EditingPlan) error {
	for i, r := range p.PrivateImageRanges {
		f := r.Focus
		if f == nil {
			continue
		}
		photo := r.Photo != nil && r.Stage != nil
		diagram := i > 0 && r.CenteredExhibit && r.ExhibitGroup != "" && p.PrivateImageRanges[i-1].ExhibitGroup == r.ExhibitGroup
		validMode := FocusLabelsFit(f.Before, f.After)
		if f.MaterialOnly {
			validMode = f.Before == "" && f.After == "" && f.Enter >= 2 && (photo || diagram && f.Integrated) && f.Start == r.Start
		}
		if f.Integrated && (!f.MaterialOnly || !photo && !diagram) {
			return errors.New("integrated motion needs one verified continuous material stage")
		}
		if i == 0 || p.PrivateImageRanges[i-1].End != r.Start || p.PrivateImageRanges[i-1].Asset == r.Asset ||
			!f.Palette.Safe() || !validMode || f.Start < r.Start || f.Start >= r.End || f.Enter < 0 || f.Enter > 30 ||
			f.Hold < 1 || f.Hold > 900 || r.End-f.Start-f.Enter < f.Hold || !(r.Photo != nil || r.ExhibitGroup != "") {
			return errors.New("invalid speech-anchored semantic focus")
		}
	}
	return nil
}

// A secondary rail, clear of both the presenter and the rights/closed-caption
// areas. Each line is set at 16px on the 360px phone viewport.
func (r PrivateImageRange) FocusBox() SceneBox {
	if r.Stage != nil && r.Focus != nil && r.Focus.Integrated {
		image, _ := r.Stage.Boxes()
		if r.Stage.Physical {
			return SceneBox{X: image.X, Y: image.Y + image.H - 76, W: image.W, H: 96}
		}
		return SceneBox{X: image.X, Y: image.Y - 96, W: image.W, H: 96}
	}
	if r.CenteredExhibit && r.Focus != nil && r.Focus.Integrated {
		image, _ := CenteredExhibitBoxes()
		// Match the measured photo-edge stroke: 4 render pixels occupy
		// two real phone rows after the decoder's 2:1 downscale. A shorter
		// stretched box creates a merely subpixel line which loses its
		// color on H.264 chroma subsampling, despite visible HTML.
		return SceneBox{X: image.X, Y: image.Y + image.H - 76, W: image.W, H: 96}
	}
	if r.CenteredExhibit {
		return SceneBox{X: 276, Y: 806, W: 168, H: 144}
	}
	if r.Stage != nil {
		return SceneBox{X: 36, Y: 258, W: 168, H: 144}
	}
	if r.Photo != nil {
		return SceneBox{X: 24, Y: 298, W: 168, H: 144}
	}
	return SceneBox{X: 276, Y: 750, W: 168, H: 144}
}

// Integrated accents keep at least three physical phone pixels even after
// 4:2:0 subsampling and local border alignment. The decoder keeps the exact
// chroma and growth checks; do not lower them for a thin line.
const integratedFocusStroke = 10

func (f SemanticFocus) SVG(advance int64) string {
	width := int64(148)
	if f.Enter > 0 && advance < f.Enter {
		width = max(1, width*(advance+1)/(f.Enter+1))
	}
	if f.MaterialOnly {
		stroke := 6
		if f.Integrated {
			stroke = integratedFocusStroke
		}
		return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="168" height="144" viewBox="0 0 168 144" preserveAspectRatio="none"><rect x="3" y="114" width="162" height="24" rx="12" fill="%s"/><path d="M10 126h%d" stroke="%s" stroke-width="%d" stroke-linecap="round"/></svg>`, f.Palette.Background, width, f.Palette.Accent, stroke)
	}
	// A 4:2:0 chroma cell on the half-size phone spans four source pixels.
	// Start on a cell boundary and round the original end (10+width) to
	// the nearest boundary so compression does not erase both endpoints.
	lineWidth := 4 * ((width + 4) / 4)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="168" height="144" viewBox="0 0 168 144"><rect width="168" height="144" fill="%s"/><g font-family="Noto Sans CJK SC,sans-serif" font-size="32" text-anchor="middle"><text x="84" y="45" fill="%s">%s</text><text x="84" y="108" fill="%s" font-weight="700">%s</text></g><path d="M8 126h%d" stroke="%s" stroke-width="8"/></svg>`, f.Palette.Background, f.Palette.Body, html.EscapeString(f.Before), f.Palette.Primary, html.EscapeString(f.After), lineWidth, f.Palette.Accent)
}

func compileSemanticFocus(b *strings.Builder, p EditingPlan) {
	for i, r := range p.PrivateImageRanges {
		if r.Focus == nil {
			continue
		}
		f, box := *r.Focus, r.FocusBox()
		for step := int64(0); step <= f.Enter; step++ {
			end := f.Start + step + 1
			if step == f.Enter {
				end = r.End
			}
			img := base64.StdEncoding.EncodeToString([]byte(f.SVG(step)))
			fmt.Fprintf(b, `<img id="focus-%d-%d" class="clip" alt="" src="data:image/svg+xml;base64,%s" data-start="%s" data-duration="%s" data-track-index="42" data-layout-allow-overlap="true" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:39">`, i, step, img, hfSeconds(f.Start+step), hfSeconds(end-f.Start-step), box.X, box.Y, box.W, box.H)
		}
	}
}
