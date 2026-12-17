package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestAssetRevealGateUsesLatestProtectedClaimWithoutExtendingAsset(t *testing.T) {
	ref := func(c string) artifact.Ref {
		return artifact.Ref{SHA256: strings.Repeat(c, 64), Size: 9, MediaType: "application/json"}
	}
	source, speech, caption, lib, image := ref("1"), ref("2"), ref("3"), ref("4"), ref("5")
	cue := videoingest.EditingCaption{StartFrame: 90, EndFrame: 180, Text: "总计12件，其中铜制"}
	clock := directorClock{Cues: []videoingest.EditingCaption{cue},
		Words: []sourceOnset{{98, "总计"}, {105, "12"}, {112, "件"}, {128, "其中"}, {141, "铜"}, {147, "制"}}}
	r := hfPlanRecord{Transcript: speech, CaptionEvidence: &caption, Plan: videoingest.EditingPlan{
		SourceSHA256: source.SHA256, Captions: clock.Cues, SceneImagesOnly: true, SceneAssetQueryPolicy: fineassets.SceneCaptionRanker,
		Assets: []fineassets.Placement{{ID: "tested-image", SHA: image.SHA256,
			Query: fineassets.Query{Start: cue.StartFrame, End: cue.EndFrame, Text: cue.Text}}},
	}}
	e := fineAssetEvidence{Library: lib, SceneOnly: true, Ledger: fineassets.Ledger{Ranker: fineassets.SceneCaptionRanker}}
	approval := func() assetRevealApproval {
		return assetRevealApproval{Schema: assetRevealSchema, Source: source.SHA256, Speech: speech, Caption: caption, Library: lib,
			Images: []assetRevealImage{{ID: "tested-image", SHA: image.SHA256, Cue: 0, Mode: "facts", Anchors: []assetRevealAnchor{
				{Claim: "总计12件", Words: "12件", First: 1, Last: 2, Frame: 105},
				{Claim: "其中铜制", Words: "铜制", First: 4, Last: 5, Frame: 141},
			}}}}
	}
	limits, err := bindAssetRevealLimits(approval(), r, clock, e)
	if err != nil || len(limits) != 1 || limits[1] != 141 {
		t.Fatalf("expected latest of two anchors: %v, %v", limits, err)
	}
	if r.Plan.Assets[0].End != 180 {
		t.Fatal("reveal policy changed the asset lifetime")
	}
	for _, tt := range []struct {
		name      string
		ix, delay int
		reject    bool
	}{
		{"caption-start", 1, 0, true},
		{"first-fact-only", 1, 15, true},
		{"one-frame-early", 1, 50, true},
		{"exact-latest-fact", 1, 51, false},
		{"unapproved-index", 2, 51, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := videoingest.Scene{StartFrame: 90, EndFrame: 180,
				Layers: []videoingest.SceneLayer{{Kind: "image", Asset: tt.ix, Delay: tt.delay}}}
			if rejected := checkAssetReveals(s, limits) != nil; rejected != tt.reject {
				t.Fatalf("rejected=%t, want %t", rejected, tt.reject)
			}
			if checkAssetReveals(s, nil) != nil {
				t.Fatal("legacy placement without the new proof changed")
			}
		})
	}
	for _, tt := range []struct {
		name string
		edit func(*assetRevealApproval)
	}{
		{"asset-hash", func(a *assetRevealApproval) { a.Images[0].SHA = ref("a").SHA256 }},
		{"cue", func(a *assetRevealApproval) { a.Images[0].Cue = 1 }},
		{"missing", func(a *assetRevealApproval) { a.Images = nil }},
		{"no-anchors", func(a *assetRevealApproval) { a.Images[0].Anchors = nil }},
		{"false-non-factual", func(a *assetRevealApproval) { a.Images[0].Mode = "no_timed_claim" }},
		{"wrong-clock", func(a *assetRevealApproval) { a.Images[0].Anchors[1].Frame-- }},
		{"wrong-word", func(a *assetRevealApproval) { a.Images[0].Anchors[1].Last-- }},
		{"wrong-captions", func(a *assetRevealApproval) { a.Caption = ref("a") }},
		{"wrong-library", func(a *assetRevealApproval) { a.Library = ref("a") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := approval()
			tt.edit(&x)
			if _, err := bindAssetRevealLimits(x, r, clock, e); err == nil {
				t.Fatal("bad reveal approval passed")
			}
		})
	}
	neutral := approval()
	neutral.Images[0].Mode, neutral.Images[0].Anchors = "no_timed_claim", nil
	if got, err := bindAssetRevealLimits(neutral, r, clock, e); err != nil || got[1] != 90 {
		t.Fatalf("explicit neutral illustration lost its approved start: %v, %v", got, err)
	}
}
