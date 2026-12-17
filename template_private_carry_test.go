package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestPrivateCarryUsesExactAdjacentApprovedWordsAndFamily(t *testing.T) {
	ref := func(x string) artifact.Ref {
		return artifact.Ref{SHA256: strings.Repeat(x, 64), Size: 24, MediaType: "application/json"}
	}
	rule, speech, caps, library := ref("1"), ref("2"), ref("3"), ref("4")
	ruleSHA := strings.Repeat("a", 64)
	source := strings.Repeat("b", 64)
	names := []string{"overview", "segment-a", "segment-b", "unrelated-left", "unrelated-right"}
	cues := []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 55, Text: "检查种子，约10.25克"},
		{StartFrame: 65, EndFrame: 102, Text: "接着观察幼芽"},
		{StartFrame: 113, EndFrame: 148, Text: "再对比幼胚"},
		{StartFrame: 152, EndFrame: 206, Text: "然后拿起玻璃瓶"},
		{StartFrame: 216, EndFrame: 267, Text: "最后盖上帽盖"},
	}
	clock := directorClock{Cues: cues, Words: []sourceOnset{{4, "检查"}, {8, "种子"}, {12, "月"}, {18, "10."}, {26, "25"}, {35, "克"}, {67, "接着"}, {78, "观察"}, {84, "幼芽"}, {115, "再"}, {123, "对比"}, {133, "幼胚"}, {153, "然后"}, {172, "拿起"}, {182, "玻璃瓶"}, {217, "最后"}, {229, "盖上"}, {240, "帽盖"}}}
	lib := fineassets.Library{Schema: fineassets.Schema}
	p := videoingest.EditingPlan{SourceSHA256: source, Frames: 300, Captions: cues, SceneImagesOnly: true, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker}
	for i, cue := range cues {
		img := image.NewRGBA(image.Rect(0, 0, fineassets.Width, fineassets.Height))
		for x := 0; x < fineassets.Width; x++ {
			img.Set(x, 0, color.RGBA{R: uint8(i * 44), A: 255})
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); err != nil {
			t.Fatal(err)
		}
		sha := fineassets.Digest(b.Bytes())
		a := fineassets.Asset{ID: names[i], SHA: sha, OriginalSHA: sha, JPEG: b.Bytes(), Description: cue.Text}
		lib.Assets = append(lib.Assets, a)
		p.Assets = append(p.Assets, fineassets.Placement{Query: fineassets.Query{Start: cue.StartFrame, End: cue.EndFrame, Text: cue.Text}, ID: a.ID, SHA: a.SHA, JPEG: a.JPEG, Score: 800})
	}
	want := []privateCarryWindow{
		{Family: "seed", Asset: 1, AssetSHA: lib.Assets[0].SHA, Cue: 0, Start: 18, End: 78, BaseEnd: 55},
		{Family: "seed", Asset: 2, AssetSHA: lib.Assets[1].SHA, Cue: 1, Start: 78, End: 123, BaseEnd: 102},
		{Family: "seed", Asset: 3, AssetSHA: lib.Assets[2].SHA, Cue: 2, Start: 123, End: 148, BaseEnd: 148},
		{Family: "equipment", Asset: 4, AssetSHA: lib.Assets[3].SHA, Cue: 3, Start: 172, End: 229, BaseEnd: 206},
		{Family: "equipment", Asset: 5, AssetSHA: lib.Assets[4].SHA, Cue: 4, Start: 229, End: 267, BaseEnd: 267},
	}
	csum, _ := captionClockSHA(cues)
	rec := hfPlanRecord{Plan: p, TemplateRule: &rule, Transcript: speech, CaptionEvidence: &caps, DirectorPolicy: audienceSkillStoryboardPolicy}
	newApproval := func() privateCarryApproval {
		rev := func(i, first, last int, anchor, claim string) privateCarryReveal {
			return privateCarryReveal{Cue: i, Claim: claim, Anchor: anchor, FirstWord: first, LastWord: last, Frame: clock.Words[first].Frame, ID: lib.Assets[i].ID, SHA: lib.Assets[i].SHA}
		}
		return privateCarryApproval{Schema: privateCarrySchema, Approved: "same-family-continuity", Rule: rule, RuleSHA: ruleSHA, SourceSHA: source, Speech: speech, Caption: caps, CaptionSHA: csum, Library: library,
			Families: []privateCarryFamily{
				{ID: "seed", Reveals: []privateCarryReveal{rev(0, 3, 5, "10.25克", "约10.25克"), rev(1, 7, 8, "观察幼芽", "接着观察幼芽"), rev(2, 10, 11, "对比幼胚", "再对比幼胚")}},
				{ID: "equipment", Reveals: []privateCarryReveal{rev(3, 13, 14, "拿起玻璃瓶", "然后拿起玻璃瓶"), rev(4, 16, 17, "盖上帽盖", "最后盖上帽盖")}},
			}}
	}
	good := newApproval()
	windows, err := compilePrivateCarry(good, rec, clock, lib, ruleSHA, library)
	if err != nil || !sameRecipeJSON(windows, want) {
		t.Fatalf("carry mismatch %v %v", err, windows)
	}
	for _, x := range []struct {
		label  string
		change func(*privateCarryApproval)
	}{
		{"stale-rule", func(a *privateCarryApproval) { a.RuleSHA = strings.Repeat("c", 64) }},
		{"different-library", func(a *privateCarryApproval) { a.Library = ref("5") }},
		{"different-clocking", func(a *privateCarryApproval) { a.CaptionSHA = strings.Repeat("c", 64) }},
		{"different-source-audio", func(a *privateCarryApproval) { a.Speech = ref("5") }},
		{"duplicate-asset", func(a *privateCarryApproval) {
			a.Families[0].Reveals[1].ID = a.Families[0].Reveals[0].ID
			a.Families[0].Reveals[1].SHA = a.Families[0].Reveals[0].SHA
		}},
		{"wrong-asset-digest", func(a *privateCarryApproval) { a.Families[0].Reveals[1].SHA = ref("5").SHA256 }},
		{"early-unspoken", func(a *privateCarryApproval) { a.Families[0].Reveals[1].Frame-- }},
		{"wrong-first-word", func(a *privateCarryApproval) { a.Families[0].Reveals[0].FirstWord-- }},
		{"cut-number", func(a *privateCarryApproval) {
			a.Families[0].Reveals[0].Anchor = "25克"
			a.Families[0].Reveals[0].LastWord--
		}},
		{"nonconsecutive", func(a *privateCarryApproval) {
			a.Families[0].Reveals = append(a.Families[0].Reveals[:1], a.Families[0].Reveals[2])
		}},
		{"overlap-families", func(a *privateCarryApproval) { a.Families[1].Reveals[0] = a.Families[0].Reveals[2] }},
		{"unsupported-family-scope", func(a *privateCarryApproval) { a.Approved = "guessed" }},
	} {
		t.Run(x.label, func(t *testing.T) {
			a := newApproval()
			x.change(&a)
			if _, err := compilePrivateCarry(a, rec, clock, lib, ruleSHA, library); err == nil {
				t.Fatal("accepted untrusted carry")
			}
		})
	}
	legacy := rec
	legacy.Plan.SceneAssetQueryPolicy = ""
	if _, err := compilePrivateCarry(good, legacy, clock, lib, ruleSHA, library); err == nil {
		t.Fatal("default asset lifetime changed")
	}
}
