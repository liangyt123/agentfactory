package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestNarrativeEvidenceAndTypedPlan(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db := filepath.Join(dir, "rules.sqlite")
	store, err := artifact.NewFilesystem(dir, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 64)
	m := narrativeReferenceManifest{Schema: narrativeManifestSchema, TemplateSHA256: sha}
	im := image.NewRGBA(image.Rect(0, 0, 48, 48))
	var b bytes.Buffer
	if err = jpeg.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	sheet, err := store.Put(ctx, &b, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range templaterules.OpeningSteps() {
		m.Opening = append(m.Opening, narrativeReferenceBeat{Role: r.Role, FrameSheet: narrativeRuleRef(sheet)})
	}
	ref, err := saveJSON(ctx, store, m)
	if err != nil {
		t.Fatal(err)
	}
	n, err := buildNarrativeGroup(ctx, store, ref, sha)
	if err != nil {
		t.Fatal(err)
	}
	badManifest := m
	badManifest.Opening = append([]narrativeReferenceBeat(nil), m.Opening...)
	badManifest.Opening[1].Role = "viewer_stakes"
	if err = verifyNarrativeManifest(ctx, store, badManifest, sha); err == nil {
		t.Fatal("bad reviewed order accepted")
	}
	badManifest = m
	badManifest.Opening = append([]narrativeReferenceBeat(nil), m.Opening...)
	badManifest.Opening[1].FrameSheet.SHA256 = strings.Repeat("e", 64)
	if err = verifyNarrativeManifest(ctx, store, badManifest, sha); err == nil {
		t.Fatal("missing evidence accepted")
	}
	if err = verifyNarrativeManifest(ctx, store, m, strings.Repeat("b", 64)); err == nil {
		t.Fatal("reference substitution accepted")
	}
	version := templaterules.Version{Name: "lesson", Version: "1", TemplateSHA256: sha, Evidence: templaterules.Ref{SHA256: strings.Repeat("c", 64), Size: 120, MediaType: "application/json"}, Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 75, Mechanisms: []templaterules.Mechanism{{Role: "establish", Structure: "presenter", Progression: "clean-cut"}}, Narrative: n}}
	r, err := templaterules.Register(ctx, db, version)
	if err != nil {
		t.Fatal(err)
	}
	opened, err := templaterules.Resolve(ctx, db, templaterules.Selection{Name: "lesson", Version: "1"})
	if err != nil || opened.Digest != r.Digest {
		t.Fatal("SQLite round trip", err)
	}
	phrases := []string{"The shelter is open", "Neighbors say the gate is locked", "But the side entrance remains open", "Visitors can still get in"}
	target := narrativeTarget{Schema: narrativeTargetSchema, ClockBasis: "approved-word-clock", Frames: 120, Assets: []narrativeTargetAsset{{ID: "site", Usage: "approved-target-asset", Cue: 1, Evidence: m.Opening[1].FrameSheet}}}
	a := narrativeAnnotations{Schema: narrativeRolesSchema}
	for i, v := range phrases {
		from := int64(i * 30)
		target.Cues = append(target.Cues, videoingest.EditingCaption{StartFrame: from, EndFrame: from + 30, Text: v})
		first := len(target.Words)
		for j, w := range strings.Fields(v) {
			target.Words = append(target.Words, narrativeWord{At: from + int64(j), Text: w})
		}
		e := narrativeAnnotation{Role: n.Steps[i].Role, Cue: i, First: first, Last: len(target.Words) - 1, Quote: v}
		if i == 1 || i == 2 {
			e.AssetID = "site"
		}
		if i == 2 {
			past := 1
			e.PriorCue = &past
		}
		a.Beats = append(a.Beats, e)
	}
	a.TargetSHA256, _ = narrativeTargetDigest(target)
	gated := func(asset narrativeTargetAsset) bool { return asset.ID == "site" }
	plan, err := compileNarrativePlan(target, a, opened, gated)
	if err != nil || len(plan.Shots) != 4 || len(plan.Skipped) != 0 || plan.Shots[1].AssetSHA256 != plan.Shots[2].AssetSHA256 || plan.Shots[2].Start != 60 || plan.Shots[2].Handoff != "same_subject_cut" {
		t.Fatalf("%+v %v", plan, err)
	}
	missed, err := compileNarrativePlan(target, a, opened, nil)
	var blocked *narrativeAssetBlocked
	if !errors.As(err, &blocked) || blocked.Code != "missing_required_asset" ||
		blocked.Rule != "lesson@1" || blocked.Role != "reported_claim" || blocked.Cue != 1 ||
		blocked.AssetID != "site" || len(missed.Shots) != 0 {
		t.Fatalf("missing required asset must block without a partial plan: %+v, %v", missed, err)
	}
	noPivot := a
	noPivot.Beats = []narrativeAnnotation{a.Beats[0], a.Beats[1], a.Beats[3]}
	omitted, err := compileNarrativePlan(target, noPivot, opened, gated)
	if err != nil || len(omitted.Skipped) != 1 || omitted.Skipped[0].Role != "reframe" {
		t.Fatalf("%+v %v", omitted, err)
	}
	for _, mutate := range []func(*narrativeAnnotations){
		func(v *narrativeAnnotations) { v.TargetSHA256 = strings.Repeat("c", 64) },
		func(v *narrativeAnnotations) { v.Beats[2].AssetID = "other-asset" },
		func(v *narrativeAnnotations) { v.Beats[2].First-- },
		func(v *narrativeAnnotations) { v.Beats[2].Quote = "unsupported claim" },
		func(v *narrativeAnnotations) { wrong := 0; v.Beats[2].PriorCue = &wrong },
	} {
		p := a
		p.Beats = append([]narrativeAnnotation(nil), a.Beats...)
		mutate(&p)
		if _, e := compileNarrativePlan(target, p, opened, gated); e == nil {
			t.Fatal("accepted a false target binding")
		}
	}
}
