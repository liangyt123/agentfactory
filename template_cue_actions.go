package main

import (
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/videoingest"
	"slices"
	"strings"
)

const (
	cueContinue = "continue"
	cueReplace  = "replace_layer"
	cueScene    = "new_scene"
)

// Planning owns the cue-by-cue intent before materials exist. The final
// Director binds the immutable intent to executable, individually verified layers.
type cueVisualIntent struct {
	Cue      *int   `json:"cue"`
	Kind     string `json:"kind"`
	Anchor   string `json:"spoken_anchor"`
	Subject  string `json:"subject"`
	Material string `json:"material_channel,omitempty"`
}
type cueLayerRef struct {
	ID  string `json:"asset_id"`
	SHA string `json:"sha256"`
}
type cueFocusChange struct {
	Composition string `json:"composition,omitempty"`

	Before string `json:"before_spoken"`
	After  string `json:"after_spoken"`
	Style  string `json:"transition"`
}

type cueVisualAction struct {
	MaterialTrigger *assetRevealAnchor `json:"private_material_trigger,omitempty"`
	Focus           *cueFocusChange    `json:"focus_change,omitempty"`

	EntryAnchor string `json:"entry_spoken_anchor,omitempty"`
	cueVisualIntent
	Clock     string       `json:"anchor_clock"`
	Keep      string       `json:"keep"`
	Out       *cueLayerRef `json:"outgoing_layer,omitempty"`
	In        *cueLayerRef `json:"incoming_layer,omitempty"`
	MinStable int64        `json:"min_stable_frames,omitempty"`
	Exit      string       `json:"exit_condition"`
}

func precedingCueChange(n int, cue func(int) cueVisualIntent) int {
	for n--; n >= 0; n-- {
		if cue(n).Kind != cueContinue {
			return n
		}
	}
	return -1
}

func authorizedCueGap(first, last int, intents []cueVisualIntent) bool {
	if last == first+1 {
		return true
	}
	if first < 0 || last <= first || last >= len(intents) || intents[last].Kind != cueReplace || intents[first].Subject != intents[last].Subject {
		return false
	}
	for _, a := range intents[first+1 : last] {
		if a.Kind != cueContinue || a.Material != "" || a.Subject != intents[first].Subject {
			return false
		}
	}
	return true
}
func validateCueOutline(inv filmCoverageInventory, cues []videoingest.EditingCaption) error {
	if len(cues) == 0 || len(inv.CueIntents) != len(cues) {
		return errors.New("planning must classify every approved cue before preparing assets")
	}
	visual := map[int]string{}
	for _, x := range inv.Items {
		if x.Channel != "caption" {
			if x.Cue < 0 || x.Cue >= len(cues) || visual[x.Cue] != "" && visual[x.Cue] != x.Channel {
				return fmt.Errorf("cue %d has incompatible visual needs", x.Cue)
			}
			visual[x.Cue] = x.Channel
		}
	}
	for i, a := range inv.CueIntents {
		if a.Cue == nil || *a.Cue != i || !exactBriefAnchor(cues[i].Text, a.Anchor) || !editorialReason(a.Subject, 140) || a.Material != visual[i] {
			return fmt.Errorf("cue %d needs its exact spoken anchor, subject and independent source channel", i)
		}
		switch a.Kind {
		case cueContinue:
			if i == 0 || a.Material != "" || a.Subject != inv.CueIntents[i-1].Subject {
				return fmt.Errorf("cue %d continuation cannot add a visual or change subject", i)
			}
		case cueReplace:
			prev := precedingCueChange(i, func(j int) cueVisualIntent { return inv.CueIntents[j] })
			if prev < 0 || (a.Material != "diagram" && a.Material != licensedPhoto) || inv.CueIntents[prev].Material != a.Material || !authorizedCueGap(prev, i, inv.CueIntents) || a.Subject != inv.CueIntents[prev].Subject {
				return fmt.Errorf("cue %d same-scene replacement must request a new state of the existing exhibit", i)
			}
		case cueScene:
		default:
			return fmt.Errorf("cue %d requires continue, replace_layer or new_scene", i)
		}
		if a.Material != "" {
			match := false
			for _, need := range inv.Items {
				match = match || need.Cue == i && need.Channel == a.Material && strings.Contains(need.Anchor, a.Anchor)
			}
			if !match {
				return fmt.Errorf("cue %d source need must bind to the planned spoken anchor before sourcing", i)
			}
		}
	}
	return nil
}
func validCueLayer(a *cueLayerRef) bool {
	return a != nil && privateCarryID.MatchString(a.ID) && canonicalEditorialHash(a.SHA)
}
func bindCueActions(p paragraphVisualPlan, inv filmCoverageInventory) error {
	if len(inv.CueIntents) == 0 && len(p.CueActions) == 0 {
		return nil
	} // historical replay only; native preparation requires all intents
	if len(inv.CueIntents) == 0 || len(p.CueActions) != len(inv.CueIntents) {
		return errors.New("director must execute every independently locked cue intent")
	}
	for i, a := range p.CueActions {
		bad := func(msg string) error { return fmt.Errorf("cue %d: %s", i, msg) }
		if !sameRecipeJSON(a.cueVisualIntent, inv.CueIntents[i]) {
			return bad("director cannot change the locked subject, channel, spoken anchor or visual class")
		}
		if (a.Clock != "cue" && a.Clock != "word") || a.In != nil && !validCueLayer(a.In) || a.Out != nil && !validCueLayer(a.Out) {
			return bad("invalid cue action clock or exact asset identity")
		}
		if a.MaterialTrigger != nil && (p.LocalDirector != localDirectorPolicy || a.EntryAnchor != "" || (a.Kind != cueScene && a.Kind != cueReplace) || a.Material == "" || a.In == nil || a.Clock != "word") {
			return bad("only a private sourced material action can use a separate independent trigger")
		}
		if a.EntryAnchor != "" && (a.In == nil || a.Kind != cueScene || a.Clock != "word" || !strings.Contains(a.EntryAnchor, a.Anchor)) {
			return bad("independent material entry must include the locked spoken anchor")
		}
		switch a.Kind {
		case cueContinue:
			if a.Clock != "cue" || a.Keep != "current_visual" || a.In != nil || a.Out != nil || a.MinStable != 0 || a.Exit != "unchanged" {
				return bad("continuation cannot insert an effect or replace a layer")
			}
		case cueReplace:
			if i == 0 || a.Clock != "word" || a.Keep != "exhibit_backdrop" || a.In == nil || a.Out == nil || *a.In == *a.Out {
				return bad("same-scene replacement needs an audible word and two distinct exact layers")
			}
			prev := precedingCueChange(i, func(j int) cueVisualIntent { return p.CueActions[j].cueVisualIntent })
			if prev < 0 || p.CueActions[prev].In == nil || *p.CueActions[prev].In != *a.Out {
				return bad("outgoing layer is not the previous foreground")
			}
		case cueScene:
			if a.Keep != "none" || (a.Material == "") != (a.In == nil) {
				return bad("new scene must establish a different composition with its planned material or presenter")
			}
		default:
			return bad("unknown cue action")
		}
		if a.In == nil {
			if a.Kind == cueScene && (a.Exit != "at_anchor" || a.MinStable != 0) {
				return bad("presenter scene must resolve at its spoken anchor")
			}
		} else {
			if a.MinStable < 1 || a.MinStable > 900 {
				return bad("new material needs a minimum stable reading hold")
			}
			switch a.Exit {
			case "next_layer", "cue_end", "approved_hold", "clip_end":
			default:
				return bad("new layer needs an executable exit condition")
			}
		}
	}
	return nil
}
func cueActionFrame(a cueVisualAction, c directorClock) (int64, error) {
	if a.Cue == nil || *a.Cue < 0 || *a.Cue >= len(c.Cues) {
		return 0, errors.New("cue action has no verified clock")
	}
	i := *a.Cue
	q := c.Cues[i]
	if a.MaterialTrigger != nil {
		f := *a.MaterialTrigger
		if a.Clock != "word" || (a.Kind != cueScene && a.Kind != cueReplace) || a.Material == "" || a.In == nil || !matchPrivateCarryWord(q, c.Words, privateCarryReveal{
			Claim: f.Claim, Anchor: f.Words, FirstWord: f.First, LastWord: f.Last, Frame: f.Frame,
		}) {
			return 0, fmt.Errorf("cue %d lacks its independently verified material word onset", i)
		}
		return f.Frame, nil
	}
	if a.Clock == "cue" && exactBriefAnchor(q.Text, a.Anchor) {
		return q.StartFrame, nil
	}
	if a.Clock == "word" {
		anchor := a.Anchor
		if a.EntryAnchor != "" {
			anchor = a.EntryAnchor
		}
		if row, ok := c.tableOnsets[i]; ok && a.Kind == cueScene && a.Material == "evidence" && row.Anchor == anchor {
			return row.Frame, nil
		}
		if a.EntryAnchor != "" {
			anchor = a.EntryAnchor
			if !exactBriefAnchor(q.Text, anchor) {
				return 0, errors.New("entry anchor differs from approved cue")
			}
			// For an approved whole-cue word span, use its actual first word (not its caption edge).
			if anchor == q.Text {
				for _, w := range c.Words {
					if w.Frame >= q.StartFrame && w.Frame < q.EndFrame {
						return w.Frame, nil
					}
				}
			}
		}
		if (a.Material == licensedPhoto || a.Focus != nil) && anchor == q.Text {
			// A photo may replace on the first word of a complete approved contrast.
			// Require its exact bounded source word span, not just the caption edge.
			first := slices.IndexFunc(c.Words, func(w sourceOnset) bool { return w.Frame >= q.StartFrame })
			if first >= 0 {
				end := first
				for end < len(c.Words) && c.Words[end].Frame < q.EndFrame {
					end++
				}
				if matchPrivateCarryWord(q, c.Words, privateCarryReveal{Claim: q.Text, Anchor: q.Text, FirstWord: first, LastWord: end - 1, Frame: c.Words[first].Frame}) {
					return c.Words[first].Frame, nil
				}
			}
		}

		if x, ok := c.window(i, anchor, q.StartFrame, q.EndFrame); ok {
			return x.First, nil
		}
	}
	return 0, fmt.Errorf("cue %d action does not resolve to the required approved spoken onset", i)
}
func cueLayerMatches(layer *cueLayerRef, p videoingest.EditingPlan, k int) bool {
	return layer != nil && k >= 1 && k <= len(p.Assets) && layer.ID == p.Assets[k-1].ID && layer.SHA == p.Assets[k-1].SHA
}

// The ordinary storyboard reserves and renders these verified windows. This
// compiler uses the spoken actions to enforce which ready material replaces
// the current state, how long it stays readable, and the real exit condition.
func compileCueActions(p *paragraphVisualPlan, edit videoingest.EditingPlan, c directorClock, ws []privateCarryWindow) error {
	if p == nil || len(p.CueActions) == 0 {
		return nil
	}
	if len(p.CueActions) != len(c.Cues) {
		return errors.New("incomplete cue action plan before storyboard")
	}
	byCue := map[int]int{}
	for i, w := range ws {
		byCue[w.Cue] = i
	}
	needed := map[int]bool{}
	var missing []int
	for i, a := range p.CueActions {
		if _, ok := byCue[i]; a.In != nil && !ok {
			missing = append(missing, i)
		}
	}
	if len(missing) != 0 {
		return &missingEditorialAssets{missing}
	}
	for i, a := range p.CueActions {
		at, e := cueActionFrame(a, c)
		if e != nil {
			return e
		}
		if a.In == nil {
			continue
		}
		j := byCue[i]
		needed[i] = true
		w := &ws[j]
		if !cueLayerMatches(a.In, edit, w.Asset) || w.Start != at {
			return fmt.Errorf("cue %d needs its exact verified material at the spoken reveal", i)
		}
		if a.Kind == cueReplace {
			if j == 0 || !adjacentReplacement(ws[j-1], *w, a.Material) || w.Timing != nil || ws[j-1].End != at || !cueLayerMatches(a.Out, edit, ws[j-1].Asset) {
				return fmt.Errorf("cue %d replacement must clear the actual old foreground at the word without restarting the scene", i)
			}
			if !transitionImagesDiffer(edit.Assets[ws[j-1].Asset-1], edit.Assets[w.Asset-1]) {
				return fmt.Errorf("cue %d replacement has no distinct decoded new foreground", i)
			}
		} else if j > 0 && w.ExhibitGroup != "" && ws[j-1].ExhibitGroup == w.ExhibitGroup {
			return fmt.Errorf("cue %d cannot turn an internal exhibit layer into a cut", i)
		}
		// Derive the interval from the action and verified clock. The prior
		// material approval is an authorization boundary, not an authoring input.
		end := w.End
		switch a.Exit {
		case "next_layer":
			if j+1 < len(ws) {
				nextCue := ws[j+1].Cue
				if nextCue < 0 || nextCue >= len(p.CueActions) {
					return fmt.Errorf("cue %d outgoing layer has an invalid next cue", i)
				}
				next, err := cueActionFrame(p.CueActions[nextCue], c)
				if err != nil {
					return err
				}
				end = next
			}
		case "cue_end":
			end = c.Cues[i].EndFrame
		case "clip_end":
			end = edit.Frames
		}
		if w.End != end {
			return fmt.Errorf("cue %d derives an exit outside the independently approved material interval", i)
		}
		w.Start, w.End = at, end
		if a.Kind == cueReplace {
			ws[j-1].End = at
		}
		ready, until := w.Start, w.End
		if w.Timing != nil {
			ready += w.Timing.Dwell + w.Timing.Enter
			until -= w.Timing.Exit
		}
		if until-ready < a.MinStable {
			return fmt.Errorf("cue %d needs %d stable frames after entry/before exit, has %d", i, a.MinStable, until-ready)
		}
		valid := false
		switch a.Exit {
		case "next_layer":
			valid = j+1 < len(ws) && ws[j+1].Start == w.End && adjacentReplacement(*w, ws[j+1], a.Material)
		case "cue_end":
			valid = w.End == c.Cues[i].EndFrame
		case "approved_hold":
			valid = w.End > c.Cues[i].EndFrame
		case "clip_end":
			valid = w.End == edit.Frames && i == len(c.Cues)-1
		}
		if !valid {
			return fmt.Errorf("cue %d declared exit differs from the verified exclusive end", i)
		}
	}
	for _, w := range ws {
		if !needed[w.Cue] {
			return fmt.Errorf("cue %d visual is not authorized by a planned action", w.Cue)
		}
	}
	return nil
}

func checkCompiledCueActions(p *paragraphVisualPlan, edit videoingest.EditingPlan, program videoingest.SceneProgram, c directorClock) error {
	c = withSpokenTableClock(c, *p, edit, edit.SourceTables)
	for _, a := range p.CueActions {
		f, e := cueActionFrame(a, c)
		if e != nil {
			return e
		}
		if f <= 0 || *a.Cue == 0 && a.In == nil {
			continue
		}
		old, next := transitionSceneAt(program, f-1), transitionSceneAt(program, f)
		if old == nil || next == nil {
			return fmt.Errorf("cue %d compiled action has a video gap", *a.Cue)
		}
		oldRange, nextRange := transitionRangeAt(edit, f-1), transitionRangeAt(edit, f)
		prev, in := transitionLayers(old, f-1), transitionLayers(next, f)
		switch a.Kind {
		case cueContinue:
			if transitionLayersDiffer(prev, in, edit) || old.Presenter != next.Presenter || old.Background != next.Background || old.BackdropBlur != next.BackdropBlur || old != next && !hardVisualBoundary(old, next, oldRange, f) {
				return fmt.Errorf("cue %d ordinary continuation got an unplanned cut, layer or effect", *a.Cue)
			}
		case cueReplace:
			if oldRange == nil || nextRange == nil || !cueLayerMatches(a.Out, edit, oldRange.Asset) || !cueLayerMatches(a.In, edit, nextRange.Asset) || !adjacentReplacement(privateCarryWindow{Photo: oldRange.Photo, ExhibitGroup: oldRange.ExhibitGroup}, privateCarryWindow{Photo: nextRange.Photo, ExhibitGroup: nextRange.ExhibitGroup}, a.Material) || !hardVisualBoundary(old, next, oldRange, f) || len(prev) != 1 || len(in) != 1 || prev[0].Kind != "image" || in[0].Kind != "image" || prev[0].Asset != oldRange.Asset || in[0].Asset != nextRange.Asset || prev[0].Box != in[0].Box || old.Presenter != next.Presenter || old.Background != next.Background || old.BackdropBlur != next.BackdropBlur {
				return fmt.Errorf("cue %d did not execute the same-scene layer replacement", *a.Cue)
			}
		case cueScene:
			if a.In == nil {
				// A planned change of subject is not necessarily a visual cut.
				// When bare presenter footage already runs across the cue boundary,
				// no outgoing graphic exists to clear. Never signal a visual return
				// or fabricate an effect in order to satisfy this rhetorical change.
				if a.Out == nil && oldRange == nil && nextRange == nil && plainTransitionPresenter(old, nil, f-1) &&
					plainTransitionPresenter(next, nil, f) && old.Background == next.Background && old.BackdropBlur == next.BackdropBlur &&
					(old == next || hardVisualBoundary(old, next, nil, f)) {
					continue
				}
				if !plainTransitionPresenter(next, nextRange, f) || !hardVisualBoundary(old, next, oldRange, f) || (plainTransitionPresenter(old, oldRange, f-1) && old.Background == next.Background) || (a.Out == nil) != (oldRange == nil) || oldRange != nil && !cueLayerMatches(a.Out, edit, oldRange.Asset) {
					return fmt.Errorf("cue %d planned presenter return did not clear its outgoing composition", *a.Cue)
				}
			} else if nextRange == nil || !cueLayerMatches(a.In, edit, nextRange.Asset) || !hardVisualBoundary(old, next, oldRange, f) || !transitionLayersDiffer(prev, in, edit) {
				return fmt.Errorf("cue %d planned new-scene material did not make a genuine visible change", *a.Cue)
			}
		}
	}
	return nil
}
