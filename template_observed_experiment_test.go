package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestAutoOverviewCuesNoManualLayout(t *testing.T) {
	p := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 30, Text: "这一段先看同一张清单。"},
		{StartFrame: 30, EndFrame: 52, Text: "其中布料由冷库负责。"},
		{StartFrame: 57, EndFrame: 86, Text: "另有物件由展厅负责。"},
		{StartFrame: 89, EndFrame: 115, Text: "这不是两座完全不同的建筑。"},
	}}
	x, e := autoOverviewCues(p)
	if e != nil || x.ObservationID != templaterules.PatternReveal || x.First.Cue.Cue != 1 || x.Second.Cue.Cue != 2 || x.Release.Cue != 3 || x.First.Label != "冷库" || x.Second.Label != "展厅" {
		t.Fatalf("wrong automatically sourced cue intent %#v %v", x, e)
	}
	p.Captions[2].Text = "另有物件由冷库负责。"
	if _, e = autoOverviewCues(p); e == nil {
		t.Fatal("duplicate item mistaken for progressive reveal")
	}
	p.Captions[2].Text = "另有物件由展厅负责。"
	p.Captions[3].Text = "这时还需要说明另一个细节。"
	if _, e = autoOverviewCues(p); e == nil {
		t.Fatal("missing editorial release forced")
	}
}
func TestSyntheticVoiceCannotMoveASRBoundaries(t *testing.T) {
	src := videoingest.Source{SHA256: strings.Repeat("a", 64), DurationMS: 2000}
	raw := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: src.SHA256, DurationMS: 2000, Model: "local", Provider: "observed_raw", Language: "zh", Segments: []videoingest.SpeechSegment{{Text: "错误识别", Start: 0, End: 1}, {Text: "原声二", Start: 1.08, End: 1.98}}}
	a := syntheticNarrationApproval{Rate: 22050, Utterances: []syntheticNarrationLine{{Text: "经核的固定文字", Start: 120, End: 21950}, {Text: "又一句", Start: 24000, End: 43500}}}
	out, e := bindSyntheticNarration(a, raw, src)
	if e != nil || out.Segments[0].Text != "经核的固定文字" || out.Segments[0].Start != raw.Segments[0].Start || out.Segments[1].End != raw.Segments[1].End || raw.Segments[0].Text != "错误识别" {
		t.Fatalf("incorrect scope %#v %v", out, e)
	}
	a.Utterances[1].Start = 30000
	if _, e := bindSyntheticNarration(a, raw, src); e == nil {
		t.Fatal("approved text stretched to incompatible audio clock")
	}
}

func TestRevealCarriesOnlyEarlierApprovedItemInSameChapter(t *testing.T) {
	shape := &videoingest.SceneGraphic{Elements: []videoingest.SceneGraphicElement{{Kind: "rect", X: 20, Y: 20, Width: 600, Height: 600, Color: "#234500"}, {Kind: "rect", X: 60, Y: 40, Width: 300, Height: 180, Color: "#675423"}}}
	base := videoingest.SceneLayer{Kind: "infographic", Graphic: shape, Color: "#228844", Box: videoingest.SceneBox{X: 220, Y: 175, W: 360, H: 300}}
	label := func(s string, y, mx, my int) videoingest.SceneLayer {
		entry := 0
		if mx != 0 || my != 0 {
			entry = 6
		}
		return videoingest.SceneLayer{Kind: "text", Text: s, Color: "#FFFFFF", Box: videoingest.SceneBox{X: 410, Y: y, W: 242, H: 72, Entry: entry}, MoveX: mx, MoveY: my}
	}
	p := videoingest.EditingPlan{Frames: 160, Captions: []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 30, Text: "这一段先看同一张清单。"},
		{StartFrame: 30, EndFrame: 52, Text: "其中布料由冷库负责。"},
		{StartFrame: 57, EndFrame: 86, Text: "另有物件由展厅负责。"},
		{StartFrame: 89, EndFrame: 115, Text: "这不是两座完全不同的建筑。"},
	}}
	a, e := autoOverviewCues(p)
	if e != nil {
		t.Fatal(e)
	}
	a.policy = &editorialRules{Version: productionEditorialRuleSchema, CaptionSafeY: 1000, WarningMaxFrames: 18}
	a.SubjectSHA, e = renderIdentityJSON(shape)
	if e != nil {
		t.Fatal(e)
	}
	b := hfInputBinding{}
	a.CaptionSHA, e = renderIdentityJSON(p.Captions)
	if e != nil {
		t.Fatal(e)
	}
	b.CaptionsSHA = a.CaptionSHA
	pose := videoingest.SceneBox{X: 20, Y: 535, W: 230, H: 425}
	p.SceneProgram = &videoingest.SceneProgram{Scenes: []videoingest.Scene{
		{StartFrame: 0, EndFrame: 30, Presenter: pose, Background: "#123456", Layers: []videoingest.SceneLayer{base}},
		{StartFrame: 30, EndFrame: 57, Presenter: pose, Background: "#123456", Layers: []videoingest.SceneLayer{base, label("冷库", 540, 12, 0)}},
		{StartFrame: 57, EndFrame: 89, Presenter: pose, Background: "#123456", Layers: []videoingest.SceneLayer{base, label("冷库", 540, 0, 0), label("展厅", 645, 0, 14)}},
		{StartFrame: 89, EndFrame: 160, Presenter: videoingest.FullScenePresenter(), Background: "#123456"},
	}}
	p.StoryboardCarries = replicaRevealCarries(p, a)
	if _, e = verifyReplicaComparison(p, b, a, artifact.Ref{}); e != nil {
		t.Fatal(e)
	}
	p.SceneProgram.Scenes[1].Layers = append(p.SceneProgram.Scenes[1].Layers, label("展厅", 645, 0, 14))
	if _, e = verifyReplicaComparison(p, b, a, artifact.Ref{}); e == nil {
		t.Fatal("second item leaked into first cue")
	}
	p.SceneProgram.Scenes[1].Layers = p.SceneProgram.Scenes[1].Layers[:2]
	p.StoryboardCarries[0].End++
	if _, e = verifyReplicaComparison(p, b, a, artifact.Ref{}); e == nil {
		t.Fatal("first item carried beyond approved chapter")
	}
	p.StoryboardCarries = replicaRevealCarries(p, a)
	p.SceneProgram.Scenes[2].Background = "#ABCDEF"
	if _, e = verifyReplicaComparison(p, b, a, artifact.Ref{}); e == nil {
		t.Fatal("same label accepted on another background/topic")
	}
}
