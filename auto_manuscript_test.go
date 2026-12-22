package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestScriptDecisionGate(t *testing.T) {
	var a scriptAlignment
	if e := json.Unmarshal([]byte(`{"differences":[{"allowed":["keep","use_script"]}]}`), &a); e != nil {
		t.Fatal(e)
	}
	var good scriptDecision
	if e := json.Unmarshal([]byte(`{"status":"checked","summary":"Homophone corrected","choices":[{"id":0,"action":"use_script","reason":"The company name matches the script."}]}`), &good); e != nil {
		t.Fatal(e)
	}
	if e := a.check(good); e != nil {
		t.Fatal(e)
	}
	if e := a.check(scriptDecision{Status: "checked", Summary: "skip", Choices: []scriptChoice{}}); e == nil {
		t.Fatal("accepted skipped decision")
	}
	if e := a.check(scriptDecision{Status: "block", Summary: "Conflicting amount", Choices: []scriptChoice{}}); e != nil {
		t.Fatal(e)
	}
	a.Differences[0].Allowed = nil
	if e := a.check(good); e == nil {
		t.Fatal("accepted quantity override")
	}
}
func TestScriptSnapshot(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "input.txt")
	for _, txt := range []string{"", "   ", "\xff", "x\x00y", "文字稿"} {
		if e := os.WriteFile(file, []byte(txt), 0600); e != nil {
			t.Fatal(e)
		}
		pin, e := snapshotScript(file, dir)
		if (txt == "文字稿") != (e == nil && pin == digest([]byte(txt))) {
			t.Fatalf("bad snapshot %q", txt)
		}
	}
}
