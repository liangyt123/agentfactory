package productioncycle

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"
	"time"
)

// This CPU-only fixture executes actual binary-search candidates. It is a
// deterministic research protocol test, not a model-driven RSI experiment.
type pilotCase struct {
	Values []int
	Target int
}

type pilotTask struct {
	Upper                bool
	Development, Holdout []pilotCase
}

func pilotCases(seed int64, upper bool) pilotTask {
	r := rand.New(rand.NewSource(seed))
	positions := r.Perm(1000)
	if upper {
		for i := range positions {
			positions[i] += 2000
		}
	}
	cases := func(offset int) []pilotCase {
		var rows []pilotCase
		for i := 0; i < 8; i++ {
			x := 5 * positions[offset+i]
			v := []int{x, x + 1, x + 1, x + 3}
			for _, target := range []int{x - 1, x + 1, x + 2, x + 5} {
				rows = append(rows, pilotCase{v, target})
			}
		}
		return rows
	}
	return pilotTask{upper, cases(0), cases(8)}
}

// mask bit 1 repairs equality semantics; bit 2 repairs the no-result boundary.
func pilotExecute(c pilotCase, upper bool, mask int) int {
	lo, hi := 0, len(c.Values)
	for lo < hi {
		mid := lo + (hi-lo)/2
		skipEqual := upper == (mask&1 != 0)
		if c.Values[mid] < c.Target || (skipEqual && c.Values[mid] == c.Target) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if mask&2 == 0 && lo == len(c.Values) {
		return lo - 1
	}
	return lo
}

func pilotOracle(c pilotCase, upper bool) int {
	for i, v := range c.Values {
		if v > c.Target || (!upper && v == c.Target) {
			return i
		}
	}
	return len(c.Values)
}

func pilotMeasure(cases []pilotCase, upper bool, mask int) (score, evidence int) {
	for _, c := range cases {
		got, want := pilotExecute(c, upper, mask), pilotOracle(c, upper)
		if got == want {
			score++
			continue
		}
		if want == len(c.Values) {
			evidence |= 2
		} else {
			evidence |= 1
		}
	}
	return score, evidence
}

// All policies can choose any of the same three repairs and use two probes.
// Only development observations are available to the search policy.
func pilotSearch(t *testing.T, b *ResearchBudget, development []pilotCase, upper bool, method string) (int, int) {
	t.Helper()
	if err := b.Reserve(1); err != nil {
		t.Fatal(err)
	}
	bestScore, evidence := pilotMeasure(development, upper, 0)
	best := 0
	order := []int{1, 2, 3}
	switch method {
	case "single-first":
	case "combined-first":
		order = []int{3, 1, 2}
	case "failure-guided":
		if evidence != 0 {
			order = []int{evidence}
			for _, i := range []int{1, 2, 3} {
				if i != evidence {
					order = append(order, i)
				}
			}
		}
	default:
		t.Fatal("unknown pilot method")
	}
	for _, mask := range order[:2] {
		if err := b.Reserve(1); err != nil {
			t.Fatal(err)
		}
		score, _ := pilotMeasure(development, upper, mask)
		if score > bestScore {
			best, bestScore = mask, score
		}
	}
	return best, bestScore
}

func TestResearchPilotSourceToTransfer(t *testing.T) {
	hash := func(v any) string {
		t.Helper()
		d, err := researchHash(v)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	methods := []string{"single-first", "combined-first", "failure-guided"}
	scores := map[string]int{}
	var source, transfer []ResearchTrialSpec
	tasks := map[ResearchTrialSpec]pilotTask{}
	rows := map[string][]ResearchTrial{}
	profile := hash("three development probes per arm")
	evaluator := hash("binary-bound linear-oracle fixture v1")
	for _, phase := range []string{"base", "near"} {
		for seed := 1; seed <= 3; seed++ {
			task := pilotCases(int64(seed), false)
			if phase == "near" {
				task = pilotCases(int64(1000+seed), true)
			}
			spec := ResearchTrialSpec{phase, uint64(seed), hash(task), evaluator, profile}
			tasks[spec] = task
			if phase == "base" {
				source = append(source, spec)
			} else {
				transfer = append(transfer, spec)
			}
		}
	}
	if err := (ResearchSuiteSpec{source, transfer}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, suite := range [][]ResearchTrialSpec{source, transfer} {
		for _, spec := range suite {
			phase, seed := spec.TaskID, spec.Seed
			task := tasks[spec]
			for _, method := range methods {
				version := hash(method)
				budget, err := OpenResearchBudget(t.TempDir(), ResearchBudgetSpec{hash([]string{phase, fmt.Sprint(seed), method}), time.Now().UTC().Add(time.Minute), 3})
				if err != nil {
					t.Fatal(err)
				}
				mask, dev := pilotSearch(t, budget, task.Development, task.Upper, method)
				if budget.Used() != 3 {
					t.Fatal("unequal probe budget")
				}
				if err := budget.Close(); err != nil {
					t.Fatal(err)
				}
				if phase == "base" {
					scores[method] += dev
					continue
				}
				// A trusted oracle evaluates the fresh transfer target after search.
				n, _ := pilotMeasure(task.Holdout, task.Upper, mask)
				score := n * 1000000 / len(task.Holdout)
				receipt := hash([]any{spec, version, mask, n, len(task.Holdout), 3})
				rows[version] = append(rows[version], ResearchTrial{spec, version, receipt, "completed", score})
			}
		}
		if suite[0].TaskID == "base" {
			// Freeze source-only ranking before transfer. Ties use method ID.
			sort.Slice(methods[1:], func(i, j int) bool {
				a, b := methods[i+1], methods[j+1]
				if scores[a] != scores[b] {
					return scores[a] > scores[b]
				}
				return a < b
			})
		}
	}
	base := hash(methods[0])
	selected := hash(methods[1])
	other := hash(methods[2])
	results, err := CompareMethodCandidates(base, transfer, rows[base], map[string][]ResearchTrial{selected: rows[selected], other: rows[other]})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("deterministic source-only selection=%s; baseline transfer=%d/%d, selected=%d/%d, other=%d/%d (normalized totals)", methods[1], results[selected].BaselineTotal, 3*1000000, results[selected].CandidateTotal, 3*1000000, results[other].CandidateTotal, 3*1000000)
	if results[selected].DeltaTotal <= 0 {
		t.Fatal("fixture failed to demonstrate transfer")
	}
}
