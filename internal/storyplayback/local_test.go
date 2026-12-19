package storyplayback

import (
	"strings"
	"testing"
)

func TestLocalSplitReceiptCannotClaimContinuousModelPlaybackOrUnseenFrames(t *testing.T) {
	h := func(x string) string { return strings.Repeat(x, 64) }
	ref := &Reference{Schema: "agentfactory.reference-playback/v1", Selector: "demo@first", Rule: h("a"), Source: h("b"), Profile: h("c"),
		Frames: 30, Clips: []Clip{{Start: 0, End: 30, SHA: h("d")}}}
	candidate := h("e")
	full := FullDecode{MediaSHA: candidate, DecodeSHA: h("f"), Frames: 30, AudioSamples: 48000, PacketCount: 47}
	template := full
	template.MediaSHA = ref.Clips[0].SHA
	sp := VisualSpan{Media: []PhoneSample{{0, h("1")}, {15, h("2")}, {29, h("3")}},
		Reference: []PhoneSample{{0, h("4")}, {15, h("5")}, {29, h("6")}}}
	for _, d := range Dimensions() {
		sp.Aspects = append(sp.Aspects, Aspect{Dimension: d, Role: "explain", Witness: h("d"), ReferenceFrame: 0, FilmFrame: 0,
			ReferenceEnd: 16, FilmEnd: 16, Result: "matches", ReferenceFact: "Reference observation " + d,
			CandidateFact: "Candidate observation " + d, Rationale: "Synthetic binding fixture, not a quality verdict."})
	}
	r := Receipt{Schema: LocalSchema, Reference: ref, Video: candidate, Frames: 30, Holdout: true, Beats: []Beat{{Start: 0, End: 30}},
		Local: &LocalEvidence{ModelRevision: QwenRevision, Weights: QwenWeights, Worker: h("7"), Qualification: h("8"), Candidate: full, Reference: []FullDecode{template}, Spans: []VisualSpan{sp}},
		Verdict: Verdict{Access: LocalAccess, Status: "pass", Reference: ref.Digest(), Aspects: sp.Aspects, Reason: "Synthetic binding fixture.",
			Observations: []Observation{{Frame: 15, ReferenceFrame: new(int64), ReferenceClip: h("d"), Role: "explain", Reason: "This observation is in both recorded sample clocks."}}},
	}
	if !r.Accepted(candidate, 30, true) {
		t.Fatal("properly scoped proof fixture rejected")
	}
	private := r
	cp := *r.Local
	cp.Qualification = ""
	private.Local = &cp
	private.Schema = PrivateDiagnosticSchema
	if !private.DiagnosticVisualEvidence() || private.Accepted(candidate, 30, true) {
		t.Fatal("private diagnostic evidence must validate on its own but can never release")
	}
	for _, name := range []string{"pretend_continuous", "unseen_frame", "missing_audio", "skipped_visual_interval", "wrong_model"} {
		t.Run(name, func(t *testing.T) {
			bad := r
			local := *r.Local
			bad.Local = &local
			local.Spans = []VisualSpan{sp}
			bad.Verdict.Observations = append([]Observation(nil), r.Verdict.Observations...)
			switch name {
			case "pretend_continuous":
				bad.Verdict.Access = "continuous_av"
			case "unseen_frame":
				bad.Verdict.Observations[0].Frame = 14
			case "missing_audio":
				local.Candidate.PacketCount = 0
			case "skipped_visual_interval":
				local.Spans[0].Media = []PhoneSample{sp.Media[0], sp.Media[2]}
			case "wrong_model":
				local.Weights = h("9")
			}
			if bad.Accepted(candidate, 30, true) {
				t.Fatal("invalid derived evidence qualified")
			}
		})
	}
}
