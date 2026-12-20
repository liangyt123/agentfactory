package templaterules

import (
	"errors"
	"math"
	"strconv"
)

// Style is an executable, evidence-bound extension; absence retains v1 behavior.
// Reference evidence IDs are private provenance, never target scene times.
type Style struct {
	SceneColors *SceneColors `json:"scene_colors,omitempty"`
	Palette     *Palette     `json:"palette,omitempty"`
	Asset       *AssetRule   `json:"asset_takeover,omitempty"`
	Continuity  *Continuity  `json:"continuity,omitempty"`
}
type Palette struct {
	Background string `json:"background"`
	Primary    string `json:"primary"`
	Body       string `json:"body"`
	Accent     string `json:"accent"`
	Still      int    `json:"still_id"`
}
type AssetRule struct {
	Role    string `json:"role"`
	Trigger string `json:"trigger"`
	Missing string `json:"missing"`
	Still   int    `json:"still_id"`
}
type Continuity struct {
	Role   string `json:"role"`
	Mode   string `json:"mode"`
	Origin string `json:"origin"`
	Frames int    `json:"frames_30fps"`
	Motion int    `json:"motion_sample_id"`
	Stills []int  `json:"framing_still_ids,omitempty"`
}

func ratio(a, b string) float64 {
	l := func(s string) float64 {
		if !shaColor(s) {
			return -1
		}
		x, _ := strconv.ParseUint(s[1:], 16, 24)
		lin := func(c uint64) float64 {
			v := float64(c&255) / 255
			if v <= .04045 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .2126*lin(x>>16) + .7152*lin(x>>8) + .0722*lin(x)
	}
	x, y := l(a), l(b)
	if x < 0 || y < 0 {
		return 0
	}
	return (max(x, y) + .05) / (min(x, y) + .05)
}
func shaColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func (p Palette) Safe() bool {
	// All roles render opaque over the same compiled background. Deliberately
	// use the normal-size text threshold even for oversized numeric emphasis.
	return ratio(p.Primary, p.Background) >= 4.5 && ratio(p.Body, p.Background) >= 4.5 && ratio(p.Accent, p.Background) >= 4.5
}
func (p Palette) Fallback() Palette {
	if p.Safe() {
		return p
	}
	return Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4", Still: p.Still}
}
func (s *Style) validate() error {
	if s == nil {
		return nil
	}
	if s.SceneColors == nil && s.Palette == nil && s.Asset == nil && s.Continuity == nil {
		return errors.New("style package has no reviewed mechanism")
	}
	if s.SceneColors != nil {
		if s.Palette != nil {
			return errors.New("a calibrated scene-color rule cannot have a fallback global hue")
		}
		if err := s.SceneColors.validate(); err != nil {
			return err
		}
	}
	if p := s.Palette; p != nil && (!shaColor(p.Background) || !shaColor(p.Primary) || !shaColor(p.Body) || !shaColor(p.Accent) || p.Still < 0 || p.Still >= 18) {
		return errors.New("invalid palette or palette evidence")
	}
	if a := s.Asset; a != nil && (a.Role != "subject-evidence" || a.Trigger != "exact-approved-phrase" || a.Missing != "presenter" || a.Still < 0 || a.Still >= 18) {
		return errors.New("invalid evidenced asset policy")
	}
	if c := s.Continuity; c != nil {
		hasMotion := c.Motion >= 0 && c.Motion < 6 && len(c.Stills) == 0
		hasFrames := c.Motion == -1 && len(c.Stills) == 2 && c.Stills[0] >= 0 && c.Stills[0] < c.Stills[1] && c.Stills[1] < 18
		timingOK := c.Mode == "cut" && c.Frames == 0 && (c.Origin == "reference-observation" && hasMotion || c.Origin == "safe-default" && hasFrames) ||
			c.Mode == "eased" && c.Frames >= 4 && c.Frames <= 6 && (c.Origin == "reference-observation" && hasMotion || c.Origin == "editorial-override" && (hasMotion || hasFrames))
		if c.Role != "same-presenter-circle" || !timingOK {
			return errors.New("invalid evidenced continuity policy")
		}
	}
	return nil
}
