package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const narrativeTargetSchema = "agentfactory.narrative-target/v1"
const narrativeRolesSchema = "agentfactory.approved-cue-roles/v1"

type narrativeWord struct {
	At   int64  `json:"start_frame"`
	Text string `json:"text"`
}
type narrativeTarget struct {
	Presentation      *narrativePresentationRequest `json:"approved_opening_presentation,omitempty"`
	SubjectContinuity *narrativeSubjectContinuity   `json:"subject_continuity,omitempty"`
	Schema            string                        `json:"schema"`
	ClockBasis        string                        `json:"clock_basis"`
	Frames            int64                         `json:"frames_30fps"`
	Cues              []videoingest.EditingCaption  `json:"approved_cues"`
	Words             []narrativeWord               `json:"approved_word_onsets"`
	Assets            []narrativeTargetAsset        `json:"approved_assets"`
}
type narrativeTargetAsset struct {
	Active   *narrativeAssetLifetime `json:"authorized_lifetime,omitempty"`
	ID       string                  `json:"id"`
	Usage    string                  `json:"usage"`
	Cue      int                     `json:"subject_cue_id"`
	Evidence templaterules.Ref       `json:"approved_asset"`
}
type narrativeAssetLifetime struct {
	From  int64 `json:"start_frame"`
	Until int64 `json:"end_exclusive"`
}
type narrativeAnnotation struct {
	Role       string `json:"role"`
	Cue        int    `json:"cue_id"`
	ThroughCue *int   `json:"through_cue_id,omitempty"`
	First      int    `json:"first_word_id"`
	Last       int    `json:"last_word_id"`
	Quote      string `json:"quote"`
	AssetID    string `json:"asset_id,omitempty"`
	PriorCue   *int   `json:"reported_claim_cue_id,omitempty"`
}
type narrativeAnnotations struct {
	Schema       string                `json:"schema"`
	TargetSHA256 string                `json:"target_sha256"`
	Beats        []narrativeAnnotation `json:"roles"`
}
type narrativeShot struct {
	subjectRecall bool
	Start         int64  `json:"start_frame"`
	End           int64  `json:"end_exclusive"`
	Role          string `json:"role"`
	Composition   string `json:"composition"`
	Cue           int    `json:"cue_id"`
	First         int    `json:"first_word_id"`
	Last          int    `json:"last_word_id"`
	Quote         string `json:"approved_excerpt,omitempty"`
	AssetID       string `json:"asset_id,omitempty"`
	AssetSHA256   string `json:"asset_sha256,omitempty"`
	AssetUsage    string `json:"asset_usage,omitempty"`
	ThroughCue    *int   `json:"through_cue_id,omitempty"`
	Handoff       string `json:"handoff,omitempty"`
	HandoffFrames int    `json:"handoff_frames,omitempty"`
}
type narrativeSkip struct {
	Role   string `json:"role"`
	Reason string `json:"reason"`
}
type narrativePlan struct {
	Presentation      *narrativePresentationPlan `json:"opening_presentation,omitempty"`
	AutoRequestSHA256 string                     `json:"auto_request_sha256,omitempty"`
	BoundRoles        []narrativeAutoBound       `json:"bound_roles,omitempty"`
	AutoStatus        string                     `json:"auto_status,omitempty"`
	Mode              string                     `json:"mode"`
	Classification    string                     `json:"classification"`
	Rule              string                     `json:"rule"`
	RuleSHA256        string                     `json:"rule_sha256"`
	TargetSHA256      string                     `json:"target_sha256"`
	ClockBasis        string                     `json:"clock_basis"`
	Shots             []narrativeShot            `json:"shots"`
	Skipped           []narrativeSkip            `json:"skipped"`
	Unrecorded        []string                   `json:"unrecorded"`
	Palette           map[string]any             `json:"style,omitempty"`
}

var narrativeAssetID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)

func narrativeTargetDigest(t narrativeTarget) (string, error) {
	b, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	return digest(b), nil
}
func verifyNarrativeTarget(t narrativeTarget) error {
	if t.Schema != narrativeTargetSchema || t.ClockBasis != "approved-word-clock" && t.ClockBasis != "reviewed-caption-clock" || t.Frames < 30 || t.Frames > 54000 || len(t.Cues) < 1 || len(t.Cues) > 600 || len(t.Words) < 1 || len(t.Words) > 12000 || len(t.Assets) > 24 {
		return errors.New("bounded approved target cues and words are required")
	}
	var end int64
	for _, q := range t.Cues {
		if q.StartFrame < end || q.EndFrame <= q.StartFrame || q.EndFrame > t.Frames || strings.TrimSpace(q.Text) == "" || utf8.RuneCountInString(q.Text) > 160 {
			return errors.New("invalid approved target cue order or text")
		}
		end = q.EndFrame
	}
	known := map[string]bool{}
	for _, a := range t.Assets {
		if !narrativeAssetID.MatchString(a.ID) || known[a.ID] || (a.Usage != "approved-target-asset" && a.Usage != "reference-evidence-proxy") || a.Cue < 0 || a.Cue >= len(t.Cues) || narrativeArtifact(a.Evidence).Validate() != nil ||
			a.Evidence.Size < 1 || a.Evidence.Size > 24<<20 || a.Evidence.MediaType != "image/jpeg" && a.Evidence.MediaType != "image/png" && a.Evidence.MediaType != "video/mp4" {
			return errors.New("invalid or duplicated approved target asset identity")
		}
		if l := a.Active; l != nil && (l.From < 0 || l.Until <= l.From || l.Until > t.Frames) {
			return errors.New("invalid approved target asset lifetime")
		}
		known[a.ID] = true
	}
	prev := int64(-1)
	for _, w := range t.Words {
		if w.At < 0 || w.At >= t.Frames || w.At < prev || normalizedOnset(w.Text) == "" || utf8.RuneCountInString(w.Text) > 80 {
			return errors.New("invalid approved target word clock")
		}
		prev = w.At
	}
	return nil
}
func narrativeWindow(t narrativeTarget, a narrativeAnnotation) (narrativeShot, error) {
	s := narrativeShot{Cue: a.Cue, First: a.First, Last: a.Last, Quote: a.Quote, Role: a.Role}
	if a.Cue < 0 || a.Cue >= len(t.Cues) || a.First < 0 || a.Last < a.First || a.Last >= len(t.Words) || a.Last-a.First > 48 || strings.TrimSpace(a.Quote) == "" {
		return s, errors.New("role lacks a bounded approved cue and word window")
	}
	q := t.Cues[a.Cue]
	if !strings.Contains(q.Text, a.Quote) || strings.Count(normalizedOnset(q.Text), normalizedOnset(a.Quote)) != 1 {
		return s, errors.New("role quote is not unique in its approved target cue")
	}
	s.Start = t.Words[a.First].At
	s.End = q.EndFrame
	if t.ClockBasis == "reviewed-caption-clock" && (a.Quote != q.Text || a.First != a.Last || s.Start != q.StartFrame) {
		return s, errors.New("caption proxy can only anchor a whole verified target cue, not a word")
	}
	if a.ThroughCue != nil {
		k := *a.ThroughCue
		if k < a.Cue || k >= len(t.Cues) || k-a.Cue > 5 || t.Cues[k].EndFrame-s.Start > 360 {
			return s, errors.New("role carry has no bounded approved cue range")
		}
		for i := a.Cue + 1; i <= k; i++ {
			if t.Cues[i].StartFrame-t.Cues[i-1].EndFrame > 18 {
				return s, errors.New("role carry cannot bridge a large source gap")
			}
		}
		s.End = t.Cues[k].EndFrame
		s.ThroughCue = a.ThroughCue
	}
	var b strings.Builder
	for _, w := range t.Words[a.First : a.Last+1] {
		if w.At < q.StartFrame || w.At >= q.EndFrame {
			return s, errors.New("role word window leaves its approved cue")
		}
		b.WriteString(normalizedOnset(w.Text))
	}
	if b.String() != normalizedOnset(a.Quote) || s.End-s.Start < 6 {
		return s, errors.New("role words differ from its quoted target evidence")
	}
	return s, nil
}

// A recall is an editorial fallback, not evidence for an empirical transition.
const narrativeRecallFrames int64 = 360

func narrativeAssetCovers(asset narrativeTargetAsset, start, end int64) bool {
	return asset.Active == nil || asset.Active.From <= start && end <= asset.Active.Until
}

func narrativeAssetAllowsRecall(asset narrativeTargetAsset, report, pivot narrativeShot) bool {
	return asset.Usage == "approved-target-asset" && asset.Active != nil &&
		pivot.Start >= report.End && pivot.Start-report.Start <= narrativeRecallFrames &&
		narrativeAssetCovers(asset, report.Start, pivot.End)
}

type narrativeAssetBlocked struct {
	Code    string `json:"code"`
	Rule    string `json:"rule"`
	Role    string `json:"role"`
	AssetID string `json:"asset_id,omitempty"`
	Cue     int    `json:"target_cue"`
	Reason  string `json:"reason"`
}

func (e *narrativeAssetBlocked) Error() string {
	return fmt.Sprintf("%s: %s role %s target cue %d asset %q: %s", e.Code, e.Rule, e.Role, e.Cue, e.AssetID, e.Reason)
}

func blockNarrativeAsset(rule string, role narrativeAnnotation, assetID, reason string) (narrativePlan, error) {
	return narrativePlan{}, &narrativeAssetBlocked{
		Code: "missing_required_asset", Rule: rule, Role: role.Role, AssetID: assetID, Cue: role.Cue, Reason: reason,
	}
}

func compileNarrativePlan(t narrativeTarget, roles narrativeAnnotations, selected templaterules.Resolved, assetPresent func(narrativeTargetAsset) bool, requireSubject ...bool) (narrativePlan, error) {
	var out narrativePlan
	if err := selected.Verify(); err != nil {
		return out, err
	}
	n := selected.Rule.Narrative
	if n == nil {
		return out, errors.New("use an explicit registered narrative template rule")
	}
	if err := verifyNarrativeTarget(t); err != nil {
		return out, err
	}
	targetID, err := narrativeTargetDigest(t)
	if err != nil || roles.Schema != narrativeRolesSchema || roles.TargetSHA256 != targetID || len(roles.Beats) == 0 || len(roles.Beats) > 4 {
		return out, errors.New("manual role annotations are not bound to this exact target")
	}
	out = narrativePlan{Mode: "plan-only", Classification: "manually-approved-role-annotations", Rule: selected.Name + "@" + selected.Version.Version, RuleSHA256: selected.Digest, TargetSHA256: targetID, ClockBasis: t.ClockBasis, Shots: []narrativeShot{}, Skipped: []narrativeSkip{}, Unrecorded: n.Unrecorded, Palette: publicDirectorStyle(selected.Rule)}
	byRole := map[string]narrativeAnnotation{}
	for _, a := range roles.Beats {
		_, repeat := byRole[a.Role]
		order := false
		for _, s := range n.Steps {
			order = order || s.Role == a.Role
		}
		if repeat || !order || a.Role != "reframe" && a.PriorCue != nil || (a.Role == "claim" || a.Role == "viewer_stakes") && a.AssetID != "" {
			return out, errors.New("unexpected, repeated or misattached narrative role")
		}
		byRole[a.Role] = a
	}
	guardedSubject := t.Presentation != nil || t.SubjectContinuity != nil || (len(requireSubject) > 0 && requireSubject[0])
	guardedPivot := false
	if guardedSubject {
		report, found := byRole["reported_claim"]
		if found {
			asset, carry, pivot := approvedNarrativeSubject(t, n, report, byRole["reframe"])
			if asset == "" {
				return blockNarrativeAsset(out.Rule, report, report.AssetID, "no authorized subject asset for the selected role")
			}
			report.AssetID, report.ThroughCue = asset, carry
			byRole["reported_claim"] = report
			guardedPivot = pivot
		}
	}
	var reported *narrativeShot
	var reportedAsset narrativeTargetAsset
	var lastEnd int64
	var lastStart int64 = -1
	for _, step := range n.Steps {
		a, ok := byRole[step.Role]
		if !ok {
			if !step.Optional {
				return out, errors.New("opening lacks its approved claim")
			}
			out.Skipped = append(out.Skipped, narrativeSkip{step.Role, "no_approved_role"})
			continue
		}
		s, err := narrativeWindow(t, a)
		if err != nil {
			return out, fmt.Errorf("%s: %w", a.Role, err)
		}
		if s.Start <= lastStart {
			return out, errors.New("approved roles must advance in target word time")
		}
		lastStart = s.Start
		s.Composition = step.Composition
		switch step.Role {
		case "reported_claim":
			for _, asset := range t.Assets {
				if asset.ID == a.AssetID && asset.Cue == a.Cue && narrativeAssetCovers(asset, s.Start, s.End) && assetPresent != nil && assetPresent(asset) {
					s.AssetID = asset.ID
					s.AssetSHA256 = asset.Evidence.SHA256
					s.AssetUsage = asset.Usage
					reportedAsset = asset
					break
				}
			}
			if s.AssetID == "" {
				return blockNarrativeAsset(out.Rule, a, a.AssetID, "absent, unverified, or unauthorized for the selected interval")
			}
			copy := s
			reported = &copy
		case "reframe":
			if a.PriorCue == nil {
				return out, errors.New("reframe must cite the approved earlier reported claim")
			}
			b, exists := byRole["reported_claim"]
			if !exists || b.Cue != *a.PriorCue || a.Cue == b.Cue {
				return out, errors.New("reframe refers to an unrelated reported claim")
			}
			if a.AssetID != "" && a.AssetID != b.AssetID {
				return out, errors.New("reframe cannot substitute another subject asset")
			}
			if reported == nil || !narrativeAssetCovers(reportedAsset, s.Start, s.End) {
				return blockNarrativeAsset(out.Rule, a, b.AssetID, "required retained asset is unavailable for the reframing interval")
			}
			if n.Policy == templaterules.NarrativeFusedOpening && reportedAsset.Active == nil && s.Start-lastEnd > 6 {
				return blockNarrativeAsset(out.Rule, a, b.AssetID, "reusing the required asset across a gap needs an explicit target authorization interval")
			}
			if guardedSubject && !guardedPivot {
				out.Skipped = append(out.Skipped, narrativeSkip{a.Role, "subject_continuity_not_approved"})
				continue
			}
			s.subjectRecall = n.Policy == templaterules.NarrativeFusedOpening &&
				narrativeAssetAllowsRecall(reportedAsset, *reported, s)
			s.AssetID, s.AssetSHA256, s.AssetUsage = reported.AssetID, reported.AssetSHA256, reported.AssetUsage
			if s.Start > lastEnd && s.Start-lastEnd <= 6 && narrativeAssetCovers(reportedAsset, reported.Start, s.Start) && len(out.Shots) > 0 && out.Shots[len(out.Shots)-1].Role == "reported_claim" {
				out.Shots[len(out.Shots)-1].End = s.Start
				lastEnd = s.Start
			}
			s.Handoff = "same_subject_cut"
			if st := selected.Rule.Style; st != nil && st.Continuity != nil && st.Continuity.Mode == "eased" && s.End-s.Start >= int64(st.Continuity.Frames)+6 {
				s.Handoff, s.HandoffFrames = "same_subject_eased", st.Continuity.Frames
			}
		}
		if s.Start < lastEnd {
			// The next spoken word controls, never a reference timestamp.
			out.Shots[len(out.Shots)-1].End = s.Start
		}
		if s.Start > lastEnd && len(out.Shots) > 0 {
			out.Shots = append(out.Shots, narrativeShot{Start: lastEnd, End: s.Start, Role: "fallback", Composition: "speaker", Cue: -1, First: -1, Last: -1})
		}
		if len(out.Shots) == 0 && s.Start > 0 {
			out.Shots = append(out.Shots, narrativeShot{Start: 0, End: s.Start, Role: "fallback", Composition: "speaker", Cue: -1, First: -1, Last: -1})
		}
		out.Shots = append(out.Shots, s)
		lastEnd = s.End
	}
	if lastEnd < t.Frames {
		out.Shots = append(out.Shots, narrativeShot{Start: lastEnd, End: t.Frames, Role: "fallback", Composition: "speaker", Cue: -1, First: -1, Last: -1})
	}
	if err := normalizeNarrativeCoverage(&out, t.Frames); err != nil {
		return out, err
	}
	out.Presentation = bindNarrativePresentation(t, byRole, guardedPivot, out)
	return out, nil
}

func runNarrativePlan(args []string, w io.Writer) error {
	fs := flag.NewFlagSet("template-narrative-plan", flag.ContinueOnError)
	db := fs.String("template-rule-db", "", "SQLite template rule library")
	selector := fs.String("template-rule", "", "explicit name@version")
	cas := fs.String("artifacts", "", "private filesystem CAS")
	targetPath := fs.String("target", "", "approved target cue/word/asset JSON")
	rolePath := fs.String("cue-roles", "", "approved typed cue-role JSON")
	auto := fs.Bool("auto-roles", false, "offline classifier request/receipt; never calls a network model")
	autoResponse := fs.String("auto-response", "", "strict local classifier receipt; omit to write request only")
	requireSubject := fs.Bool("require-subject-continuity", false, "plan only: require an editor-approved cue-by-cue subject thread; block selected roles with missing required assets")
	digestOnly := fs.Bool("target-digest", false, "output normalized target digest to bind cue roles")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *targetPath == "" {
		return errors.New("provide an approved target JSON")
	}
	var t narrativeTarget
	if err := readNarrativeFile(*targetPath, 2<<20, &t); err != nil {
		return err
	}
	if err := verifyNarrativeTarget(t); err != nil {
		return err
	}
	if *digestOnly {
		id, err := narrativeTargetDigest(t)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(map[string]string{"target_sha256": id})
	}
	if (*auto && *rolePath != "") || (!*auto && *autoResponse != "") {
		return errors.New("use either -auto-roles or -cue-roles, not both")
	}
	var request narrativeClassifierRequest
	var aliases map[string]narrativeAliasIndex
	if *auto {
		var err error
		request, aliases, err = classifyNarrative(t)
		if err != nil {
			return err
		}
		if *autoResponse == "" {
			return json.NewEncoder(w).Encode(request)
		}
	}
	if *db == "" || *selector == "" || *cas == "" || (!*auto && *rolePath == "") {
		return errors.New("plan-only requires exact rule, CAS and approved cue role JSON")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	_, rule, err := resolveTemplateRuleProduction(ctx, store, *db, *selector)
	if err != nil {
		return err
	}
	var roles narrativeAnnotations
	var classified narrativeClassifierResult
	if *auto {
		if rule.Selection.Rule.Narrative == nil {
			return errors.New("registered rule does not support narrative planning")
		}
		answer, e := readNarrativeClassifierReceipt(*autoResponse, request)
		if e != nil {
			return e
		}
		classified = answer
		roles, e = bindNarrativeRoles(t, aliases, answer)
		if e == nil && rule.Selection.Rule.Narrative.Policy == templaterules.NarrativeFusedOpening {
			bindNarrativeRecallAsset(t, &roles)
		}
		if e != nil {
			return e
		}
		if answer.Status == "no_match" {
			plan, e := narratorOnly(t, rule.Selection)
			plan.AutoRequestSHA256 = classified.requestDigest
			plan.Presentation = bindNarrativePresentation(t, nil, false, plan)
			if e != nil {
				return e
			}
			return json.NewEncoder(w).Encode(plan)
		}
	} else if err = readNarrativeFile(*rolePath, 64<<10, &roles); err != nil {
		return err
	}
	assetPresent := func(a narrativeTargetAsset) bool {
		r := narrativeArtifact(a.Evidence)
		data, err := readProductionBlob(ctx, store, r, 24<<20)
		return err == nil && digest(data) == r.SHA256
	}
	plan, err := compileNarrativePlan(t, roles, rule.Selection, assetPresent, *requireSubject)
	if err != nil {
		var blocked *narrativeAssetBlocked
		if errors.As(err, &blocked) {
			return errors.Join(err, json.NewEncoder(w).Encode(map[string]any{
				"status": "asset_search_required_render_blocked", "missing_assets": []*narrativeAssetBlocked{blocked},
				"render_allowed": false,
			}))
		}
		return err
	}
	if *auto {
		plan.Classification = narrativeFirstPassMethod
		plan.AutoStatus = "identified"
		plan.AutoRequestSHA256 = classified.requestDigest
		plan.BoundRoles = boundRoleAudit(t, roles, classified, aliases)
	}
	return json.NewEncoder(w).Encode(plan)
}
