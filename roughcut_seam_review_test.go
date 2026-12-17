package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func fixtureSeamRef(c, media string) artifact.Ref {
	return artifact.Ref{SHA256: strings.Repeat(c, 64), Size: 100, MediaType: media}
}
func fixtureRoughcutSeam(t *testing.T) (videoingest.RoughCutPlan, videoingest.CutApproval, videoingest.Speech, roughcutSeamEvidence, []asrHypothesis) {
	t.Helper()
	src := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 12000}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: src.SHA256, Provider: "fixture", Model: "fixture", Language: "zh", DurationMS: src.DurationMS, Segments: []videoingest.SpeechSegment{
		{Start: 2, End: 2.4, Text: "旧值", Words: []videoingest.SpeechWord{{Start: 2, End: 2.4, Text: "旧值", Probability: .9}}},
		{Start: 3, End: 3.4, Text: "新一轮", Words: []videoingest.SpeechWord{{Start: 3, End: 3.4, Text: "新一轮", Probability: .9}}},
		{Start: 5, End: 5.4, Text: "前一句", Words: []videoingest.SpeechWord{{Start: 5, End: 5.4, Text: "前一句", Probability: .9}}},
		{Start: 6, End: 6.4, Text: "后一句", Words: []videoingest.SpeechWord{{Start: 6, End: 6.4, Text: "后一句", Probability: .9}}},
	}}
	tokens, err := videoingest.CutTokens(speech, src)
	if err != nil {
		t.Fatal(err)
	}
	sourceReview := fixtureSeamRef("b", "application/json")
	plan := videoingest.RoughCutPlan{SchemaVersion: "agentfactory.roughcut-plan/v1", Source: src, SourceReview: &sourceReview,
		Transcript: fixtureSeamRef("c", "application/json"), Policy: videoingest.DefaultRoughCutPolicy(), Tokens: tokens, Candidates: []videoingest.CutCandidate{
			{ID: "cut-old", Kind: "retake", Range: videoingest.CutRange{StartMS: 2000, EndMS: 2400}, Tokens: []int{0}, Compare: []int{1}},
			{ID: "cut-keep", Kind: "retake", Range: videoingest.CutRange{StartMS: 5000, EndMS: 5400}, Tokens: []int{2}, Compare: []int{3}},
		}}
	approval := videoingest.CutApproval{Plan: fixtureSeamRef("d", "application/json"), IDs: []string{"cut-old", "cut-keep"}}
	prior := fixtureSeamRef("e", "application/json")
	manifest := roughcutSeamManifest{Schema: roughcutSeamSchema, SourceSHA: src.SHA256, TranscriptSHA: plan.Transcript.SHA256,
		PriorAttempt: &prior, Seams: []roughcutSeam{{CandidateID: "cut-old", StartMS: 2000, OldEndMS: 2400, NewEndMS: 2600}}}
	w, err := bindRoughcutSeams(plan, approval, speech, manifest)
	if err != nil {
		t.Fatal(err)
	}
	alt := []asrHypothesis{{Window: w[0], Alternative: []videoingest.SpeechSegment{
		// Independent ASR may omit the short edge remnant. The actual-audio
		// review attests to the old tail; ASR protects the following words.
		{Start: 3, End: 3.4, Text: "新一轮", Words: []videoingest.SpeechWord{{Start: 3, End: 3.4, Text: "新一轮", Probability: .94}}},
	}}}
	e := roughcutSeamEvidence{Manifest: manifest, Proofs: []roughcutSeamProof{{Window: w[0], Audio: fixtureSeamRef("f", "audio/wav"),
		Verdict: roughcutSeamVerdict{CandidateID: "cut-old", Status: "verified_old_tail", Reason: "fixture review"},
		Receipt: externalDecisionReceipt{ID: "fixture", Reviewer: "fixture", RequestSHA256: strings.Repeat("1", 64), ResponseSHA256: strings.Repeat("2", 64)},
	}}}
	return plan, approval, speech, e, alt
}
func TestRoughcutSeamSupersedesOnlyNamedRightEdge(t *testing.T) {
	p, a, s, e, h := fixtureRoughcutSeam(t)
	newPlan, err := applyRoughcutSeams(p, a, s, e, h, fixtureSeamRef("f", "application/json"))
	if err != nil {
		t.Fatal(err)
	}
	old, nextErr := videoingest.BuildRoughCutEDL(p, a.IDs)
	next, err := videoingest.BuildRoughCutEDL(newPlan, a.IDs)
	if nextErr != nil || err != nil || next.Delete[0].End-old.Delete[0].End != 6 || next.Delete[1] != old.Delete[1] ||
		!slices.Equal(next.DeletedWords, old.DeletedWords) || !sameRecipeJSON(p.Tokens, newPlan.Tokens) {
		t.Fatalf("unrelated audio changed: previous=%+v next=%+v, errors=%v, %v", old, next, nextErr, err)
	}
}
func TestRoughcutSeamRejectsUnboundSpeechAndFollowingWord(t *testing.T) {
	for _, change := range []string{"different source", "different ledger", "shift left", "uncertain hearing", "independent next word overlaps", "wrong following word", "timing on old next word", "wrong original id", "over budget", "overlap"} {
		t.Run(change, func(t *testing.T) {
			p, a, s, e, h := fixtureRoughcutSeam(t)
			switch change {
			case "different source":
				e.Manifest.SourceSHA = strings.Repeat("9", 64)
			case "different ledger":
				e.Manifest.TranscriptSHA = strings.Repeat("9", 64)
			case "shift left":
				e.Manifest.Seams[0].StartMS -= 20
			case "uncertain hearing":
				e.Proofs[0].Verdict.Status = "uncertain"
			case "independent next word overlaps":
				h[0].Alternative[0].Words[0].Start = 2.575
			case "wrong following word":
				h[0].Alternative[0].Words[0].Text = "其他"
			case "timing on old next word":
				e.Manifest.Seams[0].NewEndMS = 2970
			case "wrong original id":
				e.Manifest.Seams[0].CandidateID = "cut-missing"
			case "over budget":
				e.Manifest.Seams = make([]roughcutSeam, 17)
			case "overlap":
				e.Manifest.Seams = append(e.Manifest.Seams, e.Manifest.Seams[0])
			}
			if _, err := applyRoughcutSeams(p, a, s, e, h, fixtureSeamRef("f", "application/json")); err == nil {
				t.Fatal("unverified modification accepted")
			}
		})
	}
}

func TestRoughcutSeamRejectsClockSwitchEvenWithSameDeletedWords(t *testing.T) {
	p, a, _, e, _ := fixtureRoughcutSeam(t)
	prev, err := videoingest.BuildRoughCutEDL(p, a.IDs)
	if err != nil {
		t.Fatal(err)
	}
	next := prev
	next.DeleteAudio = []videoingest.SampleRange{{Start: 96000, End: 124800}, {Start: 240000, End: 259200}}
	if err := ensureSeamsOnly(prev, next, e.Manifest.Seams); err == nil {
		t.Fatal("clock switch accepted")
	}
}

func TestRoughcutSeamWAVIncludesLaterRetainedWordAndGuard(t *testing.T) {
	tokens := []videoingest.CutToken{
		{Index: 0, Text: "earlier tail", EndMS: 242420},
		{Index: 1, Text: "another rehearsal", StartMS: 244100, EndMS: 244500},
		{Index: 2, Text: "next intact", StartMS: 248140, EndMS: 248540},
	}
	kept, err := seamNextRetainedWord(tokens, []int{0, 1}, 0)
	if err != nil || kept.Index != 2 {
		t.Fatalf("later removed word mistaken for retained: %+v / %v", kept, err)
	}
	a, b, err := seamWAVBounds(235000, 242420, 242540, kept.EndMS, 270000)
	if err != nil || a*1000/30 >= 242420 || b*1000/30 < 248990 {
		t.Fatalf("clip truncates later context: %d %d %v", a, b, err)
	}
	if _, _, err := seamWAVBounds(235000, 242420, 242540, 266000, 270000); err == nil {
		t.Fatal("overlong clip approved without complete evidence")
	}
	if _, _, err := seamWAVBounds(235000, 242420, 242540, 248540, 248800); err == nil {
		t.Fatal("clip ended before context protection window")
	}
}

func TestRoughcutSeamScopedProtectedOnsetSupersedesOnlyThatClock(t *testing.T) {
	p, a, original, e, h := fixtureRoughcutSeam(t)
	// The old protected token began at 2.4, but actual evidence locates it
	// at 2.93 (outside the unrelated automatic focus-fusion threshold).
	original.Segments[1].Start = 2.4
	original.Segments[1].End = 3.6
	original.Segments[1].Words[0].Start = 2.4
	original.Segments[1].Words[0].End = 3.6
	var err error
	p.Tokens, err = videoingest.CutTokens(original, p.Source)
	if err != nil {
		t.Fatal(err)
	}
	e.Manifest.Seams[0].NewEndMS = 2850
	e.Manifest.Seams[0].Onset = &seamProtectedOnset{WordIndex: 1, Word: "新一轮", OldMS: 2400, NewMS: 2930}
	w, err := bindRoughcutSeams(p, a, original, e.Manifest)
	if err != nil || w[0].StartMS != 2930 {
		t.Fatalf("exact onset probe wasn't routed: %v %v", w, err)
	}
	h[0].Window = w[0]
	h[0].Alternative[0].Start = 2.93
	h[0].Alternative[0].End = 3.6
	h[0].Alternative[0].Words[0].Start = 2.93
	h[0].Alternative[0].Words[0].End = 3.6
	e.Proofs[0].Window = w[0]
	ref := fixtureSeamRef("8", "application/json")
	e.ResultTranscript = &ref
	if _, err := applyRoughcutSeams(p, a, original, e, h, fixtureSeamRef("9", "application/json")); err == nil {
		t.Fatal("missing real-audio onset confirmation accepted")
	}
	e.Proofs[0].Verdict.OnsetConfirmed = true
	after, err := applyRoughcutSeams(p, a, original, e, h, fixtureSeamRef("9", "application/json"))
	if err != nil {
		t.Fatal(err)
	}
	want := slices.Clone(p.Tokens)
	want[1].StartMS = 2930
	if !slices.Equal(after.Tokens, want) || after.Transcript != ref || original.Segments[1].Words[0].Start != 2.4 {
		t.Fatal("protected onset changed other words or old ledger")
	}
	if p.Candidates[1].Range != after.Candidates[1].Range {
		t.Fatal("protected clock changed unrelated approval")
	}
	e.Manifest.Seams[0].Onset.Word = "改字"
	if _, err := applyRoughcutSeams(p, a, original, e, h, fixtureSeamRef("9", "application/json")); err == nil {
		t.Fatal("text substitution was authorized")
	}
	e.Manifest.Seams[0].Onset.Word = "新一轮"
	e.Manifest.Seams[0].Onset.NewMS = 3580
	if _, err := applyRoughcutSeams(p, a, original, e, h, fixtureSeamRef("9", "application/json")); err == nil {
		t.Fatal("protected word would be truncated")
	}
}

func TestRoughcutSeamRecognizedWordSegmentationAndScript(t *testing.T) {
	next := seamSpeechText("储存")
	if !seamASRStartsWord([]videoingest.SpeechWord{{Text: "儲存晶片"}}, 0, next) {
		t.Fatal("merged token wasn't recognized")
	}
	if !seamASRStartsWord([]videoingest.SpeechWord{{Text: "儲", Start: 1, End: 1.15}, {Text: "存", Start: 1.17, End: 1.35}}, 0, next) {
		t.Fatal("adjacent split was rejected")
	}
	if seamASRStartsWord([]videoingest.SpeechWord{{Text: "儲", Start: 1, End: 1.15}, {Text: "存", Start: 1.9, End: 2}}, 0, next) {
		t.Fatal("unrelated distant terms were concatenated")
	}
	if seamASRStartsWord([]videoingest.SpeechWord{{Text: "楚存"}}, 0, next) {
		t.Fatal("misrecognition was treated as exact")
	}
}

func TestRoughcutSeamShortReadbackNeedsExplicitAudibleResolution(t *testing.T) {
	p, a, s, e, h := fixtureRoughcutSeam(t)
	// Wide ASR stretches the later word across the proposed splice.
	h[0].Alternative[0].Words[0].Start = 2.39
	edl, err := videoingest.BuildRoughCutEDL(p, a.IDs)
	if err != nil {
		t.Fatal(err)
	}
	w, _, err := seamGuardWindow(p, edl, e.Manifest.Seams[0])
	if err != nil {
		t.Fatal(err)
	}
	guard := asrHypothesis{Window: w, Alternative: []videoingest.SpeechSegment{{Start: 3, End: 3.4, Text: "新一轮", Words: []videoingest.SpeechWord{{Start: 3, End: 3.4, Text: "新一轮", Probability: .97}}}}}
	ref := fixtureSeamRef("f", "application/json")
	if _, err := applyRoughcutSeams(p, a, s, e, h, ref, guard); err == nil {
		t.Fatal("fresh ASR was substituted for resolving unaccounted speech by actual listening")
	}
	e.Proofs[0].Verdict.BoundaryDisagreementResolved = true
	if _, err := applyRoughcutSeams(p, a, s, e, h, ref, guard); err != nil {
		t.Fatal(err)
	}
	guard.Alternative[0].Words[0].Text = "其他"
	if _, err := applyRoughcutSeams(p, a, s, e, h, ref, guard); err == nil {
		t.Fatal("proposed protected word not present in the independent short probe")
	}
}

func TestHeardTailRequiresMeasuredGapAndIndependentVerification(t *testing.T) {
	p, a, s, e, h := fixtureRoughcutSeam(t)
	signal := videoingest.RetakeSeamSignal{CandidateID: "cut-old", StartMS: 2000, EndMS: 2400, RightMS: 2400, NextWordMS: 3000, NextWord: "新一轮", RMSDB: []int{-24, -23, -70, -72, -73}}
	proof := sourceSeamScreenProof{Signal: signal, Audio: e.Proofs[0].Audio, Receipt: e.Proofs[0].Receipt, Verdict: roughcutSeamVerdict{CandidateID: "cut-old", Status: "old_tail", Reason: "heard"}}
	screen := sourceSeamScreenResult{SourceSHA: p.Source.SHA256, TranscriptSHA: p.Transcript.SHA256, Cut: *e.Manifest.PriorAttempt, Signals: []videoingest.RetakeSeamSignal{signal}, Reviews: []sourceSeamScreenProof{proof}}
	for _, test := range []struct {
		levels []int
		want   int64
	}{
		{signal.RMSDB, 2500}, {[]int{-22, -21, -25, -35, -71, -72, -73}, 2540},
	} {
		screen.Signals[0].RMSDB = test.levels
		screen.Reviews[0].Signal = screen.Signals[0]
		m, err := screen.repairProposal()
		if err != nil || m == nil || len(m.Seams) != 1 || m.Seams[0].NewEndMS != test.want || m.ProjectedDecision == nil || *m.ProjectedDecision != screen.Cut {
			t.Fatalf("proposal %+v: %v", m, err)
		}
		if _, err := bindRoughcutSeams(p, a, s, *m); err != nil {
			t.Fatal(err)
		}
		e.Manifest = *m
		e.Proofs[0].Verdict = proof.Verdict
		if _, err := applyRoughcutSeams(p, a, s, e, h, fixtureSeamRef("f", "application/json")); err == nil {
			t.Fatal("screen replaced independent verification")
		}
	}
	for _, test := range []string{"intact", "uncertain", "no quiet", "unbound", "missing proof", "missing audio", "missing receipt", "close word"} {
		screen.Signals[0] = signal
		screen.Reviews = []sourceSeamScreenProof{proof}
		switch test {
		case "intact", "uncertain":
			screen.Reviews[0].Verdict.Status = test
		case "no quiet":
			screen.Signals[0].RMSDB = []int{-26, -30, -55, -65}
			screen.Reviews[0].Signal = screen.Signals[0]
		case "unbound":
			screen.Reviews[0].Signal.StartMS++
		case "missing proof":
			screen.Reviews = nil
		case "missing audio":
			screen.Reviews[0].Audio = artifact.Ref{}
		case "missing receipt":
			screen.Reviews[0].Receipt = externalDecisionReceipt{}
		case "close word":
			screen.Signals[0].NextWordMS = 2559
			screen.Reviews[0].Signal = screen.Signals[0]
		}
		if m, err := screen.repairProposal(); m != nil || (err == nil) != (test == "intact") {
			t.Fatalf("%s returned %+v: %v", test, m, err)
		}
	}
}
