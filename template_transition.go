package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"sort"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
)

// One existing edit boundary, not a renderer instruction. Clear is the
// end-exclusive frame of the outgoing layer; no effect may be inferred.
type editorialTransition struct {
	Cue    *int   `json:"trigger_cue"`
	Anchor string `json:"spoken_anchor"`
	Clock  string `json:"anchor_clock"`
	Keep   string `json:"keep"`
	First  string `json:"first_visual_change"`
	Frame  *int64 `json:"change_frame"`
	Clear  *int64 `json:"clear_frame"`
}

type transitionIntent struct {
	Kind     string               `json:"kind"`
	Subject  string               `json:"same_exhibit_family,omitempty"`
	Evidence *editorialTransition `json:"evidence"`
}

func intendedTransitions(p *paragraphVisualPlan, compiled ...*videoingest.EditingPlan) ([]transitionIntent, error) {
	if p == nil {
		return nil, nil
	}
	var out []transitionIntent
	add := func(kind, family string, cue int, t *editorialTransition) error {
		if t == nil || t.Cue == nil || *t.Cue != cue || t.Frame == nil || t.Clear == nil ||
			*t.Frame < 1 || *t.Clear != *t.Frame || (t.Clock != "cue" && t.Clock != "word") {
			return fmt.Errorf("transition at cue %d needs an exact trigger, change and end-exclusive clear frame; no unverified overlap", cue)
		}
		valid := false
		switch kind {
		case "cut":
			valid = t.Keep == "none" && (t.First == "new_composition" || t.First == "return_to_presenter")
		case "hold_presenter":
			valid = t.Keep == "presenter" && t.First == "caption"
		case "reveal_exhibit":
			valid = t.Keep == "none" && t.First == "new_exhibit"
		case "same_exhibit":
			valid = family != "" && t.Keep == "exhibit_backdrop" && t.First == "exhibit_state"
		}
		if !valid {
			return fmt.Errorf("transition at cue %d has unsupported retained layer or first visual change for %s", cue, kind)
		}
		out = append(out, transitionIntent{kind, family, t})
		return nil
	}
	if len(p.Beats) == 0 || len(p.Joins) != len(p.Beats)-1 {
		return nil, errors.New("transition evidence requires all paragraph boundaries")
	}
	for i, b := range p.Beats {
		if i > 0 {
			j := p.Joins[i-1]
			if j.NextCue != b.FirstCue {
				return nil, fmt.Errorf("transition refers to the wrong next paragraph at cue %d", b.FirstCue)
			}
			anchor := j.NextCue
			if j.Kind == "reveal_exhibit" {
				switch {
				case b.Visual == "required_progression" && len(b.RevealCues) > 0:
					anchor = b.RevealCues[0]
				case b.Visual == "required_images" && len(b.ImageSlots) > 0:
					anchor = b.ImageSlots[0].Cue
				default:
					return nil, fmt.Errorf("reveal at cue %d requires a planned visual", anchor)
				}
			}
			if err := add(j.Kind, "", anchor, j.Transition); err != nil {
				return nil, err
			}
		}
		if b.Visual != "required_progression" {
			if len(b.Transitions) != 0 {
				return nil, errors.New("internal visual transition requires an approved progression")
			}
			continue
		}
		if len(p.CueActions) > 0 {
			if len(b.RevealCues) < 2 || len(b.Transitions) > 0 {
				return nil, errors.New("native progression must derive transitions from cue actions, not author a second timing sequence")
			}
			for _, q := range b.RevealCues[1:] {
				if q < 0 || q >= len(p.CueActions) || p.CueActions[q].Kind != cueReplace {
					return nil, fmt.Errorf("progression cue %d needs a layer replacement action", q)
				}
				if len(compiled) == 0 {
					continue
				}
				a := p.CueActions[q]
				var found *videoingest.PrivateImageRange
				for i := range compiled[0].PrivateImageRanges {
					w := &compiled[0].PrivateImageRanges[i]
					if w.ExhibitGroup == b.Family && cueLayerMatches(a.In, *compiled[0], w.Asset) {
						found = w
						break
					}
				}
				if found == nil {
					return nil, fmt.Errorf("cue %d replacement not executed in the compiled storyboard", q)
				}
				f, anchor := found.Start, a.Anchor
				if p.LocalDirector == localDirectorPolicy && a.MaterialTrigger != nil {
					anchor = a.MaterialTrigger.Words
				}
				if err := add("same_exhibit", b.Family, q, &editorialTransition{Cue: a.Cue, Anchor: anchor, Clock: a.Clock, Keep: a.Keep, First: "exhibit_state", Frame: &f, Clear: &f}); err != nil {
					return nil, err
				}
			}
			continue
		}
		if len(b.RevealCues) < 2 || len(b.Transitions) != len(b.RevealCues)-1 {
			return nil, fmt.Errorf("progression at cue %d must account for every meaningful state change", b.FirstCue)
		}
		for j := range b.Transitions {
			if err := add("same_exhibit", b.Family, b.RevealCues[j+1], &b.Transitions[j]); err != nil {
				return nil, err
			}
		}
	}
	for i := 1; i < len(out); i++ {
		if *out[i].Evidence.Frame <= *out[i-1].Evidence.Frame {
			return nil, errors.New("transition frames must be unique and in narration order")
		}
	}
	return out, nil
}

func verifyTransitionClock(t *editorialTransition, c directorClock) error {
	cue, frame := *t.Cue, *t.Frame
	if cue < 0 || cue >= len(c.Cues) || !exactBriefAnchor(c.Cues[cue].Text, t.Anchor) {
		return fmt.Errorf("transition at cue %d needs one exact approved spoken excerpt", cue)
	}
	q := c.Cues[cue]
	if t.Clock == "cue" && q.StartFrame == frame {
		return nil
	}
	if t.Clock == "word" {
		if r, ok := c.tableOnsets[cue]; ok && r.Anchor == t.Anchor && r.Frame == frame && (t.First == "new_exhibit" || t.First == "new_composition") {
			return nil
		}
		if a, ok := c.window(cue, t.Anchor, q.StartFrame, q.EndFrame); ok && a.First == frame {
			return nil
		}
	}
	return fmt.Errorf("transition at cue %d frame %d differs from the approved %s onset", cue, frame, t.Clock)
}

func transitionSceneAt(p videoingest.SceneProgram, f int64) *videoingest.Scene {
	i := sort.Search(len(p.Scenes), func(i int) bool { return p.Scenes[i].EndFrame > f })
	if i == len(p.Scenes) || p.Scenes[i].StartFrame > f {
		return nil
	}
	return &p.Scenes[i]
}

func transitionRangeAt(p videoingest.EditingPlan, f int64) *videoingest.PrivateImageRange {
	for i := range p.PrivateImageRanges {
		r := &p.PrivateImageRanges[i]
		if r.Start <= f && f < r.End {
			return r
		}
	}
	return nil
}

func transitionLayers(s *videoingest.Scene, f int64) []videoingest.SceneLayer {
	var out []videoingest.SceneLayer
	for _, l := range s.Layers {
		if f >= s.StartFrame+int64(l.Delay) && (l.End == 0 || f < s.StartFrame+int64(l.End)) {
			// A new slot number, layer role or relative offsets are not
			// a visible composition change.
			l.Delay, l.End, l.AssetRole = 0, 0, ""
			out = append(out, l)
		}
	}
	return out
}

// Asset-slot or encoding changes alone are not visible. This deliberately
// proves only exact decoded still identity, not perceptual similarity.
func transitionImagesDiffer(a, b fineassets.Placement) bool {
	if a.SHA == b.SHA || !canonicalEditorialHash(a.SHA) || !canonicalEditorialHash(b.SHA) {
		return false
	}
	decode := func(p fineassets.Placement) image.Image {
		if len(p.JPEG) == 0 || len(p.JPEG) > 1<<20 || digest(p.JPEG) != p.SHA {
			return nil
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(p.JPEG))
		if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1024 || cfg.Height > 1024 {
			return nil
		}
		img, _, err := image.Decode(bytes.NewReader(p.JPEG))
		if err != nil {
			return nil
		}
		return img
	}
	before, after := decode(a), decode(b)
	if before == nil || after == nil {
		return false // Unreadable inputs cannot witness a new picture.
	}
	x, y := before.Bounds(), after.Bounds()
	if x.Size() != y.Size() {
		return true
	}
	for j := 0; j < x.Dy(); j++ {
		for i := 0; i < x.Dx(); i++ {
			r, g, b, a := before.At(i+x.Min.X, j+x.Min.Y).RGBA()
			u, v, w, z := after.At(i+y.Min.X, j+y.Min.Y).RGBA()
			if r != u || g != v || b != w || a != z {
				return true
			}
		}
	}
	return false
}

func transitionLayersDiffer(previous, incoming []videoingest.SceneLayer, plan videoingest.EditingPlan) bool {
	if len(previous) != len(incoming) {
		return true
	}
	for i, a := range previous {
		b := incoming[i]
		if a.Kind == "image" && b.Kind == "image" && a.Asset > 0 && a.Asset <= len(plan.Assets) &&
			b.Asset > 0 && b.Asset <= len(plan.Assets) && !transitionImagesDiffer(plan.Assets[a.Asset-1], plan.Assets[b.Asset-1]) {
			b.Asset = a.Asset // Same decoded still or no proof of a new still.
		}
		if !sameRecipeJSON(a, b) {
			return true
		}
	}
	return false
}

func transitionCaptionChanged(plan videoingest.EditingPlan, f int64) (bool, error) {
	display, err := plan.DisplayCaptions()
	if err != nil {
		return false, err
	}
	var before, after string
	for _, c := range display {
		if c.StartFrame <= f-1 && c.EndFrame > f-1 {
			before = c.Text
		}
		if c.StartFrame <= f && c.EndFrame > f {
			after = c.Text
		}
	}
	return after != "" && before != after, nil
}

func hardVisualBoundary(a, b *videoingest.Scene, old *videoingest.PrivateImageRange, f int64) bool {
	if a.EndFrame != f || b.StartFrame != f || a.FlashFrames != 0 || b.FlashFrames != 0 ||
		b.Presenter.Entry != 0 || b.PresenterContinuity != nil || len(b.PresenterMotion) != 0 ||
		old != nil && old.ExhibitTiming != nil && old.ExhibitTiming.Exit > 0 {
		return false
	}
	for _, l := range transitionLayers(b, f) {
		if l.Box.Entry != 0 || len(l.Keyframes) != 0 {
			return false
		}
	}
	return true
}

func plainTransitionPresenter(s *videoingest.Scene, r *videoingest.PrivateImageRange, f int64) bool {
	return r == nil && s.Presenter == videoingest.FullScenePresenter() && s.PresenterContinuity == nil &&
		len(s.PresenterMotion) == 0 && s.FlashFrames == 0 && len(transitionLayers(s, f)) == 0
}

func checkCompiledTransitions(p *paragraphVisualPlan, plan videoingest.EditingPlan, program videoingest.SceneProgram, c directorClock) error {
	if p != nil {
		c = withSpokenTableClock(c, *p, plan, plan.SourceTables)
	}
	specs, err := intendedTransitions(p, &plan)
	if err != nil {
		return err
	}
	for _, j := range specs {
		t := j.Evidence
		if j.Kind == "same_exhibit" && p.LocalDirector == localDirectorPolicy && *t.Cue < len(p.CueActions) && p.CueActions[*t.Cue].MaterialTrigger != nil {
			a := p.CueActions[*t.Cue]
			onset, err := cueActionFrame(a, c)
			if err != nil || t.Anchor != a.MaterialTrigger.Words || onset != *t.Frame {
				return fmt.Errorf("transition at cue %d differs from its independently verified local exhibit trigger", *t.Cue)
			}
		} else if err := verifyTransitionClock(t, c); err != nil {
			return err
		}
		f := *t.Frame
		a, b := transitionSceneAt(program, f-1), transitionSceneAt(program, f)
		if a == nil || b == nil {
			return fmt.Errorf("transition at cue %d has a compiled video gap", *t.Cue)
		}
		old, next := transitionRangeAt(plan, f-1), transitionRangeAt(plan, f)
		previous, incoming := transitionLayers(a, f-1), transitionLayers(b, f)
		show := func(r *videoingest.PrivateImageRange, l []videoingest.SceneLayer) bool {
			return r != nil && len(l) == 1 && l[0].Kind == "image" && l[0].Asset == r.Asset && l[0].Box.W > 0 && l[0].Box.H > 0
		}
		pass := false
		switch j.Kind {
		case "hold_presenter":
			changed, err := transitionCaptionChanged(plan, f)
			if err != nil {
				return err
			}
			pass = changed && plainTransitionPresenter(a, old, f-1) && plainTransitionPresenter(b, next, f)
		case "cut":
			pass = hardVisualBoundary(a, b, old, f) && (a.Presenter != b.Presenter || a.BackdropBlur != b.BackdropBlur ||
				transitionLayersDiffer(previous, incoming, plan) || (old == nil) != (next == nil))
			if t.First == "return_to_presenter" {
				pass = pass && plainTransitionPresenter(b, next, f)
			}
		case "reveal_exhibit":
			pass = hardVisualBoundary(a, b, old, f) && plainTransitionPresenter(a, old, f-1) && show(next, incoming) && next.Start == f
		case "same_exhibit":
			pass = hardVisualBoundary(a, b, old, f) && show(old, previous) && show(next, incoming) &&
				old.End == f && next.Start == f && old.ExhibitGroup == j.Subject && next.ExhibitGroup == j.Subject &&
				old.ExhibitInset && next.ExhibitInset && next.ExhibitTiming == nil &&
				old.Asset > 0 && old.Asset <= len(plan.Assets) && next.Asset > 0 && next.Asset <= len(plan.Assets) &&
				transitionImagesDiffer(plan.Assets[old.Asset-1], plan.Assets[next.Asset-1]) &&
				a.Presenter == b.Presenter && a.Background == b.Background && a.BackdropBlur == b.BackdropBlur &&
				previous[0].Box == incoming[0].Box
		}
		if !pass {
			return fmt.Errorf("transition at cue %d frame %d did not realize %s: keep %s, change first %s, clear at %d", *t.Cue, f, j.Kind, t.Keep, t.First, *t.Clear)
		}
	}
	return nil
}
