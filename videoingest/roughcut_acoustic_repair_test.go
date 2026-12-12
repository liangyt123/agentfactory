package videoingest

import (
	"encoding/binary"
	"testing"
)

func repairFixture() (RoughCutPlan, []byte) {
	p := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{DurationMS: 10000}, Policy: DefaultRoughCutPolicy()}
	p.Tokens = []CutToken{
		{Index: 0, StartMS: 100, EndMS: 2490, Text: "retained"},
		{Index: 1, StartMS: 2490, EndMS: 2700, Text: "re"},
		{Index: 2, StartMS: 2700, EndMS: 3800, Text: "take"},
		{Index: 3, StartMS: 4100, EndMS: 4300, Text: "re"},
		{Index: 4, StartMS: 4300, EndMS: 5400, Text: "take"},
	}
	p.Candidates = []CutCandidate{{ID: "retake", Kind: "retake", Range: CutRange{2490, 3800}, Tokens: []int{1, 2}, Compare: []int{3, 4}}}
	return p, make([]byte, 10000*32)
}

func TestQuietRetakeRepairPreservesRetainedFrames(t *testing.T) {
	p, pcm := repairFixture()
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err == nil {
		t.Fatal("unrepaired collision accepted")
	}
	refineRetakeRepairs(pcm, p.Candidates, p.Tokens, 300)
	c := p.Candidates[0]
	if c.AcousticFrames == nil || *c.AcousticFrames != (FrameRange{75, 114}) {
		t.Fatal(c)
	}
	e, err := BuildRoughCutEDL(p, []string{"retake"})
	if err != nil || len(e.DeletedWords) != 2 || e.Delete[0] != *c.AcousticFrames || p.Tokens[1].StartMS != 2490 {
		t.Fatal(e, err)
	}
	p.Policy.RepairRetakeBoundaries = false
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err == nil {
		t.Fatal("legacy policy accepted new repair")
	}
}

func TestQuietRetakeRepairRejectsSpeechAndTampering(t *testing.T) {
	p, pcm := repairFixture()
	for i := 2440 * 16; i < 2560*16; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], 12000)
	}
	if _, ok := deriveRetakeRepair(pcm, p.Candidates[0], p.Tokens, 300); ok {
		t.Fatal("nonquiet boundary accepted")
	}
	p.Candidates[0].AcousticFrames = &FrameRange{74, 114}
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err == nil {
		t.Fatal("retained word collision accepted")
	}
	p.Candidates[0].AcousticFrames = &FrameRange{75, 125}
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err == nil {
		t.Fatal("retained comparison collision accepted")
	}
}

func TestQuietSharedFrameRetainsNeighborSpeech(t *testing.T) {
	p, pcm := repairFixture()
	// Loud retained speech defeats the old neighborhood check. The
	// omitted deleted fraction [2490,2500) remains quiet.
	for i := 2440 * 16; i < 2490*16; i++ {
		binary.LittleEndian.PutUint16(pcm[i*2:i*2+2], 12000)
	}
	if quietRetakeFrame(pcm, 75) {
		t.Fatal("fixture must contain nearby retained speech")
	}
	refineRetakeRepairs(pcm, p.Candidates, p.Tokens, 300)
	c := p.Candidates[0]
	if c.AcousticFrames == nil || *c.AcousticFrames != (FrameRange{75, 114}) {
		t.Fatal(c)
	}
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err != nil {
		t.Fatal(err)
	}
	// Even a very short loud deleted fraction is not a quiet edge.
	binary.LittleEndian.PutUint16(pcm[2495*32:2495*32+2], 12000)
	if _, ok := deriveRetakeRepair(pcm, c, p.Tokens, 300); ok {
		t.Fatal("audible omitted fraction accepted")
	}
}

func TestQuietSharedFrameSingleWordRetake(t *testing.T) {
	p, pcm := repairFixture()
	p.Candidates[0].Tokens = []int{1}
	p.Candidates[0].Range.EndMS = 2700
	refineRetakeRepairs(pcm, p.Candidates, p.Tokens, 300)
	if p.Candidates[0].AcousticFrames == nil {
		t.Fatal("single-token repair not recalled")
	}
	if _, err := BuildRoughCutEDL(p, []string{"retake"}); err != nil {
		t.Fatal(err)
	}
}
