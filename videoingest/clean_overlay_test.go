package videoingest

import "testing"

func TestDraftOverlay(t *testing.T) {
	for _, s := range []string{"数据来源于：口播", "芯片观察 / 口播节选", "示 意 图", "据口播整理", "待替换"} {
		if !draftOverlay(s) {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"长期协议", "协议总价值", "高端闪存", "数据中心"} {
		if draftOverlay(s) {
			t.Errorf("rejected %q", s)
		}
	}
}
