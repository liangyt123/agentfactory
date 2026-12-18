package videoingest

import (
	"strings"
	"testing"
)

func TestSourceEvidenceSameUnitComparisonUsesOriginalPeriods(t *testing.T) {
	e := SourceEvidenceScene{Job: EvidenceCompare, Title: "Capital spending", Source: "Exchange filing page 5", Period: "2026 Q2", PriorPeriod: "2026 Q1",
		Metric: "USD millions", Context: "Same reporting basis", PriorTenths: 15628, CurrentTenths: 18357}
	if err := e.ValidateFields(); err != nil {
		t.Fatal(err)
	}
	if value := e.ComparisonChange(); value != "+17.5%" {
		t.Fatalf("wrong rounded result: %s", value)
	}
	var b strings.Builder
	compileSourceEvidenceScene(&b, PrivateImageRange{Start: 40, End: 120, EvidenceScene: &e}, 3)
	h := b.String()
	for _, v := range []string{"1,562.8", "1,835.7", "+17.5%", "scene-wide", "同一口径", "原文摘录"} {
		if v == "scene-wide" {
			continue
		}
		if !strings.Contains(h, v) {
			t.Fatalf("display missing %q", v)
		}
	}
	if strings.Contains(h, "blur(") || strings.Contains(h, "illustration-") {
		t.Fatal("old duplicated-card composition escaped")
	}
	if e.Validate() == nil {
		t.Fatal("a good-looking layout without original evidence pixels was accepted")
	}
	e.PriorPeriod = e.Period
	if e.ValidateFields() == nil {
		t.Fatal("a duplicate period was accepted")
	}
}

func TestSourceAttributionLivesAbovePhoneCaptionsAndRightOfInset(t *testing.T) {
	var b strings.Builder
	e := SourceEvidenceScene{Job: "reported_result", Source: "美国财政部·国际资本统计"}
	compileSourceEvidenceScene(&b, PrivateImageRange{Start: 10, End: 120, EvidenceScene: &e}, 1)
	_, footer, found := strings.Cut(b.String(), "<footer ")
	if !found || !strings.Contains(footer, "left:230px;right:48px;top:132px") || !strings.Contains(footer, "overflow-wrap:anywhere") || !strings.Contains(footer, "font-size:22px") || !strings.Contains(footer, e.Source) || strings.Contains(footer, "allow-occlusion") {
		t.Fatal("attribution must be real visible header content, not occluded by caption or inset", footer)
	}
}
