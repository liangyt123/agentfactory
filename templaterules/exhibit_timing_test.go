package templaterules

import (
	"strings"
	"testing"
)

func TestMeasuredExhibitFit(t *testing.T) {
	r := &ExhibitTiming{Evidence: Ref{SHA256: strings.Repeat("a", 64), Size: 128, MediaType: "application/json"}, Dwell: 91, Enter: 4, Stable: 182, Dissolve: 17}
	for _, tc := range []struct {
		length, floor int64
		dissolve      bool
		want          [4]int64
	}{
		{58, 30, false, [4]int64{18, 4, 36, 0}},
		{130, 36, true, [4]int64{36, 4, 73, 17}},
		{58, 48, false, [4]int64{6, 4, 48, 0}},
	} {
		d, i, h, o, err := r.Fit(tc.length, tc.floor, tc.dissolve)
		if got := [4]int64{d, i, h, o}; err != nil || got != tc.want {
			t.Fatalf("measured motion or reading floor changed: got %v (%v), want %v", got, err, tc.want)
		}
	}
	if _, _, _, _, err := r.Fit(54, 34, true); err == nil {
		t.Fatal("accepted a slot with no time after held reading and motion")
	}
	if _, _, _, _, err := (*ExhibitTiming)(nil).Fit(80, 30, false); err == nil {
		t.Fatal("used invented motion without evidence")
	}
	r.Dissolve = 0
	if _, _, _, _, err := r.Fit(100, 30, true); err == nil {
		t.Fatal("invented dissolve from the opening hard cut")
	}
}
