package videoingest

import (
	"strings"
	"testing"
)

func TestCaptionDisplayRestoresOnlyTimedContinuation(t *testing.T) {
	sha := strings.Repeat("d", 64)
	head := "讲解员今天依次介绍怎样把手边的零件正确装入固定支"
	tail := "架里"
	s := Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: sha, DurationMS: 4000, Provider: "test", Model: "test", Language: "zh", Segments: []SpeechSegment{{End: 2.3, Text: head + tail, Words: []SpeechWord{{Start: 0, End: 2, Text: head}, {Start: 2, End: 2.3, Text: tail}}}}}
	p := EditingPlan{SchemaVersion: EditingPlanSchema, SourceSHA256: sha, SourceDurationMS: 4000, Frames: 120, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: []EditingCaption{{StartFrame: 0, EndFrame: 60, Text: head}, {StartFrame: 60, EndFrame: 69, Text: tail}}}
	if err := p.BindCaptionDisplay(s); err != nil {
		t.Fatal(err)
	}
	shown, err := p.DisplayCaptions()
	if err != nil || len(shown) != 1 || shown[0].Text != head+tail || shown[0].EndFrame != 69 || len(p.Captions) != 2 || p.Captions[0].EndFrame != 60 {
		t.Fatal("wrong display projection", shown, err)
	}
	page, err := CompileHyperFrames(p)
	if err != nil || !strings.Contains(page, "<br>") || strings.Count(page, `data-track-index="2"`) != 1 {
		t.Fatal("renderer ignored projection", err)
	}
	p.CaptionTailJoins[0].BreakAfter++
	if _, err := CompileHyperFrames(p); err == nil {
		t.Fatal("wrong split accepted")
	}
	p.CaptionTailJoins = nil
	s.Segments = []SpeechSegment{{End: 2, Text: head, Words: []SpeechWord{{End: 2, Text: head}}}, {Start: 2, End: 2.3, Text: tail, Words: []SpeechWord{{Start: 2, End: 2.3, Text: tail}}}}
	if err := p.BindCaptionDisplay(s); err != nil || len(p.CaptionTailJoins) != 0 {
		t.Fatal("cross-segment join accepted", err)
	}
	s.Segments[0].Words = nil
	s.Segments[0].WordTimingFallback = true
	if err := p.BindCaptionDisplay(s); err != nil || len(p.CaptionTailJoins) != 0 {
		t.Fatal("unsupported timing was not a clean no-join", err)
	}
}

func TestCaptionAtomicNamesKeepApprovedTextAndCanOverrideUnsafeBreak(t *testing.T) {
	text := "一个是美股储存巨头闪迪，单日暴涨超13%<&"
	prefix := "一个是美股储存巨头"
	html, explicit := renderCaptionText(text, len([]rune(prefix+"闪")))
	if explicit || strings.Contains(html, "<br>") ||
		!strings.Contains(html, `<span class="caption-atomic">闪迪</span>`) ||
		!strings.HasSuffix(html, "&lt;&amp;") {
		t.Fatal(html, explicit)
	}
	html, explicit = renderCaptionText("名词像SK 海力士结束", len([]rune("名词像SK 海力士")))
	if !explicit || strings.Count(html, "<span") != 1 || !strings.Contains(html, `SK 海力士</span><br>结束`) {
		t.Fatal(html, explicit)
	}
	html, explicit = renderCaptionText("普通字符照常换行", 0)
	if explicit || html != "普通字符照常换行" {
		t.Fatal(html, explicit)
	}
}
