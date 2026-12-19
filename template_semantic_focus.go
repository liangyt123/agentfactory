package main

import (
	"fmt"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

// Never turn a replacement into an invented claim. Both labels must name
// previously authorized consecutive visual states in the original narration.
// Only the exact incoming word opens the new comparison; speech never moves.
func bindSemanticFocus(actions []cueVisualAction, clock directorClock, windows []privateCarryWindow, ranges []videoingest.PrivateImageRange, rule templaterules.Rule) error {
	if len(windows) != len(ranges) || len(clock.Cues) != len(actions) {
		return fmt.Errorf("semantic focus requires all locked cues and material windows")
	}
	for j, w := range windows {
		i := w.Cue
		if i < 0 || i >= len(actions) || w.Start != ranges[j].Start || w.Asset != ranges[j].Asset {
			return fmt.Errorf("unbound focus at material %d", j)
		}
		action := actions[i]
		if action.Kind != cueReplace {
			if action.Focus != nil {
				return fmt.Errorf("cue %d: a comparison focus cannot decorate a new subject", i)
			}
			continue
		}
		f := action.Focus
		if j == 0 || f == nil || !videoingest.FocusLabelsFit(f.Before, f.After) || windows[j-1].End != w.Start ||
			!strings.Contains(clock.Cues[windows[j-1].Cue].Text, f.Before) {
			return fmt.Errorf("cue %d: layer replacement needs two readable, distinct, source-bound focus labels", i)
		}
		at := action
		at.Anchor, at.EntryAnchor, at.Clock = f.After, "", "word"
		// The focus phrase is independent from the material availability onset.
		start, err := cueActionFrame(at, clock)
		if err != nil || start < w.Start {
			return fmt.Errorf("cue %d: incoming focus has no independent spoken onset", i)
		}
		if rule.Style == nil || rule.Style.Palette == nil || !rule.Style.Palette.Safe() {
			return fmt.Errorf("cue %d: selected template lacks a verified readable palette", i)
		}
		timing := rule.ExhibitTiming
		enter := int64(0)
		switch f.Style {
		case "cut":
		case "measured_emphasis":
			if timing == nil || timing.Enter < 2 || timing.Enter > 30 {
				return fmt.Errorf("cue %d: no measured frames for emphasis; do not invent a fade", i)
			}
			enter = timing.Enter
		default:
			return fmt.Errorf("cue %d: choose cut or measured_emphasis", i)
		}
		hold := max(action.MinStable, 24+2*(readingUnits(f.Before)+readingUnits(f.After)))
		if w.End-start-enter < hold {
			return fmt.Errorf("cue %d: focus needs %d stable frames after entry, has %d; shorten exact labels or extend only within authorized same-subject speech", i, hold, w.End-start-enter)
		}
		ranges[j].Focus = &videoingest.SemanticFocus{Palette: *rule.Style.Palette, Before: f.Before, After: f.After, Start: start, Enter: enter, Hold: hold}
	}
	return nil
}
