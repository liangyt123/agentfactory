package main

import (
	"encoding/json"
	"errors"
	"github.com/liangyt123/agentfactory/videoingest"
)

// Compare the typed, validated whole project; only independently failed locators
// may differ. An author cannot use a retry to alter speech, visuals or edit timing.
func hasUnboundFocus(p videoProject, display map[int]videoingest.SourceEvidenceScene) bool {
	for _, b := range p.Paragraph.Beats {
		if b.Audience == nil {
			continue
		}
		for _, m := range b.Audience.Moments {
			if d, ok := display[m.Cue]; ok && m.Treatment == "evidence" && !sourceShowsFocus(&d, m.Readable) {
				return true
			}
		}
	}
	return false
}
func checkFocusRepair(old, next videoProject, display map[int]videoingest.SourceEvidenceScene) error {
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	var compare videoProject
	if err = json.Unmarshal(raw, &compare); err != nil {
		return err
	}
	for i, b := range old.Paragraph.Beats {
		if b.Audience == nil {
			continue
		}
		for j, m := range b.Audience.Moments {
			d, ok := display[m.Cue]
			if !ok || m.Treatment != "evidence" || sourceShowsFocus(&d, m.Readable) {
				continue
			}
			if i >= len(compare.Paragraph.Beats) || compare.Paragraph.Beats[i].Audience == nil || j >= len(compare.Paragraph.Beats[i].Audience.Moments) {
				return errors.New("reading repair changed the ordered project")
			}
			out := &compare.Paragraph.Beats[i].Audience.Moments[j]
			if !sourceShowsFocus(&d, out.Readable) {
				return unboundFocus{m.Cue}
			}
			out.Readable = m.Readable
		}
	}
	if !sameRecipeJSON(old, compare) {
		return errors.New("reading repair changed more than the previously unbound source focus")
	}
	return nil
}
