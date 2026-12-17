package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestFusedNarrativeRecallKeepsInterveningSpeakerAndExactPivot(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "rules.sqlite")
	ref := templaterules.Ref{SHA256: strings.Repeat("a", 64), Size: 100, MediaType: "application/json"}
	fused := templaterules.Version{Name: "opening", Version: "fused", TemplateSHA256: strings.Repeat("b", 64), Evidence: ref,
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 75,
			Mechanisms: []templaterules.Mechanism{{Role: "establish", Structure: "presenter", Progression: "clean-cut"}},
			Narrative: &templaterules.NarrativeGroup{Policy: templaterules.NarrativeFusedOpening, Evidence: ref,
				Steps: templaterules.FusedOpeningSteps(), Unrecorded: []string{"subsequent_groups", "empirical_transition_timing"}}}}
	if _, err := templaterules.Register(ctx, db, fused); err != nil {
		t.Fatal(err)
	}
	picked, err := templaterules.Resolve(ctx, db, templaterules.Selection{Name: fused.Name, Version: fused.Version})
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name         string
		last         int64
		pivot        int64
		usage        string
		missing      bool
		unauthorized bool
		ambiguous    bool
		blocked      bool
		want         bool
	}{
		{name: "returns same graphic after speaker-only gap", last: 365, pivot: 313, want: true},
		{name: "expired before end of pivot", last: 364, pivot: 313, blocked: true},
		{name: "asset missing in CAS", last: 365, pivot: 313, missing: true, blocked: true},
		{name: "reference proxy is not a target asset", last: 365, pivot: 313, usage: "reference-evidence-proxy"},
		{name: "not explicitly authorized", pivot: 313, unauthorized: true, blocked: true},
		{name: "beyond bounded opening", last: 533, pivot: 481},
		{name: "ambiguous automatic selection", last: 365, pivot: 313, ambiguous: true, blocked: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := narrativeTarget{Schema: narrativeTargetSchema, ClockBasis: "reviewed-caption-clock", Frames: 626,
				Cues: []videoingest.EditingCaption{
					{StartFrame: 0, EndFrame: 74, Text: "Debt rose"},
					{StartFrame: 119, EndFrame: 166, Text: "Some claim a crisis is imminent"},
					{StartFrame: 181, EndFrame: 269, Text: "Most people focus only on the headline number"},
					{StartFrame: test.pivot, EndFrame: test.pivot + 52, Text: "The real risk is who owns the debt"},
				}}
			for _, cue := range target.Cues {
				target.Words = append(target.Words, narrativeWord{At: cue.StartFrame, Text: cue.Text})
			}
			usage := test.usage
			if usage == "" {
				usage = "approved-target-asset"
			}
			asset := narrativeTargetAsset{ID: "bond", Usage: usage, Cue: 1,
				Evidence: templaterules.Ref{SHA256: strings.Repeat("d", 64), Size: 100, MediaType: "image/jpeg"}}
			if !test.unauthorized {
				asset.Active = &narrativeAssetLifetime{From: 119, Until: test.last}
			}
			target.Assets = []narrativeTargetAsset{asset}
			if test.ambiguous {
				other := asset
				other.ID = "other-bond"
				target.Assets = append(target.Assets, other)
			}
			dig, _ := narrativeTargetDigest(target)
			prior := 1
			roles := narrativeAnnotations{Schema: narrativeRolesSchema, TargetSHA256: dig,
				Beats: []narrativeAnnotation{
					{Role: "claim", Cue: 0, First: 0, Last: 0, Quote: target.Cues[0].Text},
					{Role: "reported_claim", Cue: 1, First: 1, Last: 1, Quote: target.Cues[1].Text},
					{Role: "reframe", Cue: 3, First: 3, Last: 3, Quote: target.Cues[3].Text, PriorCue: &prior},
				}}
			bindNarrativeRecallAsset(target, &roles)
			if roles.Beats[1].ThroughCue != nil {
				t.Fatal("the first picture must not be stretched")
			}
			if !test.ambiguous && roles.Beats[1].AssetID == "" {
				// Also exercise direct/manual input when the auto binding refuses it.
				roles.Beats[1].AssetID = asset.ID
			}
			got, err := compileNarrativePlan(target, roles, picked, func(narrativeTargetAsset) bool { return !test.missing })
			if test.blocked {
				var blocked *narrativeAssetBlocked
				if !errors.As(err, &blocked) || blocked.Code != "missing_required_asset" || len(got.Shots) != 0 {
					t.Fatalf("missing or unusable selected asset must block the plan: %+v, %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var hasRecall bool
			for i, shot := range got.Shots {
				if shot.Role != "reframe" {
					continue
				}
				hasRecall = true
				if i < 2 || shot.Start != test.pivot || shot.End != test.pivot+52 ||
					shot.AssetSHA256 != asset.Evidence.SHA256 || shot.Handoff != "same_subject_recall_cut" || shot.HandoffFrames != 0 ||
					got.Shots[i-1] != narrativeFallback(166, test.pivot) || got.Shots[i-2].End != 166 {
					t.Fatal(got.Shots)
				}
			}
			if hasRecall != test.want {
				t.Fatalf("recall=%v, expected %v; %+v", hasRecall, test.want, got)
			}
		})
	}
}
