package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"io"
	"os"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const editorialRuleSchema = "agentfactory.editorial-preflight/v2"

type editorialRules struct {
	Version          string `json:"version"`
	WarningMaxFrames int64  `json:"warning_max_frames"`
	CaptionSafeY     int    `json:"caption_safe_y"`
}
type editorialBinding struct {
	SourceSHA string `json:"source_sha256"`
	TargetSHA string `json:"target_sha256"`
	RuleSHA   string `json:"rule_sha256"`
}
type editorialAnchor struct {
	Cue      narrativePresentationCue `json:"cue"`
	Asset    string                   `json:"asset,omitempty"`
	Label    string                   `json:"label,omitempty"`
	Relation string                   `json:"relation,omitempty"`
	Search   *editorialSearchIntent   `json:"search,omitempty"`
}
type editorialStageApproval struct {
	editorialBinding
	Schema          string                     `json:"schema"`
	ReferenceSHA    string                     `json:"reference_sha256"`
	ReferenceStills []editorialReferenceStill  `json:"reference_stills"`
	Reaction        map[string]editorialAnchor `json:"reaction"`
	Comparison      map[string]editorialAnchor `json:"comparison"`
	ProtectedObject videoingest.SceneBox       `json:"protected_shared_object_box"`
	Rights          []editorialRights          `json:"approved_rights"`
	Scope           *editorialScope            `json:"scope,omitempty"`
}
type editorialReferenceStill struct {
	Frame    int               `json:"frame"`
	Evidence templaterules.Ref `json:"evidence"`
}
type editorialLayer struct {
	Role     string               `json:"role"`
	Start    int64                `json:"start"`
	End      int64                `json:"end_exclusive"`
	AssetSHA string               `json:"asset_sha256,omitempty"`
	Label    string               `json:"label,omitempty"`
	Box      videoingest.SceneBox `json:"box"`
}
type editorialWindow struct {
	Fallback string           `json:"fallback,omitempty"`
	Layers   []editorialLayer `json:"layers"`
	Missing  []string         `json:"missing_assets,omitempty"`
}
type editorialCompiled struct {
	editorialBinding
	Schema     string          `json:"schema"`
	Reaction   editorialWindow `json:"reaction"`
	Comparison editorialWindow `json:"comparison"`
}

type editorialCheckInput struct {
	rules           editorialRules
	t               narrativeTarget
	approval        editorialStageApproval
	plan            editorialCompiled
	verify          func(templaterules.Ref) error
	verifyReference func(editorialReferenceStill) error
	searchLocal     func(context.Context, editorialSearchIntent) ([]editorialSearchCandidate, error)
	externalSource  func(context.Context, string, int) ([]fineassets.Acquired, error)
}
type editorialQualified struct {
	Status           string                   `json:"status"`
	Release          string                   `json:"release"`
	Warnings         []string                 `json:"warnings,omitempty"`
	Binding          editorialBinding         `json:"binding"`
	PlanSHA          string                   `json:"compiled_events_sha256"`
	StageApprovalSHA string                   `json:"stage_approval_sha256"`
	Sourcing         []editorialSearchRequest `json:"sourcing_requests,omitempty"`
}

func checkEditorialPreflight(a editorialCheckInput) (editorialQualified, error) {
	absent := editorialQualified{}
	h, err := narrativeTargetDigest(a.t)
	if err != nil || verifyNarrativeTarget(a.t) != nil || h != a.approval.TargetSHA || a.approval.editorialBinding != a.plan.editorialBinding ||
		a.approval.Schema != "agentfactory.editorial-stage-approval/v2" || a.plan.Schema != "agentfactory.editorial-compiled-events/v2" ||
		(a.rules.Version != editorialRuleSchema && a.rules.Version != productionEditorialRuleSchema) || a.rules.WarningMaxFrames < 4 || a.rules.WarningMaxFrames > 24 || a.rules.CaptionSafeY < 720 || a.rules.CaptionSafeY > 1000 ||
		!canonicalEditorialHash(a.approval.SourceSHA) || !canonicalEditorialHash(a.approval.RuleSHA) || !canonicalEditorialHash(a.approval.ReferenceSHA) || a.approval.SourceSHA == a.approval.ReferenceSHA || a.verify == nil || a.verifyReference == nil {
		return absent, errors.New("unbound editorial source, approved clock, rule or compiler events")
	}
	if len(a.approval.ReferenceStills) < 4 || len(a.approval.ReferenceStills) > 8 {
		return absent, errors.New("missing bounded reference observation witnesses")
	}
	witness := map[string]bool{}
	previousFrame := -1
	for _, w := range a.approval.ReferenceStills {
		r := w.Evidence
		if w.Frame <= previousFrame || w.Frame > 54000 || witness[r.SHA256] || r.MediaType != "image/png" || a.verifyReference(w) != nil {
			return absent, errors.New("reference still does not match the exact approved frame of the pinned original")
		}
		witness[r.SHA256] = true
		previousFrame = w.Frame
	}

	compiledJSON, err := json.Marshal(a.plan)
	if err != nil {
		return absent, err
	}
	approvalJSON, err := json.Marshal(a.approval)
	if err != nil {
		return absent, err
	}
	result := editorialQualified{Status: "render_eligible_not_release", Release: "independent_rendered_review_required", Binding: a.plan.editorialBinding, PlanSHA: digest(compiledJSON), StageApprovalSHA: digest(approvalJSON)}
	type family struct {
		anchors map[string]editorialAnchor
		window  editorialWindow
		name    string
	}
	families := []family{{a.approval.Reaction, a.plan.Reaction, "reaction"}, {a.approval.Comparison, a.plan.Comparison, "comparison"}}
	active, err := selectEditorialScope(a.rules.Version, a.approval.Scope, a.t, a.approval.Reaction, a.approval.Comparison)
	if err != nil {
		return absent, err
	}

	for _, f := range families {
		if !active[f.name] {
			if len(f.window.Layers) != 0 || len(f.window.Missing) != 0 || f.window.Fallback != "" {
				return absent, fmt.Errorf("%s: unapproved or untriggered mechanism cannot emit layers or sourcing", f.name)
			}
			continue
		}

		if f.window.Fallback != "" {
			return absent, fmt.Errorf("%s: replica never changes missing assets to presenter fallback", f.name)
		}
		if len(f.window.Missing) > 0 {
			if len(f.window.Layers) != 0 {
				return absent, fmt.Errorf("%s: unsatisfied mechanism cannot emit substitution layers", f.name)
			}
			requests, err := a.sourceRequests(f.name, f.anchors, f.window.Missing)
			if err != nil {
				return absent, err
			}
			result.Sourcing = append(result.Sourcing, requests...)
			result.Status = "asset_search_required_render_blocked"
			result.Release = "blocked"
			continue
		}

		if err := a.checkFamily(f.name, f.anchors, f.window.Layers, witness); err != nil {
			return absent, fmt.Errorf("%s: %w", f.name, err)
		}
	}
	if a.approval.Scope == nil && len(result.Sourcing) == 0 {
		end, e := nativeChapterCue(a.t, a.approval.Reaction["return"].Cue)
		if e != nil {
			return absent, e
		}
		start, e := nativeChapterCue(a.t, a.approval.Comparison["shared_object"].Cue)
		if e != nil {
			return absent, e
		}
		if end > start {
			return absent, errors.New("mechanism visual ownership overlaps")
		}
	}
	return result, nil
}

func editorialRoleContract(f string, approved map[string]editorialAnchor) (map[string]string, []string) {
	isReaction := f == "reaction"
	required := []string{"shared_object", "condition_a", "condition_b", "return"}
	relation := map[string]string{"shared_object": "same_subject_equal_quantity", "condition_a": "first_condition", "condition_b": "second_condition", "return": "release"}
	if isReaction {
		required = []string{"reaction_base", "comment", "return"}
		relation = map[string]string{"reaction_base": "attributed_context", "comment": "quoted_reaction", "warning": "explicit_warning", "return": "rhetorical_return"}
	}
	if isReaction && approved["warning"].Cue.Quote != "" {
		required = append(required, "warning")
	}
	return relation, required
}
func (a editorialCheckInput) checkFamily(f string, approved map[string]editorialAnchor, layers []editorialLayer, witness map[string]bool) error {
	isReaction := f == "reaction"
	relation, required := editorialRoleContract(f, approved)
	need := len(required)

	if len(approved) != need || len(layers) != need {
		return errors.New("required mechanisms or non-placeholder composited layers missing")
	}
	seen := map[string]editorialLayer{}
	for _, l := range layers {
		if _, ok := seen[l.Role]; ok {
			return errors.New("duplicated visual role")
		}
		seen[l.Role] = l
	}
	matchAsset := func(role string, l editorialLayer, an editorialAnchor) error {
		if l.AssetSHA == "" && l.Label == "" {
			return errors.New("empty placeholder instead of evidence")
		}
		if an.Asset == "" || l.AssetSHA == "" || witness[l.AssetSHA] || !editorialRight(a.approval.Rights, l.AssetSHA) {
			return errors.New("requires independently approved rights and genuine target asset, never a template witness")
		}
		for _, x := range a.t.Assets {
			if x.ID != an.Asset || x.Usage != "approved-target-asset" || x.Cue != an.Cue.Cue || x.Evidence.SHA256 != l.AssetSHA {
				continue
			}
			if x.Active == nil || l.Start < x.Active.From || l.End > x.Active.Until || (x.Evidence.MediaType != "image/png" && x.Evidence.MediaType != "image/jpeg") || a.verify(x.Evidence) != nil {
				return errors.New("asset proof or authorization lifetime invalid")
			}
			return nil
		}
		return fmt.Errorf("%s asset differs from approved source subject", role)
	}
	for _, r := range required {
		an, ok := approved[r]
		l, have := seen[r]
		if !ok || !have || relation[r] != an.Relation {
			return errors.New("compiled role lacks independent approval of its semantic relationship")
		}
		frame, err := nativeChapterCue(a.t, an.Cue)
		if err != nil {
			return err
		}
		if l.Start != frame || l.End <= l.Start || l.End > a.t.Frames || l.Label != an.Label {
			return errors.New("unapproved text or scene cue time, including premature reveal")
		}
		box := l.Box
		if r == "return" {
			if l.AssetSHA != "" || l.Label != "" || an.Asset != "" || box != videoingest.FullScenePresenter() || l.End < a.t.Cues[an.Cue.Cue].EndFrame {
				return errors.New("must restore full presenter for complete return cue")
			}
			continue
		}
		if l.Label != "" && !strings.Contains(an.Cue.Quote, l.Label) {
			return errors.New("label introduces words, source, or numbers absent from approved cue")
		}
		if r == "reaction_base" || r == "shared_object" {
			if box != videoingest.FullScenePresenter() || l.Label != "" {
				return errors.New("base must have no separate unapproved claim text")
			}
		} else if box.X < 0 || box.Y < 0 || box.W < 24 || box.H < 24 || box.W > 720 || box.H > a.rules.CaptionSafeY || box.X > 720-box.W || box.Y > a.rules.CaptionSafeY-box.H || box.Entry != 0 || box.Radius != 0 || box.Rotation != 0 {
			return errors.New("unsupported overlay geometry or subtitle conflict")
		}
		if err = matchAsset(r, l, an); err != nil {
			return err
		}
	}
	if isReaction {
		b, c, e := seen["reaction_base"], seen["comment"], seen["return"]
		if b.Start >= c.Start || c.Start >= e.Start || b.End != e.Start || c.End != e.Start || b.AssetSHA == c.AssetSHA || c.Box.W >= 680 && c.Box.H >= 880 {
			return errors.New("comment must enter on its own layer and retain attributed background until rhetorical return")
		}
		if w, ok := seen["warning"]; ok && (w.Start < c.Start || w.End > c.End || w.End-w.Start > a.rules.WarningMaxFrames || w.AssetSHA == b.AssetSHA || w.AssetSHA == c.AssetSHA || w.Box.W > 300 || w.Box.H > 300) {
			return errors.New("warning must be a brief source-bearing overlay, never a new full-screen scene")
		}
	} else {
		p := a.approval.ProtectedObject
		if p.X < 0 || p.Y < 0 || p.W < 60 || p.H < 60 || p.W > 720 || p.H > a.rules.CaptionSafeY || p.X > 720-p.W || p.Y > a.rules.CaptionSafeY-p.H {
			return errors.New("missing or unsafe independently approved shared-object protected region")
		}
		overlap := func(x videoingest.SceneBox) bool {
			return x.X < p.X+p.W && p.X < x.X+x.W && x.Y < p.Y+p.H && p.Y < x.Y+x.H
		}
		if overlap(seen["condition_a"].Box) || overlap(seen["condition_b"].Box) {
			return errors.New("condition graphic occludes independently protected shared object")
		}

		s, x, y, e := seen["shared_object"], seen["condition_a"], seen["condition_b"], seen["return"]
		if s.Start > x.Start || x.Start >= y.Start || y.Start >= e.Start || s.End != e.Start || x.End != y.Start || y.End != e.Start || x.AssetSHA == y.AssetSHA || x.AssetSHA == s.AssetSHA || y.AssetSHA == s.AssetSHA ||
			x.End < a.t.Cues[approved["condition_a"].Cue.Cue].EndFrame || y.End < a.t.Cues[approved["condition_b"].Cue.Cue].EndFrame ||
			x.Label == "" || y.Label == "" || x.Label == y.Label || x.Box.W >= 480 || y.Box.W >= 480 {
			return errors.New("conditions need distinct source-bound visible payloads and one unchanged shared object through both cues")
		}
	}
	return nil
}

func canonicalEditorialHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789abcdef", r) }) < 0
}

func runEditorialPreflight(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-editorial-preflight", flag.ContinueOnError)
	reference := f.String("reference", "", "original local reference media")
	approvalPin := f.String("stage-approval-sha256", "", "independently issued approval SHA256")
	planPin := f.String("compiled-events-sha256", "", "pinned typed compiler event SHA256")
	source := f.String("source", "", "local approved target MP4")
	rule := f.String("rules", "", "immutable edition of versioned preflight rules")
	pin := f.String("rules-sha256", "", "pinned SHA256 of rules file")
	target := f.String("target", "", "approved target clock JSON")
	review := f.String("stage-approval", "", "independent stage owner approvals JSON")
	compiled := f.String("compiled-events", "", "typed compiler layer evidence JSON")
	cas := f.String("artifacts", "", "verified local CAS")
	local := f.String("licensed-asset-index", "", "optional pinned local finecut-assets-index Library ref")
	localPin := f.String("licensed-asset-index-sha256", "", "independently pinned local Library ref SHA")

	commons := f.String("commons-user-agent", "", "explicit opt-in to existing public-topic Commons sourcing (no automatic approval)")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *source == "" || *reference == "" || !canonicalEditorialHash(*approvalPin) || !canonicalEditorialHash(*planPin) || *rule == "" || *target == "" || *review == "" || *compiled == "" || *cas == "" || !canonicalEditorialHash(*pin) {
		return errors.New("editorial preflight needs pinned rules, local source, target, approvals, compiler events and CAS")
	}
	var a editorialCheckInput
	if err := readNarrativeFile(*target, 2<<20, &a.t); err != nil {
		return err
	}
	if err := readPinnedEditorialJSON(*rule, *pin, 4096, &a.rules); err != nil {
		return err
	}
	if err := readPinnedEditorialJSON(*review, *approvalPin, 32<<10, &a.approval); err != nil {
		return err
	}
	if err := readPinnedEditorialJSON(*compiled, *planPin, 32<<10, &a.plan); err != nil {
		return err
	}
	if a.approval.RuleSHA != *pin {
		return errors.New("editorial rules digest differs from approval")
	}

	ctx := context.Background()
	id, n, err := videoingest.InspectEditingSource(ctx, *source, videoingest.FFmpegToolchain{})
	if err != nil || id.SHA256 != a.approval.SourceSHA || n != a.t.Frames {
		return errors.New("editorial gate source or clock changed")
	}
	ref, err := videoingest.RoughCutSource(ctx, *reference, videoingest.FFmpegToolchain{})
	if err != nil || ref.SHA256 != a.approval.ReferenceSHA {
		return errors.New("editorial original reference digest differs from approval")
	}
	a.verifyReference = func(w editorialReferenceStill) error {
		b, err := measureChapterReferenceStill(ctx, *reference, w.Frame)
		if err != nil || int64(len(b)) != w.Evidence.Size || len(b) == 0 || len(b) > 4<<20 || digest(b) != w.Evidence.SHA256 {
			return errors.New("reference frame bytes changed")
		}
		return nil
	}

	x, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	a.verify = func(ref templaterules.Ref) error {
		b, err := readProductionBlob(ctx, x, narrativeArtifact(ref), 24<<20)
		if err != nil {
			return err
		}
		img, kind, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || "image/"+kind != ref.MediaType || img.Width < 48 || img.Height < 48 || img.Width > 4096 || img.Height > 4096 {
			return errors.New("editorial CAS witness is not a bounded image of its declared type")
		}
		return nil
	}
	if *local != "" || *localPin != "" {
		if *local == "" || !canonicalEditorialHash(*localPin) {
			return errors.New("local licensed asset index needs an exact external pin")
		}
		var libRef artifact.Ref
		if err := readPinnedEditorialJSON(*local, *localPin, 8192, &libRef); err != nil {
			return err
		}
		lib, err := artifact.ReadJSON[fineassets.Library](ctx, x, libRef, maxArtifact)
		if err != nil {
			return err
		}
		if err = lib.Validate(); err != nil {
			return err
		}
		a.searchLocal = func(_ context.Context, h editorialSearchIntent) ([]editorialSearchCandidate, error) {
			return matchEditorialLocal(lib, a.approval.Rights, h)
		}
	}

	if *commons != "" {
		client, err := fineassets.NewCommons(*commons)
		if err != nil {
			return err
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		budget := 2
		a.externalSource = func(_ context.Context, q string, n int) ([]fineassets.Acquired, error) {
			if budget == 0 {
				return nil, errors.New("editorial external lookup budget exhausted")
			}
			budget--
			return client.Search(lookupCtx, q, n)
		}
	}

	out, err := checkEditorialPreflight(a)
	if err != nil {
		return err
	}
	out.PlanSHA = *planPin
	out.StageApprovalSHA = *approvalPin
	if err = json.NewEncoder(w).Encode(out); err != nil {
		return err
	}
	if len(out.Sourcing) > 0 {
		return errEditorialSourcingRequired
	}
	return nil
}

func readPinnedEditorialJSON(path, pin string, cap int64, out any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("editorial evidence must be a regular file")
	}
	rf, err := os.Open(path)
	if err != nil {
		return err
	}
	b, re := io.ReadAll(io.LimitReader(rf, cap+1))
	err = errors.Join(re, rf.Close())
	if err != nil || len(b) == 0 || int64(len(b)) > cap || digest(b) != pin {
		return errors.New("bounded editorial evidence file or pinned digest differs")
	}
	return decodeNarrative(b, out)
}
