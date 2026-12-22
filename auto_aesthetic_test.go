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
