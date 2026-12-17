package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/fineassets"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

// Generic public-safe exercise, not a reference replica. In a museum logistics
// talk the same crate must travel either the climate store or floor staging.
func museumEditorialCase(t *testing.T) editorialCheckInput {
	t.Helper()
	text := []string{"The public has been discussing the exhibit.", "A visitor says the whole exhibit is closing.", "Here is the safety alert being discussed.", "But does that tell us what will be moved?", "Both routes carry the exact same crate.", "Climate store keeps humidity controlled.", "Floor staging leaves the crate exposed.", "Now back to the presenter for the decision."}
	fr := []int64{30, 60, 80, 110, 160, 185, 235, 280}
	end := []int64{52, 75, 103, 142, 180, 215, 267, 313}
	n := narrativeTarget{Schema: narrativeTargetSchema, ClockBasis: "reviewed-caption-clock", Frames: 330}
	binary := map[string][]byte{}
	newRef := func(i int) templaterules.Ref {
		im := image.NewRGBA(image.Rect(0, 0, 160, 160))
		im.Set(0, 0, color.RGBA{R: uint8(i), A: 255})
		var b bytes.Buffer
		if e := png.Encode(&b, im); e != nil {
			t.Fatal(e)
		}
		s := digest(b.Bytes())
		binary[s] = bytes.Clone(b.Bytes())
		return templaterules.Ref{SHA256: s, Size: int64(b.Len()), MediaType: "image/png"}
	}
	for i, x := range text {
		n.Cues = append(n.Cues, videoingest.EditingCaption{StartFrame: fr[i], EndFrame: end[i], Text: x})
		n.Words = append(n.Words, narrativeWord{At: fr[i], Text: x})
	}
	full := videoingest.FullScenePresenter()
	top := videoingest.SceneBox{X: 20, Y: 40, W: 190, H: 180}
	protected := videoingest.SceneBox{X: 255, Y: 300, W: 210, H: 360}
	reaction := map[string]editorialAnchor{}
	rights := []editorialRights{}
	comparison := map[string]editorialAnchor{}
	rl := []editorialLayer{}
	cl := []editorialLayer{}
	add := func(dest *map[string]editorialAnchor, destL *[]editorialLayer, role, relation, label string, idx int, last int64, box videoingest.SceneBox, useAsset bool) {
		a := editorialAnchor{Cue: narrativePresentationCue{Cue: idx, Quote: text[idx]}, Label: label, Relation: relation}
		l := editorialLayer{Role: role, Start: fr[idx], End: last, Label: label, Box: box}
		if useAsset {
			ref := newRef(idx + 1)
			a.Asset = fmt.Sprintf("subject-%d", idx)
			l.AssetSHA = ref.SHA256
			rights = append(rights, editorialRights{AssetSHA: ref.SHA256, Kind: "owned", Class: "original_illustration", License: "owner-authorized", Source: "production-owned museum fixtures", Usage: "approved-replica-visual"})
			n.Assets = append(n.Assets, narrativeTargetAsset{ID: a.Asset, Cue: idx, Usage: "approved-target-asset", Evidence: ref, Active: &narrativeAssetLifetime{From: fr[idx], Until: last}})
		}
		(*dest)[role] = a
		*destL = append(*destL, l)
	}
	add(&reaction, &rl, "reaction_base", "attributed_context", "", 0, 110, full, true)
	add(&reaction, &rl, "comment", "quoted_reaction", "whole exhibit is closing", 1, 110, top, true)
	add(&reaction, &rl, "warning", "explicit_warning", "safety alert", 2, 92, top, true)
	add(&reaction, &rl, "return", "rhetorical_return", "", 3, 142, full, false)
	add(&comparison, &cl, "shared_object", "same_subject_equal_quantity", "", 4, 280, full, true)
	add(&comparison, &cl, "condition_a", "first_condition", "Climate store", 5, 235, top, true)
	add(&comparison, &cl, "condition_b", "second_condition", "Floor staging", 6, 280, top, true)
	add(&comparison, &cl, "return", "release", "", 7, 313, full, false)
	h, e := narrativeTargetDigest(n)
	if e != nil {
		t.Fatal(e)
	}
	bind := editorialBinding{SourceSHA: strings.Repeat("a", 64), TargetSHA: h, RuleSHA: strings.Repeat("b", 64)}
	return editorialCheckInput{rules: editorialRules{Version: productionEditorialRuleSchema, WarningMaxFrames: 18, CaptionSafeY: 1000}, t: n,
		approval: editorialStageApproval{editorialBinding: bind, Schema: "agentfactory.editorial-stage-approval/v2", ReferenceSHA: strings.Repeat("c", 64),
			ReferenceStills: []editorialReferenceStill{{10, newRef(31)}, {20, newRef(32)}, {30, newRef(33)}, {40, newRef(34)}}, Reaction: reaction, Comparison: comparison, ProtectedObject: protected, Rights: rights, Scope: &editorialScope{Active: []string{"reaction", "comparison"}, Dependencies: []editorialDependency{{Before: "reaction", After: "comparison"}}}},
		plan: editorialCompiled{editorialBinding: bind, Schema: "agentfactory.editorial-compiled-events/v2", Reaction: editorialWindow{Layers: rl}, Comparison: editorialWindow{Layers: cl}},
		verifyReference: func(w editorialReferenceStill) error {
			p := binary[w.Evidence.SHA256]
			if w.Frame < 10 || w.Frame > 40 || w.Frame%10 != 0 || len(p) == 0 || digest(p) != w.Evidence.SHA256 {
				return errors.New("reference does not provide this still")
			}
			return nil
		},

		verify: func(r templaterules.Ref) error {
			b := binary[r.SHA256]
			if len(b) == 0 || int64(len(b)) != r.Size || digest(b) != r.SHA256 {
				return errors.New("asset not present")
			}
			return nil
		},
	}
}
func TestEditorialPreflightNonFinancialEvidence(t *testing.T) {
	a := museumEditorialCase(t)
	q, e := checkEditorialPreflight(a)
	if e != nil || q.Status != "render_eligible_not_release" || q.Release != "independent_rendered_review_required" {
		t.Fatalf("museum case did not pass exact host gate: %#v %v", q, e)
	}
}
func TestEditorialPreflightRejectsObservedWeakPlans(t *testing.T) {
	cases := []struct {
		name  string
		alter func(*editorialCheckInput)
	}{
		{"legacy-duration-only-sample", func(a *editorialCheckInput) { a.plan.Reaction.Layers = nil; a.plan.Comparison.Layers = nil }},
		{"reaction-without-commentary", func(a *editorialCheckInput) {
			r := a.plan.Reaction.Layers
			a.plan.Reaction.Layers = append(r[:1], r[2:]...)
		}},
		{"empty-structure-placeholder", func(a *editorialCheckInput) {
			l := &a.plan.Comparison.Layers[1]
			l.Label = ""
			l.AssetSHA = ""
			b := a.approval.Comparison["condition_a"]
			b.Label = ""
			a.approval.Comparison["condition_a"] = b
		}},
		{"replace-the-whole-shared-object", func(a *editorialCheckInput) {
			l := &a.plan.Comparison.Layers[2]
			l.Box = videoingest.FullScenePresenter()
		}},
		{"switch-topics-despite-neighboring-valid-cues", func(a *editorialCheckInput) {
			b := a.approval.Comparison["condition_b"]
			b.Relation = "new_subject"
			a.approval.Comparison["condition_b"] = b
		}},
		{"warning-becomes-full-screen", func(a *editorialCheckInput) { a.plan.Reaction.Layers[2].Box = videoingest.FullScenePresenter() }},
		{"comment-before-its-cue", func(a *editorialCheckInput) { a.plan.Reaction.Layers[1].Start-- }},
		{"caption-conflict", func(a *editorialCheckInput) { a.plan.Comparison.Layers[2].Box.Y = 925 }},
		{"invented-numeric-label", func(a *editorialCheckInput) {
			b := a.approval.Comparison["condition_b"]
			b.Label = "9 hours"
			a.approval.Comparison["condition_b"] = b
			a.plan.Comparison.Layers[2].Label = b.Label
		}},
		{"graphic-obscures-central-object", func(a *editorialCheckInput) {
			a.plan.Comparison.Layers[2].Box.X = 365
			a.plan.Comparison.Layers[2].Box.Y = 310
		}},
		{"reference-frame-from-another-source", func(a *editorialCheckInput) { a.approval.ReferenceStills[2].Evidence.SHA256 = strings.Repeat("d", 64) }},
		{"media-sha-swapped", func(a *editorialCheckInput) {
			a.plan.Comparison.Layers[2].AssetSHA = a.plan.Comparison.Layers[0].AssetSHA
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := museumEditorialCase(t)
			c.alter(&a)
			if _, e := checkEditorialPreflight(a); e == nil {
				t.Fatal("bad plan accepted")
			}
		})
	}
}

func TestEditorialPreflightRejectsOldPresenterFallbackAndUnlicensed(t *testing.T) {
	a := museumEditorialCase(t)
	a.plan.Reaction = editorialWindow{Fallback: "missing_approved_asset"}
	if _, e := checkEditorialPreflight(a); e == nil {
		t.Fatal("missing assets rendered as old presenter fallback")
	}
	a = museumEditorialCase(t)
	a.approval.Rights[0].License = "all-rights-reserved"
	if _, e := checkEditorialPreflight(a); e == nil {
		t.Fatal("accepted unavailable license")
	}
	a = museumEditorialCase(t)
	a.approval.Rights[0].Usage = "reference-only"
	if _, e := checkEditorialPreflight(a); e == nil {
		t.Fatal("accepted nonproduction or reference-only grant")
	}
}
func TestEditorialSourcingRealLocalFineAssetIndexAndGuardedExternalRequest(t *testing.T) {
	a := museumEditorialCase(t)
	a.plan.Reaction = editorialWindow{Missing: []string{"reaction_base"}}
	assetNeed := a.approval.Reaction["reaction_base"]
	assetNeed.Asset = ""
	assetNeed.Search = &editorialSearchIntent{Shot: "gallery context", Purpose: "Establish the source of public discussion", Look: "environmental wide, report tone", LocalQuery: "museum exhibition gallery", Alternative: []string{"original_illustration", "licensed_photo"}, PublicTopic: "museum-exhibit"}
	a.approval.Reaction["reaction_base"] = assetNeed
	d := t.TempDir()
	im := image.NewRGBA(image.Rect(0, 0, 576, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 576; x++ {
			im.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 140, A: 255})
		}
	}
	data := bytes.NewBuffer(nil)
	if e := png.Encode(data, im); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(d, "gallery.png"), data.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	lib, e := fineassets.Index(d, []fineassets.Input{{ID: "gallery", File: "gallery.png", Description: "museum exhibition gallery"}})
	if e != nil {
		t.Fatal(e)
	}
	lib.Assets[0].Synthetic = true
	r := editorialRights{AssetSHA: lib.Assets[0].SHA, Kind: "owned", Class: "original_illustration", License: "owner-authorized", Source: "local illustrative fixture", Usage: "approved-replica-visual"}
	rights := append(a.approval.Rights, r)
	a.searchLocal = func(_ context.Context, h editorialSearchIntent) ([]editorialSearchCandidate, error) {
		return matchEditorialLocal(lib, rights, h)
	}
	calls := 0
	a.externalSource = func(_ context.Context, q string, n int) ([]fineassets.Acquired, error) {
		calls++
		if q != "museum exhibition gallery" || n != 2 {
			t.Fatal("raw source cue or unapproved request supplied to external search")
		}
		// Prove unapproved candidate remains pending even after CC0 provider screening.
		return []fineassets.Acquired{{Asset: lib.Assets[0], Origin: fineassets.Origin{Provider: "wikimedia-commons", Query: q, License: "CC0", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg"}}}, nil
	}
	got, e := checkEditorialPreflight(a)
	if e != nil || got.Status != "asset_search_required_render_blocked" || calls != 0 || len(got.Sourcing) != 1 || got.Sourcing[0].SearchStatus != "local_candidate_needs_fit_approval" || got.Sourcing[0].Candidates[0].SHA != lib.Assets[0].SHA {
		t.Fatalf("local rights-checked index did not match: %#v %v", got, e)
	}
	rights[len(rights)-1].License = "all-rights-reserved"
	got, e = checkEditorialPreflight(a)
	if e != nil || calls != 1 || got.Release != "blocked" || len(got.Sourcing[0].Candidates) != 1 || got.Sourcing[0].Candidates[0].Status != "external_unapproved_needs_rights_and_fit" {
		t.Fatalf("miss or external candidate was not blocked/flagged: %#v %v", got, e)
	}
	a.externalSource = nil
	assetNeed.Search.PublicTopic = ""
	a.approval.Reaction["reaction_base"] = assetNeed
	got, e = checkEditorialPreflight(a)
	if e != nil || got.Sourcing[0].ExternalProvider != "curated-licensed-source-or-original-commission" || got.Sourcing[0].ExternalQuery != "" || got.Sourcing[0].Cue.Quote == "" || got.Sourcing[0].Intent.Purpose == "" {
		t.Fatalf("missing actionable bounded search need: %#v %v", got, e)
	}
	a = museumEditorialCase(t)
	got, e = checkEditorialPreflight(a)
	if e != nil || got.Status != "render_eligible_not_release" {
		t.Fatalf("complete licensed and bound visual case blocked: %#v %v", got, e)
	}
}

func TestEditorialPreflightRejectsRetiredPolicyAndMissingScope(t *testing.T) {
	a := museumEditorialCase(t)
	a.rules.Version = "agentfactory.editorial-preflight/v2"
	if _, err := checkEditorialPreflight(a); err == nil {
		t.Fatal("retired editorial preflight policy was accepted")
	}
	a.rules.Version = productionEditorialRuleSchema
	a.approval.Scope = nil
	if _, err := checkEditorialPreflight(a); err == nil {
		t.Fatal("omitted scope silently enabled mechanisms")
	}
}
