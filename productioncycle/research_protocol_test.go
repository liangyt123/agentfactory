package productioncycle

import (
	"strings"
	"testing"
	"time"
)

func TestResearcherMethodRevision(t *testing.T) {
	d := strings.Repeat("a", 64)
	p := ResearcherSnapshot{ModelSHA: d, AgentSHA: d, RecipeSHA: d, WorkflowSHA: d, ToolsSHA: d, PromptSHA: d, HookSHA: d, MemorySHA: d, ContextSHA: d, RuntimeSHA: d, Method: ResearchMethod{"search", d, d}}
	id, err := p.Digest()
	if err != nil {
		t.Fatal(err)
	}
	c := p
	c.ParentSHA = id
	c.Method.ConfigurationSHA = strings.Repeat("b", 64)
	if err := CheckMethodRevision(p, c); err != nil {
		t.Fatal(err)
	}
	c.ModelSHA = strings.Repeat("c", 64)
	if CheckMethodRevision(p, c) == nil {
		t.Fatal("model change accepted")
	}
}

func TestResearchMetaAndCompetition(t *testing.T) {
	d := func(c string) string { return strings.Repeat(c, 64) }
	s := ResearchTrialSpec{"near", 1, d("a"), d("b"), d("c")}
	base := ResearchTrialSpec{"base", 1, d("d"), d("b"), d("c")}
	if err := (ResearchSuiteSpec{[]ResearchTrialSpec{base}, []ResearchTrialSpec{s}}).Validate(); err != nil {
		t.Fatal(err)
	}
	if (ResearchSuiteSpec{[]ResearchTrialSpec{base}, []ResearchTrialSpec{base}}).Validate() == nil {
		t.Fatal("leak")
	}
	if (ResearchSuiteSpec{[]ResearchTrialSpec{base, base}, []ResearchTrialSpec{s}}).Validate() == nil {
		t.Fatal("duplicate")
	}
	trial := func(researcher, receipt string, score int) []ResearchTrial {
		return []ResearchTrial{{s, d(researcher), d(receipt), "completed", score}}
	}
	cb, ca, eb, ea := trial("1", "5", 40), trial("2", "6", 50), trial("3", "7", 55), trial("4", "8", 73)
	ms := MetaComparisonSpec{d("1"), d("2"), d("3"), d("4"), d("a"), d("a"), []ResearchTrialSpec{s}}
	out, err := CompareMetaTrials(ms, cb, ca, eb, ea)
	if err != nil || out.DeltaTotal != 8 || !out.Monotonic {
		t.Fatalf("%+v %v", out, err)
	}
	ea[0].Score = 51
	out, err = CompareMetaTrials(ms, cb, ca, eb, ea)
	if err != nil || out.DeltaTotal != -14 || out.Monotonic {
		t.Fatalf("%+v %v", out, err)
	}
	ea[0].ReceiptSHA = cb[0].ReceiptSHA
	if _, err := CompareMetaTrials(ms, cb, ca, eb, ea); err == nil {
		t.Fatal("receipt reuse")
	}
	ms.EvolvedEvolutionBudgetSHA = d("b")
	if _, err := CompareMetaTrials(ms, cb, ca, eb, trial("4", "8", 73)); err == nil {
		t.Fatal("budget mismatch")
	}
	results, err := CompareMethodCandidates(d("1"), []ResearchTrialSpec{s}, cb, map[string][]ResearchTrial{d("2"): ca, d("3"): eb})
	if err != nil || results[d("2")].DeltaTotal != 10 || results[d("3")].DeltaTotal != 15 {
		t.Fatalf("%+v %v", results, err)
	}
}

func TestResearchBudgetResume(t *testing.T) {
	s := ResearchBudgetSpec{strings.Repeat("a", 64), time.Now().UTC().Add(time.Hour), 3}
	dir := t.TempDir()
	b, err := OpenResearchBudget(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenResearchBudget(dir, s); err == nil {
		t.Fatal("second writer")
	}
	if err := b.Reserve(2); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	b, err = OpenResearchBudget(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	if b.Used() != 2 || b.Reserve(2) == nil {
		t.Fatal("budget reset")
	}
	if err := b.Reserve(1); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	s.Units++
	if _, err := OpenResearchBudget(dir, s); err == nil {
		t.Fatal("changed budget")
	}
	s.Deadline = time.Now().UTC().Add(-time.Second)
	b, err = OpenResearchBudget(t.TempDir(), s)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.Reserve(1) == nil {
		t.Fatal("expired budget")
	}
}

func TestResearchReward(t *testing.T) {
	s := ResearchRewardScale{Metric: "loss", Min: 0, Max: 10, LowerIsBetter: true}
	out, err := DecodeResearchReward([]byte(`{"loss":2.5,"secondary":4}`), s)
	if err != nil || out != 750000 {
		t.Fatalf("%d %v", out, err)
	}
	for _, raw := range []string{`{"loss":1,"loss":2}`, `{"loss":null}`, `{"loss":1,"audit":"pass"}`, `{"loss":11}`, `{"other":1}`, `{"loss":1} {}`, `{"loss":1e500}`} {
		if _, err := DecodeResearchReward([]byte(raw), s); err == nil {
			t.Fatalf("invalid reward accepted: %s", raw)
		}
	}
}
