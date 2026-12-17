package main

import "testing"

func TestCardWitnessRequiresFourDarkFramesAndActualRise(t *testing.T) {
	fake := func(a []byte) []byte {
		x := make([]byte, len(a)*3200)
		for i, v := range a {
			for j := 0; j < 3200; j++ {
				x[i*3200+j] = v
			}
		}
		return x
	}
	if !verifyCardRamp(fake([]byte{75, 75, 8, 8, 8, 8, 27, 48, 71, 94, 116})) {
		t.Fatal("observed shaped ramp must pass")
	}
	for _, a := range [][]byte{
		{75, 75, 8, 8, 8, 27, 48, 71, 94, 116, 116},
		{75, 75, 8, 8, 8, 8, 8, 27, 48, 71, 94},
		{75, 75, 8, 8, 8, 8, 110, 110, 110, 110, 110},
		{75, 75, 8, 8, 8, 8, 27, 48, 71, 94},
	} {
		if verifyCardRamp(fake(a)) {
			t.Fatal("unsafe or wrong-length shape passed", a)
		}
	}
}
