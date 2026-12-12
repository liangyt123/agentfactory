package videoingest

import "testing"

func TestAdjacentSequenceRecall(t *testing.T) {
	tokens := []CutToken{
		{Segment: 0, Text: "而是显示屏高端的", StartMS: 100, EndMS: 1000},
		{Segment: 1, Text: "而是高端显示屏", StartMS: 1300, EndMS: 2300},
		{Segment: 2, Text: "第一本地缓存方案重点评估两类指标", StartMS: 3000, EndMS: 5000},
		{Segment: 3, Text: "一类是类似命中率的", StartMS: 5000, EndMS: 6200},
		{Segment: 4, Text: "第一本地缓存方案重点评估两类指标", StartMS: 6800, EndMS: 8800},
		{Segment: 5, Text: "一类是类似命中率的性能指标", StartMS: 8800, EndMS: 10000},
		{Segment: 6, Text: "完全不同的下一部分", StartMS: 11000, EndMS: 12000},
	}
	cs, err := recallAdjacentRetakes(tokens, nil)
	if err != nil {
		t.Fatal(err)
	}
	var reordered, multisegment bool
	for _, c := range cs {
		if len(c.Tokens) == 1 && c.Tokens[0] == 0 && c.Compare[0] == 1 {
			reordered = true
		}
		if len(c.Tokens) == 2 && c.Tokens[0] == 2 && c.Tokens[1] == 3 && c.Compare[0] == 4 && len(c.Compare) == 2 {
			multisegment = true
		}
		if c.Tokens[len(c.Tokens)-1] >= c.Compare[0] {
			t.Fatal("comparison overlaps deletion", c)
		}
	}
	if !reordered || !multisegment {
		t.Fatal(cs)
	}
	if adjacentRetakeScore([]rune("第一项设备投入"), []rune("第二项人员薪资")) != 0 {
		t.Fatal("unrelated text recalled")
	}
}
