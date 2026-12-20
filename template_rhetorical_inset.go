package main

import (
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

type rhetoricalInsetApproval struct {
	HeadTop int                  `json:"reviewed_minimum_head_top_px"`
	Photos  []privateCarryReveal `json:"exact_photo_pair"`
	Exit    int64                `json:"exit_frame_exclusive"`
}

type directorRhetoricalLayout struct {
	Kind         string                             `json:"style_mechanism"`
	ReferenceSHA string                             `json:"frozen_mechanism_evidence_sha256"`
	Photos       []privateCarryReveal               `json:"exact_photo_pair"`
	PhotoBox     videoingest.SceneBox               `json:"photo_box"`
	Beat         videoingest.RhetoricalPresentation `json:"word_anchored_presenter_and_label"`
}

func planRhetoricalInset(approval *rhetoricalInsetApproval, rule templaterules.Rule, c directorClock, p videoingest.EditingPlan) (*directorRhetoricalLayout, error) {
	if approval == nil {
		return nil, nil
	}
	if !rule.RhetoricalPresentation.Executable() || len(approval.Photos) != 2 || approval.HeadTop < videoingest.RhetoricalEvidenceInsetClearance() || approval.HeadTop > 1000 {
		return nil, errors.New("presenter inset needs exact pair and a verified head-clear lane under the frozen mechanism")
	}
	a, b := approval.Photos[0], approval.Photos[1]
	if a.Cue < 0 || b.Cue != a.Cue+1 || b.Cue >= len(c.Cues) || a.ID == b.ID || a.SHA == b.SHA ||
		!matchPrivateCarryWord(c.Cues[a.Cue], c.Words, a) || !matchPrivateCarryWord(c.Cues[b.Cue], c.Words, b) || c.Cues[b.Cue].EndFrame != approval.Exit {
		return nil, errors.New("presenter inset changed a verified original photo onset or exit")
	}
	for _, w := range approval.Photos {
		found := false
		for _, a := range p.Assets {
			if a.ID == w.ID && a.SHA == w.SHA && !a.Synthetic && !a.Motion {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("presenter inset cue %d has no exact staged photo", w.Cue)
		}
	}
	// Candidate photos remain authored as licensed standalone examples.
	// This dedicated approval is presentation only, not authority to extend
	// their time or convert either to documentary/transaction evidence.
	beats, err := deriveRhetoricalObligations(rule, c, p)
	if err != nil {
		return nil, err
	}
	for _, x := range beats {
		if x.Cue == a.Cue && a.Frame < x.Turn && x.Turn == b.Frame && x.Exit == approval.Exit {
			return &directorRhetoricalLayout{Kind: templaterules.ExcludeThenReveal, ReferenceSHA: rule.RhetoricalPresentation.Evidence.SHA256,
				Photos: approval.Photos, PhotoBox: videoingest.RhetoricalEvidenceInsetBox(), Beat: x}, nil
		}
	}
	return nil, errors.New("presenter inset has no independently matching rhetorical utterance")
}

func bindRhetoricalInsetWindows(p *directorRhetoricalLayout, windows []privateCarryWindow) error {
	if p == nil {
		return nil
	}
	if len(p.Photos) != 2 {
		return errors.New("missing rhetorical layout photo pair")
	}
	n := 0
	for i, w := range windows {
		for j, a := range p.Photos {
			if w.Cue != a.Cue {
				continue
			}
			until := p.Beat.Exit
			if j == 0 {
				until = p.Beat.Turn
			}
			if w.Photo == nil || w.Photo.Validate() != nil || w.AssetSHA != a.SHA || w.Start != a.Frame || w.End != until || w.Family != licensedPhoto || w.Timing != nil || w.ExhibitInset || w.SourceEvidence != nil {
				return fmt.Errorf("rhetorical inset cue %d approved photo/reading window differs (want [%d,%d), got [%d,%d), photo=%t, licensed=%t)", w.Cue, a.Frame, until, w.Start, w.End, w.Photo != nil, w.Family == licensedPhoto)
			}
			windows[i].RhetoricalInset = true
			n++
		}
	}
	if n != 2 {
		return errors.New("rhetorical inset dropped required evidence")
	}
	return nil
}
