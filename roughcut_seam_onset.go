package main

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/liangyt123/agentfactory/videoingest"
)

// An operator may request one onset remeasurement in a seam batch. This
// never changes the text, word order or END of the reviewed word. The only
// allowed word is the immediately following, actually retained source word.
// The request alone does not establish the new onset.
type seamProtectedOnset struct {
	WordIndex int    `json:"word_index"`
	Word      string `json:"exact_word"`
	OldMS     int64  `json:"previous_start_ms"`
	NewMS     int64  `json:"protected_start_ms"`
}

// Preview the exact ledger change for the independent probe/listener. A new
// immutable ledger is issued only after a bound actual-audio verdict.
func prepareSeamOnset(plan videoingest.RoughCutPlan, speech videoingest.Speech, m roughcutSeamManifest, edl videoingest.RoughCutEDL) (videoingest.RoughCutPlan, videoingest.Speech, bool, error) {
	out := plan
	newSpeech := speech
	changed := false
	for _, s := range m.Seams {
		o := s.Onset
		if o == nil {
			continue
		}
		i := slices.IndexFunc(plan.Candidates, func(c videoingest.CutCandidate) bool { return c.ID == s.CandidateID })
		if changed || i < 0 || o.WordIndex < 1 || o.WordIndex >= len(plan.Tokens) || len(plan.Candidates[i].Tokens) == 0 ||
			o.WordIndex != plan.Candidates[i].Tokens[len(plan.Candidates[i].Tokens)-1]+1 ||
			slices.Contains(edl.DeletedWords, o.WordIndex) {
			return plan, speech, false, errors.New("onset review permits one immediately following retained word only")
		}
		t := plan.Tokens[o.WordIndex]
		if t.StartMS != o.OldMS || t.Text != o.Word || t.EndMS-o.NewMS < 50 ||
			o.NewMS <= o.OldMS || o.NewMS-o.OldMS > 750 || o.NewMS < s.NewEndMS+60 ||
			o.OldMS < s.OldEndMS || o.OldMS-s.OldEndMS > 300 {
			return plan, speech, false, fmt.Errorf("%s: unbound or unsafe protected onset", s.CandidateID)
		}
		newSpeech.Segments = slices.Clone(speech.Segments)
		seg := &newSpeech.Segments[t.Segment]
		seg.Words = slices.Clone(seg.Words)
		j := slices.IndexFunc(seg.Words, func(w videoingest.SpeechWord) bool {
			return w.Text == o.Word && int64(math.Round(w.Start*1000)) == o.OldMS && int64(math.Round(w.End*1000)) == t.EndMS
		})
		if j < 0 {
			return plan, speech, false, errors.New("protected word was not found byte-for-byte in source ASR")
		}
		seg.Words[j].Start = float64(o.NewMS) / 1000
		if j == 0 {
			seg.Start = seg.Words[0].Start
		}
		newTokens, err := videoingest.CutTokens(newSpeech, plan.Source)
		want := slices.Clone(plan.Tokens)
		want[o.WordIndex].StartMS = o.NewMS
		if err != nil || !slices.Equal(newTokens, want) {
			return plan, speech, false, errors.New("protected onset changed other source words")
		}
		out.Tokens = newTokens
		changed = true
	}
	return out, newSpeech, changed, nil
}
