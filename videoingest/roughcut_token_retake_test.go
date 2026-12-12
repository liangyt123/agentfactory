package videoingest

import "testing"

func TestTokenRetakeInsideOneASRSegment(t *testing.T) {
	texts := []string{"先看", "产业", "真相", "产业真相", "为什么", "闪迪"}
	tokens := make([]CutToken, len(texts))
	for i, text := range texts {
		tokens[i] = CutToken{Index: i, Segment: 0, Text: text, StartMS: int64(i) * 400, EndMS: int64(i+1)*400 - 40}
	}
	p := DefaultRoughCutPolicy()
	p.RecallRetakeSequences = true
	cs, err := RoughCutCandidates(tokens, nil, p, 3000)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.Kind == "retake" && len(c.Tokens) == 2 && c.Tokens[0] == 1 && c.Tokens[1] == 2 &&
			len(c.Compare) == 1 && c.Compare[0] == 3 {
			return
		}
	}
	t.Fatal("same-segment repeat was missed", cs)
}

func TestTokenRetakeDoesNotMatchChangedNumbers(t *testing.T) {
	tokens := []CutToken{
		{Text: "毛利率80%", StartMS: 0, EndMS: 1000},
		{Text: "毛利率18%", StartMS: 1050, EndMS: 2000},
	}
	cs, err := recallTokenRetakes(tokens, nil)
	if err != nil || len(cs) != 0 {
		t.Fatal(cs, err)
	}
}
