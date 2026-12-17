package main

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestStoryLandmarksKeepBothEndsWithoutExtendingTheEvidenceBudget(t *testing.T) {
	cues := make([]videoingest.EditingCaption, 85)
	for i := range cues {
		cues[i].Text = fmt.Sprintf("%d %s", i, strings.Repeat("声", 200))
	}
	got := editorialStoryLandmarks(cues)
	if len(got) > 16 || got[0].Index != 0 || got[1].Index != 1 ||
		got[len(got)-2].Index != 83 || got[len(got)-1].Index != 84 {
		t.Fatalf("opening/payoff cues missing, or request oversized: %+v", got)
	}
	for i, cue := range got {
		if !utf8.ValidString(cue.Excerpt) || !strings.HasPrefix(cues[cue.Index].Text, cue.Excerpt) ||
			len([]rune(cue.Excerpt)) > 120 || (i > 0 && got[i-1].Index >= cue.Index) {
			t.Fatalf("fabricated, unordered or oversized source landmark: %+v", cue)
		}
	}
}
