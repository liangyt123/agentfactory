package studioengine

import (
	"errors"
	"slices"
	"strconv"

	"github.com/liangyt123/agentfactory/templaterules"
)

// TemplateSummary is safe to display to the owner in the library. It is a
// projection of the active version, not a skill prompt, and contains no
// reference text, frame IDs or media links. It is never input to production.
type TemplateSummary struct {
	VisualModes      []string `json:"visual_modes"`
	MedianShotFrames int64    `json:"median_shot_frames"`
	Palette          string   `json:"palette,omitempty"`
	Handoff          string   `json:"handoff,omitempty"`
	HandoffOrigin    string   `json:"handoff_origin,omitempty"`
	Unknown          []string `json:"unknown"`
}

var summariesVisualModes = []string{"presenter", "presenter-with-graphic", "full-graphic"}
var summariesUnknown = []string{"presenter-placement", "graphic-placement", "text-hierarchy", "continuity", "entry-exit", "transition", "audio-style", "visual-palette"}

func (s TemplateSummary) Validate() error {
	if s.MedianShotFrames < 12 || s.MedianShotFrames > 240 || len(s.VisualModes) < 1 ||
		!orderedSubset(s.VisualModes, summariesVisualModes) || !orderedSubset(s.Unknown, summariesUnknown) {
		return errors.New("invalid Studio template summary coverage")
	}
	if s.Palette != "" && !slices.Contains([]string{"dark-high-contrast", "light-high-contrast", "custom"}, s.Palette) {
		return errors.New("invalid Studio palette summary")
	}
	if s.Handoff == "" && s.HandoffOrigin != "" || s.Handoff != "" &&
		(!slices.Contains([]string{"cut", "eased"}, s.Handoff) || !slices.Contains([]string{"reference-observation", "safe-default", "editorial-override"}, s.HandoffOrigin)) {
		return errors.New("invalid Studio handoff summary")
	}
	if (s.Palette == "") != slices.Contains(s.Unknown, "visual-palette") {
		return errors.New("inconsistent Studio palette summary")
	}
	return nil
}

func orderedSubset(values, order []string) bool {
	last := -1
	for _, v := range values {
		i := slices.Index(order, v)
		if i <= last {
			return false
		}
		last = i
	}
	return true
}

func summarizeTemplate(r templaterules.Rule) (*TemplateSummary, error) {
	s := &TemplateSummary{MedianShotFrames: r.MedianShotFrames, VisualModes: []string{}, Unknown: []string{}}
	visual := map[string]bool{}
	for _, m := range r.Mechanisms {
		visual[m.Structure] = true
	}
	for _, mode := range summariesVisualModes {
		if visual[mode] {
			s.VisualModes = append(s.VisualModes, mode)
		}
	}
	if r.Style != nil {
		if p := r.Style.Palette; p != nil {
			effective := p.Fallback()
			hex, err := strconv.ParseUint(effective.Background[1:], 16, 24)
			if err != nil {
				return nil, err
			}
			// Display buckets describe background brightness. The rendering palette
			// was already contrast-checked; this display classification isn't a gate.
			r, g, b := (hex>>16)&255, (hex>>8)&255, hex&255
			y := (2126*r + 7152*g + 722*b) / 10000
			s.Palette = "custom"
			if y < 85 {
				s.Palette = "dark-high-contrast"
			}
			if y > 170 {
				s.Palette = "light-high-contrast"
			}
		}
		if h := r.Style.Continuity; h != nil {
			s.Handoff, s.HandoffOrigin = h.Mode, h.Origin
		}
	}
	for _, u := range summariesUnknown {
		if slices.Contains(r.Unknown, u) || u == "visual-palette" && s.Palette == "" {
			s.Unknown = append(s.Unknown, u)
		}
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return s, nil
}
