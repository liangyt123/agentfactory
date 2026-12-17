package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/fineedit"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestSceneCaptionAssetStagingKeepsAdjacentCuesAndLegacyReplay(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	assets := fineassets.Library{Schema: fineassets.Schema, Assets: []fineassets.Asset{}}
	for i, a := range []struct{ ID, Text string }{{"seed", "种子吸水外壳逐渐变软"}, {"sprout", "胚根向下生长幼苗发芽"}} {
		img := image.NewRGBA(image.Rect(0, 0, fineassets.Width, fineassets.Height))
		for y := 0; y < fineassets.Height; y++ {
			for x := 0; x < fineassets.Width; x++ {
				img.Set(x, y, color.RGBA{R: uint8(51 * i), G: uint8(x / 3), B: uint8(y / 2), A: 255})
			}
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 70}); err != nil {
			t.Fatal(err)
		}
		sha := fineassets.Digest(out.Bytes())
		assets.Assets = append(assets.Assets, fineassets.Asset{ID: a.ID, Description: a.Text, OriginalSHA: sha, SHA: sha, JPEG: out.Bytes()})
	}
	library, err := saveJSON(ctx, store, assets)
	if err != nil {
		t.Fatal(err)
	}
	plan := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: strings.Repeat("a", 64), SourceDurationMS: 10000, Frames: 300, FPS: 30, Width: 720, Height: 1280, Layout: "explain-semantic",
		Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 40, Text: "种子吸水可以观察"}, {StartFrame: 40, EndFrame: 84, Text: "种子吸水外壳逐渐变软"}, {StartFrame: 84, EndFrame: 125, Text: "胚根向下生长幼苗发芽"}, {StartFrame: 126, EndFrame: 278, Text: "接下来想想这个过程"}}}
	cues := []fineedit.Cue{}
	for _, c := range plan.Captions {
		cues = append(cues, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	cards, err := fineedit.Plan(plan.Frames, cues)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cards {
		plan.Cards = append(plan.Cards, videoingest.EditingCard{StartFrame: c.Start, EndFrame: c.End, Text: c.Text})
	}
	base := hfPlanRecord{Plan: plan}
	cfg := fineAssetConfig{Library: library, SceneOnly: true}
	legacy, err := buildFineAssetPlan(ctx, store, base, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy.Plan.Assets) >= 2 || legacy.Plan.SceneAssetQueryPolicy != "" {
		t.Fatal("old footage changed cadence")
	}
	replay, err := replayFineAssets(ctx, store, base, *legacy.AssetEvidence)
	if err != nil || !sameRecipeJSON(legacy, replay) {
		t.Fatal("legacy receipt cannot replay", err)
	}
	cfg.SceneCueCoverage = true
	exact, err := buildFineAssetPlan(ctx, store, base, cfg)
	if err != nil {
		t.Fatal(err)
	}
	hits := exact.Plan.Assets
	if len(hits) != 2 || hits[0].ID != "seed" || hits[0].Start != 40 || hits[0].End != 84 || hits[1].ID != "sprout" || hits[1].Start != 84 || hits[1].End != 125 {
		t.Fatal("exact adjacent evidence was lost or borrowed to an earlier weak keyword", hits)
	}
	ev, err := artifact.ReadJSON[fineAssetEvidence](ctx, store, *exact.AssetEvidence, maxArtifact)
	if err != nil || ev.Ledger.Ranker != fineassets.SceneCaptionRanker || len(ev.Ledger.Queries) != len(plan.Captions) {
		t.Fatalf("missing exact dense ledger: %v", err)
	}
	replay, err = replayFineAssets(ctx, store, base, *exact.AssetEvidence)
	if err != nil || !sameRecipeJSON(exact, replay) {
		t.Fatal("exact version differs from replay", err)
	}
	for _, mutate := range []func(*fineAssetEvidence){
		func(e *fineAssetEvidence) { e.SceneOnly = false },
		func(e *fineAssetEvidence) { e.Ledger.Queries[1].Start-- },
		func(e *fineAssetEvidence) { e.Ledger.Ranker = "invented-policy" },
	} {
		var forged fineAssetEvidence
		forged, err = artifact.ReadJSON[fineAssetEvidence](ctx, store, *exact.AssetEvidence, maxArtifact)
		if err != nil {
			t.Fatal(err)
		}
		mutate(&forged)
		r, err := saveJSON(ctx, store, forged)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = replayFineAssets(ctx, store, base, r); err == nil {
			t.Fatal("accepted malicious query evidence")
		}
	}
	forged := exact.Plan
	forged.Assets = append([]fineassets.Placement(nil), forged.Assets...)
	forged.Assets[0].Start--
	if forged.Validate() == nil {
		t.Fatal("accepted visual before its exact caption")
	}
	forged.Assets[0] = exact.Plan.Assets[0]
	forged.Assets[0].End++
	if forged.Validate() == nil {
		t.Fatal("accepted visual after its exact caption")
	}
	forged.Assets[0] = exact.Plan.Assets[0]
	forged.Assets[0].Motion = true
	if forged.Validate() == nil {
		t.Fatal("accepted unrelated asset motion")
	}
	cfg.Generate = true
	if validateFineAssetConfig(cfg) == nil {
		t.Fatal("allowed network/generation in private scene staging")
	}
}

func TestVideoProduceSceneCueStagingRequiresPrivateSkill(t *testing.T) {
	err := runVideoProduce([]string{"-source", "unused.mp4", "-output", "unused", "-model-dir", "unused", "-execute", "-asset-scene-cues"})
	if err == nil || !strings.Contains(err.Error(), "asset-scene-cues requires") {
		t.Fatalf("unscoped dense staging accepted: %v", err)
	}
}
