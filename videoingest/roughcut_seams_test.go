package videoingest

import (
	"encoding/binary"
	"testing"
)

func TestSeamGuardMeasuresActualPCM(t *testing.T) {
	raw := make([]byte, 32000*2)
	edl := RoughCutEDL{FPS: 30, Keep: []TimelineSpan{{Output: FrameRange{0, 30}}, {Output: FrameRange{30, 60}}}}
	out, err := measureSeams(raw, edl)
	if err != nil || len(out) != 1 || !out[0].Passed {
		t.Fatal(out, err)
	}
	binary.LittleEndian.PutUint16(raw[32000:32002], 30000)
	out, err = measureSeams(raw, edl)
	if err != nil || out[0].Passed {
		t.Fatal("impulse at splice not detected", out, err)
	}
}
