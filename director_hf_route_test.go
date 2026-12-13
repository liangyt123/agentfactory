package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRouteHyperFramesRuntimeBinding(t *testing.T) {
	p := filepath.Join(t.TempDir(), "runtime")
	if err := os.WriteFile(p, []byte("runtime"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := jointFileHash(p)
	if err != nil {
		t.Fatal(err)
	}
	f := routeHFFile{Path: p, SHA: h}
	r := &routeHFProvider{Node: f, Entry: f, GSAP: f, Browser: f}
	if err = r.validate(); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if r.validate() == nil {
		t.Fatal("changed runtime accepted")
	}
	r.Node.Path = "relative"
	if r.validate() == nil {
		t.Fatal("relative runtime accepted")
	}
	var optional *routeHFProvider
	if optional.validate() != nil {
		t.Fatal("optional provider must remain optional")
	}
}
