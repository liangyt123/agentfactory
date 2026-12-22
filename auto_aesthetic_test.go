package main

import "testing"

func TestAutoVisualContract(t *testing.T) {
	choices := [][]string{{"contrast"}, {}}
	n := visualNote{0, "contrast", "Unreadable title on red"}
	for _, v := range []visualVerdict{{"accept", "clear", []visualNote{}}, {"revise", "weak", []visualNote{n}}, {"block", "wrong image", []visualNote{}}} {
		if e := v.check(choices); e != nil {
			t.Fatal(e)
		}
	}
	for _, v := range []visualVerdict{{"accept", "", []visualNote{}}, {"accept", "ok", nil}, {"accept", "ok", []visualNote{n}}, {"revise", "bad", []visualNote{n, n}}, {"revise", "bad", []visualNote{{1, "contrast", "wrong"}}}, {"revise", "bad", []visualNote{{-1, "contrast", "wrong"}}}, {"revise", "bad", []visualNote{{0, "replace", "wrong"}}}, {"pass", "ok", []visualNote{}}} {
		if v.check(choices) == nil {
			t.Fatalf("accepted invalid verdict %+v", v)
		}
	}
}

func TestLongReviewCoverage(t *testing.T) {
	for _, n := range []int{1, 16, 17, 31, 32, 33, 104} {
		end := 0
		for i, p := range sheetRanges(n) {
			if (i == 0 && p[0] != 0) || (i > 0 && p[0] != end-1) || p[1]-p[0] > 16 {
				t.Fatal(n, p)
			}
			end = p[1]
		}
		if end != n {
			t.Fatal(n)
		}
	}
	a := visualVerdict{"accept", "ok", []visualNote{}}
	b := visualVerdict{"block", "missing", []visualNote{}}
	r := visualVerdict{"revise", "issue", []visualNote{{0, "contrast", "faint"}}}
	if combineVisual([]visualVerdict{a, b, a}).Status != "block" || combineVisual(nil).Status != "block" || len(combineVisual([]visualVerdict{r, a, r}).Notes) != 1 {
		t.Fatal("aggregation")
	}
}
