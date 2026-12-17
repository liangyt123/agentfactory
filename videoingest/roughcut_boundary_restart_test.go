package videoingest

import "testing"

func TestBoundaryRestartRecallsInterruptedSuffix(t *testing.T) {
	tokens := []CutToken{
		{Text: "看", Segment: 0, StartMS: 0, EndMS: 300},
		{Text: "产", Segment: 0, StartMS: 300, EndMS: 600},
		{Text: "产", Segment: 1, StartMS: 1600, EndMS: 1900},
		{Text: "业", Segment: 1, StartMS: 1900, EndMS: 2200},
		{Text: "真相", Segment: 1, StartMS: 2200, EndMS: 2500},
	}
	cs, err := recallBoundaryRestarts(tokens, nil)
	if err != nil || len(cs) != 1 || len(cs[0].Tokens) != 1 || cs[0].Tokens[0] != 1 || cs[0].Compare[0] != 2 {
		t.Fatal(cs, err)
	}
}

func TestBoundaryRestartRecallsReorderedTail(t *testing.T) {
	texts := []string{"保留前文", "而是", "闪存", "高端", "而是", "高端", "闪存"}
	tokens := make([]CutToken, len(texts))
	for i, text := range texts {
		tokens[i] = CutToken{Text: text, StartMS: int64(i) * 400, EndMS: int64(i+1) * 400}
		if i >= 4 {
			tokens[i].Segment = 1
		}
	}
	cs, err := recallBoundaryRestarts(tokens, nil)
	if err != nil || len(cs) != 1 || cs[0].Tokens[0] != 1 || cs[0].Compare[0] != 4 {
		t.Fatal(cs, err)
	}
}

func TestBoundaryRestartDoesNotRecallShortRepeatedNumber(t *testing.T) {
	cs, err := recallBoundaryRestarts([]CutToken{
		{Text: "80", Segment: 0, StartMS: 0, EndMS: 300},
		{Text: "80", Segment: 1, StartMS: 1500, EndMS: 1800},
	}, nil)
	if err != nil || len(cs) != 0 {
		t.Fatal(cs, err)
	}
}
