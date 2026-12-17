package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestNarrativePresentationKeepsSeparatePictureAndMeaningClocks(t *testing.T) {
	for _, scale := range []int64{1, 2} {
		t.Run(map[bool]string{true: "normal", false: "slower"}[scale == 1], func(t *testing.T) {
			qs := []string{"The tram service resumed", "There are reports", "The entire line closed", "Look at the route diagram", "That applies to the east branch", "Commuters can use the west branch"}
			cuts := [][2]int64{{0, 22}, {24, 50}, {50, 80}, {88, 116}, {116, 146}, {152, 182}}
			target := narrativeTarget{ClockBasis: "reviewed-caption-clock", SubjectContinuity: &narrativeSubjectContinuity{}}
			for i, q := range qs {
				a, b := cuts[i][0]*scale, cuts[i][1]*scale
				target.Cues = append(target.Cues, videoingest.EditingCaption{StartFrame: a, EndFrame: b, Text: q})
				target.Words = append(target.Words, narrativeWord{At: a, Text: q})
			}
			asset := narrativeTargetAsset{ID: "tram", Evidence: templaterules.Ref{SHA256: strings.Repeat("a", 64), MediaType: "image/png"}, Active: &narrativeAssetLifetime{From: 24 * scale, Until: 152 * scale}}
			target.Assets = []narrativeTargetAsset{asset}
			at := func(i int) narrativePresentationCue { return narrativePresentationCue{Cue: i, Quote: qs[i]} }
			spec := narrativePresentationRequest{Schema: narrativePresentationSchema, Intro: at(1), Foreground: at(3), Pivot: at(4), Release: at(5)}
			target.Presentation = &spec
			shots := narrativePlan{Shots: []narrativeShot{
				{Cue: 2, Start: 50 * scale, End: 116 * scale, Role: "reported_claim", AssetID: asset.ID, AssetSHA256: asset.Evidence.SHA256},
				{Cue: 4, Start: 116 * scale, End: 146 * scale, Role: "reframe", AssetID: asset.ID, AssetSHA256: asset.Evidence.SHA256},
			}}
			roles := map[string]narrativeAnnotation{"reported_claim": {Cue: 2}, "reframe": {Cue: 4}}
			got := bindNarrativePresentation(target, roles, true, shots)
			if got.Status != "identified" || len(got.Events) != 4 {
				t.Fatalf("%+v", got)
			}
			for i, w := range []int64{24, 88, 116, 152} {
				e := got.Events[i]
				if e.Frame != w*scale || (i < 3 && e.BackgroundSHA != asset.Evidence.SHA256) || (i == 3 && e.BackgroundSHA != "") {
					t.Fatalf("%+v", e)
				}
			}
			if got.Events[2].Action != "spoken_pivot_keep_composition" {
				t.Fatal(got.Events)
			}
			if out := bindNarrativePresentation(target, roles, false, shots); len(out.Events) != 0 {
				t.Fatal("changed topic got presentation events")
			}
			target.Assets[0].Active.Until--
			if out := bindNarrativePresentation(target, roles, true, shots); len(out.Events) != 0 {
				t.Fatal("expired asset got presentation events")
			}
			target.Assets[0].Active.Until++
			spec.Pivot.Quote = qs[3]
			if out := bindNarrativePresentation(target, roles, true, shots); len(out.Events) != 0 {
				t.Fatal("uncited pivot got presentation events")
			}
		})
	}
}
