package main

import (
	"slices"
	"testing"
)

func TestProjectContinuityEdges(t *testing.T) {
	f := []visualFinding{{Samples: []int{9, 10, 11}}}
	a := []templateFindingAssessment{{Finding: 0, Status: "reviewed", ConclusionVerdict: "adequate"}}
	good := []continuityEdge{{9, 10, "same", "changed", "same"}, {10, 11, "same", "same", "changed"}}
	tests := []struct {
		name string
		edit func([]continuityEdge, []visualFinding, []templateFindingAssessment)
		want []int
		err  bool
	}{
		{"ordered independent states", nil, []int{9, 10, 11}, false},
		{"missing subtitle relation", func(e []continuityEdge, _ []visualFinding, _ []templateFindingAssessment) { e[1].Caption = "unknown" }, nil, false},
		{"topic replacement", func(e []continuityEdge, _ []visualFinding, _ []templateFindingAssessment) { e[1].Base = "changed" }, nil, false},
		{"foreground moves together with subtitle", func(e []continuityEdge, _ []visualFinding, _ []templateFindingAssessment) { e[0].Emphasis = "changed" }, nil, false},
		{"unreviewed conclusion", func(_ []continuityEdge, _ []visualFinding, a []templateFindingAssessment) {
			a[0].ConclusionVerdict = "revise"
		}, nil, true},
		{"uncertain visual claim", func(_ []continuityEdge, _ []visualFinding, a []templateFindingAssessment) { a[0].Status = "uncertain" }, nil, true},
		{"outside attached window", func(e []continuityEdge, _ []visualFinding, _ []templateFindingAssessment) { e[0].From = 8 }, nil, true},
		{"wrong evidence from another finding", func(_ []continuityEdge, f []visualFinding, _ []templateFindingAssessment) {
			f[0].Samples = []int{0, 1, 2}
		}, nil, true},
		{"invented trigger vocabulary", func(e []continuityEdge, _ []visualFinding, _ []templateFindingAssessment) {
			e[1].Caption = "topic-word"
		}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ee, ff, aa := slices.Clone(good), slices.Clone(f), slices.Clone(a)
			if tt.edit != nil {
				tt.edit(ee, ff, aa)
			}
			got, err := projectContinuityEdges([]continuityObservation{{Finding: 0, Edges: ee}}, ff, aa)
			if (err != nil) != tt.err || !slices.Equal(got, tt.want) {
				t.Fatalf("got %v %v; want %v (err=%v)", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestFuseContinuityEdges(t *testing.T) {
	a := []continuityObservation{{0, []continuityEdge{{9, 10, "same", "changed", "same"}, {10, 11, "same", "unknown", "changed"}}}}
	b := []continuityObservation{{0, []continuityEdge{{10, 11, "unknown", "same", "unknown"}}}}
	c := []continuityObservation{{0, []continuityEdge{{10, 11, "changed", "unknown", "unknown"}}}}
	if got := fuseContinuityEdges(a); len(got) != 0 {
		t.Fatalf("unobserved caption relation activated rule: %v", got)
	}
	want := []int{9, 10, 11}
	for _, arms := range [][][]continuityObservation{{a, b}, {b, a}, {a, b, b}} {
		if got := fuseContinuityEdges(arms...); !slices.Equal(got, want) {
			t.Fatalf("failed complementary merge: %v", got)
		}
	}
	if got := fuseContinuityEdges(a, b, c); len(got) != 0 {
		t.Fatalf("contradicted backdrop activated rule: %v", got)
	}
}
