package main

import "testing"

func TestEditorialScopeSingleNonFinanceMechanism(t *testing.T) {
	a := museumEditorialCase(t)
	a.rules.Version = productionEditorialRuleSchema
	a.approval.Scope = &editorialScope{Active: []string{"comparison"}}
	a.approval.Reaction = nil
	a.plan.Reaction = editorialWindow{}
	v, e := checkEditorialPreflight(a)
	if e != nil || v.Status != "render_eligible_not_release" || len(v.Sourcing) != 0 {
		t.Fatalf("single input-specific mechanism blocked or requested nonexistent roles: %#v %v", v, e)
	}
	a.plan.Reaction.Missing = []string{"comment"}
	if _, e = checkEditorialPreflight(a); e == nil {
		t.Fatal("untriggered reaction requested assets")
	}
	a.plan.Reaction = editorialWindow{}
	a.approval.Scope.Dependencies = []editorialDependency{{Before: "reaction", After: "comparison"}}
	if _, e = checkEditorialPreflight(a); e == nil {
		t.Fatal("dependency on missing approved mechanism accepted")
	}
}
func TestEditorialScopeExplicitReverseOrderAndDependencies(t *testing.T) {
	a := museumEditorialCase(t)
	comparison := map[string]editorialAnchor{"shared_object": a.approval.Reaction["reaction_base"], "return": a.approval.Reaction["return"]}
	reaction := map[string]editorialAnchor{"reaction_base": a.approval.Comparison["shared_object"], "return": a.approval.Comparison["return"]}
	for _, s := range []*editorialScope{{Active: []string{"comparison", "reaction"}}, {Active: []string{"comparison", "reaction"}, Dependencies: []editorialDependency{{Before: "comparison", After: "reaction"}}}} {
		if _, e := selectEditorialScope(productionEditorialRuleSchema, s, a.t, reaction, comparison); e != nil {
			t.Fatal(e)
		}
	}
	bad := &editorialScope{Active: []string{"comparison", "reaction"}, Dependencies: []editorialDependency{{Before: "reaction", After: "comparison"}}}
	if _, e := selectEditorialScope(productionEditorialRuleSchema, bad, a.t, reaction, comparison); e == nil {
		t.Fatal("contradictory trigger order accepted")
	}
}
