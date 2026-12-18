package studioengine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKnownBenchmarksFailClosedWithoutBlockingNewUploads(t *testing.T) {
	root, workspace := t.TempDir(), t.TempDir()
	s, r := strings.Repeat("1", 64), strings.Repeat("a", 64)
	if l, _, e := frameBenchmark("", workspace, s, r); e != nil || l != nil {
		t.Fatal("no benchmark is not a failed production", e)
	}
	if l, _, e := frameBenchmark(root, workspace, s, r); e != nil || l != nil {
		t.Fatal("new upload must not need new human PNGs", e)
	}
	staged := filepath.Join(root, s, r)
	if err := os.MkdirAll(staged, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, e := frameBenchmark(root, workspace, s, r); e == nil {
		t.Fatal("malformed registered benchmark bypassed")
	}
	paths, err := filepath.Glob("../../testdata/frame-behavior/*")
	if err != nil || len(paths) == 0 {
		t.Fatal("missing independent fixture", err)
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(staged, filepath.Base(p)), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if l, _, e := frameBenchmark(root, workspace, s, r); e != nil || l == nil {
		t.Fatal("registered exact benchmark not enforced", e)
	}
	if err = os.WriteFile(filepath.Join(staged, "contract.sha256"), []byte(s), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, e := frameBenchmark(root, workspace, s, r); e == nil {
		t.Fatal("replaced reference accepted")
	}
}
