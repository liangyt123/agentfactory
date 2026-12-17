package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRouteProbeBoundedInputs(t *testing.T) {
	p := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(p, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := jointFileHash(p)
	if err != nil {
		t.Fatal(err)
	}
	s := routeProbeSpec{Scene: "compute_flash", Title: "title", UpperLabel: "upper", LowerLabel: "lower", Captions: []routeCaption{{Start: 10, Text: "a"}, {Start: 80, Text: "b"}}, CaptionFile: p, CaptionSHA: h, Source: p, SourceSHA: h, Baseline: p, BaselineSHA: h, Asset: p, AssetSHA: h, Reference: p, ReferenceSHA: h, Font: p, Start: 10, End: 154, Switch: 80}
	if err := validateRouteProbeSpec(s); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*routeProbeSpec){"too_long": func(v *routeProbeSpec) { v.End = 161 }, "unknown_scene": func(v *routeProbeSpec) { v.Scene = "anything" }, "wrong_digest": func(v *routeProbeSpec) {
		v.AssetSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	}, "out_of_window": func(v *routeProbeSpec) { v.Switch = v.End }, "missing_cue": func(v *routeProbeSpec) { v.Captions = nil }, "unbound_initial_cue": func(v *routeProbeSpec) { v.Captions = []routeCaption{{Start: 11, Text: "a"}} }}
	for name, f := range cases {
		t.Run(name, func(t *testing.T) {
			v := s
			f(&v)
			if validateRouteProbeSpec(v) == nil {
				t.Fatal("invalid probe accepted")
			}
		})
	}
}
