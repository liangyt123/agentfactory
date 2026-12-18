package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestStandaloneDiagramGateAndDirector(t *testing.T) {
	ctx := t.Context()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := store.Put(ctx, strings.NewReader("<html><head><title>not in public content</title></head><body>Official release states <b>8%</b> yield.</body></html>"), "text/html")
	if err != nil {
		t.Fatal(err)
	}
	img, err := fineassets.DrawEditorialDiagram([]fineassets.DiagramShape{
		{Kind: "box", Color: "support", X: 8, Y: 10, U: 32, V: 42},
		{Kind: "line", Color: "light", X: 32, Y: 26, U: 58, V: 26},
		{Kind: "ellipse", Color: "accent", X: 58, Y: 9, U: 92, V: 42},
	})
	if err != nil {
		t.Fatal(err)
	}
	cap := videoingest.EditingCaption{StartFrame: 0, EndFrame: 96, Text: "本次披露的收益率为8%。"}
	idx := 0
	rev := standaloneDiagramReview{Schema: "agentfactory.standalone-diagram-review/v1", Cue: &idx, SHA: digest(img), Claim: cap.Text, Anchor: "收益率", Origin: "https://issuer.example.test/releases/yield", Document: pub, Excerpt: "Official release states 8% yield.", Target: "收益率", Labels: []string{"收益率", "8%"}, Useful: true, Faithful: true}
	plan := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{cap}, Assets: []fineassets.Placement{{Query: fineassets.Query{Start: 0, End: 96, Text: cap.Text}, ID: "concept", SHA: digest(img), JPEG: img, Synthetic: true}}}
	coverage := filmCoverageInventory{Items: []filmCoverageItem{{Cue: 0, Channel: "diagram", Anchor: "收益率"}}, CueIntents: []cueVisualIntent{{Cue: &idx, Kind: cueScene, Material: "diagram"}}}
	check := func(t *testing.T, r standaloneDiagramReview, p videoingest.EditingPlan, inv filmCoverageInventory, mut func(*assetRevealImage)) (map[int]string, error) {
		t.Helper()
		ref, e := saveJSON(ctx, store, r)
		if e != nil {
			t.Fatal(e)
		}
		a := assetRevealImage{ID: "concept", SHA: digest(img), Cue: 0, Mode: "facts", StandaloneDiagram: &ref, Anchors: []assetRevealAnchor{{Claim: cap.Text, Words: "披露的收益率"}}}
		if mut != nil {
			mut(&a)
		}
		return verifiedStandaloneDiagrams(ctx, store, p, assetRevealApproval{Images: []assetRevealImage{a}}, inv)
	}
	targets, err := check(t, rev, plan, coverage, nil)
	if err != nil || targets[0] != "收益率" {
		t.Fatalf("positive: %v %v", targets, err)
	}
	tests := []struct {
		name string
		mut  func(*standaloneDiagramReview)
	}{
		{"unsupported value", func(v *standaloneDiagramReview) { v.Labels = []string{"收益率", "80%"} }},
		{"unit differs", func(v *standaloneDiagramReview) { v.Labels = []string{"收益率", "8亿元"} }},
		{"ambiguous number", func(v *standaloneDiagramReview) { v.Labels = []string{"收益率", "8"} }},
		{"omitted source URL", func(v *standaloneDiagramReview) { v.Origin = "" }},
		{"unverified protocol", func(v *standaloneDiagramReview) { v.Origin = "http://issuer.example.test" }},
		{"wrong document", func(v *standaloneDiagramReview) { v.Document.SHA256 = strings.Repeat("0", 64) }},
		{"unattested source", func(v *standaloneDiagramReview) { v.Faithful = false }},
		{"missing cue", func(v *standaloneDiagramReview) { v.Cue = nil }},
		{"another image", func(v *standaloneDiagramReview) { v.SHA = strings.Repeat("0", 64) }},
		{"another caption", func(v *standaloneDiagramReview) { v.Claim += "新增" }},
		{"another locked anchor", func(v *standaloneDiagramReview) { v.Anchor = "披露" }},
		{"absent reading target", func(v *standaloneDiagramReview) { v.Labels = []string{"其他"} }},
		{"unreviewed placeholder", func(v *standaloneDiagramReview) { v.Useful = false }},
		{"hidden HTML text", func(v *standaloneDiagramReview) { v.Excerpt = "not in public content" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := rev
			tt.mut(&r)
			if _, e := check(t, r, plan, coverage, nil); e == nil {
				t.Error("accepted invalid review")
			}
		})
	}
	for _, tt := range []struct {
		name string
		mut  func(*assetRevealImage)
	}{
		{"cross cue hold", func(i *assetRevealImage) { i.HoldThrough = &idx }},
		{"untimed", func(i *assetRevealImage) { i.Mode = "plain" }},
		{"document instead", func(i *assetRevealImage) { i.SourceEvidence = &sourceEvidenceApproval{} }},
		{"corrupt proof", func(i *assetRevealImage) { i.StandaloneDiagram.SHA256 = strings.Repeat("0", 64) }},
		{"wrong reveal", func(i *assetRevealImage) { i.Anchors[0].Words = "本次披露" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, e := check(t, rev, plan, coverage, tt.mut); e == nil {
				t.Error("accepted invalid reveal")
			}
		})
	}
	for _, kind := range []string{cueReplace, cueContinue} {
		inv := coverage
		inv.CueIntents = []cueVisualIntent{{Kind: kind, Material: "diagram"}}
		if _, e := check(t, rev, plan, inv, nil); e == nil {
			t.Errorf("accepted independent diagram as %s", kind)
		}
	}
	family := coverage
	family.CueIntents = append(append([]cueVisualIntent{}, coverage.CueIntents...), cueVisualIntent{Kind: cueContinue}, cueVisualIntent{Kind: cueReplace})
	if _, e := check(t, rev, plan, family, nil); e == nil {
		t.Error("accepted standalone receipt for first state of continued family")
	}
	duplicate := plan
	duplicate.Assets = append(append([]fineassets.Placement{}, plan.Assets...), plan.Assets[0])
	if _, e := check(t, rev, duplicate, coverage, nil); e == nil {
		t.Error("accepted duplicate pixels")
	}
	absent := plan
	absent.Assets = nil
	if _, e := check(t, rev, absent, coverage, nil); e == nil {
		t.Error("accepted missing asset")
	}
	b := paragraphVisualBeat{Visual: "required_images", Audience: &paragraphAudience{Before: "尚不清楚读法", Insight: "现在理解读法", Keep: "保持读数直到句末", Moments: []audienceMoment{{Cue: 0, Treatment: "diagram", Anchor: "收益率", Readable: "收益率"}}}, ImageSlots: []paragraphImageSlot{{Cue: 0, Use: standaloneDiagramUse}}}
	if err := validateParagraphAudience(true, b, plan.Captions); err != nil {
		t.Fatal(err)
	}
	pp := paragraphVisualPlan{Beats: []paragraphVisualBeat{b}}
	// The production replay path reopens the inventory YAML, immutable approval
	// and original publisher document; a director-authored target alone is insufficient.
	receipt, err := saveJSON(ctx, store, rev)
	if err != nil {
		t.Fatal(err)
	}
	approval := assetRevealApproval{Images: []assetRevealImage{{ID: "concept", SHA: digest(img), Cue: 0, Mode: "facts", StandaloneDiagram: &receipt, Anchors: []assetRevealAnchor{{Claim: cap.Text, Words: "披露的收益率"}}}}}
	if e := replayStandaloneDiagramSlots(ctx, store, pp, plan, approval); e == nil {
		t.Fatal("replay without upstream inventory passed")
	}
	coverage.Schema = filmCoverageSchema
	coverage.SourceSHA = digest([]byte("source"))
	coverage.CaptionSHA = digest([]byte("caption"))
	coverage.Caption = receipt
	coverage.Speech = receipt
	invpin, _, err := testFilmCoverageYAML(ctx, store, coverage)
	if err != nil {
		t.Fatal(err)
	}
	pp.CoverageInventory = &invpin
	if e := replayStandaloneDiagramSlots(ctx, store, pp, plan, approval); e != nil {
		t.Fatalf("CAS and YAML replay: %v", e)
	}
	if e := replayStandaloneDiagramSlots(ctx, store, pp, plan, assetRevealApproval{}); e == nil {
		t.Fatal("replay accepted removing the trusted approval")
	}
	if e := bindStandaloneDiagramSlots(pp, targets); e != nil {
		t.Fatal(e)
	}
	if e := bindStandaloneDiagramSlots(pp, nil); e == nil {
		t.Error("accepted unreviewed slot")
	}
	if e := bindStandaloneDiagramSlots(paragraphVisualPlan{}, targets); e == nil {
		t.Error("silently skipped reviewed diagram")
	}
	b.Audience.Moments[0].Readable = "凭空编出的数字"
	if e := bindStandaloneDiagramSlots(pp, targets); e == nil {
		t.Error("accepted relabeled reading target")
	}
	b.Audience.Moments[0].Treatment = "evidence"
	if e := validateParagraphAudience(true, b, plan.Captions); e == nil {
		t.Error("slotted illustration as source evidence")
	}
}
func TestStandaloneDiagramNumericSubstringAndUnits(t *testing.T) {
	for _, x := range []struct {
		label, source string
		want          bool
	}{
		{"8%", "18%", false}, {"8%", "-8%", false}, {"8%", "8%以上", true}, {"8", "8%", false}, {"8美元", "8欧元", false}, {"80%", "8%", false}, {"百分之八", "official page states no figure", false}, {"半数", "official page states no figure", false}, {"八", "the source never gives a quantity", false}, {"普通示意标签", "foreign-language original", true},
	} {
		if got := diagramLabelSupported(x.label, x.source); got != x.want {
			t.Errorf("%q in %q: %v", x.label, x.source, got)
		}
	}
}
