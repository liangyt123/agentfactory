package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

const localDirectorPolicy = "locked-cue-local/v1"

// These intervals are maximum permissions, not extra frames. A shorter
// placement may not turn into an earlier reveal or cross a locked topic.
func localEvidenceHold(p paragraphVisualPlan, cue int, through *int) bool {
	if p.LocalDirector != localDirectorPolicy || cue < 0 || cue >= len(p.CueActions) || p.CueActions[cue].Material != "evidence" {
		return false
	}
	if through == nil {
		return true
	}
	if *through <= cue || *through >= len(p.CueActions) {
		return false
	}
	for _, a := range p.CueActions[cue+1 : *through+1] {
		if a.Kind != cueContinue || a.Subject != p.CueActions[cue].Subject || a.Material != "" {
			return false
		}
	}
	return true
}

type localDirectorBlock struct {
	First, Last int
	Family      string
}

func localDirectorBlocks(reveal assetRevealApproval, carry []privateCarryWindow, inv filmCoverageInventory) ([]localDirectorBlock, map[int]int, error) {
	images := map[int]assetRevealImage{}
	for _, im := range reveal.Images {
		images[im.Cue] = im
	}
	families := map[int]localDirectorBlock{}
	for i := 0; i < len(carry); {
		first, last := carry[i].Cue, carry[i].Cue
		family := carry[i].Family
		for i < len(carry) && carry[i].Family == family {
			last = carry[i].Cue
			if carry[i].CaptionTail != nil {
				last = carry[i].CaptionTail.Cue
			}
			i++
		}
		for n := first; n <= last; n++ {
			if _, ok := families[n]; ok {
				return nil, nil, fmt.Errorf("cue %d has overlapping approved visual progressions", n)
			}
			families[n] = localDirectorBlock{first, last, family}
		}
	}
	holds := map[int]int{}
	for _, im := range reveal.Images {
		if im.HoldThrough == nil {
			continue
		}
		if im.SourceEvidence == nil {
			return nil, nil, fmt.Errorf("cue %d lacks an independently approved type for its cross-cue hold", im.Cue)
		}
		q := im.Cue
		for i := q + 1; i <= *im.HoldThrough && i < len(inv.CueIntents); i++ {
			x := inv.CueIntents[i]
			if x.Kind != cueContinue || x.Subject != inv.CueIntents[im.Cue].Subject || x.Material != "" {
				break
			}
			q = i
		}
		if q > im.Cue {
			holds[im.Cue] = q
		}
	}
	var out []localDirectorBlock
	for i := 0; i < len(inv.CueIntents); {
		if b, ok := families[i]; ok {
			if i != b.First {
				return nil, nil, fmt.Errorf("cue %d cannot split the approved visual progression", i)
			}
			out = append(out, b)
			i = b.Last + 1
			continue
		}
		j, count := i, 0
		for j < len(inv.CueIntents) && j-i < 12 {
			if _, ok := families[j]; ok {
				break
			}
			if _, ok := images[j]; ok {
				if count == 6 {
					break
				}
				count++
			}
			if q, held := holds[j]; held {
				if q-i >= 12 {
					break
				}
				for n := j + 1; n <= q; n++ {
					if _, ok := families[n]; ok {
						return nil, nil, fmt.Errorf("cue %d's hold overlaps a required progression", j)
					}
				}
				j = q
			}
			j++
		}
		if j <= i {
			return nil, nil, fmt.Errorf("cue %d cannot fit a bounded visual paragraph", i)
		}
		out = append(out, localDirectorBlock{i, j - 1, ""})
		i = j
	}
	return out, holds, nil
}

func localFramePtr(n int64) *int64 { return &n }

func localMoment(i int, cue videoingest.EditingCaption, intent cueVisualIntent, inventory filmCoverageInventory, im *assetRevealImage) (audienceMoment, error) {
	m := audienceMoment{Cue: i, Anchor: intent.Anchor, Treatment: "presenter", ProjectProof: &projectMomentProof{Asset: "not_applicable"}}
	required := []string{intent.Anchor}
	if im != nil {
		// The rehearsal clock places the picture at its independently
		// verified phrase; the outline and content coverage still keep
		// their own exact anchors, even when the portrait starts earlier.
		required = nil
	}
	for j, item := range inventory.Items {
		if item.Cue == i {
			required = append(required, item.Anchor)
			m.CoverageIDs = append(m.CoverageIDs, coverageID(j))
		}
	}
	fits := func(s string) bool {
		return exactBriefAnchor(cue.Text, s) && !slices.ContainsFunc(required, func(x string) bool { return !strings.Contains(s, x) })
	}
	if im != nil && im.Mode != "no_timed_claim" {
		latest := int64(-1)
		for _, a := range im.Anchors {
			latest = max(latest, a.Frame)
		}
		for _, a := range im.Anchors {
			if a.Frame == latest && fits(a.Words) {
				m.Anchor = a.Words
				return m, nil
			}
		}
		if !slices.ContainsFunc(im.Anchors, func(a assetRevealAnchor) bool {
			return a.Frame == latest && slices.ContainsFunc(inventory.Items, func(x filmCoverageItem) bool {
				return x.Cue == i && x.Channel == intent.Material && strings.Contains(a.Claim, x.Anchor)
			})
		}) {
			return m, fmt.Errorf("cue %d: no approved material word onset contains the locked narration and all its coverage anchors", i)
		}
	}
	if fits(m.Anchor) {
		return m, nil
	}
	// Find a contiguous approved span, never a newly assembled caption.
	lo, hi := len(cue.Text), 0
	for _, a := range required {
		at := strings.Index(cue.Text, a)
		if at < 0 {
			return m, fmt.Errorf("cue %d: missing locked narration anchor", i)
		}
		lo, hi = min(lo, at), max(hi, at+len(a))
	}
	if lo >= hi || !fits(cue.Text[lo:hi]) {
		return m, fmt.Errorf("cue %d: coverage anchors have no single unambiguous approved span", i)
	}
	m.Anchor = cue.Text[lo:hi]
	return m, nil
}

func verifyLocalMaterialTrigger(p paragraphVisualPlan, m audienceMoment, im assetRevealImage) error {
	if p.LocalDirector != localDirectorPolicy {
		return nil
	}
	bad := fmt.Errorf("cue %d: local visual onset differs from the original material claim and word proof", m.Cue)
	if m.Cue < 0 || m.Cue >= len(p.CueActions) || m.ProjectProof == nil || m.ProjectProof.Window == nil {
		return bad
	}
	a := p.CueActions[m.Cue]
	if im.Mode == "no_timed_claim" {
		if a.MaterialTrigger != nil || m.ProjectProof.Window.Trigger != "" {
			return bad
		}
		return nil
	}
	f := a.MaterialTrigger
	if f == nil || a.In == nil || *a.In != (cueLayerRef{ID: im.ID, SHA: im.SHA}) ||
		m.ProjectProof.Window.Trigger != f.Words || m.ProjectProof.Window.Open == nil || *m.ProjectProof.Window.Open != f.Frame ||
		!slices.Contains(im.Anchors, *f) {
		return bad
	}
	return nil
}

func localPhotoComposition(rule templaterules.Rule) string {
	if slices.ContainsFunc(rule.Mechanisms, func(m templaterules.Mechanism) bool {
		return (m.Role == "explain" || m.Role == "compare") && m.Structure == "presenter-with-graphic"
	}) {
		return "circle_and_subject"
	}
	return "subject_takeover"
}

func localSourceFocus(d videoingest.SourceEvidenceScene) string {
	for _, x := range []string{d.Value, d.Metric, d.Title, d.Period} {
		if x != "" && utf8.RuneCountInString(x) <= 28 {
			return x
		}
	}
	return ""
}

func localFocusLabels(s ...string) []string {
	var out []string
	for _, x := range s {
		if x == "" {
			continue
		}
		out = append(out, x)
		if len(directorQuantities.FindAllString(x, -1)) != 0 || directorUncertainty.MatchString(x) {
			continue
		}
		for _, term := range strings.FieldsFunc(x, func(r rune) bool { return strings.ContainsRune("/／、，；", r) }) {
			if term = strings.TrimSpace(term); term != "" && term != x {
				out = append(out, term)
			}
		}
		for _, prefix := range []string{"这一类是", "另一类是", "另一种是", "第一种是", "第二种是", "比如", "而是", "也就是", "就是", "是"} {
			if y, ok := strings.CutPrefix(x, prefix); ok && y != "" {
				out = append(out, y)
			}
		}
	}
	return slices.Compact(out)
}

// Build YAML solely from the immutable coverage outline, original word clock
// and independently verified asset offers. The regular native author validator
// and scene replay still see this exact YAML and perform the same checks.
func compileLocalDirector(header videoProject, edit videoingest.EditingPlan, clock directorClock, inv filmCoverageInventory, reveal assetRevealApproval, standalone map[int]string, carry []privateCarryWindow, onsets map[int]int64, permission map[int]int, rule templaterules.Rule) (directorProjectAnswer, error) {
	var answer directorProjectAnswer
	if header.Paragraph.LocalDirector != localDirectorPolicy || len(clock.Cues) == 0 || !sameRecipeJSON(clock.Cues, edit.Captions) {
		return answer, errors.New("local director needs its exact immutable caption clock")
	}
	if err := validateCueOutline(inv, clock.Cues); err != nil {
		return answer, err
	}
	blocks, holds, err := localDirectorBlocks(reveal, carry, inv)
	if err != nil {
		return answer, err
	}
	display, err := edit.DisplayCaptions()
	if err != nil {
		return answer, err
	}
	cues, p := clock.Cues, header.Paragraph
	images := map[int]assetRevealImage{}
	moments := map[int]audienceMoment{}
	family := map[int]privateCarryWindow{}
	tails := map[int]documentaryField{}
	bounds := map[int]int64{}
	for _, w := range carry {
		family[w.Cue] = w
		if w.CaptionTail != nil {
			tails[w.CaptionTail.Cue] = *w.CaptionTail
		}
	}
	for _, im := range reveal.Images {
		if im.Cue < 0 || im.Cue >= len(cues) || inv.CueIntents[im.Cue].Material == "" || images[im.Cue].ID != "" {
			return answer, fmt.Errorf("cue %d has an extra or ambiguous material outside its locked slot", im.Cue)
		}
		images[im.Cue] = im
	}
	for i, intent := range inv.CueIntents {
		a := cueVisualAction{cueVisualIntent: intent, Clock: "cue", Keep: "none", Exit: "at_anchor"}
		if intent.Kind == cueContinue {
			a.Keep, a.Exit = "current_visual", "unchanged"
		}
		im, present := images[i]
		if intent.Material != "" && !present {
			return answer, &missingEditorialAssets{[]int{i}}
		}
		var offered *assetRevealImage
		if present {
			offered = &im
		}
		m, err := localMoment(i, cues[i], intent, inv, offered)
		if err != nil {
			return answer, err
		}
		if present {
			a.In = &cueLayerRef{ID: im.ID, SHA: im.SHA}
			a.MinStable, a.Exit = 30, "cue_end"
			if im.Mode != "no_timed_claim" {
				a.Clock = "word"
				ix := slices.IndexFunc(im.Anchors, func(f assetRevealAnchor) bool {
					return !slices.ContainsFunc(im.Anchors, func(other assetRevealAnchor) bool { return other.Frame > f.Frame })
				})
				if ix < 0 {
					return answer, fmt.Errorf("cue %d is missing the independently approved material onset", i)
				}
				f := im.Anchors[ix]
				a.MaterialTrigger = &f
			}
			switch {
			case im.Photo != nil:
				m.Treatment, m.Readable, m.ProjectProof.Asset = licensedPhoto, im.Photo.Subject, licensedPhoto
			case im.SourceEvidence != nil:
				d := im.SourceEvidence.Display
				m.Treatment, m.Readable, m.ProjectProof.Asset = "evidence", localSourceFocus(d), "primary_source"
				m.ProjectProof.Scope = &projectSourceScope{Publisher: d.Source, URL: im.SourceEvidence.Origin,
					Period: d.Period, Unit: d.Metric, PriorPeriod: d.PriorPeriod}
			case standalone[i] != "":
				m.Treatment, m.Readable, m.ProjectProof.Asset = "diagram", standalone[i], "illustration"
			case family[i].Family != "":
				m.Treatment, m.Readable, m.ProjectProof.Asset = "diagram", m.Anchor, "illustration"
				if a.MaterialTrigger != nil {
					m.Readable = a.MaterialTrigger.Words
				}
			default:
				return answer, fmt.Errorf("cue %d: illustration lacks an independent visual or sequence proof", i)
			}
			a.MinStable = max(a.MinStable, briefReadFrames(m))
		}
		if tail, ok := tails[i]; ok {
			if present || !strings.Contains(m.Anchor, tail.Excerpt) && !strings.Contains(tail.Excerpt, m.Anchor) {
				return answer, fmt.Errorf("cue %d: approved caption tail does not match locked outline", i)
			}
			m.Anchor, m.Treatment = tail.Excerpt, "caption_tail"
		}
		p.CueActions = append(p.CueActions, a)
		moments[i] = m
	}
	for _, block := range blocks {
		b := paragraphVisualBeat{FirstCue: block.First, LastCue: block.Last, Goal: "Understand the approved narration: " + inv.CueIntents[block.Last].Subject,
			Visual: "presenter", Reason: "Keep the speaker and approved captions as the focal surface."}
		b.Audience = &paragraphAudience{Before: "Follow the preceding approved narration before the next explanation.",
			Insight: "Understand: " + inv.CueIntents[block.Last].Subject, Keep: "Retain the approved narration and keep each verified visual readable until its cut."}
		if block.Family != "" {
			b.Visual, b.Family, b.MinHold, b.ExhibitInset = "required_progression", block.Family, 24, true
			b.Reason = "Keep the same verified exhibit and replace only its explained state."
		}
		retainedThrough := -1
		for i := block.First; i <= block.Last; i++ {
			m, im := moments[i], images[i]
			if m.Treatment == "presenter" && i <= retainedThrough {
				m.Treatment = "retained_evidence"
			}
			if im.ID != "" && block.Family != "" {
				if family[i].Family != block.Family {
					return answer, fmt.Errorf("cue %d: required independent material overlaps a different exhibit family", i)
				}
				b.RevealCues = append(b.RevealCues, i)
			} else if im.ID != "" {
				b.Visual, b.Reason = "required_images", "Show the precise evidence or labeled example when first spoken, preserving an unobstructed presenter elsewhere."
				slot := paragraphImageSlot{Cue: i, Purpose: inv.CueIntents[i].Subject, Use: standaloneDiagramUse, MinHold: p.CueActions[i].MinStable}
				switch m.Treatment {
				case "evidence":
					slot.Use, slot.EvidenceJob = "source_evidence", im.SourceEvidence.Display.Job
					if q, ok := holds[i]; ok {
						slot.HoldThrough, retainedThrough = &q, q
					}
				case licensedPhoto:
					slot.Use = licensedPhoto
				}
				b.ImageSlots = append(b.ImageSlots, slot)
			}
			b.Audience.Moments = append(b.Audience.Moments, m)
		}
		p.Beats = append(p.Beats, b)
	}
	windows, err := compileEditorialWindows(p, edit, carry, onsets, exhibitScope{rule.ExhibitTiming, permission})
	if err != nil {
		return answer, err
	}
	attachPhotoWindows(windows, reveal)
	if err := bindRhetoricalInsetWindows(p.RhetoricalLayout, windows); err != nil {
		return answer, err
	}
	if p.SourcePresentation == spokenTablePolicy {
		for _, w := range windows {
			im := images[w.Cue]
			if im.SourceEvidence == nil {
				continue
			}
			i := w.Cue
			a := p.CueActions[i]
			d := im.SourceEvidence.Display
			title := ""
			for _, s := range []string{d.Title, a.Anchor, d.Metric} {
				if safeTableTitle(s) && exactBriefAnchor(cues[i].Text, s) {
					title = s
					break
				}
			}
			if title == "" || a.MaterialTrigger == nil {
				return answer, fmt.Errorf("cue %d: native ledger needs one exact nonnumeric subject and original material trigger", i)
			}
			p.SpokenTables = append(p.SpokenTables, projectSpokenTable{Intro: &i, Title: title, Rows: []projectSpokenRow{{Cue: &i, Anchor: a.MaterialTrigger.Words}}})
		}
	}
	var sourceBudgets []error
	for j, w := range windows {
		i := w.Cue
		a := &p.CueActions[i]
		m := moments[i]
		ready, until := w.Start, w.End
		exit := "hard_cut"
		if w.Timing != nil {
			ready += w.Timing.Dwell + w.Timing.Enter
			until -= w.Timing.Exit
		}
		if j+1 < len(windows) && w.End == windows[j+1].Start && w.Family != "" && w.Family == windows[j+1].Family {
			exit = "same_scene"
			a.Exit = "next_layer"
		} else if w.End == edit.Frames && i == len(cues)-1 {
			exit, a.Exit = "end_of_clip", "clip_end"
		} else if w.End > cues[i].EndFrame {
			a.Exit = "approved_hold"
		}
		bounds[i] = w.Start
		m.ProjectProof.Window = &projectReadingWindow{Open: localFramePtr(w.Start), Ready: localFramePtr(ready), Until: localFramePtr(until),
			Close: localFramePtr(w.End), Clock: a.Clock, Exit: exit}
		if a.MaterialTrigger != nil {
			m.ProjectProof.Window.Trigger = a.MaterialTrigger.Words
		}
		if until-ready < a.MinStable {
			return answer, fmt.Errorf("cue %d: needs %d stable frames after entry, has %d; no legal same-subject extension", i, a.MinStable, until-ready)
		}
		if im := images[i]; im.SourceEvidence != nil && p.SourcePresentation != spokenTablePolicy {
			d := im.SourceEvidence.Display
			if err := validateSourceReading(m, d, display); err != nil {
				if !canCompactEvidencePublisher(d, im.SourceEvidence.Origin) || m.Readable == d.Title {
					sourceBudgets = append(sourceBudgets, fmt.Errorf("cue %d: %w", i, err))
					continue
				}
				d.PublisherAsTitle = true
				if err = validateSourceReading(m, d, display); err != nil {
					sourceBudgets = append(sourceBudgets, fmt.Errorf("cue %d, after removing duplicated publisher copy: %w", i, err))
					continue
				}
				for bi := range p.Beats {
					for si := range p.Beats[bi].ImageSlots {
						if p.Beats[bi].ImageSlots[si].Cue == i {
							p.Beats[bi].ImageSlots[si].PublisherAsTitle = true
						}
					}
				}
			}
		}
		if a.Kind == cueReplace {
			if j == 0 {
				return answer, fmt.Errorf("cue %d: replacement has no verified previous exhibit", i)
			}
			prev := windows[j-1].Cue
			a.Out, a.Keep = p.CueActions[prev].In, "exhibit_backdrop"
			if w.RhetoricalInset {
				a.Focus = &cueFocusChange{Style: "measured_material", Composition: localPhotoComposition(rule)}
				continue
			}
			found := false
			for _, after := range localFocusLabels(m.Readable, a.Anchor, m.Anchor) {
				k := *a
				k.Anchor, k.EntryAnchor, k.MaterialTrigger = after, "", nil
				start, resolveErr := cueActionFrame(k, clock)
				if resolveErr != nil || start < w.Start {
					continue
				}
				for _, before := range localFocusLabels(moments[prev].Readable, p.CueActions[prev].Anchor, moments[prev].Anchor) {
					if !strings.Contains(cues[prev].Text, before) || !videoingest.FocusLabelsFit(before, after) {
						continue
					}
					hold := max(a.MinStable, 24+2*(readingUnits(before)+readingUnits(after)))
					if w.End-start < hold {
						continue
					}
					f := cueFocusChange{Before: before, After: after, Style: "cut"}
					if rule.ExhibitTiming != nil && w.End-start >= hold+rule.ExhibitTiming.Enter {
						f.Style = "measured_emphasis"
					}
					if a.Material == licensedPhoto {
						f.Composition = localPhotoComposition(rule)
					}
					a.Focus, found = &f, true
					break
				}
				if found {
					break
				}
			}
			if !found && a.Material == licensedPhoto && a.MaterialTrigger != nil && rule.ExhibitTiming != nil && rule.ExhibitTiming.Enter >= 2 && w.End-w.Start >= a.MinStable+rule.ExhibitTiming.Enter {
				// An independently approved contextual photo may highlight the
				// changing object while the unmodified caption carries the words.
				// Do not invent or squeeze an extra label into the shorter term window.
				a.Focus = &cueFocusChange{Style: "measured_material", Composition: localPhotoComposition(rule)}
				found = true
			}
			if !found {
				sourceBudgets = append(sourceBudgets, fmt.Errorf("cue %d: visibly distinct emphasis cannot fit the approved spoken-onset interval", i))
			}
		}
	}
	if err := errors.Join(sourceBudgets...); err != nil {
		return answer, err
	}
	at := func(f int64) *privateCarryWindow {
		for j := range windows {
			if windows[j].Start <= f && f < windows[j].End {
				return &windows[j]
			}
		}
		return nil
	}
	for i, a := range p.CueActions {
		if a.Kind == cueScene && a.In == nil {
			if w := at(cues[i].StartFrame - 1); w != nil {
				p.CueActions[i].Out = p.CueActions[w.Cue].In
			}
		}
	}
	for i, b := range p.Beats {
		if i == 0 {
			continue
		}
		n := b.FirstCue
		f := cues[n].StartFrame
		before, after := at(f-1), at(f)
		j := paragraphJoin{NextCue: n, Kind: "hold_presenter", Reason: "Keep the presenter continuous while the approved words move the story forward."}
		t := editorialTransition{Cue: &n, Anchor: inv.CueIntents[n].Anchor, Clock: "cue", Keep: "presenter", First: "caption", Frame: localFramePtr(f), Clear: localFramePtr(f)}
		if before != nil && after == nil {
			j.Kind, j.Reason, t.Keep, t.First = "cut", "Return to the presenter once the prior exhibit has fulfilled its reading time.", "none", "return_to_presenter"
		} else if before != nil && after != nil && before != after {
			j.Kind, j.Reason, t.Keep, t.First = "cut", "Change composition at the independently approved new subject.", "none", "new_composition"
		} else if before == nil && (len(b.ImageSlots) > 0 || len(b.RevealCues) > 0) {
			target := n
			if len(b.ImageSlots) > 0 {
				target = b.ImageSlots[0].Cue
			} else {
				target = b.RevealCues[0]
			}
			if edit.Captions[target].StartFrame == bounds[target] {
				j.Kind, j.Reason = "reveal_exhibit", "Show the required exhibit on its locked entrance, not on an earlier decorative insert."
				t = editorialTransition{Cue: &target, Anchor: inv.CueIntents[target].Anchor, Clock: "cue", Keep: "none", First: "new_exhibit", Frame: localFramePtr(bounds[target]), Clear: localFramePtr(bounds[target])}
			}
		}
		if before != nil && before == after {
			return answer, fmt.Errorf("cue %d: a paragraph boundary would split a required visible hold", n)
		}
		j.Transition = &t
		p.Joins = append(p.Joins, j)
	}
	header.Paragraph = p
	raw, err := strictyaml.Encode(header)
	if err != nil {
		return answer, err
	}
	return directorProjectAnswer{YAML: string(raw)}, nil
}
