package main

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func documentaryMoment(start, end int64) audienceMoment {
	return audienceMoment{Treatment: "evidence", Readable: "3,005.6",
		ProjectProof: &projectMomentProof{Window: &projectReadingWindow{Ready: &start, Until: &end}}}
}

func TestSourceReadingRejectsActualThirtySixFrameRevenueFixture(t *testing.T) {
	m := documentaryMoment(406, 442)
	e := videoingest.SourceEvidenceScene{
		Job: videoingest.EvidenceActual, Title: "中芯国际：二季度营收", Source: "港交所公告 · 第1页",
		Period: "2026 年第二季度", Metric: "百万美元", Context: "未经审计", Value: "3,005.6",
	}
	caption := videoingest.DisplayCaption{EditingCaption: videoingest.EditingCaption{StartFrame: 406, EndFrame: 442, Text: "二是咱们国内的中芯国际二季度的首次突破了30亿美元"}}
	if got := briefReadFrames(m); got != 36 {
		t.Fatalf("old focus-only gate needed %d frames, not fixture's 36", got)
	}
	base, subtitle, err := sourceReadingFrames(e, []videoingest.DisplayCaption{caption}, 406, 442)
	if err != nil || base <= 36 || subtitle == 0 {
		t.Fatalf("full source reading and caption cost not measured: %d %d %v", base, subtitle, err)
	}
	if err := validateSourceReading(m, e, []videoingest.DisplayCaption{caption}); err == nil ||
		!strings.Contains(err.Error(), "got 36 at [406,442)") || !strings.Contains(err.Error(), "visible captions") {
		t.Fatalf("actual old revenue-time defect passed: %v", err)
	}
}

func TestSourceReadingAllowsShortCleanEvidenceAndRejectsIncompleteFields(t *testing.T) {
	e := videoingest.SourceEvidenceScene{
		Job: videoingest.EvidenceActual, Title: "出货", Source: "公告",
		Period: "Q2", Metric: "吨", Context: "估算", Value: "8",
	}
	m := documentaryMoment(10, 46)
	m.Readable = "8"
	d := []videoingest.DisplayCaption{{EditingCaption: videoingest.EditingCaption{StartFrame: 10, EndFrame: 46, Text: "Q2 出货 8 吨"}}}
	if err := validateSourceReading(m, e, d); err != nil {
		t.Fatalf("simple supported scene did not fit in 1.2s: %v", err)
	}
	for _, mutate := range []func(*videoingest.SourceEvidenceScene){
		func(x *videoingest.SourceEvidenceScene) { x.Metric = "" },
		func(x *videoingest.SourceEvidenceScene) { x.Context = "" },
		func(x *videoingest.SourceEvidenceScene) { x.Title = "" },
		func(x *videoingest.SourceEvidenceScene) { x.Job = "unknown" },
	} {
		invalid := e
		mutate(&invalid)
		if err := validateSourceReading(m, invalid, d); err == nil {
			t.Fatal("accepted absent critical source field or unknown evidence job")
		}
	}
	unrelated := []videoingest.DisplayCaption{{EditingCaption: videoingest.EditingCaption{StartFrame: 10, EndFrame: 46, Text: "本季首次显著变化，预计下半年另外一个指标还要提高"}}}
	if err := validateSourceReading(m, e, unrelated); err == nil {
		t.Fatal("same short interval ignored substantial competing captions")
	}
}

func TestComparisonBudgetCountsBothPeriodsAndAmounts(t *testing.T) {
	e := videoingest.SourceEvidenceScene{Job: videoingest.EvidenceCompare, Title: "开支", Source: "公告", Period: "Q2",
		Metric: "美元", Context: "不等于订单", PriorPeriod: "Q1", PriorTenths: 15628, CurrentTenths: 18357}
	got, err := sourceReadingFields(e)
	seen := strings.Join(got, "|")
	if err != nil || !strings.Contains(seen, "Q1|1562.8|1835.7|+17.5%") {
		t.Fatalf("actual comparative values/period/load absent: %v %v", got, err)
	}
	if err := validateSourceReading(documentaryMoment(40, 70), e, nil); err == nil {
		t.Fatal("declarative intent cannot replace actual short stable comparative time")
	}
}

func TestDocumentaryReadingReviewRequiresContinuousMobileAndNextCue(t *testing.T) {
	s := videoingest.Scene{StartFrame: 406, EndFrame: 442}
	p := videoingest.EditingPlan{
		Frames:             1000,
		Captions:           []videoingest.EditingCaption{{StartFrame: 350, EndFrame: 442}, {StartFrame: 442, EndFrame: 517}, {StartFrame: 517, EndFrame: 539}},
		PrivateImageRanges: []videoingest.PrivateImageRange{{Start: 406, End: 442, EvidenceScene: &videoingest.SourceEvidenceScene{}}},
	}
	a, b, required := sourceReadingReviewBounds(s, p)
	if a != 391 || b != 517 || !required {
		t.Fatalf("bad continuous documentary review range: [%d,%d), %t", a, b, required)
	}
	v := []sceneVisualVerdict{cadencePassSceneFixture()}
	limitSourceReadingReview(v, map[int]bool{0: true}, nil)
	if v[0].Legibility != "uncertain" || v[0].Continuity != "uncertain" || v[0].passed() {
		t.Fatal("static images certified normal-speed reading", v)
	}
	v[0].Legibility = "repair"
	limitSourceReadingReview(v, map[int]bool{0: true}, nil)
	if v[0].Legibility != "repair" {
		t.Fatal("review downgraded a documented defect into an uncertainty", v)
	}
	v[0] = cadencePassSceneFixture()
	limitSourceReadingReview(v, map[int]bool{0: true}, map[int]bool{0: true})
	if !v[0].passed() {
		t.Fatal("legitimate reviewer verdict with appropriate continuous evidence rejected", v)
	}
}
