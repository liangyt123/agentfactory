package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type paragraphJoin struct {
	NextCue int    `json:"next_cue"`
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
}

type paragraphImageSlot struct {
	Cue     int    `json:"cue"`
	Purpose string `json:"purpose"`
	MinHold int64  `json:"min_hold_frames"`
}

func editorialReason(s string, max int) bool {
	n := utf8.RuneCountInString(s)
	return strings.TrimSpace(s) == s && n >= 5 && n <= max
}

func validateEditorialParagraphStructure(p paragraphVisualPlan, cues []videoingest.EditingCaption) error {
	if len(p.Beats) == 0 || len(p.Joins) != len(p.Beats)-1 {
		return errors.New("choose a specific supported join at every paragraph boundary")
	}
	next, total := 0, 0
	families := map[string]bool{}
	for i, b := range p.Beats {
		if b.FirstCue != next || b.LastCue < next || b.LastCue >= len(cues) ||
			!editorialReason(b.Goal, 160) || !editorialReason(b.Reason, 160) {
			return fmt.Errorf("paragraph %d must cover the next cues and explain its viewer goal and visual decision", i+1)
		}
		next = b.LastCue + 1
		if b.FullGraphic && b.Visual != "required_progression" {
			return errors.New("full_graphic is only available for a required progression")
		}
		switch b.Visual {
		case "presenter":
			if b.Family != "" || len(b.RevealCues) != 0 || b.MinHold != 0 || len(b.ImageSlots) != 0 {
				return errors.New("presenter-only paragraphs cannot silently request a visual")
			}
		case "required_images":
			if len(b.ImageSlots) == 0 || len(b.ImageSlots) > 6 || b.Family != "" || len(b.RevealCues) != 0 || b.MinHold != 0 {
				return errors.New("required_images needs 1–6 explicit image slots rather than borrowed progression fields")
			}
			last := b.FirstCue - 1
			for _, x := range b.ImageSlots {
				if x.Cue <= last || x.Cue > b.LastCue || !editorialReason(x.Purpose, 160) ||
					x.MinHold < 24 || x.MinHold > 180 || cues[x.Cue].EndFrame-cues[x.Cue].StartFrame < x.MinHold {
					return fmt.Errorf("required image slot at cue %d must name what viewers see and fit its minimum reading time", x.Cue)
				}
				last = x.Cue
			}
			total += len(b.ImageSlots)
		case "required_progression":
			if !privateCarryID.MatchString(b.Family) || families[b.Family] || len(b.RevealCues) < 2 ||
				len(b.RevealCues) > 8 || len(b.ImageSlots) != 0 || b.MinHold < 24 || b.MinHold > 180 ||
				b.RevealCues[len(b.RevealCues)-1] != b.LastCue {
				return errors.New("required progression needs a unique family, 2–8 adjacent reveals and its closing cue")
			}
			families[b.Family] = true
			last := b.FirstCue - 1
			for j, q := range b.RevealCues {
				if q <= last || q > b.LastCue || j > 0 && q != last+1 {
					return fmt.Errorf("required progression %s cannot skip a cue", b.Family)
				}
				last = q
			}
			if cues[b.LastCue].EndFrame-cues[b.LastCue].StartFrame < b.MinHold {
				return errors.New("last progression cue is shorter than its minimum visual hold")
			}
			total += len(b.RevealCues)
		default:
			return errors.New("choose presenter, required_images or required_progression; no optional visual")
		}
		if i == 0 {
			continue
		}
		j := p.Joins[i-1]
		if j.NextCue != b.FirstCue || !editorialReason(j.Reason, 160) {
			return fmt.Errorf("paragraph at cue %d has no matching justified join", b.FirstCue)
		}
		switch j.Kind {
		case "cut":
		case "hold_presenter":
		case "reveal_exhibit":
			if b.Visual == "presenter" {
				return errors.New("reveal_exhibit join needs a required next asset")
			}
		default:
			return fmt.Errorf("unsupported join at cue %d", j.NextCue)
		}
	}
	if next != len(cues) || total > 96 {
		return errors.New("paragraph recipe omits target cues or exceeds the visual budget")
	}
	return nil
}

func requireEditorialVisualFloor(p paragraphVisualPlan, rule templaterules.Rule) error {
	if p.Schema != paragraphEditorialSchema {
		return errors.New("production requires paragraph visual plan v2; replan rather than inherit optional visuals")
	}
	for _, b := range p.Beats {
		if b.Visual != "presenter" {
			return nil
		}
	}
	for _, m := range rule.Mechanisms {
		switch m.Structure {
		case "presenter-with-graphic", "full-graphic", "montage":
			return errors.New("a visual template cannot pass as an entirely presenter-only production")
		}
	}
	return nil
}

// Compile everything selected; reject independently approved but unrequested
// carry. An asset purpose is an editorial need, never an authorization.
func compileEditorialWindows(p paragraphVisualPlan, plan videoingest.EditingPlan, carry []privateCarryWindow, reveals map[int]int64) ([]privateCarryWindow, error) {
	if err := checkRequiredParagraphWindows(&p, plan.Captions, carry); err != nil {
		return nil, err
	}
	byFamily := map[string]paragraphVisualBeat{}
	for _, b := range p.Beats {
		if b.Visual == "required_progression" {
			byFamily[b.Family] = b
		}
	}
	out := make([]privateCarryWindow, 0, len(carry))
	for _, w := range carry {
		b, ok := byFamily[w.Family]
		if !ok {
			return nil, fmt.Errorf("approved exhibit %q is outside the current editorial recipe", w.Family)
		}
		if b.FullGraphic {
			first, approved := reveals[w.Asset]
			if !approved || first != w.Start || w.Asset < 1 || w.Asset > len(plan.Assets) || plan.Assets[w.Asset-1].SHA != w.AssetSHA {
				return nil, fmt.Errorf("full_graphic for %q requires the exact approved asset and reveal", w.Family)
			}
		}
		w.FullGraphic = b.FullGraphic
		out = append(out, w)
	}
	for _, b := range p.Beats {
		for _, want := range b.ImageSlots {
			cue := plan.Captions[want.Cue]
			var slots []privateCarryWindow
			for i, a := range plan.Assets {
				start, verified := reveals[i+1]
				if verified && start >= cue.StartFrame && a.Start == cue.StartFrame && a.End == cue.EndFrame && a.Text == cue.Text &&
					!a.Motion && cue.EndFrame-start >= want.MinHold {
					slots = append(slots, privateCarryWindow{Asset: i + 1, AssetSHA: a.SHA, Cue: want.Cue, Start: start, End: cue.EndFrame, BaseEnd: cue.EndFrame})
				}
			}
			if len(slots) != 1 {
				return nil, fmt.Errorf("required visual slot at cue %d needs exactly one approved image with adequate on-screen time", want.Cue)
			}
			out = append(out, slots[0])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out, nil
}

func editorialCutSlots(slots []sceneSlot, p *paragraphVisualPlan, cues []videoingest.EditingCaption) []sceneSlot {
	if p == nil {
		return slots
	}
	cuts := map[int64]bool{}
	for _, j := range p.Joins {
		if j.Kind == "cut" {
			cuts[cues[j.NextCue].StartFrame] = true
		}
	}
	var out []sceneSlot
	for _, s := range slots {
		var edges []int64
		for f := range cuts {
			if s.StartFrame < f && f < s.EndFrame {
				edges = append(edges, f)
			}
		}
		slices.Sort(edges)
		if len(edges) == 0 {
			out = append(out, s)
			continue
		}
		edges = append([]int64{s.StartFrame}, append(edges, s.EndFrame)...)
		for i := 1; i < len(edges); i++ {
			n := s
			n.StartFrame, n.EndFrame = edges[i-1], edges[i]
			n.Captions = nil
			for _, q := range cues {
				if q.StartFrame < n.EndFrame && q.EndFrame > n.StartFrame {
					n.Captions = append(n.Captions, q)
				}
			}
			out = append(out, n)
		}
	}
	return out
}

func checkEditorialJoins(p *paragraphVisualPlan, plan videoingest.EditingPlan, program videoingest.SceneProgram) error {
	if p == nil {
		return nil
	}
	at := func(f int64) *videoingest.Scene {
		i := sort.Search(len(program.Scenes), func(i int) bool { return program.Scenes[i].EndFrame > f })
		if i >= len(program.Scenes) || program.Scenes[i].StartFrame > f {
			return nil
		}
		return &program.Scenes[i]
	}
	clear := func(s *videoingest.Scene, f int64) bool {
		if s == nil || s.Presenter != videoingest.FullScenePresenter() || s.PresenterContinuity != nil || len(s.PresenterMotion) != 0 || s.FlashFrames != 0 {
			return false
		}
		for _, l := range s.Layers {
			e := s.EndFrame
			if l.End != 0 {
				e = s.StartFrame + int64(l.End)
			}
			if f >= s.StartFrame+int64(l.Delay) && f < e {
				return false
			}
		}
		return true
	}
	for _, j := range p.Joins {
		f := plan.Captions[j.NextCue].StartFrame
		switch j.Kind {
		case "cut":
			if s := at(f); s == nil || s.StartFrame != f {
				return fmt.Errorf("planned cut at cue %d was not realized", j.NextCue)
			}
		case "hold_presenter":
			if !clear(at(f-1), f-1) || !clear(at(f), f) {
				return fmt.Errorf("presenter hold interrupted at cue %d", j.NextCue)
			}
		case "reveal_exhibit":
			i := slices.IndexFunc(p.Beats, func(b paragraphVisualBeat) bool { return b.FirstCue == j.NextCue })
			b := p.Beats[i]
			q := b.FirstCue
			if b.Visual == "required_progression" {
				q = b.RevealCues[0]
			} else {
				q = b.ImageSlots[0].Cue
			}
			cue := plan.Captions[q]
			ok := false
			for _, r := range plan.PrivateImageRanges {
				if r.Start < cue.StartFrame || r.Start >= cue.EndFrame {
					continue
				}
				if s := at(r.Start); s != nil && s.StartFrame == r.Start && len(s.Layers) == 1 &&
					s.Layers[0].Kind == "image" && s.Layers[0].Asset == r.Asset && clear(at(r.Start-1), r.Start-1) {
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("no approved image takes over from presenter at cue %d", q)
			}
		}
	}
	// Intentional presenter passages allow existing source emphasis cards but
	// reject still-image or diagram layers that were never selected.
	for _, b := range p.Beats {
		if b.Visual != "presenter" {
			continue
		}
		first, last := plan.Captions[b.FirstCue].StartFrame, plan.Captions[b.LastCue].EndFrame
		for _, s := range program.Scenes {
			if s.StartFrame >= last || s.EndFrame <= first {
				continue
			}
			for _, l := range s.Layers {
				if l.Kind != "image" && l.Kind != "infographic" && l.Kind != "document" {
					continue
				}
				end := s.EndFrame
				if l.End != 0 {
					end = s.StartFrame + int64(l.End)
				}
				if s.StartFrame+int64(l.Delay) < last && end > first {
					return fmt.Errorf("unplanned asset in presenter paragraph at cue %d", b.FirstCue)
				}
			}
		}
	}
	return nil
}

func editorialPlanForReplay(ctx context.Context, store artifact.Store, r hfPlanRecord) (*paragraphVisualPlan, error) {
	if r.ParagraphEvidence == nil {
		if r.DirectorPolicy == audienceSkillStoryboardPolicy {
			return nil, errors.New("director checkpoint lacks the current paragraph plan; start a fresh run")
		}
		return nil, nil
	}
	if r.TemplateRule == nil {
		return nil, errors.New("editorial recipe missing fixed rule")
	}
	rule, err := readRuleResolution(ctx, store, *r.TemplateRule)
	if err != nil {
		return nil, err
	}
	return readParagraphVisualPlan(ctx, store, r, &rule)
}

func writeEditorialAssetNeeds(root string, p *paragraphVisualPlan) error {
	if root == "" {
		return nil
	}
	type need struct {
		FirstCue   int                  `json:"first_cue"`
		LastCue    int                  `json:"last_cue"`
		Purpose    string               `json:"purpose"`
		Family     string               `json:"family,omitempty"`
		RevealCues []int                `json:"reveal_cues,omitempty"`
		ImageSlots []paragraphImageSlot `json:"image_slots,omitempty"`
	}
	var n []need
	for _, b := range p.Beats {
		if b.Visual != "presenter" {
			n = append(n, need{b.FirstCue, b.LastCue, b.Goal, b.Family, b.RevealCues, b.ImageSlots})
		}
	}
	return writeLocalVideoJSON(filepath.Join(root, "editorial-asset-needs.json"), map[string]any{
		"schema": "agentfactory.editorial-asset-needs/v1", "source_sha256": p.SourceSHA, "caption_clock_sha256": p.CaptionSHA,
		"resolved_rule_sha256": p.RuleSHA, "required_visuals": n,
	})
}

// Include boundary context in both adjacent storyboard batches and in the
// independent review; a hard validator must not rely on undisclosed inputs.
func editorialJoinsForRange(p *paragraphVisualPlan, cues []videoingest.EditingCaption, start, end int64) []paragraphJoin {
	if p == nil {
		return nil
	}
	var out []paragraphJoin
	for _, j := range p.Joins {
		f := cues[j.NextCue].StartFrame
		if f >= start-15 && f <= end+15 {
			out = append(out, j)
		}
	}
	return out
}
