package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateObservationKeepsClockAndRegionalWitnesses(t *testing.T) {
	n := observationWidth * observationHeight
	a := make([]byte, n)
	b := make([]byte, n)
	for i := n / 4; i < n/2; i++ {
		b[i] = 255
	}
	raw := bytes.Join([][]byte{a, a, b, b, a}, nil)
	out, e := scanCandidateRasters(bytes.NewReader(raw), 100)
	if e != nil || out.Frames != 5 || out.RasterSHA != digest(raw) || len(out.Edges) != 2 {
		t.Fatalf("%+v %v", out, e)
	}
	for i, edge := range out.Edges {
		if edge.Start != 2+2*i || edge.End != 3+2*i || edge.Bands != [4]int{0, 100, 0, 0} || edge.Before == edge.After {
			t.Fatal(edge)
		}
	}
	if out.Edges[0].Before != digest(a) || out.Edges[0].After != digest(b) {
		t.Fatal(out.Edges)
	}
}
func TestCandidateObservationQuietOrTruncated(t *testing.T) {
	n := observationWidth * observationHeight
	out, e := scanCandidateRasters(bytes.NewReader(make([]byte, 3*n)), 3)
	if e != nil || out.Frames != 3 || len(out.Edges) != 0 {
		t.Fatal(out, e)
	}
	if _, e = scanCandidateRasters(bytes.NewReader(make([]byte, 2*n+1)), 3); e == nil || !strings.Contains(e.Error(), "[2,3)") {
		t.Fatal(e)
	}
}
func TestCandidateReferenceRejectsChangedPin(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reference")
	if e := os.WriteFile(p, []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := observeCandidate(context.Background(), p, digest([]byte("original")), 4); e == nil || !strings.Contains(e.Error(), "selected bytes") {
		t.Fatal(e)
	}
}
