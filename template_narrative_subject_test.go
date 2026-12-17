package main

import (
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"strings"
	"testing"
)

func TestApprovedSubjectContinuityIsEditorialNotAnAssetLifetime(t *testing.T) {
	for _, scale := range []int64{1, 2} {
		cueTexts := []string{"The library branch reopened", "Several residents say the library has closed", "The notice concerns the same branch", "Only the first floor of this branch remains closed"}
		target := narrativeTarget{ClockBasis: "reviewed-caption-clock"}
		for i, text := range cueTexts {
			start := int64(i) * 30 * scale
			target.Cues = append(target.Cues, videoingest.EditingCaption{StartFrame: start, EndFrame: start + 30*scale, Text: text})
			target.Words = append(target.Words, narrativeWord{At: start, Text: text})
		}
		target.Assets = []narrativeTargetAsset{{ID: "owned-hall", Usage: "approved-target-asset", Cue: 1, Evidence: templaterules.Ref{SHA256: strings.Repeat("a", 64), Size: 1, MediaType: "image/jpeg"}, Active: &narrativeAssetLifetime{From: 30 * scale, Until: 120 * scale}}}
		rule := &templaterules.NarrativeGroup{Policy: templaterules.NarrativeFusedOpening}
		p := 1
		report := narrativeAnnotation{Cue: 1, First: 1, Last: 1, Quote: cueTexts[1]}
		pivot := narrativeAnnotation{Cue: 3, First: 3, Last: 3, PriorCue: &p, Quote: cueTexts[3]}
		if _, _, ok := approvedNarrativeSubject(target, rule, report, pivot); ok {
			t.Fatal("mere authorization implies semantic continuity")
		}
		target.SubjectContinuity = &narrativeSubjectContinuity{Schema: narrativeSubjectSchema, Approval: "editor_approved", AssetID: "owned-hall", Cues: []narrativeSubjectCue{{1, cueTexts[1], "report_anchor"}, {2, cueTexts[2], "same_subject_context"}, {3, cueTexts[3], "same_subject_pivot"}}}
		if a, x, ok := approvedNarrativeSubject(target, rule, report, pivot); !ok || a != "owned-hall" || x == nil || *x != 2 {
			t.Fatal(a, x, ok)
		}
		target.SubjectContinuity.Cues[1].State = "subject_break"
		if a, x, ok := approvedNarrativeSubject(target, rule, report, pivot); ok || x != nil || a != "owned-hall" {
			t.Fatal("intervening break reused background")
		}
		target.SubjectContinuity.Cues[1].State = "same_subject_context"
		target.SubjectContinuity.Cues[1].Quote = "wrong cue"
		if _, _, ok := approvedNarrativeSubject(target, rule, report, pivot); ok {
			t.Fatal("changed source evidence accepted")
		}
		target.SubjectContinuity.Cues[1].Quote = cueTexts[2]
		target.Assets[0].Active.Until--
		if _, _, ok := approvedNarrativeSubject(target, rule, report, pivot); ok {
			t.Fatal("lifetime clipped pivot reused background")
		}
		target.Assets[0].Active = nil
		if a, _, _ := approvedNarrativeSubject(target, rule, report, pivot); a != "" {
			t.Fatal("unauthorized asset established")
		}
	}
}
