package main

import (
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestSourceEvidenceMissingRowOrLayoutBlocksBeforeStoryboard(t *testing.T) {
	p := &paragraphVisualPlan{
		EvidenceStudy: &artifact.Ref{},
		Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 0, Visual: "required_images",
			Goal: "Explain two reporting periods", Reason: "Original evidence must be visible",
			Audience: &paragraphAudience{Before: "Viewer knows there are two periods", Insight: "Compare the same capital spending measure", Keep: "Keep period and amounts together",
				Moments: []audienceMoment{{Cue: 0, Anchor: "capital spending", Treatment: "evidence", Readable: "Q2"}}},
			ImageSlots: []paragraphImageSlot{{Cue: 0, Use: "source_evidence", EvidenceJob: videoingest.EvidenceCompare, MinHold: 32, Purpose: "Compare two independently reviewed periods"}},
		}},
	}
	plan := videoingest.EditingPlan{Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 70, Text: "This quarter capital spending rose"}}}
	if err := validateEditorialParagraphStructure(*p, plan.Captions); err != nil {
		t.Fatal(err)
	}
	missing := assetRevealApproval{Images: []assetRevealImage{{Cue: 0}}}
	if _, err := compileSourceEvidenceScenes(context.Background(), nil, p, plan, missing); err == nil || !strings.Contains(err.Error(), "source evidence cue 0 (period_comparison): missing reviewed primary-source rows") {
		t.Fatalf("missing exact error for absent source row: %v", err)
	}
	p.Beats[0].ImageSlots[0].Use = "explanation"
	if err := validateEditorialParagraphStructure(*p, plan.Captions); err == nil || !strings.Contains(err.Error(), "rather than an old card") {
		t.Fatalf("untyped legacy card escaped the active evidence study: %v", err)
	}
	p.Beats[0].ImageSlots[0].Use = "source_evidence"
	p.EvidenceStudy = nil
	if err := validateEditorialParagraphStructure(*p, plan.Captions); err == nil || !strings.Contains(err.Error(), "missing approved layout") {
		t.Fatalf("unresolved study layout was accepted: %v", err)
	}
}
