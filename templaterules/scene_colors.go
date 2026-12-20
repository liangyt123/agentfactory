package templaterules

import (
	"errors"
	"fmt"
	"strconv"
)

const (
	RevealAccent         = "reveal-accent"
	EvidenceMain         = "evidence-main"
	EvidenceSecondary    = "evidence-secondary"
	PresenterEnvironment = "presenter-environment"
)

// Each color carries only one reviewed role. Environment and secondary data
// remain observations, not authorization to grade the whole scene.
type SceneColors struct {
	Calibration *Ref   `json:"private_calibration_receipt,omitempty"`
	Reveal      string `json:"reveal_accent,omitempty"`
	Evidence    string `json:"evidence_main,omitempty"`
	Secondary   string `json:"evidence_secondary_observed,omitempty"`
	Environment string `json:"presenter_environment_observed,omitempty"`
}

func (s *SceneColors) validate() error {
	w := s.Calibration
	if w != nil && (!shaFormat.MatchString(w.SHA256) || w.MediaType != "application/json" || w.Size < 1 || w.Size > 24<<10) {
		return errors.New("invalid calibration receipt")
	}
	for _, c := range []string{s.Reveal, s.Evidence, s.Secondary, s.Environment} {
		if c != "" && !shaColor(c) {
			return errors.New("invalid witnessed scene hue")
		}
	}
	return nil
}
func (s *Style) PaletteFor(role string) *Palette {
	if s == nil {
		return nil
	}
	if s.SceneColors == nil {
		return s.Palette
	} // unchanged immutable legacy release
	var c, bg string
	switch role {
	case RevealAccent:
		c, bg = s.SceneColors.Reveal, "#181818"
	case EvidenceMain:
		c, bg = s.SceneColors.Evidence, "#122129"
	default:
		return nil
	}
	if !shaColor(c) {
		return nil
	}
	n, _ := strconv.ParseUint(c[1:], 16, 24)
	r, g, b := int(n>>16), int(n>>8)&255, int(n)&255
	for mix := 0; mix <= 100; mix++ {
		adjust := func(a int) int { return (a*(100-mix) + 255*mix + 50) / 100 }
		a, v, z := adjust(r), adjust(g), adjust(b)
		if max(a, v, z)-min(a, v, z) < 30 {
			return nil
		}
		color := fmt.Sprintf("#%02X%02X%02X", a, v, z)
		// Narrow numeral strokes are resampled to the phone viewport then
		// chroma-subsampled. Reserve luma headroom for the existing decoded
		// foreground glyph check while retaining the exact hue.
		phoneInk := role != EvidenceMain || (a+2*v+z)/4 >= 178
		if ratio(color, bg) >= 4.5 && phoneInk {
			return &Palette{Background: bg, Primary: "#FFFFFF", Body: "#E8E8E8", Accent: color}
		}
	}
	return nil
}
