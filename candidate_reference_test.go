package main

import (
	"github.com/liangyt123/agentfactory/videoingest"
	"strings"
	"testing"
)

func TestCandidateReferenceWindows(t *testing.T) {
	src := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 4000}
	sp := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: src.SHA256, DurationMS: 4000, Provider: "fixture", Model: "fixture", Language: "en", Segments: []videoingest.SpeechSegment{{Start: .01, End: .50, Text: "They say the library is shut"}, {Start: .50, End: 1.01, Text: "It is only the east door"}, {Start: 1.4, End: 3, Text: "not fully observed"}}}
	o := candidateObservation{Frames: 45, Source: src.SHA256, Edges: []candidateEdge{{Peak: 14}, {Peak: 15}, {Peak: 31}}}
	q, e := referenceCueWindows(sp, src, o)
	if e != nil || len(q) != 2 || q[0].Start != 1 || q[0].End != 15 || len(q[0].Peaks) != 1 || q[1].End != 31 || len(q[1].Peaks) != 1 || q[1].Peaks[0] != 15 {
		t.Fatal(q, e)
	}
	o.Cues = q
	k := 15
	pos := candidateRefPair{candidateCitation{q[0].ID, q[0].Quote}, candidateCitation{q[1].ID, q[1].Quote}, &k}
	for _, c := range []struct {
		name   string
		mutate func(*candidateRefPair)
		bad    bool
	}{
		{"actual", func(*candidateRefPair) {}, false}, {"wrong_concept_quote", func(p *candidateRefPair) { p.Report.Quote = "It is open" }, true}, {"reversed", func(p *candidateRefPair) { p.Report, p.Reframe = p.Reframe, p.Report }, true}, {"unobserved_frame", func(p *candidateRefPair) { f := 16; p.Peak = &f }, true}, {"absent_frame", func(p *candidateRefPair) { p.Peak = nil }, true}} {
		t.Run(c.name, func(t *testing.T) {
			p := pos
			c.mutate(&p)
			e := validateCandidatePair(candidatePairedResult{narrativeClassifierResult{Status: "identified"}, &p}, o)
			if (e != nil) != c.bad {
				t.Fatal(e)
			}
		})
	}
	if e = validateCandidatePair(candidatePairedResult{Target: narrativeClassifierResult{Status: "no_match"}}, o); e != nil {
		t.Fatal(e)
	}
	if e = validateCandidatePair(candidatePairedResult{narrativeClassifierResult{Status: "no_match"}, &pos}, o); e == nil {
		t.Fatal("no-match may not carry evidence")
	}
	sp.SourceSHA256 = strings.Repeat("b", 64)
	if _, e = referenceCueWindows(sp, src, o); e == nil {
		t.Fatal("different ASR source")
	}
}
func TestCandidateOpeningNoManualStoryboardOrFallback(t *testing.T) {
	z := testAutoNarrativeTarget()
	no := narrativeClassifierResult{Status: "no_match", Roles: []narrativeClassifierRole{}}
	if _, _, e := deriveCandidateOpening(z, no); e == nil || !strings.Contains(e.Error(), "semantic_no_match [0,120)") {
		t.Fatal(e)
	}
	z.Presentation = &narrativePresentationRequest{}
	if _, _, e := deriveCandidateOpening(z, no); e == nil || !strings.Contains(e.Error(), "manual_storyboard") {
		t.Fatal(e)
	}
}
func TestCandidateOpeningProjectsProviderRolesOntoTargetClock(t *testing.T) {
	z := testAutoNarrativeTarget()
	ins := videoingest.EditingCaption{StartFrame: 60, EndFrame: 90, Text: "Here is their note"}
	z.Cues = append(z.Cues[:2:2], append([]videoingest.EditingCaption{ins}, z.Cues[2:]...)...)
	for i := 3; i < len(z.Cues); i++ {
		z.Cues[i].StartFrame += 30
		z.Cues[i].EndFrame += 30
	}
	z.Words = nil
	for _, c := range z.Cues {
		z.Words = append(z.Words, narrativeWord{At: c.StartFrame, Text: c.Text})
	}
	z.Frames = 150
	r := narrativeClassifierResult{Status: "identified", Roles: []narrativeClassifierRole{{Role: "claim", Cue: "c01", Quote: z.Cues[0].Text}, {Role: "reported_claim", Cue: "c02", Quote: z.Cues[1].Text}, {Role: "reframe", Cue: "c04", Quote: z.Cues[3].Text, RelatedReport: "c02", Preparation: "c03"}}}
	if _, _, err := deriveCandidateOpening(z, r); err == nil || !strings.Contains(err.Error(), "source_identity_evidence_missing [30,120)") {
		t.Fatal(err)
	}
	z.SubjectContinuity = &narrativeSubjectContinuity{} // only this helper; native compilation still checks evidence, source and asset
	out, _, err := deriveCandidateOpening(z, r)
	if err != nil {
		t.Fatal(err)
	}
	p := out.Presentation
	if p == nil || p.Intro.Cue != 0 || p.Foreground.Cue != 2 || p.Pivot.Cue != 3 || p.Release.Cue != 4 || z.Presentation != nil {
		t.Fatal(p)
	}
}
