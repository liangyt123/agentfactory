package main

import (
	"encoding/json"
	"github.com/liangyt123/agentfactory/templaterules"
	"testing"
)

func TestOutlineRequiresScopedEvidenceNotModelFacts(t *testing.T) {
	offered := offeredDirectorOutlineRules(&templaterules.ObservedExecution{Ledger: &templaterules.ObservedLedgerContract{}, EvidenceWindows: &templaterules.ObservedEvidenceWindowsContract{}})
	cues := []directorOutlineCue{{"c01", "总量四十万亿元。"}, {"c02", "其中十万亿元，另附甲类。"}, {"c03", "另外三十万亿元，归乙类。"}, {"c04", "有另一张说明纸。"}}
	choose := func(s string, c ...string) directorOutlineResult {
		return directorOutlineResult{"selected", []directorOutlineSlot{{Rule: s, Explain: "whole_and_parts", Need: "official_dated_table", Cues: c}}}
	}
	if err := validateDirectorOutline(offered, cues, choose(templaterules.PatternReveal, "c01", "c02", "c03")); err != nil {
		t.Fatal(err)
	}
	for _, r := range []directorOutlineResult{choose(templaterules.PatternCommentary, "c01", "c02", "c03"), choose(templaterules.PatternReveal, "c01", "c02", "c99"), choose(templaterules.PatternReveal, "c02", "c03", "c04"), choose(templaterules.PatternReveal, "c01", "c03", "c04")} {
		if err := validateDirectorOutline(offered, cues, r); err == nil {
			t.Fatalf("accepted %v", r)
		}
	}
	var pick directorOutlinePick
	if err := json.Unmarshal([]byte(`{"status":"selected","slots":[{"option_id":"o1","cues":["c01","c02","c03"],"total":42}]}`), &pick); err == nil {
		t.Fatal("model wrote a value")
	}
	if err := json.Unmarshal([]byte(`{"status":"no_match","slots":[]}`), &pick); err != nil {
		t.Fatal(err)
	}
	if _, err := bindDirectorOutlinePick(offered, cues, pick); err != nil {
		t.Fatal(err)
	}
	if _, err := bindDirectorOutlinePick(offered, cues, directorOutlinePick{"selected", []directorOutlineChoice{{"o99", []string{"c01", "c02", "c03"}}}}); err == nil {
		t.Fatal("unknown option picked")
	}
	res, err := bindDirectorOutlinePick(offered, cues, directorOutlinePick{"selected", []directorOutlineChoice{{"o1", []string{"c01", "c02", "c03"}}}})
	if err != nil || res.Slots[0].Need != "official_dated_table" {
		t.Fatalf("host did not expand option: %v %#v", err, res)
	}
}
