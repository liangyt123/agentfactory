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
func bindSemanticFocus(actions []cueVisualAction, clock directorClock, windows []privateCarryWindow, ranges []videoingest.PrivateImageRange, edit videoingest.EditingPlan, rule templaterules.Rule, phoneEditorial ...bool) error {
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
		if j == 0 || f == nil || windows[j-1].End != w.Start {
			return fmt.Errorf("cue %d: layer replacement needs one contiguous verified comparison", i)
		}
		phone := len(phoneEditorial) == 1 && phoneEditorial[0]
		materialOnly := f.Style == "measured_material"
		at := action
		if materialOnly {
			if action.Material != licensedPhoto || action.MaterialTrigger == nil || f.Before != "" || f.After != "" || ranges[j].Photo == nil || ranges[j-1].Photo == nil {
				return fmt.Errorf("cue %d: material-only emphasis needs the exact isolated private licensed comparison, without extra copy", i)
			}
		} else {
			if !videoingest.FocusLabelsFit(f.Before, f.After) || !strings.Contains(clock.Cues[windows[j-1].Cue].Text, f.Before) {
				return fmt.Errorf("cue %d: layer replacement needs two readable, distinct, source-bound focus labels", i)
			}
			// Additional text has its own spoken onset, unlike material itself.
			at.Anchor, at.EntryAnchor, at.Clock, at.MaterialTrigger = f.After, "", "word", nil
		}
		start, err := cueActionFrame(at, clock)
		if err != nil || start < w.Start || materialOnly && start != w.Start {
			return fmt.Errorf("cue %d: incoming focus has no independent spoken onset", i)
		}
		palette := rule.Style.PaletteFor(templaterules.RevealAccent)
		if palette == nil || !palette.Safe() {
			return fmt.Errorf("cue %d: selected template lacks a verified readable palette", i)
		}
		timing := rule.ExhibitTiming
		enter := int64(0)
		switch f.Style {
		case "cut":
		case "measured_emphasis", "measured_material":
			if timing == nil || timing.Enter < 2 || timing.Enter > 30 {
				return fmt.Errorf("cue %d: no measured frames for emphasis; do not invent a fade", i)
			}
			enter = timing.Enter
		default:
			return fmt.Errorf("cue %d: choose a witnessed typography or private material emphasis", i)
		}
		hold := max(action.MinStable, 24+2*(readingUnits(f.Before)+readingUnits(f.After)))
		if w.End-start-enter < hold {
			return fmt.Errorf("cue %d: focus needs %d stable frames after entry, has %d; shorten exact labels or extend only within authorized same-subject speech", i, hold, w.End-start-enter)
		}
		if ranges[j].RhetoricalInset || ranges[j-1].RhetoricalInset {
			if !ranges[j].RhetoricalInset || !ranges[j-1].RhetoricalInset || !materialOnly || action.Material != licensedPhoto {
				return fmt.Errorf("cue %d: rhetorical inset can only preserve the exact verified licensed photo pair", i)
			}
			// Its independent large-letter obligation replaces this material's
			// optional accent, not the already verified asset or provenance.
			continue
		}
		if action.Material == licensedPhoto {
			structure := ""
			switch f.Composition {
			case "circle_and_subject":
				structure = "presenter-with-graphic"
			case "subject_takeover":
				structure = "full-graphic"
			default:
				return fmt.Errorf("cue %d: choose one template-compatible shared comparison stage", i)
			}
			supported := false
			for _, mechanism := range rule.Mechanisms {
				supported = supported || mechanism.Structure == structure && (mechanism.Role == "compare" || mechanism.Role == "explain")
			}
			first := ranges[j-1].Asset
			if prior := ranges[j-1].Stage; prior != nil {
				if prior.Treatment != f.Composition {
					return fmt.Errorf("cue %d cannot switch the shared scene mid-comparison", i)
				}
				first = prior.FirstAsset
			}
			if !supported || first < 1 || first > len(edit.Assets) || ranges[j].Photo == nil || ranges[j-1].Photo == nil {
				return fmt.Errorf("cue %d comparison has no selected-template mechanism or verified photo pair", i)
			}
			light, err := videoingest.MaterialEdgeColor(edit.Assets[first-1].JPEG)
			if err != nil {
				return err
			}
			stage := &videoingest.PhotoStage{Spatial: phone, FirstAsset: first, Base: palette.Background, Light: light, Treatment: f.Composition}
			ranges[j-1].Stage, ranges[j].Stage = stage, stage
		} else if f.Composition != "" {
			return fmt.Errorf("cue %d: preserve the illustrated exhibit's own group rather than imposing a photo stage", i)
		}
		before, after := f.Before, f.After
		if phone && !materialOnly && enter >= 2 && start == w.Start && ranges[j].CenteredExhibit && ranges[j].ExhibitGroup != "" && ranges[j].ExhibitGroup == ranges[j-1].ExhibitGroup {
			// The exact words and their budget were just verified. The diagram
			// already states the new concept and the original subtitle is
			// unchanged: add visual emphasis, not competing duplicate copy.
			materialOnly, before, after = true, "", ""
		}
		ranges[j].Focus = &videoingest.SemanticFocus{Palette: *palette, Before: before, After: after, Start: start, Enter: enter, Hold: hold, MaterialOnly: materialOnly,
			Integrated: materialOnly && phone, WitnessedAccent: rule.Style.SceneColors != nil}
	}
	return nil
}
