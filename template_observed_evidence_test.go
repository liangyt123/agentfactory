package main

import (
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"strings"
	"testing"
)

func TestObservedWindowsFollowTargetOrderAndRefuseMissingOfficialEvidence(t *testing.T) {
	p := videoingest.EditingPlan{Frames: 300, Captions: []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 40, Text: "前一段已经结束。"},
		{StartFrame: 69, EndFrame: 111, Text: "想弄清旧债陆续到期，续借要付多少利息。"},
		{StartFrame: 126, EndFrame: 177, Text: "再看新发国债：谁愿意买，要求多高的收益率？"},
		{StartFrame: 190, EndFrame: 220, Text: "这里的解释已经完成。"},
	}}
	if _, detail, err := observedLaterPlan(p, 0, nil, true); err == nil || len(detail) != 1 || detail[0].State != "missing_evidence" {
		t.Fatalf("missing approved evidence fell back: %#v %v", detail, err)
	}
	scenes, detail, err := observedLaterPlan(p, 0, nil, false)
	if err != nil || len(scenes) != 1 || len(detail) != 3 || detail[0].State != "unsupported" {
		t.Fatalf("historical mode misreported: %#v %#v %v", scenes, detail, err)
	}
	v := &observedWindows{Documents: []observedWindowDoc{{Evidence: observedWindowSource{Kind: "auction_bids"}, Blob: artifact.Ref{SHA256: strings.Repeat("a", 64)}}, {Evidence: observedWindowSource{Kind: "maturity_refinance"}, Blob: artifact.Ref{SHA256: strings.Repeat("b", 64)}}}}
	scenes, detail, err = observedLaterPlan(p, 0, v, true)
	if err != nil || len(scenes) != 4 || scenes[1].StartFrame != 69 || scenes[2].StartFrame != 126 || scenes[1].Presenter != scenes[2].Presenter || len(scenes[0].Layers) != 0 || len(scenes[3].Layers) != 0 ||
		detail[0].Intent != "maturity_refinance" || detail[1].Intent != "auction_bids" || detail[2].State != "not_applicable" {
		t.Fatalf("did not follow target cue order and preserve presenter: %#v %#v %v", scenes, detail, err)
	}
	if err := validateTemplateSceneProgram(videoingest.SceneProgram{Scenes: scenes}, p); err == nil {
		t.Fatal("external text accepted without its bound projection")
	}
	p.SourceDisplay = officialWindowDisplay(p, scenes, detail)
	if len(p.SourceDisplay) != 4 {
		t.Fatal("official source text not bound for all applied windows")
	}
	if err := validateTemplateSceneProgram(videoingest.SceneProgram{Scenes: scenes}, p); err != nil {
		t.Fatal(err)
	}
}
