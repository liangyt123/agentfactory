package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestNativeStaticTableHonorsExactHoldAndLiteralSecondNumber(t *testing.T) {
	intro, row, hold := 0, 0, 1
	const quote = "约940亿美元"
	const begin, end = int64(58), int64(158)
	captions := []videoingest.EditingCaption{
		{StartFrame: 0, EndFrame: 78, Text: "闪迪的8家客户，合同总值约940亿美元。"},
		{StartFrame: 83, EndFrame: end, Text: "这仍然只是合同总值，不是当期收入。"},
	}
	const origin = "https://example.org/filing"
	show := projectReadingWindow{Open: pInt(begin), Ready: pInt(begin), Until: pInt(end), Close: pInt(end), Exit: "end_of_clip", Clock: "word"}
	f := videoingest.SourceEvidenceScene{Job: videoingest.EvidenceActual, Title: "闪迪协议", Metric: "合同总值", Source: "公司公告", Period: "本季", Value: "939亿美元", Context: "签约总额"}
	offer := assetRevealApproval{Images: []assetRevealImage{{Cue: row, ID: "contracts", SHA: strings.Repeat("a", 64), Mode: "facts", HoldThrough: &hold, SourceEvidence: &sourceEvidenceApproval{Rows: []documentaryPanel{{}}, Origin: origin, Display: f},
		Anchors: []assetRevealAnchor{{Claim: "合同总值约940亿美元", Words: quote, First: 1, Last: 1, Frame: begin}}}}}
	proof := artifact.Ref{SHA256: strings.Repeat("b", 64), Size: 1, MediaType: "application/json"}
	p := paragraphVisualPlan{SourcePresentation: spokenTablePolicy, CoverageInventory: &proof, EvidenceStudy: &proof,
		CueActions: []cueVisualAction{
			{cueVisualIntent: cueVisualIntent{Cue: &row, Kind: cueScene, Anchor: quote, Subject: "合同总值", Material: "evidence"}, Clock: "word", In: &cueLayerRef{ID: offer.Images[0].ID, SHA: offer.Images[0].SHA}, Keep: "none", MinStable: 38, Exit: "approved_hold"},
			{cueVisualIntent: cueVisualIntent{Cue: &hold, Kind: cueContinue, Anchor: "不是当期收入", Subject: "合同总值"}, Clock: "cue", Keep: "current_visual", Exit: "unchanged"},
		},
		SpokenTables: []projectSpokenTable{{Intro: &intro, Title: "闪迪", Rows: []projectSpokenRow{{Cue: &row, Anchor: quote}}}},
		Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 1, Goal: "让观众理解合同总值不是收入", Reason: "保留表格好读原始披露", Visual: "required_images",
			ImageSlots: []paragraphImageSlot{{Cue: 0, Use: "source_evidence", EvidenceJob: videoingest.EvidenceActual, Purpose: "显示已核准的合同总值", MinHold: 36, HoldThrough: &hold}},
			Audience: &paragraphAudience{Before: "还不清楚长协总值", Insight: "看见独立财务来源和合同总值", Keep: "金额稳定到说明结束", Moments: []audienceMoment{
				{Cue: row, Anchor: quote, Treatment: "evidence", Readable: "939亿美元", ProjectProof: &projectMomentProof{Asset: "primary_source", Window: &show, Scope: &projectSourceScope{URL: origin}}},
			}},
		}},
	}
	edit := videoingest.EditingPlan{Frames: end, Captions: captions, Assets: []fineassets.Placement{
		{ID: offer.Images[0].ID, SHA: offer.Images[0].SHA, Query: fineassets.Query{Start: 0, End: 78, Text: captions[0].Text}},
	}}
	clock := directorClock{Cues: captions, Words: []sourceOnset{{21, "8家"}, {begin, quote}, {120, "不是当期收入"}}}
	scope := exhibitScope{holds: map[int]int{1: hold}}
	starts := map[int]int64{1: begin}
	run := func() (videoingest.SourceTable, error) {
		if e := validateEditorialParagraphStructure(p, captions); e != nil {
			return videoingest.SourceTable{}, e
		}
		w, e := compileEditorialWindows(p, edit, nil, starts, scope)
		if e != nil {
			return videoingest.SourceTable{}, e
		}
		r, e := bindSpokenTables(p, edit, offer, w, clock)
		if e != nil {
			return videoingest.SourceTable{}, e
		}
		c := withSpokenTableClock(clock, p, edit, r)
		if e = compileCueActions(&p, edit, c, w); e != nil {
			return videoingest.SourceTable{}, e
		}
		return r[0], nil
	}
	r, e := run()
	if e != nil || len(r.Rows) != 1 || r.Rows[0].Reveal != 58 || r.Rows[0].Until != 158 {
		t.Fatalf("actual compiler held wrong row: %+v %v", r, e)
	}
	c := withSpokenTableClock(clock, p, edit, []videoingest.SourceTable{r})
	for _, when := range []int64{21, 57, 58, 59} {
		tr := editorialTransition{Cue: &row, Clock: "word", Anchor: quote, First: "new_composition", Frame: &when}
		if (verifyTransitionClock(&tr, c) == nil) != (when == 58) {
			t.Fatalf("admitted wrong table disclosure frame %d", when)
		}
	}
	incomplete := p.CueActions[0]
	incomplete.Material = "diagram"
	if _, e := cueActionFrame(incomplete, c); e == nil {
		t.Fatal("an illustration borrowed protected table word")
	}
	dupPlan := p
	dupPlan.SpokenTables = append(append([]projectSpokenTable(nil), p.SpokenTables...), p.SpokenTables[0])
	if c := withSpokenTableClock(clock, dupPlan, edit, []videoingest.SourceTable{r, r}); len(c.tableOnsets) != 0 {
		t.Fatal("ambiguous replay retained a guessed table clock")
	}

	for _, m := range []struct {
		reason     string
		set, reset func()
	}{
		{"no independent hold", func() { delete(scope.holds, 1) }, func() { scope.holds[1] = hold }},
		{"cross-subject", func() { p.CueActions[1].Subject = "另一家公司" }, func() { p.CueActions[1].Subject = "合同总值" }},
		{"photo masquerading as table", func() { p.Beats[0].ImageSlots[0].Use = licensedPhoto }, func() { p.Beats[0].ImageSlots[0].Use = "source_evidence" }},
		{"forced exhibit motion", func() { p.Beats[0].ImageSlots[0].Presentation = exhibitThenInset }, func() { p.Beats[0].ImageSlots[0].Presentation = "" }},
		{"column before voice", func() { starts[1] = 21 }, func() { starts[1] = begin }},
		{"new graphic in continuation", func() { p.CueActions[1].Material = licensedPhoto }, func() { p.CueActions[1].Material = "" }},
		{"insufficient stable dwell", func() { show.Until = pInt(begin + 12) }, func() { show.Until = pInt(end) }},
	} {
		m.set()
		if _, e := run(); e == nil {
			t.Error("accepted " + m.reason)
		}
		m.reset()
	}
}
func pInt(n int64) *int64 { return &n }
