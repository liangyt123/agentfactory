package videoingest

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func semanticFixture(t *testing.T) (RoughCutPlan, SemanticEvidence, artifact.Ref) {
	t.Helper()
	base := RoughCutPlan{SchemaVersion: roughCutSchema, Source: Source{DurationMS: 12000}, Tokens: []CutToken{
		{Index: 0, Segment: 0, Text: "资金成本正在下降", StartMS: 100, EndMS: 1600},
		{Index: 1, Segment: 1, Text: "借钱变得更便宜了", StartMS: 2000, EndMS: 3600},
		{Index: 2, Segment: 2, Text: "现在介绍另一项数据", StartMS: 5000, EndMS: 7000},
	}}
	utterances, err := SemanticUtterances(base.Tokens)
	if err != nil {
		t.Fatal(err)
	}
	ref := artifact.Ref{SHA256: strings.Repeat("a", 64), Size: 1, MediaType: "application/json"}
	e := SemanticEvidence{SchemaVersion: SemanticSchema, Base: ref, Provider: "ollama-local",
		Model: "fixture:latest", ModelDigest: strings.Repeat("b", 64), Threshold: 0.88,
		Utterances: utterances, Vectors: [][]float32{{1, 0, 0}, {0.98, 0.05, 0}, {0, 0, 1}}}
	return base, e, ref
}

func TestSemanticRecallPreservesOriginalTokenRanges(t *testing.T) {
	base, evidence, ref := semanticFixture(t)
	out, err := ApplySemanticEvidence(base, evidence, ref)
	if err != nil || len(out.Candidates) != 1 {
		t.Fatalf("unexpected candidate: %+v %v", out.Candidates, err)
	}
	c := out.Candidates[0]
	if c.Kind != "semantic_retake" || !reflect.DeepEqual(c.Tokens, []int{0}) ||
		!reflect.DeepEqual(c.Compare, []int{1}) || c.Range != (CutRange{100, 1600}) ||
		!reflect.DeepEqual(out.Tokens, base.Tokens) || len(base.Candidates) != 0 {
		t.Fatal("semantic recall changed source or lost evidence", c)
	}
	edl, err := BuildRoughCutEDL(out, nil)
	if err != nil || len(edl.DeletedWords) != 0 {
		t.Fatal("unapproved semantic deletion", err)
	}
	edl, err = BuildRoughCutEDL(out, []string{c.ID})
	if err != nil || !reflect.DeepEqual(edl.DeletedWords, []int{0}) {
		t.Fatal("approved semantic cut failed", err)
	}
	base.Candidates = []CutCandidate{{ID: "cut-0001", Kind: "retake", Tokens: []int{0}}}
	out, err = ApplySemanticEvidence(base, evidence, ref)
	if err != nil || len(out.Candidates) != 1 || out.Candidates[0].Kind != "retake" {
		t.Fatal("lexical candidate duplicated", err)
	}
}

func TestSemanticEvidenceFailsClosed(t *testing.T) {
	for _, mode := range []string{"text", "count", "dimension", "zero", "nonfinite", "digest", "threshold"} {
		t.Run(mode, func(t *testing.T) {
			base, e, ref := semanticFixture(t)
			switch mode {
			case "text":
				e.Utterances[0].Text = "changed"
			case "count":
				e.Vectors = e.Vectors[:2]
			case "dimension":
				e.Vectors[0] = []float32{1, 0}
			case "zero":
				e.Vectors[0] = []float32{0, 0, 0}
			case "nonfinite":
				e.Vectors[0][0] = float32(math.Inf(1))
			case "digest":
				e.ModelDigest = "invalid"
			case "threshold":
				e.Threshold = 0.4
			}
			if _, err := ApplySemanticEvidence(base, e, ref); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}

func TestSemanticRecallRejectsDistantUtterance(t *testing.T) {
	base, e, ref := semanticFixture(t)
	base.Tokens[1].StartMS += 35000
	base.Tokens[1].EndMS += 35000
	base.Tokens[2].StartMS += 35000
	base.Tokens[2].EndMS += 35000
	base.Source.DurationMS = 50000
	out, err := ApplySemanticEvidence(base, e, ref)
	if err != nil || len(out.Candidates) != 0 {
		t.Fatal("distant repeated theme considered a retake", err)
	}
}
