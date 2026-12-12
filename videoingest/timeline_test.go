package videoingest

import "testing"

func TestScenePTSAndCrossShotSpeech(t *testing.T) {
	raw := "frame:0 pts:300 pts_time:1.25\nlavfi.scene_score=0.6\nframe:1 pts:600 pts_time:2.5\nlavfi.scene_score=0.7\n"
	cuts, err := ParseCuts(raw, 4000)
	if err != nil || len(cuts) != 2 || cuts[0].TimeMS != 1250 {
		t.Fatalf("unexpected cuts: %v %v", cuts, err)
	}
	shots, err := AlignShots(4000, cuts, []SpeechSegment{{Start: 1, End: 3, Text: "crossing"}})
	if err != nil || len(shots) != 3 {
		t.Fatalf("unexpected shots: %v %v", shots, err)
	}
	for i, want := range []SpeechOverlap{{Segment: 0, StartMS: 1000, EndMS: 1250}, {Segment: 0, StartMS: 1250, EndMS: 2500}, {Segment: 0, StartMS: 2500, EndMS: 3000}} {
		if len(shots[i].Speech) != 1 || shots[i].Speech[0] != want {
			t.Fatalf("incorrect overlap in shot %d: %v", i, shots[i])
		}
	}
}

func TestSceneParserRejectsTruncatedOrUnorderedOutput(t *testing.T) {
	for _, raw := range []string{
		"frame:0 pts:10 pts_time:1\n",
		"frame:0 pts:10 pts_time:1\nlavfi.scene_score=NaN",
		"frame:0 pts:10 pts_time:1\nlavfi.scene_score=0.5\nframe:1 pts:5 pts_time:0.5\nlavfi.scene_score=0.6",
	} {
		if _, err := ParseCuts(raw, 4000); err == nil {
			t.Fatalf("accepted malformed cuts %s", raw)
		}
	}
}

func TestSpeechRejectsWrongSourceAndOverlappingCues(t *testing.T) {
	source := Source{SHA256: "source", DurationMS: 4000}
	speech := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: "source", DurationMS: 4000,
		Provider: "fixture", Model: "fixture", Language: "zh",
		Segments: []SpeechSegment{{Start: 0, End: 1, Text: "first"}, {Start: 1, End: 2, Text: "second"}}}
	if err := ValidateSpeech(speech, source); err != nil {
		t.Fatal(err)
	}
	speech.Segments[1].Start = 0.9
	if err := ValidateSpeech(speech, source); err == nil {
		t.Fatal("overlapping speech accepted")
	}
	speech.Segments[1].Start = 1
	speech.SourceSHA256 = "other"
	if err := ValidateSpeech(speech, source); err == nil {
		t.Fatal("wrong source accepted")
	}
}
