package fineedit

import "testing"

func TestVerbatimAndSalience(t *testing.T) {
	c := []Cue{{0, 30, "今天来聊一个话题"}, {45, 75, "美债达到40万亿"}, {90, 130, "但这不是危机的结论"}, {180, 210, "这是普通的过渡句"}, {240, 280, "因此风险需要关注"}}
	out, err := Plan(420, c)
	if err != nil || len(out) != 2 || out[0].Text != c[2].Text || out[1].Text != c[4].Text {
		t.Fatal(out, err)
	}
	a, err := Assess(420, c, out)
	if err != nil || a.Loss != 0 || a.Matched != 2 {
		t.Fatal(a, err)
	}
	old, err := Assess(420, c, []Cue{{0, 90, c[0].Text}, {180, 270, c[3].Text}})
	if err != nil || old.Loss <= a.Loss {
		t.Fatal(old, err)
	}
	out[0].Text = "危机已经发生"
	if _, err := Assess(420, c, out); err == nil {
		t.Fatal("fabricated quote accepted")
	}
}
func TestNoCueNoCard(t *testing.T) {
	out, err := Plan(300, []Cue{{0, 40, "今天我们聊聊天"}})
	if err != nil || len(out) != 0 {
		t.Fatal(out, err)
	}
}
func TestBoundsAndTiming(t *testing.T) {
	c := []Cue{{150, 175, "为什么利率上涨？"}, {180, 220, "因此需要重新评估"}, {290, 300, "最后再来总结"}}
	out, err := Plan(300, c)
	if err != nil || len(out) != 1 || out[0].Start != 180 {
		t.Fatal(out, err)
	}
	if _, err := Assess(300, c, []Cue{{151, 220, c[0].Text}}); err == nil {
		t.Fatal("shifted card accepted")
	}
	if _, err := Plan(300, []Cue{{0, 80, "这是一个完整句"}, {70, 90, "字幕发生重叠"}}); err == nil {
		t.Fatal("overlap accepted")
	}
}
