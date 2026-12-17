package templaterules

import "testing"

func TestObservedExecutionKeepsFactsOutAndRequiresEvidencePattern(t *testing.T) {
	const identity = "per_run_exact_official_source"
	e := &ObservedExecution{Version: ObservedExecutionPolicy, Ledger: &ObservedLedgerContract{
		Rule: PatternReveal, SubjectRelation: "same_metric_and_holding_basis",
		RequiredFields: []string{"date", "metric", "unit", "total", "dated_components"},
		Retention:      "retain_prior_items_and_report_context_until_release", FactSource: identity},
		EvidenceWindows: &ObservedEvidenceWindowsContract{Rule: PatternSplit, Presenter: "fixed_within_explanation", WindowSwitch: "at_approved_semantic_cue", FactSource: identity},
	}
	p := []ObservedPattern{{ID: PatternReveal}, {ID: PatternSplit}}
	if err := e.Validate(p); err != nil {
		t.Fatal(err)
	}
	if err := e.Validate(p[:1]); err == nil {
		t.Fatal("exec cannot create a missing observed mechanism")
	}
	e.Ledger.RequiredFields = e.Ledger.RequiredFields[:4]
	if err := e.Validate(p); err == nil {
		t.Fatal("ledger missing its progressive components restriction")
	}
	e.Ledger.RequiredFields = append(e.Ledger.RequiredFields, "dated_components")
	e.Ledger.FactSource = "template_number"
	if err := e.Validate(p); err == nil {
		t.Fatal("locked SQLite template treated as per-run factual source")
	}
}
