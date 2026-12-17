package main

import (
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"testing"
)

func TestObservedFactsRequireFirstColumnAndSpokenRounding(t *testing.T) {
	a := observedFactsApproval{Date: "2041-09-30"}
	page := "BALANCE     BALANCE\nITEM    September 30, 2041   September 30, 2040\n" +
		"Debt Held by the Public  2,700,010,000,000.00  1,500,000,000,000.00\n" +
		"Intragovernmental Holdings  1,200,000,000,000.00  1,100,000,000,000.00\n" +
		"Total Treasury securities outstanding  3,900,010,000,000.00  2,600,000,000,000.00\n"
	got, err := parseObservedFacts(a, page)
	if err != nil || got.First != "2,700,010,000,000.00" {
		t.Fatalf("read first dated column: %v %#v", err, got)
	}
	if x, err := observedTrillionQuote("其中约二点七万亿，由公众持有。", got.First); err != nil || x != "约二点七万亿" {
		t.Fatalf("prior-window figure comparison: %q %v", x, err)
	}
	if _, err := observedTrillionQuote("其中约一点五万亿，由公众持有。", got.First); err == nil {
		t.Fatal("prior-year amount passed")
	}
	if _, err := observedTrillionQuote("约二点七万亿或一点五万亿", got.First); err == nil {
		t.Fatal("ambiguous quote passed")
	}
	a.Date = "2040-09-30"
	if _, err := parseObservedFacts(a, page); err == nil {
		t.Fatal("wrong column allowed")
	}
}

func TestSourcedObservedLedgerRejectsOldEmptyAndEarlyGraphic(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 180, Captions: []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 20, Text: "数据来自二零四一年九月末公布的结算。"},
		{StartFrame: 25, EndFrame: 50, Text: "按同一张表，国债余额约三点九万亿美元。"},
		{StartFrame: 55, EndFrame: 75, Text: "其中约二点七万亿，由公众持有。"},
		{StartFrame: 80, EndFrame: 110, Text: "另外约一点二万亿，由联邦政府内部账户持有。"},
		{StartFrame: 115, EndFrame: 145, Text: "这不是按地理区域划分。"},
	}}
	a, err := autoOverviewCues(p)
	if err != nil {
		t.Fatal(err)
	}
	a.Facts = &observedFacts{Date: "2041", Total: "3,900,010,000,000.00", First: "2,700,010,000,000.00", Second: "1,200,000,000,000.00"}
	a.policy = &editorialRules{Version: productionEditorialRuleSchema, CaptionSafeY: 1000, WarningMaxFrames: 18}
	b, err := bindObservedFactBook(p, a)
	if err != nil {
		t.Fatal(err)
	}
	subject := &videoingest.SceneGraphic{Elements: []videoingest.SceneGraphicElement{
		{Kind: "rect", X: 20, Y: 20, Width: 600, Height: 600, Color: "#234500"},
		{Kind: "rect", X: 60, Y: 40, Width: 300, Height: 180, Color: "#675423"},
	}}
	a.SubjectSHA, _ = renderIdentityJSON(subject)
	a.CaptionSHA, _ = renderIdentityJSON(p.Captions)
	pose := videoingest.SceneBox{X: 20, Y: 535, W: 230, H: 425}
	base := videoingest.SceneLayer{Kind: "infographic", Box: replicaSubjectBox(a), Graphic: subject, Color: "#543001"}
	f := func(start, end int64, stage string) videoingest.Scene {
		s := videoingest.Scene{StartFrame: start, EndFrame: end, Presenter: pose, Background: "#123456", Layers: []videoingest.SceneLayer{base}}
		label := func(text string, second bool, mx, my int) {
			l := videoingest.SceneLayer{Kind: "text", Text: text, Color: "#E9E3CE", Box: replicaLabelBox(a, second), MoveX: mx, MoveY: my}
			if mx != 0 || my != 0 {
				l.Box.Entry = 6
			}
			s.Layers = append(s.Layers, l)
		}
		if stage == "first" {
			label(a.First.Label, false, 12, 0)
		}
		if stage == "second" {
			label(a.First.Label, false, 0, 0)
			label(a.Second.Label, true, 0, 14)
		}
		for _, x := range b.stage(a, stage) {
			s.Layers = append(s.Layers, x.layer)
		}
		return s
	}
	full := func(s, e int64) videoingest.Scene {
		return videoingest.Scene{StartFrame: s, EndFrame: e, Presenter: videoingest.FullScenePresenter(), Background: "#123456"}
	}
	p.SceneProgram = &videoingest.SceneProgram{Scenes: []videoingest.Scene{full(0, 25), f(25, 55, "establish"), f(55, 80, "first"), f(80, 115, "second"), full(115, 180)}}
	p.StoryboardCarries = replicaRevealCarries(p, a)
	binding := hfInputBinding{CaptionsSHA: a.CaptionSHA}
	if err := validateTemplateSceneProgram(*p.SceneProgram, p); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyReplicaComparison(p, binding, a, artifact.Ref{}); err != nil {
		t.Fatal(err)
	}
	old := p.SceneProgram.Scenes[1]
	p.SceneProgram.Scenes[1].Layers = old.Layers[:1]
	if _, err := verifyReplicaComparison(p, binding, a, artifact.Ref{}); err == nil {
		t.Fatal("old blank/title-only ledger passed")
	}
	p.SceneProgram.Scenes[1] = old
	p.SceneProgram.Scenes[1].Layers = append(p.SceneProgram.Scenes[1].Layers, b.stage(a, "second")[4].layer)
	if _, err := verifyReplicaComparison(p, binding, a, artifact.Ref{}); err == nil {
		t.Fatal("future second amount revealed early")
	}
}
