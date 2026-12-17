package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectorMonitorDrain(t *testing.T) {
	root := t.TempDir()
	in, out, cat := filepath.Join(root, "in"), filepath.Join(root, "out"), filepath.Join(root, "cat")
	for _, p := range []string{in, out, cat} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	job := `{"mode":"qualify","suite":{"development":[],"holdout":[]}}`
	for _, name := range []string{"001.json", "002.json"} {
		if e := os.WriteFile(filepath.Join(in, name), []byte(job), 0600); e != nil {
			t.Fatal(e)
		}
	}
	count := 0
	fake := func(args []string, w io.Writer, head *string) error {
		count++
		want := ""
		if count == 2 {
			want = strings.Repeat("a", 64)
		}
		if *head != want {
			t.Fatalf("prior head %q want %q", *head, want)
		}
		h := strings.Repeat("a", 64)
		if count == 2 {
			h = strings.Repeat("b", 64)
		}
		if e := os.WriteFile(filepath.Join(cat, "head.json"), []byte(`{"sha256":"`+h+`"}`), 0600); e != nil {
			return e
		}
		return json.NewEncoder(w).Encode(map[string]any{"terminal": true, "promotion_allowed": false, "decision": "promote", "catalog_sha256": h, "active": "linear-v1"})
	}
	for i := 1; i <= 2; i++ {
		rows, e := directorMonitorDrain(in, out, cat, "provider", "python", 1, fake)
		if e != nil || len(rows) != 1 || count != i {
			t.Fatalf("round %d: %v %v", i, rows, e)
		}
	}
	rows, e := directorMonitorDrain(in, out, cat, "provider", "python", 1, fake)
	if e != nil || len(rows) != 0 || count != 2 {
		t.Fatalf("replay: %v %v", rows, e)
	}
	if e = os.WriteFile(filepath.Join(in, "001.json"), []byte(strings.Replace(job, "qualify", "regression", 1)), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = directorMonitorDrain(in, out, cat, "provider", "python", 1, fake); e == nil {
		t.Fatal("mutated request accepted")
	}
}

func TestDirectorMonitorPrioritizesPending(t *testing.T) {
	root := t.TempDir()
	in, out, cat := filepath.Join(root, "in"), filepath.Join(root, "out"), filepath.Join(root, "cat")
	for _, p := range []string{in, out, cat} {
		if e := os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	job := []byte(`{"mode":"qualify","suite":{"development":[],"holdout":[]}}`)
	if e := os.WriteFile(filepath.Join(in, "002.json"), job, 0600); e != nil {
		t.Fatal(e)
	}
	fail := func(_ []string, _ io.Writer, _ *string) error { return os.ErrDeadlineExceeded }
	if _, e := directorMonitorDrain(in, out, cat, "provider", "python", 1, fail); e == nil {
		t.Fatal("expected failure")
	}
	if e := os.WriteFile(filepath.Join(in, "001.json"), job, 0600); e != nil {
		t.Fatal(e)
	}
	ok := func(args []string, w io.Writer, _ *string) error {
		if !strings.Contains(strings.Join(args, " "), filepath.Join("002", "dag")) {
			t.Fatal("pending claim was not prioritized")
		}
		return json.NewEncoder(w).Encode(map[string]any{"terminal": true, "promotion_allowed": false, "decision": "promote", "catalog_sha256": strings.Repeat("a", 64), "active": "linear-v1"})
	}
	if _, e := directorMonitorDrain(in, out, cat, "provider", "python", 1, ok); e != nil {
		t.Fatal(e)
	}
	if e := os.Remove(filepath.Join(in, "002.json")); e != nil {
		t.Fatal(e)
	}
	if _, e := directorMonitorDrain(in, out, cat, "provider", "python", 1, ok); e == nil {
		t.Fatal("removed claimed job accepted")
	}
}

func TestDirectorSkillStaleHeadGuard(t *testing.T) {
	root := t.TempDir()
	cat := filepath.Join(root, "catalog")
	out := filepath.Join(root, "out")
	if e := os.Mkdir(cat, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(cat, "head.json"), []byte(`{"sha256":"`+strings.Repeat("a", 64)+`"}`), 0600); e != nil {
		t.Fatal(e)
	}
	expected := strings.Repeat("b", 64)
	e := runDirectorSkillTo([]string{"-catalog", cat, "-suite", filepath.Join(root, "suite.json"), "-output", out, "-provider", root, "-python", filepath.Join(root, "python")}, io.Discard, &expected)
	if e == nil || !strings.Contains(e.Error(), "catalog head changed") {
		t.Fatalf("wrong stale head result: %v", e)
	}
	if _, e = os.Stat(out); !os.IsNotExist(e) {
		t.Fatal("stale job created render output")
	}
}
