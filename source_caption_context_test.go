package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func contextTestTokens(words ...string) []videoingest.CutToken {
	var out []videoingest.CutToken
	for i, w := range words {
		out = append(out, videoingest.CutToken{Index: i, Segment: 0, Text: w, StartMS: int64(i * 200), EndMS: int64((i + 1) * 200), Score: .99})
	}
	return out
}
func contextDecision(e ...sourceCaptionEdit) sourceCaptionDecision {
	return sourceCaptionDecision{Edits: e, Uncertain: []int{}}
}
func contextEdit(id int, before, after string) sourceCaptionEdit {
	return sourceCaptionEdit{ID: id, Before: before, After: after, Mode: "contextual", Reason: "Paragraph supports this ordinary transcription repair."}
}
func TestContextCaptionLLMEditsWithoutLiteralASRApproval(t *testing.T) {
	for _, tc := range []struct {
		words []string
		edit  sourceCaptionEdit
		want  bool
	}{
		{[]string{"因为", "AA", "大模型", "从训练走向推理"}, contextEdit(1, "AA", "AI"), true},
		{[]string{"这是", "AA", "车险"}, contextEdit(1, "AA", "AI"), false},
		{[]string{"这是", "微软", "的模型"}, contextEdit(1, "微软", "谷歌"), false},
		{[]string{"财报显示", "销售", "提升"}, contextEdit(1, "销售", "退款"), false},
		{[]string{"他放", "化", "出来"}, contextEdit(1, "化", "话"), true},
		{[]string{"数据中心", "需要的不是普通", "运派", "而是", "高端闪存"}, contextEdit(2, "运派", "硬盘"), true},
		{[]string{"不是", "中芯", "国际推出"}, contextEdit(1, "中芯", "中心"), false},
		{[]string{"这不是", "17.5%", "环比"}, contextEdit(0, "这不是", "这是"), false},
		{[]string{"资本开支", "还比", "提升了17.5%"}, contextEdit(1, "还比", "环比"), false},
		{[]string{"利润", "30亿美元"}, contextEdit(1, "30亿美元", "40亿元"), false},
	} {
		t.Run(tc.edit.Before+"-"+tc.edit.After, func(t *testing.T) {
			words := contextTestTokens(tc.words...)
			p, err := sourceCaptionEdits(words, 0, len(words), contextDecision(tc.edit))
			if (err == nil) != tc.want || tc.want && p[tc.edit.ID] != tc.edit.After {
				t.Fatalf("want %t, edits=%v, error=%v", tc.want, p, err)
			}
		})
	}
}
func TestContextCaptionFactsNeedWholeAuthorizedOriginalSegment(t *testing.T) {
	words := contextTestTokens("国债余额约", "40.1", "70,000亿", "美元")
	last := 2
	e := sourceCaptionEdit{ID: 1, Last: &last, Before: "40.170,000亿", After: "40.17万亿", Mode: "script", Reason: "Exact authorized authored wording"}
	script := &sourceCaptionScript{Segments: []sourceCaptionScriptSegment{{StartMS: 0, EndMS: 800, Text: "国债余额约40.17万亿美元"}}}
	if _, err := sourceCaptionEdits(words, 0, len(words), contextDecision(e)); err == nil {
		t.Fatal("amount escaped without script")
	}
	if _, err := sourceCaptionEdits(words, 0, len(words), contextDecision(e), script); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []sourceCaptionScriptSegment{{StartMS: 0, EndMS: 800, Text: "另一个国家有40.17万亿美元"}, {StartMS: 4200, EndMS: 5000, Text: "国债余额约40.17万亿美元"}, {StartMS: 0, EndMS: 800, Text: "国债余额约40.17万亿欧元"}} {
		script.Segments[0] = wrong
		if _, err := sourceCaptionEdits(words, 0, len(words), contextDecision(e), script); err == nil {
			t.Fatalf("accepted false source match %+v", wrong)
		}
	}
}
func TestContextCaptionFixedCueMayChangeLengthButNotCrossCut(t *testing.T) {
	words := contextTestTokens("标签", "错误", "值")
	p := videoingest.EditingPlan{Frames: 60, Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 18, Text: "标签错误值"}}}
	e := contextEdit(1, "错误", "明确的")
	d := contextDecision(e)
	out, err := captionVerdictsOnFixedClock(p, words, []int{0, 1, 2}, d, map[int]string{1: "明确的"})
	if err != nil || len(out) != 1 || out[0].After != "标签明确的值" {
		t.Fatalf("clock was recompiled for longer wording: %v %v", out, err)
	}
	last := 2
	e.Last = &last
	if _, err := captionVerdictsOnFixedClock(p, words, []int{0, 1, 3}, contextDecision(e), map[int]string{1: "任何"}); err == nil {
		t.Fatal("replacement survived across a deleted source word")
	}
}
func TestContextCaptionArchivedWitnessChecksExactWordsTimeAndMedia(t *testing.T) {
	source, video := strings.Repeat("a", 64), strings.Repeat("b", 64)
	raw, _ := json.Marshal(map[string]string{"source_sha256": source, "roughcut_sha256": video, "period_corroboration": "53.400–55.167 seconds; in-cue local ASR: 环比提升了17.5%"})
	s := sourceCaptionScript{SourceSHA: source, WitnessVideoSHA: video, WitnessSHA: digest(raw), Segments: []sourceCaptionScriptSegment{{StartMS: 53400, EndMS: 55167, Text: "环比提升了17.5%"}}}
	if err := verifyCaptionWitness(raw, s); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []sourceCaptionScriptSegment{{StartMS: 53401, EndMS: 55167, Text: "环比提升了17.5%"}, {StartMS: 53400, EndMS: 55167, Text: "同比提升了17.5%"}} {
		b := s
		b.Segments = []sourceCaptionScriptSegment{bad}
		if verifyCaptionWitness(raw, b) == nil {
			t.Fatal("accepted altered archived wording or timing")
		}
	}
}
