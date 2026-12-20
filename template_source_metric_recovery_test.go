package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestRecoveryMetricsRequirePrimarySourceAndVerifiedValueRelationship(t *testing.T) {
	evidence := &sourceEvidenceApproval{
		Display: videoingest.SourceEvidenceScene{Job: videoingest.EvidenceActual, Title: "闪迪", Source: "闪迪投资者日 · CFO 第8页", Period: "2026.08", Metric: "8家合同底价", Value: "939亿美元", Context: "合同额非收入"},
		Origin:  "https://investor.sandisk.com/static-files/9023ed3e-9baf-44f1-944d-dbe81121ea31#page=8",
		Rows:    []documentaryPanel{{Source: artifact.Ref{SHA256: "1b78a29dbd4132d6a4de30bc4396d9f05414c2512829eff449fdc442ebcdfa93"}}},
	}
	a := assetRevealImage{SourceEvidence: evidence}
	m, err := sourceMetricTreatment(a, "940亿美元", "原口播是940亿美元")
	if err != nil || m.Mode != videoingest.MetricFloorFootnote || m.Spoken != "940亿美元" {
		t.Fatalf("exact source vs rounded caption: %+v, %v", m, err)
	}
	if _, err := sourceMetricTreatment(a, "950亿美元", "原口播是950亿美元"); err == nil {
		t.Fatal("invented a rounding relationship")
	}
	evidence.Rows[0].Source.SHA256 = "other-image"
	if _, err := sourceMetricTreatment(a, "940亿美元", "原口播是940亿美元"); err == nil {
		t.Fatal("unrelated source row admitted")
	}
	evidence.Display = videoingest.SourceEvidenceScene{Job: videoingest.EvidenceOperation, Title: "中芯", Source: "港交所 · 中芯国际报告第5页", Period: "2Q26", Metric: "利用率", Value: "93.7%", Context: "出货环比+14.4%"}
	evidence.Origin = "https://www1.hkexnews.hk/listedco/listconews/sehk/2026/0813/2026081300353.pdf#page=5"
	evidence.Rows[0].Source.SHA256 = "d6a070c82501f9e4da4fa7cc7802d9bceefb42f7abd7ba17e2510f6b5fa7b24a"
	m, err = sourceMetricTreatment(a, "出货量", "利用率逼近94%出货量暴增")
	if err != nil || m.UsedTenths != 937 || m.RemainingTenths != 63 {
		t.Fatalf("fixed denominator: %+v, %v", m, err)
	}
	evidence.Display = videoingest.SourceEvidenceScene{Job: videoingest.EvidenceForward, Title: "闪迪", Source: "闪迪投资者日 · CFO 第13页", Period: "FY28–30", Metric: "毛利率", Value: "约80%", Context: "非GAAP目标"}
	m, err = sourceMetricTreatment(a, "80%", "80%的毛利率")
	if err != nil || m.Mode != videoingest.MetricForwardTarget {
		t.Fatalf("forward target: %+v, %v", m, err)
	}
}
