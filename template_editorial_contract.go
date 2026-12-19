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
	Transition *editorialTransition `json:"transition,omitempty"`
	NextCue    int                  `json:"next_cue"`
	Kind       string               `json:"kind"`
	Reason     string               `json:"reason"`
}

type documentaryField struct {
	Cue     int    `json:"cue"`
	Excerpt string `json:"excerpt"`
}

const exhibitThenInset = "exhibit_then_inset"
const exhibitDissolve = "exhibit_then_inset_dissolve"

type paragraphImageSlot struct {
	PublisherAsTitle bool `json:"private_publisher_as_title,omitempty"`

	EvidenceJob  string             `json:"evidence_job,omitempty"`
	HoldThrough  *int               `json:"hold_through_cue,omitempty"`
	Presentation string             `json:"presentation,omitempty"`
	Use          string             `json:"use"`
	Fields       []documentaryField `json:"fields,omitempty"`
	Cue          int                `json:"cue"`
	Purpose      string             `json:"purpose"`
	MinHold      int64              `json:"min_hold_frames"`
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
	var intents []cueVisualIntent
	for _, a := range p.CueActions {
		intents = append(intents, a.cueVisualIntent)
	}
	for i, b := range p.Beats {
		if b.FirstCue != next || b.LastCue < next || b.LastCue >= len(cues) ||
			!editorialReason(b.Goal, 160) || !editorialReason(b.Reason, 160) {
			return fmt.Errorf("paragraph %d must cover the next cues and explain its viewer goal and visual decision", i+1)
		}
		next = b.LastCue + 1
		if err := validateParagraphAudience(p.EvidenceStudy != nil, b, cues); err != nil {
			return fmt.Errorf("director brief cues %d–%d: %w", b.FirstCue, b.LastCue, err)
		}
		if b.ExhibitInset && (b.Visual != "required_progression" || b.FullGraphic) {
			return errors.New("exhibit inset progression needs an exclusive required visual family")
		}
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
				if x.PublisherAsTitle && (p.LocalDirector != localDirectorPolicy || x.Use != "source_evidence" || x.Presentation != "") {
					return fmt.Errorf("cue %d: a compact publisher heading is a private static source layout only", x.Cue)
				}
				if x.Use == standaloneDiagramUse && (p.EvidenceStudy == nil || p.CoverageInventory == nil || x.HoldThrough != nil || x.EvidenceJob != "" || len(x.Fields) != 0) {
					return fmt.Errorf("cue %d: standalone diagram requires a locked single-cue inventory and no documentary or hold fields", x.Cue)
				}
				if x.Use == licensedPhoto && (p.CoverageInventory == nil || x.HoldThrough != nil || x.EvidenceJob != "" || len(x.Fields) != 0 || x.Presentation != "") {
					return fmt.Errorf("cue %d: photo must be a coverage-bound standalone example without borrowed facts, carry or exhibit timing", x.Cue)
				}
				if p.EvidenceStudy != nil && x.Use != "source_evidence" && x.Use != standaloneDiagramUse && x.Use != licensedPhoto {
					return fmt.Errorf("source evidence cue %d: evidence-study plan requires an explicit source job rather than an old card", x.Cue)
				}
				if x.Use == "source_evidence" {
					if p.EvidenceStudy == nil || !videoingest.IsSourceEvidenceJob(x.EvidenceJob) || len(x.Fields) != 0 || x.Presentation == exhibitDissolve {
						return fmt.Errorf("source evidence cue %d: missing approved layout or incompatible source job", x.Cue)
					}
				} else if x.EvidenceJob != "" {
					return fmt.Errorf("source evidence cue %d: evidence job cannot be hidden in an explanation slot", x.Cue)
				}
				if x.Cue <= last || x.Cue > b.LastCue {
					return fmt.Errorf("image at cue %d is outside its ordered paragraph", x.Cue)
				}
				lastCue := x.Cue
				if x.HoldThrough != nil {
					lastCue = *x.HoldThrough
					if lastCue <= x.Cue || lastCue > min(x.Cue+2, b.LastCue) || x.Presentation == "" && !staticSpokenTableHold(p, x) && !localEvidenceHold(p, x.Cue, x.HoldThrough) {
						return fmt.Errorf("exhibit at cue %d cannot hold across another subject", x.Cue)
					}
				}
				if !editorialReason(x.Purpose, 160) || x.MinHold < 24 || x.MinHold > 180 ||
					cues[lastCue].EndFrame-cues[x.Cue].StartFrame < x.MinHold {
					return fmt.Errorf("required image slot at cue %d must name what viewers see and fit its minimum reading time", x.Cue)
				}
				if x.Presentation != "" && x.Presentation != exhibitThenInset && x.Presentation != exhibitDissolve {
					return fmt.Errorf("unsupported required image presentation at cue %d", x.Cue)
				}
				if err := validateDocumentaryFields(x, cues); err != nil {
					return fmt.Errorf("required image slot at cue %d: %w", x.Cue, err)
				}
				last = lastCue
			}
			total += len(b.ImageSlots)
		case "required_progression":
			if !privateCarryID.MatchString(b.Family) || families[b.Family] || len(b.RevealCues) < 2 ||
				len(b.RevealCues) > 8 || len(b.ImageSlots) != 0 || b.MinHold < 24 || b.MinHold > 180 ||
				b.RevealCues[len(b.RevealCues)-1] != b.LastCue && !audienceHasCaptionTail(b) {
				return errors.New("required progression needs a unique family, 2–8 adjacent reveals and its closing cue")
			}
			families[b.Family] = true
			last := b.FirstCue - 1
			for j, q := range b.RevealCues {
				if q <= last || q > b.LastCue || j > 0 && !authorizedCueGap(last, q, intents) {
					return fmt.Errorf("required progression %s cannot skip an unapproved continuation cue", b.Family)
				}
				last = q
			}
			if cues[b.LastCue].EndFrame-cues[last].StartFrame < b.MinHold {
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
type exhibitScope struct {
	rule  *templaterules.ExhibitTiming
	holds map[int]int
}

func compileEditorialWindows(p paragraphVisualPlan, plan videoingest.EditingPlan, carry []privateCarryWindow, reveals map[int]int64, scopes ...exhibitScope) ([]privateCarryWindow, error) {
	var scope exhibitScope
	if len(scopes) > 0 {
		scope = scopes[0]
	}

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
		if b.ExhibitInset {
			if w.Asset < 1 || w.Asset > len(plan.Assets) || !plan.Assets[w.Asset-1].Synthetic {
				return nil, errors.New("measured exhibit progression needs independently staged illustration states")
			}
			w.ExhibitInset = true
			w.ExhibitGroup = w.Family
			if w.Cue == b.RevealCues[0] {
				end := plan.Captions[b.LastCue].EndFrame
				d, e, h, _, err := scope.rule.Fit(end-w.Start, b.MinHold, false)
				if err != nil {
					return nil, fmt.Errorf("exhibit progression %s: %w", b.Family, err)
				}
				w.Timing = &videoingest.PrivateExhibitTiming{Dwell: d, Enter: e, Stable: h}
			}
		}
		out = append(out, w)
	}
	for _, b := range p.Beats {
		for _, want := range b.ImageSlots {
			cue := plan.Captions[want.Cue]
			end := cue.EndFrame
			if want.HoldThrough != nil {
				if q := *want.HoldThrough; q <= want.Cue || q > min(want.Cue+2, b.LastCue) || q >= len(plan.Captions) {
					return nil, errors.New("exhibit hold would cross the approved subject")
				}
				if want.Presentation == "" && !staticSpokenTableHold(p, want) && !localEvidenceHold(p, want.Cue, want.HoldThrough) {
					return nil, errors.New("effect-free cross-cue hold needs a scoped same-subject spoken-table row")
				}
				end = plan.Captions[*want.HoldThrough].EndFrame
				// If the last caption has only a rounding frame after it,
				// don't introduce a misleading one-frame presenter flash.
				if *want.HoldThrough == len(plan.Captions)-1 && plan.Frames-end == 1 {
					end = plan.Frames
				}
			}
			var slots []privateCarryWindow
			for i, a := range plan.Assets {
				start, verified := reveals[i+1]
				q, extended := scope.holds[i+1]
				pause := extended && q == want.Cue && (want.Use == "source_evidence" || want.Use == licensedPhoto) && want.HoldThrough == nil && q+1 < len(plan.Captions)
				slotEnd := end
				if pause {
					slotEnd = plan.Captions[q+1].StartFrame
				}
				if !verified || start < cue.StartFrame || a.Start != cue.StartFrame || a.End != cue.EndFrame || a.Text != cue.Text || a.Motion || slotEnd-start < want.MinHold {
					continue
				}
				if want.HoldThrough != nil && (!extended || q != *want.HoldThrough) || want.HoldThrough == nil && extended && !pause {
					clipped := want.Use == "source_evidence" && extended && localEvidenceHold(p, want.Cue, want.HoldThrough) && (want.HoldThrough == nil || *want.HoldThrough < q)
					if !clipped {
						return nil, fmt.Errorf("exhibit hold at cue %d lacks matching independent approval", want.Cue)
					}
				}
				z := privateCarryWindow{Asset: i + 1, AssetSHA: a.SHA, Cue: want.Cue, Start: start, End: slotEnd, BaseEnd: cue.EndFrame}
				if want.Presentation != "" {
					d, e, h, x, err := scope.rule.Fit(slotEnd-start, want.MinHold, want.Presentation == exhibitDissolve)
					if err != nil {
						return nil, fmt.Errorf("exhibit cue %d: %w", want.Cue, err)
					}
					z.ExhibitInset = true
					z.Timing = &videoingest.PrivateExhibitTiming{Dwell: d, Enter: e, Stable: h, Exit: x}
				}
				slots = append(slots, z)
			}
			if len(slots) != 1 {
				return nil, fmt.Errorf("required visual slot at cue %d needs exactly one approved image with adequate on-screen time", want.Cue)
			}
			out = append(out, slots[0])
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	for i := 1; i < len(out); i++ {
		if out[i].Start < out[i-1].End {
			return nil, errors.New("approved visual windows must not overlap")
		}
	}
	return out, nil
}

func editorialCutSlots(slots []sceneSlot, p *paragraphVisualPlan, cues []videoingest.EditingCaption, clocks ...directorClock) []sceneSlot {
	if p == nil {
		return slots
	}
	cuts := map[int64]bool{}
	for _, j := range p.Joins {
		if j.Kind == "cut" {
			cuts[cues[j.NextCue].StartFrame] = true
		}
	}
	// Explicit presenter returns reserve the authored boundary before scene decisions.
	if len(clocks) == 1 {
		for _, a := range p.CueActions {
			if a.Kind == cueScene && a.In == nil {
				if f, err := cueActionFrame(a, clocks[0]); err == nil && f > 0 {
					cuts[f] = true
				}
			}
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

func checkEditorialJoins(p *paragraphVisualPlan, plan videoingest.EditingPlan, program videoingest.SceneProgram, clocks ...directorClock) error {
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
	if p.Project != nil {
		if len(clocks) != 1 {
			return errors.New("source-bound editorial transitions require an approved caption and word clock")
		}
		if err := checkCompiledCueActions(p, plan, program, clocks[0]); err != nil {
			return err
		}
		if err := checkCompiledTransitions(p, plan, program, clocks[0]); err != nil {
			return err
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

type editorialAssetNeed struct {
	FirstCue   int                  `json:"first_cue"`
	LastCue    int                  `json:"last_cue"`
	Purpose    string               `json:"purpose"`
	Family     string               `json:"family,omitempty"`
	RevealCues []int                `json:"reveal_cues,omitempty"`
	ImageSlots []paragraphImageSlot `json:"image_slots,omitempty"`
	Channel    string               `json:"channel,omitempty"`
	Anchor     string               `json:"spoken_anchor,omitempty"`
}

func writeEditorialAssetNeeds(root string, p *paragraphVisualPlan) error {
	if root == "" {
		return nil
	}

	var n []editorialAssetNeed
	for _, b := range p.Beats {
		if b.Visual != "presenter" {
			n = append(n, editorialAssetNeed{FirstCue: b.FirstCue, LastCue: b.LastCue, Purpose: b.Goal, Family: b.Family, RevealCues: b.RevealCues, ImageSlots: b.ImageSlots})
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
