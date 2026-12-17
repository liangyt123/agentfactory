package patternreplay

import (
	"encoding/json"
	"os"
	"testing"
)

func readExperimentFixture(t *testing.T) Experiment {
	t.Helper()
	b, e := os.ReadFile("testdata/editorial-and-inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	var x Experiment
	if e = json.Unmarshal(b, &x); e != nil {
		t.Fatal(e)
	}
	return x
}
func TestIndependentPositiveAndNegative(t *testing.T) {
	x := readExperimentFixture(t)
	r, e := Evaluate(x)
	if e != nil || !r.AllExpected || !r.CompleteDiagnosticCoverage {
		t.Fatalf("%#v %v", r, e)
	}
	got := r.Outcomes
	if !got[0].ProvenanceOverlap || got[1].ProvenanceOverlap || got[2].Reason != "event_order" || got[3].Reason != "subject_identity" || got[4].Reason != "trigger_not_observed" || len(got[4].Built) > 0 {
		t.Fatalf("wrong independent outcome %#v", got)
	}
	if r.Rule.Steps[0].SubjectGroup != 1 || r.Rule.Steps[1].SubjectGroup != 1 || r.Rule.Steps[2].SubjectGroup != 1 || r.Rule.Steps[3].SubjectGroup != 0 {
		t.Fatal("identity groups not learned")
	}
	c := r.Rule
	c.Steps[2].Kind = "new"
	if out, why := Rebuild(c, x.Trials[1].Request); len(out) > 0 || why != "candidate_digest_changed" {
		t.Fatal("mutated rule reused", why)
	}
}
func TestHeldoutLeakAndConflictingTrainingRejected(t *testing.T) {
	x := readExperimentFixture(t)
	x.Trials[1].Observed.Source = x.Learn[0].Source
	if _, e := Evaluate(x); e == nil {
		t.Fatal("heldout source leak was scored")
	}
	x = readExperimentFixture(t)
	x.Trials[1].Observed.Events[2].Evidence = x.Learn[0].Events[1].Evidence
	if _, e := Evaluate(x); e == nil {
		t.Fatal("heldout evidence leak was scored")
	}
	x = readExperimentFixture(t)
	x.Learn[1].Events[2].Subject = "other_subject"
	if _, e := Evaluate(x); e == nil {
		t.Fatal("conflicting observations treated as rule")
	}
	x = readExperimentFixture(t)
	x.Trials[1].Request.Trigger.Subject = "unproved_input"
	if _, e := Evaluate(x); e == nil {
		t.Fatal("ungrounded trigger taken as input")
	}
}

func TestAnAbstentionAloneCannotPassCoverage(t *testing.T) {
	x := readExperimentFixture(t)
	x.Trials = x.Trials[len(x.Trials)-1:]
	r, e := Evaluate(x)
	if e != nil || !r.AllExpected || r.CompleteDiagnosticCoverage {
		t.Fatalf("abstention-only case confused with complete coverage: %#v %v", r, e)
	}
	x.EvidenceScope = "adapter_observations"
	if _, e = Evaluate(x); e == nil {
		t.Fatal("caller self-attested as live adapter evidence")
	}
}
