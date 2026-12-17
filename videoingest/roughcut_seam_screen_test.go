package videoingest

import (
	"encoding/binary"
	"testing"
)

func TestRoughcutSeamScreenIsHintAndProtectsNormalOnset(t *testing.T) {
	pcm := make([]byte, 2*16000)
	amp := func(a, b int) {
		for i := a * 16; i < b*16; i++ {
			binary.LittleEndian.PutUint16(pcm[2*i:], 3000)
		}
	}
	amp(260, 360)
	if _, hit := retakeEdgeRMS(pcm, 100, 260); hit {
		t.Fatal("grounded later onset was flagged")
	}
	amp(140, 200)
	if levels, hit := retakeEdgeRMS(pcm, 100, 260); !hit || len(levels) != 5 {
		t.Fatalf("pre-word energy not flagged: %v, %t", levels, hit)
	}
	if _, hit := retakeEdgeRMS(pcm, 200, 260); hit {
		t.Fatal("protected guard probed as editable")
	}
}
