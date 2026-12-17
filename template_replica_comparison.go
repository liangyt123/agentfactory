package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const comparisonReplicaSchema = "agentfactory.approved-comparison-replica/v1"

type replicaComparisonCondition struct {
	Cue    narrativePresentationCue `json:"cue"`
	Label  string                   `json:"label"`
	Action string                   `json:"approved_entry_action,omitempty"`
}
type replicaComparisonApproval struct {
	Schema          string                     `json:"schema"`
	Scope           editorialScope             `json:"scope"`
	SourceSHA       string                     `json:"source_sha256"`
	CaptionSHA      string                     `json:"captions_sha256"`
	ReferenceSHA    string                     `json:"reference_sha256"`
	RuleSHA         string                     `json:"registered_rule_sha256,omitempty"`
	SubjectSHA      string                     `json:"subject_visual_sha256"`
	SubjectRights   *editorialRights           `json:"subject_image_rights,omitempty"`
	Common          narrativePresentationCue   `json:"common_subject"`
	First           replicaComparisonCondition `json:"first_condition"`
	Second          replicaComparisonCondition `json:"second_condition"`
	Release         narrativePresentationCue   `json:"return"`
	Policy          artifact.Ref               `json:"v3_policy"`
	policy          *editorialRules
	SubjectGraphic  *artifact.Ref    `json:"approved_subject_graphic,omitempty"`
	ObservationID   string           `json:"sqlite_observation_id,omitempty"`
	Facts           *observedFacts   `json:"observed_facts,omitempty"`
	Windows         *observedWindows `json:"observed_windows,omitempty"`
	WindowExecution bool             `json:"scoped_window_execution,omitempty"`
}
type replicaComparisonSegment struct {
	Start, End int64
	Role       string
	SubjectSHA string
	ActionSHA  string
}
type replicaComparisonProof struct {
	Mode               string                     `json:"mode"`
	Approval           artifact.Ref               `json:"approval"`
	ProjectedSHA       string                     `json:"compiled_projection_sha256"`
	Windows            []replicaComparisonSegment `json:"windows"`
	Policy             artifact.Ref               `json:"v3_policy"`
	ObservedEvaluation []observedWindowResult     `json:"observed_evaluation,omitempty"`
}

func loadReplicaComparison(ctx context.Context, store artifact.Store, ref artifact.Ref) (replicaComparisonApproval, error) {
	var a replicaComparisonApproval
	b, err := readProductionBlob(ctx, store, ref, 16<<10)
	if err != nil || digest(b) != ref.SHA256 {
		return a, errors.New("replica stage approval artifact missing or changed")
	}
	if err := decodeNarrative(b, &a); err != nil {
		return a, err
	}
	if a.Schema != comparisonReplicaSchema || len(a.Scope.Active) != 1 || (a.Scope.Active[0] != "comparison" && a.Scope.Active[0] != "overview_then_reveal") || len(a.Scope.Dependencies) != 0 {
		return a, errors.New("this production adapter supports explicitly approved comparison or overview/reveal only")
	}
	if a.Policy.Validate() != nil || a.Policy.MediaType != "application/json" {
		return a, errors.New("missing immutable v3 editorial policy")
	}
	policyBytes, err := readProductionBlob(ctx, store, a.Policy, 4096)
	if err != nil || digest(policyBytes) != a.Policy.SHA256 {
		return a, errors.New("v3 policy artifact missing or changed")
	}
	var policy editorialRules
	if err := decodeNarrative(policyBytes, &policy); err != nil || policy.Version != productionEditorialRuleSchema || policy.CaptionSafeY < 720 || policy.CaptionSafeY > 1000 || policy.WarningMaxFrames < 4 || policy.WarningMaxFrames > 24 {
		return a, errors.New("invalid v3 editorial policy")
	}
	a.policy = &policy

	if isReplicaReveal(a) && a.ObservationID != templaterules.PatternReveal {
		return a, errors.New("overview/reveal preview requires the exact observed SQLite principle")
	}
	if a.Facts != nil {
		if !isReplicaReveal(a) || a.Facts.Approval.SourceSHA != a.SourceSHA || a.Facts.PDF.SHA256 != a.Facts.Approval.PDFSHA {
			return a, errors.New("dated fact approval is not scoped to this reveal/source")
		}
		file, err := readProductionBlob(ctx, store, a.Facts.PDF, 48<<20)
		if err != nil || digest(file) != a.Facts.PDF.SHA256 {
			return a, errors.New("dated official statement bytes are missing or changed")
		}
		extracted, err := extractObservedFacts(ctx, a.Facts.Approval, file)
		extracted.PDF = a.Facts.PDF
		if err != nil || !sameRecipeJSON(extracted, *a.Facts) {
			return a, errors.New("dated fact values differ from exact source page")
		}

	}

	if a.WindowExecution && a.Facts == nil || a.Windows != nil && !a.WindowExecution {
		return a, errors.New("official windows are not scoped to this approved experiment")
	}
	if err := verifyObservedWindowSources(ctx, store, a.Windows); err != nil {
		return a, err
	}
	if !isReplicaReveal(a) && a.ObservationID != "" && a.ObservationID != templaterules.PatternSameObject {
		return a, errors.New("comparison scope cannot activate a different SQLite principle")
	}

	return a, nil
}
func isReplicaReveal(a replicaComparisonApproval) bool {
	return len(a.Scope.Active) == 1 && a.Scope.Active[0] == "overview_then_reveal"
}
func verifyReplicaObservation(a replicaComparisonApproval, rule *ruleEvidence) error {
	if a.ObservationID == "" {
		return nil
	}
	if rule != nil && rule.Selection.Rule.Observed != nil {
		exec := rule.Selection.Rule.Observed.Execution
		if a.WindowExecution != (isReplicaReveal(a) && exec != nil && exec.EvidenceWindows != nil) {
			return errors.New("observed window compiler scope does not match pinned SQLite version")
		}

		for _, row := range rule.Selection.Rule.Observed.Items {
			if row.ID == a.ObservationID && row.Stage == "candidate_only" {
				return nil
			}
		}
	}
	return errors.New("per-run approval refers to an observation absent from the pinned SQLite version")
}

func comparisonCue(p videoingest.EditingPlan, c narrativePresentationCue) (videoingest.EditingCaption, error) {
	if c.Cue < 0 || c.Cue >= len(p.Captions) || c.Quote == "" || p.Captions[c.Cue].Text != c.Quote {
		return videoingest.EditingCaption{}, errors.New("no-match: comparison cue is not present in the approved target clock")
	}
	return p.Captions[c.Cue], nil
}
func replicaSubjectVisual(p videoingest.EditingPlan, l videoingest.SceneLayer, rights *editorialRights) (string, error) {
	switch l.Kind {
	case "image":
		if l.Asset < 1 || l.Asset > len(p.Assets) {
			return "", errors.New("missing main image")
		}
		a := p.Assets[l.Asset-1]
		if rights == nil || !editorialRight([]editorialRights{*rights}, a.SHA) {
			return "", errors.New("main image is not approved for replica use")
		}
		return a.SHA, nil
	case "infographic":
		if l.Graphic == nil || len(l.Graphic.Elements) < 2 {
			return "", errors.New("main object requires actual compound graphic, not an empty placeholder")
		}
		for _, e := range l.Graphic.Elements {
			if e.Text != "" {
				return "", errors.New("main object cannot carry concealed reference claims or labels")
			}
		}
		return renderIdentityJSON(l.Graphic)
	default:
		return "", errors.New("unsupported subject visual")
	}
}

// Retaining an early label is not permission to invent a later fact. The
// existing renderer accepts exactly this source-cited, bounded carry.
func replicaRevealCarries(p videoingest.EditingPlan, a replicaComparisonApproval) []videoingest.StoryboardCarry {
	if !isReplicaReveal(a) {
		return nil
	}
	second, e := comparisonCue(p, a.Second.Cue)
	if e != nil {
		return nil
	}
	release, e := comparisonCue(p, a.Release)
	if e != nil {
		return nil
	}
	carries := []videoingest.StoryboardCarry{{Cue: a.First.Cue.Cue, Start: second.StartFrame, End: release.StartFrame, Text: a.First.Label}}
	if a.Facts != nil {
		book, err := bindObservedFactBook(p, a)
		if err != nil {
			return nil
		}
		common, e1 := comparisonCue(p, a.Common)
		first, e2 := comparisonCue(p, a.First.Cue)
		if e1 != nil || e2 != nil {
			return nil
		}
		for _, window := range []struct {
			stage      string
			start, end int64
		}{{"establish", common.StartFrame, first.StartFrame}, {"first", first.StartFrame, second.StartFrame}, {"second", second.StartFrame, release.StartFrame}} {
			for _, fact := range book.stage(a, window.stage) {
				carries = append(carries, videoingest.StoryboardCarry{Cue: fact.cue, Start: window.start, End: window.end, Kind: fact.kind, Text: fact.layer.Text})
			}
		}
	}
	return carries
}

func replicaLabelBox(a replicaComparisonApproval, second bool) videoingest.SceneBox {
	x, y, w, h := 410, 540, 242, 72
	if second {
		y = 645
	}
	if a.Facts != nil {
		x, y, w, h = 275, 623, 405, 44
		if second {
			y = 740
		}
	}
	return videoingest.SceneBox{X: x, Y: y, W: w, H: h}
}

func replicaSubjectBox(a replicaComparisonApproval) videoingest.SceneBox {
	if a.Facts != nil {
		return videoingest.SceneBox{X: 266, Y: 460, W: 426, H: 426}
	}
	return videoingest.SceneBox{X: 220, Y: 175, W: 360, H: 300}
}

func replicaLayerConflicts(a replicaComparisonApproval, layer, subject videoingest.SceneBox) bool {
	if a.Facts != nil && layer.X >= subject.X && layer.Y >= subject.Y &&
		layer.X+layer.W <= subject.X+subject.W && layer.Y+layer.H <= subject.Y+subject.H {
		return false
	}
	return replicaOverlap(layer, subject)
}

func projectionWindow(s videoingest.Scene, l videoingest.SceneLayer) (int64, int64) {
	end := s.EndFrame
	if l.End != 0 {
		end = s.StartFrame + int64(l.End)
	}
	return s.StartFrame + int64(l.Delay), end
}
func replicaOverlap(x, y videoingest.SceneBox) bool {
	return x.X < y.X+y.W && y.X < x.X+x.W && x.Y < y.Y+y.H && y.Y < x.Y+x.H
}
func verifyReplicaComparison(p videoingest.EditingPlan, b hfInputBinding, a replicaComparisonApproval, ref artifact.Ref) (replicaComparisonProof, error) {
	out := replicaComparisonProof{Mode: "comparison_same_object/v1", Approval: ref, Policy: a.Policy}
	reveal := isReplicaReveal(a)
	if reveal {
		out.Mode = "overview_then_reveal/v1"
	}
	if a.policy == nil || a.SourceSHA != b.SourceSHA || a.CaptionSHA != b.CaptionsSHA || a.ReferenceSHA != b.ReferenceSHA || a.RuleSHA != b.RegisteredRuleSHA || !canonicalEditorialHash(a.SubjectSHA) || p.SceneProgram == nil {
		return out, errors.New("comparison approval is not bound to this source, captions, reference, and immutable rule")
	}
	if p.SceneImagesOnly {
		return out, errors.New("this storyboard uses the single-image lane and cannot express the approved comparison overlays")
	}
	first, err := comparisonCue(p, a.First.Cue)
	if err != nil {
		return out, err
	}
	second, err := comparisonCue(p, a.Second.Cue)
	if err != nil {
		return out, err
	}
	common, err := comparisonCue(p, a.Common)
	if err != nil {
		return out, err
	}
	release, err := comparisonCue(p, a.Release)
	if err != nil {
		return out, err
	}
	if common.StartFrame > first.StartFrame || first.EndFrame > second.StartFrame || second.EndFrame > release.StartFrame || a.First.Label == a.Second.Label || a.First.Label == "" || a.Second.Label == "" ||
		!strings.Contains(a.First.Cue.Quote, a.First.Label) || !strings.Contains(a.Second.Cue.Quote, a.Second.Label) ||
		a.First.Label == a.First.Cue.Quote || a.Second.Label == a.Second.Cue.Quote {
		return out, errors.New("comparison needs two distinct approved condition excerpts and ordered full-cue evidence")
	}
	last := common.StartFrame
	haveReturn := false
	if reveal && !sameRecipeJSON(p.StoryboardCarries, replicaRevealCarries(p, a)) {
		return out, errors.New("retained overview item lacks its exact host-owned cue carry")
	}

	book, err := bindObservedFactBook(p, a)
	if err != nil {
		return out, err
	}
	var pose videoingest.SceneBox
	var subjectBox videoingest.SceneBox
	background := ""
	action := map[string]string{}
	for _, scene := range p.SceneProgram.Scenes {
		if scene.StartFrame <= release.StartFrame && release.StartFrame < scene.EndFrame {
			haveReturn = scene.StartFrame == release.StartFrame && scene.EndFrame >= release.EndFrame && len(scene.Layers) == 0 && videoingest.PrivateScenePresenterClear(scene)
		}
		if scene.EndFrame <= common.StartFrame || scene.StartFrame >= release.StartFrame {
			continue
		}
		if scene.StartFrame != last || scene.EndFrame > release.StartFrame || scene.PresenterContinuity != nil || len(scene.PresenterMotion) != 0 || scene.FlashFrames != 0 || scene.BackdropBlur != 0 ||
			scene.Presenter.Entry != 0 || scene.StylePresenterFit {
			return out, errors.New("comparison chapter changes ownership or reference stage early")
		}
		stage := "establish"
		label := ""
		if scene.StartFrame >= second.StartFrame {
			stage, label = "second", a.Second.Label
		} else if scene.StartFrame >= first.StartFrame {
			stage, label = "first", a.First.Label
			if scene.EndFrame > second.StartFrame {
				return out, errors.New("second condition has no exact compiled handoff")
			}
		} else if scene.EndFrame > first.StartFrame {
			return out, errors.New("first condition has no exact compiled handoff")
		}
		seenObject, seenAction, retained := false, false, false
		var motion string
		// Derive both roles only from the immutable renderer SceneProgram. Do not
		// consume any separately hand-written compiled-event labels or bounds.
		for _, l := range scene.Layers {
			if x, e := replicaSubjectVisual(p, l, a.SubjectRights); e == nil && x == a.SubjectSHA {
				if seenObject || l.Box.Entry != 0 || l.Box.Rotation != 0 || len(l.Keyframes) != 0 || l.MoveX != 0 || l.MoveY != 0 || l.Depth != 0 ||
					l.Delay != 0 || (l.End != 0 && int64(l.End) != scene.EndFrame-scene.StartFrame) || replicaOverlap(l.Box, scene.Presenter) {
					return out, errors.New("same subject is duplicated, animated or occluded")
				}
				if background == "" {
					background = scene.Background
					subjectBox = l.Box
					pose = scene.Presenter
				}
				if background != scene.Background || subjectBox != l.Box || pose != scene.Presenter {
					return out, errors.New("comparison moved the common object or its scene")
				}
				seenObject = true
			}
		}
		if !seenObject {
			return out, errors.New("required common object missing from compiled scene; source or recompile instead of rendering a fallback")
		}
		expectedFacts := book.stage(a, stage)
		factSeen := make([]bool, len(expectedFacts))
		for _, l := range scene.Layers {
			if x, e := replicaSubjectVisual(p, l, a.SubjectRights); e == nil && x == a.SubjectSHA {
				continue
			}
			factLayer := false
			for j, want := range expectedFacts {
				if l.Kind == "text" && l.Text == want.layer.Text {
					if factSeen[j] || !sameRecipeJSON(l, want.layer) || replicaOverlap(l.Box, scene.Presenter) || replicaLayerConflicts(a, l.Box, subjectBox) || l.Box.Y+l.Box.H > a.policy.CaptionSafeY {
						return out, errors.New("dated fact is duplicated, changed, obscured or mistimed")
					}
					factSeen[j] = true
					factLayer = true
					break
				}
			}
			if factLayer {
				continue
			}

			st, en := projectionWindow(scene, l)
			if reveal && stage == "second" && l.Kind == "text" && l.Text == a.First.Label {
				if retained || st != scene.StartFrame || en != scene.EndFrame || l.Box.Entry != 0 || l.MoveX != 0 || l.MoveY != 0 || len(l.Keyframes) != 0 ||
					l.Box.Y < 0 || l.Box.Y+l.Box.H > a.policy.CaptionSafeY || replicaLayerConflicts(a, l.Box, subjectBox) || replicaOverlap(l.Box, scene.Presenter) {
					return out, errors.New("overview/reveal replaced or reintroduced the first explanatory item")
				}
				// The host's two retained cue labels have independent readable rows.
				if l.Box != replicaLabelBox(a, false) {
					return out, errors.New("previous item did not stay at its original shared anchor")
				}
				retained = true
				continue
			}

			if stage == "establish" || seenAction || l.Kind != "text" || l.Text != label || st != scene.StartFrame || en != scene.EndFrame ||
				l.Box.X < 0 || l.Box.Y < 0 || l.Box.Y+l.Box.H > a.policy.CaptionSafeY || len(l.Keyframes) != 0 || replicaLayerConflicts(a, l.Box, subjectBox) || replicaOverlap(l.Box, scene.Presenter) {
				return out, errors.New("unapproved competing layer, mistimed condition, or subtitle/subject occlusion")
			}
			if l.Box.Entry < 1 || (l.MoveX == 0 && l.MoveY == 0) || absComparison(l.MoveX) > 24 || absComparison(l.MoveY) > 24 {
				return out, errors.New("condition needs a small visible local entry action, not a color-only replacement")
			}
			motion, _ = renderIdentityJSON([]int{l.Box.Entry, l.MoveX, l.MoveY, l.Box.X, l.Box.Y})
			if action[stage] != "" {
				return out, errors.New("this adapter does not restart an entry action within one approved condition")
			}
			swept := l.Box
			swept.X += min(l.MoveX, 0)
			swept.Y += min(l.MoveY, 0)
			swept.W += absComparison(l.MoveX)
			swept.H += absComparison(l.MoveY)
			if swept.X < 0 || swept.X+swept.W > 720 || swept.Y < 0 || swept.Y+swept.H > a.policy.CaptionSafeY || replicaLayerConflicts(a, swept, subjectBox) || replicaOverlap(swept, scene.Presenter) {
				return out, errors.New("condition swept motion crosses caption, presenter, or protected subject region")
			}
			action[stage] = motion
			seenAction = true
		}
		for _, seen := range factSeen {
			if !seen {
				return out, errors.New("rendered ledger missing a required sourced date or amount layer")
			}
		}
		if reveal && stage == "second" && !retained {
			return out, errors.New("second reveal removed the already explained first item")
		}
		if stage != "establish" && !seenAction {
			return out, fmt.Errorf("required %s condition overlay missing; source or recompile, do not fall back", stage)
		}
		out.Windows = append(out.Windows, replicaComparisonSegment{Start: scene.StartFrame, End: scene.EndFrame, Role: stage, SubjectSHA: a.SubjectSHA, ActionSHA: motion})
		last = scene.EndFrame
	}
	if last != release.StartFrame || !haveReturn || action["first"] == "" || action["second"] == "" || action["first"] == action["second"] {
		return out, errors.New("comparison lacks both visually distinct condition actions and a full presenter return")
	}

	if a.Facts != nil {
		later, evaluation, e := observedLaterPlan(p, release.StartFrame, a.Windows, a.WindowExecution)
		if e != nil {
			return out, e
		}
		if !sameRecipeJSON(p.SourceDisplay, officialWindowDisplay(p, later, evaluation)) {
			return out, errors.New("official on-screen witness text does not exactly match approved source, interval and receipt")
		}
		if a.WindowExecution {
			var actual []videoingest.Scene
			for _, s := range p.SceneProgram.Scenes {
				if s.StartFrame >= release.StartFrame {
					actual = append(actual, s)
				}
			}
			if !sameRecipeJSON(actual, later) {
				return out, errors.New("compiled official-window poses, evidence content or timing do not match approved cue projection")
			}
		}
		out.ObservedEvaluation = append([]observedWindowResult{{Mechanism: templaterules.PatternReveal, State: "applied"},
			{Mechanism: templaterules.PatternSameObject, State: "unsupported"},
			{Mechanism: templaterules.PatternCommentary, State: "unsupported"},
			{Mechanism: templaterules.PatternPresenterRelease, State: "applied"}}, evaluation...)
	}
	out.ProjectedSHA, err = renderIdentityJSON(out.Windows)
	return out, err
}
func absComparison(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

const replicaComparisonStoryboardPolicy = "approved-replica-comparison-storyboard/v1"

// The trusted compiler owns safe 9:16 geometry. The independent approval
// supplies only the subject artifact, source-grounded condition labels and
// two supported local motions. No reference pixels or timings are imported.
// Long uninterrupted presenter intervals use identical compiler slots, with
// neither a visible transition nor a caption splitting at a slot boundary.
func replicaPresenterSlots(captions []videoingest.EditingCaption, start, end int64) ([]videoingest.Scene, error) {
	var slots []videoingest.Scene
	for start < end {
		next := min(end, start+900)
		if next != end {
			for _, cue := range captions {
				if cue.StartFrame < next && cue.EndFrame > next {
					next = cue.StartFrame
					break
				}
			}
		}
		if next <= start {
			return nil, errors.New("presenter-only interval cannot be partitioned without splitting a caption")
		}
		slots = append(slots, videoingest.Scene{StartFrame: start, EndFrame: next, Presenter: videoingest.FullScenePresenter(), Background: "#142633"})
		start = next
	}
	return slots, nil
}

func approvedReplicaComparisonProgram(ctx context.Context, store artifact.Store, record hfPlanRecord, reference artifact.Ref, a replicaComparisonApproval) (videoingest.SceneProgram, error) {
	var p videoingest.SceneProgram
	if a.SubjectGraphic == nil || a.SubjectGraphic.Validate() != nil || a.SubjectGraphic.MediaType != "application/json" || a.SubjectRights != nil || record.Plan.SceneImagesOnly || len(record.Plan.Assets) > 0 || len(record.Plan.Cards) > 0 {
		return p, errors.New("approved comparison compiler currently supports a rights-approved typed graphic and no competing asset/card lane")
	}
	q, err := artifact.ReadJSON[templateReference](ctx, store, reference, maxArtifact)
	if err != nil || q.Cuts.SourceSHA256 != q.Rhythm.SourceSHA || q.Rhythm.SourceSHA != a.ReferenceSHA {
		return p, errors.New("approved comparison reference differs from measured template")
	}
	ruleSHA := ""
	var observedRule *ruleEvidence
	if record.TemplateRule != nil {
		r, e := readRuleResolution(ctx, store, *record.TemplateRule)
		if e != nil || r.Profile != reference || r.Selection.TemplateSHA256 != a.ReferenceSHA {
			return p, errors.New("approved comparison fixed rule resolves to another reference")
		}
		ruleSHA = r.Selection.Digest
		observedRule = &r
	}
	if err := verifyReplicaObservation(a, observedRule); err != nil {
		return p, err
	}
	capSHA, err := renderIdentityJSON(record.Plan.Captions)
	if err != nil || a.SourceSHA != record.Plan.SourceSHA256 || capSHA != a.CaptionSHA || ruleSHA != a.RuleSHA {
		return p, errors.New("no-match: approved comparison compiler is bound to another source, clock or rule")
	}
	b, err := readProductionBlob(ctx, store, *a.SubjectGraphic, 24<<10)
	var g videoingest.SceneGraphic
	if err != nil || digest(b) != a.SubjectGraphic.SHA256 || decodeNarrative(b, &g) != nil {
		return p, errors.New("approved comparison subject graphic missing or invalid")
	}
	subjectSHA, err := renderIdentityJSON(&g)
	if err != nil || subjectSHA != a.SubjectSHA {
		return p, errors.New("subject graphic differs from independently approved visual identity")
	}
	c, err := comparisonCue(record.Plan, a.Common)
	if err != nil {
		return p, err
	}
	f, err := comparisonCue(record.Plan, a.First.Cue)
	if err != nil {
		return p, err
	}
	s, err := comparisonCue(record.Plan, a.Second.Cue)
	if err != nil {
		return p, err
	}
	z, err := comparisonCue(record.Plan, a.Release)
	if err != nil {
		return p, err
	}
	if c.StartFrame > f.StartFrame || f.EndFrame > s.StartFrame || s.EndFrame > z.StartFrame || z.EndFrame > record.Plan.Frames {
		return p, errors.New("approved comparison cue order is inconsistent")
	}
	if a.First.Action == "" || a.First.Action == a.Second.Action {
		return p, errors.New("independent approval must select two visibly distinct supported entries")
	}
	book, err := bindObservedFactBook(record.Plan, a)
	if err != nil {
		return p, err
	}
	scenes := []videoingest.Scene{}
	add := func(start, end int64, stage *replicaComparisonCondition, subject bool) error {
		if end <= start {
			return nil
		}
		if !subject && stage == nil {
			plain, err := replicaPresenterSlots(record.Plan.Captions, start, end)
			scenes = append(scenes, plain...)
			return err
		}
		x := videoingest.Scene{StartFrame: start, EndFrame: end, Presenter: videoingest.FullScenePresenter(), Background: "#142633"}
		if subject {
			x.Presenter = videoingest.SceneBox{X: 20, Y: 535, W: 230, H: 425}
			x.Layers = append(x.Layers, videoingest.SceneLayer{Kind: "infographic", Box: replicaSubjectBox(a), Color: "#634421", Graphic: &g})
		}
		if stage != nil {
			box := replicaLabelBox(a, isReplicaReveal(a) && stage == &a.Second)
			box.Entry = 6
			y := videoingest.SceneLayer{Kind: "text", Color: "#E9E3CE", Box: box, Text: stage.Label}
			switch stage.Action {
			case "from_right":
				y.MoveX = 12
			case "from_below":
				y.MoveY = 14
			default:
				return errors.New("unsupported approved local comparison entry")
			}
			if isReplicaReveal(a) && stage == &a.Second {
				prior := videoingest.SceneLayer{Kind: "text", Color: "#E9E3CE", Box: replicaLabelBox(a, false), Text: a.First.Label}
				x.Layers = append(x.Layers, prior)
			}

			x.Layers = append(x.Layers, y)
		}
		if subject && a.Facts != nil {
			step := "establish"
			if stage == &a.First {
				step = "first"
			} else if stage == &a.Second {
				step = "second"
			}
			for _, fact := range book.stage(a, step) {
				x.Layers = append(x.Layers, fact.layer)
			}
		}

		scenes = append(scenes, x)
		return nil
	}
	if err := add(0, c.StartFrame, nil, false); err != nil {
		return p, err
	}
	if err := add(c.StartFrame, f.StartFrame, nil, true); err != nil {
		return p, err
	}
	if err := add(f.StartFrame, s.StartFrame, &a.First, true); err != nil {
		return p, err
	}
	if err := add(s.StartFrame, z.StartFrame, &a.Second, true); err != nil {
		return p, err
	}
	if a.WindowExecution {
		later, _, err := observedLaterPlan(record.Plan, z.StartFrame, a.Windows, true)
		if err != nil {
			return p, err
		}
		scenes = append(scenes, later...)
	} else if err := add(z.StartFrame, record.Plan.Frames, nil, false); err != nil {
		return p, err
	}
	p.Scenes = scenes
	plan := record.Plan
	if isReplicaReveal(a) {
		plan.StoryboardCarries = replicaRevealCarries(plan, a)
	}
	if a.WindowExecution {
		var err error
		plan.SourceDisplay, err = replicaObservedDisplay(plan, a)
		if err != nil {
			return p, err
		}
	}
	if err := validateTemplateSceneProgram(p, plan); err != nil {
		return p, err
	}
	plan.SceneProgram = &p
	_, err = verifyReplicaComparison(plan, hfInputBinding{SourceSHA: record.Plan.SourceSHA256, CaptionsSHA: capSHA, ReferenceSHA: q.Rhythm.SourceSHA, RegisteredRuleSHA: ruleSHA}, a, *record.ReplicaApproval)
	return p, err
}

func compileApprovedReplicaComparison(ctx context.Context, store artifact.Store, record hfPlanRecord, reference artifact.Ref, a replicaComparisonApproval) (hfPlanRecord, error) {
	p, err := approvedReplicaComparisonProgram(ctx, store, record, reference, a)
	if err != nil {
		return record, err
	}
	base, err := sceneBaseDigest(record)
	if err != nil {
		return record, err
	}
	ref, err := saveJSON(ctx, store, templateSceneEvidence{Reference: reference, Base: base, Program: p, Model: "host-approved-comparison", StoryboardPolicy: replicaComparisonStoryboardPolicy, Mechanisms: usedSceneMechanisms(p)})
	if err != nil {
		return record, err
	}
	record.SceneEvidence = &ref
	record.Plan.SceneProgram = &p
	if a.WindowExecution {
		record.Plan.SourceDisplay, err = replicaObservedDisplay(record.Plan, a)
		if err != nil {
			return record, err
		}
	}

	if isReplicaReveal(a) {
		record.Plan.StoryboardCarries = replicaRevealCarries(record.Plan, a)
	}
	return record, nil
}

func replicaObservedDisplay(p videoingest.EditingPlan, a replicaComparisonApproval) ([]videoingest.SourceDisplayText, error) {
	release, err := comparisonCue(p, a.Release)
	if err != nil {
		return nil, err
	}
	later, results, err := observedLaterPlan(p, release.StartFrame, a.Windows, a.WindowExecution)
	if err != nil {
		return nil, err
	}
	return officialWindowDisplay(p, later, results), nil
}
