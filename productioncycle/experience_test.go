package productioncycle

import (
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestExperienceNeverIncludesHoldout(t *testing.T) {
	ref := func(s string) artifact.Ref {
		return artifact.Ref{SHA256: strings.Repeat(s, 64), Size: 1, MediaType: "application/json"}
	}
	report := Report{SchemaVersion: "agentfactory.production-cycle/v1", Development: ref("a"), Holdout: ref("b"),
		Attempts:      []Verification{{Candidate: ref("c"), Suite: ref("a"), Receipt: ref("d"), Cases: []CaseResult{{ID: "motion", Passed: false}, {ID: "caption", Passed: true}}}},
		HoldoutResult: &Verification{Candidate: ref("c"), Suite: ref("b"), Receipt: ref("e"), Cases: []CaseResult{{ID: "secret-holdout", Passed: false}}}}
	got, err := DevelopmentFailures(report)
	if err != nil || len(got) != 1 || got[0].Case != "motion" || got[0].Receipt != ref("d") {
		t.Fatal(got, err)
	}
	report.Attempts[0].Suite = report.Holdout
	if _, err := DevelopmentFailures(report); err == nil {
		t.Fatal("holdout accepted as development experience")
	}
}
