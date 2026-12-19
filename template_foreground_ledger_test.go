package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestForegroundLedgerDecodedGuardRequiresTheActualValueAndRejectsItEarly(t *testing.T) {
	expected := make([]byte, editorialPixelW*editorialPixelH*3)
	paint := func(p []byte, x, y, n int, value byte) {
		for j := 0; j < n; j++ {
			i := (y*editorialPixelW + x + j) * 3
			p[i], p[i+1], p[i+2] = value, value, value
		}
	}
	bands := [][3]int{{14, 12, 18}, {13, 30, 18}, {98, 28, 21}, {18, 48, 18}, {18, 63, 18}}
	for _, b := range bands {
		paint(expected, b[0], b[1], b[2], 220)
	}
	c := editorialPixelCheck{continuousLedger: true, verifyLedgerWords: true, refs: [][]byte{expected}, ranges: []videoingest.PrivateImageRange{{Asset: 1, Start: 67, End: 68}}}
	if err := c.decodedFrames(bytes.NewReader(expected)); err != nil {
		t.Fatal(err)
	}
	without := bytes.Clone(expected)
	b := bands[2]
	paint(without, b[0], b[1], b[2], 0)
	if err := c.decodedFrames(bytes.NewReader(without)); err == nil {
		t.Fatal("typography without the required value passed")
	}
	c.numericAbsence = true
	c.ranges[0].Start, c.ranges[0].End = 66, 67
	if err := c.decodedFrames(bytes.NewReader(without)); err != nil {
		t.Fatal(err)
	}
	if err := c.decodedFrames(bytes.NewReader(expected)); err == nil || !strings.Contains(err.Error(), "early or stale") {
		t.Fatalf("early value did not fail explicitly: %v", err)
	}
}
