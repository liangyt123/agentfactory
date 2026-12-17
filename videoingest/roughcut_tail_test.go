package videoingest

import (
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestApprovedSourceTailPreservesOtherCutsAndSpeech(t *testing.T) {
	hash := strings.Repeat("a", 64)
	a := SourceTailApproval{
		Schema: "agentfactory.source-tail-approval/v1", SourceSHA256: hash, LastWord: "goodbye",
		SpeechEndMS: 17100, CutFrame: 528, NoiseMS: 18800, AudioSHA256: hash, FrameSHA256: hash,
		Audio: artifact.Ref{SHA256: hash, Size: 5000, MediaType: "audio/wav"}, Frame: artifact.Ref{SHA256: hash, Size: 5000, MediaType: "image/jpeg"},
	}
	p := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{SHA256: hash, DurationMS: 20000},
		Tokens: []CutToken{{Index: 0, Text: "hello", StartMS: 1000, EndMS: 1200}, {Index: 1, Text: "goodbye", StartMS: 16900, EndMS: 17130}},
		Candidates: []CutCandidate{{ID: "middle", Kind: "pause", Range: CutRange{StartMS: 5000, EndMS: 5500}},
			{ID: "later_pause", Kind: "pause", Range: CutRange{StartMS: 17800, EndMS: 18000}}},
	}
	ids := []string{"middle", "later_pause"}
	prior, err := BuildRoughCutEDL(p, ids)
	if err != nil {
		t.Fatal(err)
	}
	p.Tail = &a
	got, err := BuildRoughCutEDL(p, ids)
	if err != nil {
		t.Fatal(err)
	}
	if got.SourceFrames != prior.SourceFrames || len(got.Keep) != 2 || got.Keep[0] != prior.Keep[0] ||
		got.Delete[0] != prior.Delete[0] || got.Delete[1] != (FrameRange{Start: 528, End: 600}) ||
		got.Keep[1].Source.End != 528 || !reflect.DeepEqual(got.DeletedWords, prior.DeletedWords) {
		t.Fatalf("only the terminal cut should change: %+v -> %+v", prior, got)
	}
	for name, change := range map[string]func(*SourceTailApproval){
		"wrong-source":                   func(x *SourceTailApproval) { x.SourceSHA256 = strings.Repeat("b", 64) },
		"wrong-word":                     func(x *SourceTailApproval) { x.LastWord = "other" },
		"no-margin":                      func(x *SourceTailApproval) { x.CutFrame = 515 },
		"missing-evidence":               func(x *SourceTailApproval) { x.Audio = artifact.Ref{} },
		"noise-not-excluded":             func(x *SourceTailApproval) { x.NoiseMS = 17500 },
		"timestamp-not-in-retained-span": func(x *SourceTailApproval) { x.CutFrame = 537 },
	} {
		t.Run(name, func(t *testing.T) {
			b := a
			change(&b)
			p.Tail = &b
			if _, err := BuildRoughCutEDL(p, ids); err == nil {
				t.Fatal("unsafe terminal cut accepted")
			}
		})
	}
}

func TestApprovedSourceTailUsesSamePictureAndSampleClock(t *testing.T) {
	h := strings.Repeat("c", 64)
	a := SourceTailApproval{Schema: "agentfactory.source-tail-approval/v1", SourceSHA256: h, LastWord: "bye",
		SpeechEndMS: 17100, CutFrame: 528, NoiseMS: 18800, AudioSHA256: h, FrameSHA256: h,
		Audio: artifact.Ref{SHA256: h, Size: 5000, MediaType: "audio/wav"}, Frame: artifact.Ref{SHA256: h, Size: 5000, MediaType: "image/jpeg"}}
	p := RoughCutPlan{Source: Source{SHA256: h, DurationMS: 20000}, Tail: &a, Tokens: []CutToken{{Text: "bye", StartMS: 16900, EndMS: 17100}}}
	edl := RoughCutEDL{SourceFrames: 600, OutputFrames: 585, Delete: []FrameRange{{150, 165}}, DeleteAudio: []SampleRange{{240000, 264000}},
		Keep: []TimelineSpan{
			{Source: FrameRange{0, 150}, Output: FrameRange{0, 150}, AudioSource: &SampleRange{0, 240000}},
			{Source: FrameRange{165, 600}, Output: FrameRange{150, 585}, AudioSource: &SampleRange{264000, 960000}},
		}}
	got, err := applySourceTail(p, edl)
	if err != nil || got.Keep[1].AudioSource.End != 528*1600 || got.OutputFrames != 513 || got.DeleteAudio[0].End != 264000 || got.DeleteAudio[1].Start != 528*1600 {
		t.Fatalf("sample clock changed unrelated seam or did not end with picture: %+v (%v)", got, err)
	}
}
