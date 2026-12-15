package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestCaptionVerdictBindsOriginalText(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "陕迪"}}
	items := []captionVerdict{{Cue: 4, Before: "陕迪", After: "闪迪", Status: "correct", Reason: "homophone"}}
	if err := validateCaptionVerdicts(cues, 4, items); err != nil {
		t.Fatal(err)
	}
	items[0].Before = "other"
	if validateCaptionVerdicts(cues, 4, items) == nil {
		t.Fatal("unbound correction accepted")
	}
}

func TestUncertainTextCandidateIsPreservedButNotAudioApproved(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "全球芯片有两星文"}}
	items := []captionVerdict{{Cue: 0, Before: cues[0].Text, After: "全球芯片有两個新聞", Status: captionStatusUncertain, Reason: "context supports candidate; speech unresolved"}}
	if err := validateCaptionTextVerdicts(cues, 0, items); err != nil {
		t.Fatalf("text candidate should be retained: %v", err)
	}
	if validateCaptionVerdicts(cues, 0, items) == nil {
		t.Fatal("audio uncertainty must not silently approve a changed caption")
	}
}

func TestCaptionLLMCorrectionCanChangeNumbers(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "增长80%"}}
	items := []captionVerdict{{Cue: 0, Before: cues[0].Text, After: "增长8%", Status: captionStatusUncertain, Reason: "candidate"}}
	if err := validateCaptionTextVerdicts(cues, 0, items); err != nil {
		t.Fatalf("source-bound LLM wording should not be blocked by a lexical number filter: %v", err)
	}
}

func TestCaptionPreflightDoesNotRewriteLLMNumericCorrection(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "增长31%"}}
	items := []captionVerdict{{Cue: 0, Before: cues[0].Text, After: "增长30%", Status: captionStatusCorrect, Reason: "model proposal"}}
	events := normalizeCaptionVerdicts(cues, 0, items)
	if len(events) != 0 {
		t.Fatalf("LLM correction was unexpectedly normalized: %+v", events)
	}
	if items[0].After != "增长30%" || items[0].Status != captionStatusCorrect {
		t.Fatalf("LLM correction was rewritten: %+v", items[0])
	}
	if err := validateCaptionTextVerdicts(cues, 0, items); err != nil {
		t.Fatalf("LLM correction should pass: %v", err)
	}
}

func TestCaptionPreflightNormalizationRecordsUncertainCandidate(t *testing.T) {
	cues := []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 60, Text: "數據中心需要的不是普通的運盤"}}
	items := []captionVerdict{{Cue: 0, Before: cues[0].Text, After: "數據中心需要的不是普通的硬盤", Status: captionStatusUncertain, Reason: "context supports candidate; wording unresolved"}}
	events := normalizeCaptionVerdicts(cues, 0, items)
	if len(events) != 0 || items[0].After != "數據中心需要的不是普通的硬盤" {
		t.Fatalf("LLM candidate was rewritten: events=%+v verdict=%+v", events, items[0])
	}
	if err := validateCaptionTextVerdicts(cues, 0, items); err != nil {
		t.Fatalf("LLM candidate should pass: %v", err)
	}
}

func TestCaptionPreflightReplaysLegacyUncertainCandidate(t *testing.T) {
	cue := videoingest.EditingCaption{StartFrame: 0, EndFrame: 60, Text: "數據中心需要的不是普通的運盤"}
	items := make([]captionVerdict, 15)
	for i := range items {
		items[i].Cue = i
	}
	items[14] = captionVerdict{Cue: 14, Before: cue.Text, After: "數據中心需要的不是普通的硬盤", Status: captionStatusUncertain, Reason: "Application safeguard preserved the original caption; the proposed change violates a text or numeric constraint."}
	events := []captionNormalization{{Cue: 14, Proposed: items[14].After, Kept: cue.Text, OriginalStatus: captionStatusUncertain, Reason: "non-correction verdict changed the caption"}}
	if err := validateCaptionNormalizations(items, events); err != nil {
		t.Fatalf("legacy candidate-bearing uncertain evidence should replay: %v", err)
	}
	if err := validateCaptionVerdicts([]videoingest.EditingCaption{cue}, 14, items[14:15]); err == nil {
		t.Fatal("legacy uncertain candidate was silently promoted to approved caption")
	}
}
