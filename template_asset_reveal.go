package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const assetRevealSchema = "agentfactory.asset-reveal-approval/v1"

// This is a trusted operator input, not a director output. A reviewer marks
// images without timed claims explicitly; silence is not such an approval.
type assetRevealApproval struct {
	PrivateSelection *privateRevealSelection `json:"private_photo_selection,omitempty"`

	ReadingRevision *assetReadingRevision `json:"reading_revision,omitempty"`
	Schema          string                `json:"schema"`
	Source          string                `json:"source_sha256"`
	Speech          artifact.Ref          `json:"speech"`
	Caption         artifact.Ref          `json:"caption_audio_review"`
	Library         artifact.Ref          `json:"asset_library"`
	Images          []assetRevealImage    `json:"images"`
}
type assetRevealImage struct {
	Photo             *videoingest.LicensedPhoto `json:"licensed_photo,omitempty"`
	PauseTail         bool                       `json:"pause_tail,omitempty"`
	StandaloneDiagram *artifact.Ref              `json:"standalone_diagram,omitempty"`
	SourceEvidence    *sourceEvidenceApproval    `json:"source_evidence,omitempty"`
	HoldThrough       *int                       `json:"hold_through_cue,omitempty"`
	ID                string                     `json:"asset_id"`
	SHA               string                     `json:"asset_sha256"`
	Cue               int                        `json:"cue"`
	Mode              string                     `json:"mode"`
	Documentary       []documentaryPanel         `json:"documentary,omitempty"`
	Anchors           []assetRevealAnchor        `json:"anchors,omitempty"`
}
type assetRevealAnchor struct {
	Claim string `json:"approved_claim_excerpt"`
	Words string `json:"exact_spoken_anchor"`
	First int    `json:"first_word"`
	Last  int    `json:"last_word"`
	Frame int64  `json:"reveal_frame_30fps"`
}

func templateRequiresFactImageProof(ctx context.Context, store artifact.Store, r hfPlanRecord) (bool, error) {
	if r.TemplateRule == nil || len(r.Plan.Assets) == 0 {
		return false, nil
	}
	rule, err := readRuleResolution(ctx, store, *r.TemplateRule)
	if err != nil {
		return false, err
	}
	return rule.Selection.Rule.RequiresFactImageProof(), nil
}

func assetRevealLimits(ctx context.Context, store artifact.Store, r hfPlanRecord, c directorClock, holds ...map[int]int) (map[int]int64, error) {
	required, err := templateRequiresFactImageProof(ctx, store, r)
	if err != nil {
		return nil, err
	}
	if r.AssetEvidence == nil {
		if required {
			return nil, errors.New("registered template requires image reveal approval")
		}
		return nil, nil
	}
	e, err := readFineAssetEvidence(ctx, store, *r.AssetEvidence)
	if err != nil || e.Schema != fineassets.Schema {
		return nil, errors.New("image reveal: invalid asset evidence")
	}
	if e.RevealApproval == nil {
		if required {
			return nil, errors.New("registered template requires image reveal approval")
		}
		return nil, nil // Historical receipts have no reveal policy.
	}
	a, err := readVerifiedAssetReveals(ctx, store, *e.RevealApproval)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(a.Images, func(x assetRevealImage) bool { return x.Photo != nil }) {
		lib, err := artifact.ReadJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
		if err != nil || lib.Validate() != nil {
			return nil, errors.New("licensed photos need their exact verified local library")
		}
		for _, im := range a.Images {
			if im.Photo == nil {
				continue
			}
			j := slices.IndexFunc(r.Plan.Assets, func(p fineassets.Placement) bool { return p.ID == im.ID })
			if j < 0 {
				return nil, errors.New("licensed photo unavailable in replay")
			}
			if err := checkLicensedPhoto(im, r.Plan.Assets[j], lib.Assets, im.Photo.Subject); err != nil {
				return nil, err
			}
		}
	}
	return bindAssetRevealLimits(a, r, c, e, holds...)
}

func bindAssetRevealLimits(a assetRevealApproval, r hfPlanRecord, c directorClock, e fineAssetEvidence, holds ...map[int]int) (map[int]int64, error) {
	p := r.Plan
	if a.Schema != assetRevealSchema || r.CaptionEvidence == nil || r.CaptionTextEvidence != nil ||
		a.Source != p.SourceSHA256 || a.Speech != r.Transcript || a.Caption != *r.CaptionEvidence ||
		a.Library != e.Library || a.Speech.Validate() != nil || a.Caption.Validate() != nil || a.Library.Validate() != nil ||
		!e.SceneOnly || !p.SceneImagesOnly || e.Ledger.Ranker != fineassets.SceneCaptionRanker ||
		p.SceneAssetQueryPolicy != fineassets.SceneCaptionRanker || !sameRecipeJSON(c.Cues, p.Captions) {
		return nil, errors.New("image reveal approval differs from exact source, captions, speech or private image library")
	}
	if len(a.Images) == 0 || len(a.Images) != len(p.Assets) || len(a.Images) > fineassets.MaxPlacements {
		return nil, errors.New("image reveal approval must cover each staged image")
	}
	byID := make(map[string]assetRevealImage, len(a.Images))
	for _, image := range a.Images {
		if _, duplicate := byID[image.ID]; duplicate {
			return nil, errors.New("duplicate image reveal approval")
		}
		byID[image.ID] = image
	}
	limits := make(map[int]int64, len(p.Assets))
	for i, p := range p.Assets {
		image, ok := byID[p.ID]
		if !ok || image.SHA != p.SHA || image.Cue < 0 || image.Cue >= len(c.Cues) {
			return nil, fmt.Errorf("missing exact reveal approval for staged image index %d", i+1)
		}
		delete(byID, p.ID)
		cue := c.Cues[image.Cue]
		if image.PauseTail {
			if (image.SourceEvidence == nil && image.Photo == nil) || image.HoldThrough != nil || image.Cue+1 >= len(c.Cues) ||
				c.Cues[image.Cue+1].StartFrame <= cue.EndFrame || c.Cues[image.Cue+1].StartFrame-cue.EndFrame > 30 {
				return nil, errors.New("pause-tail requires a bounded silent gap before the next spoken cue")
			}
			for _, w := range c.Words {
				if w.Frame >= cue.EndFrame && w.Frame < c.Cues[image.Cue+1].StartFrame && normalizedOnset(w.Text) != "" {
					return nil, errors.New("pause-tail overlaps a verified spoken word")
				}
			}
			if len(holds) > 0 {
				holds[0][i+1] = image.Cue
			}
		}
		if image.HoldThrough != nil {
			if q := *image.HoldThrough; q <= image.Cue || q >= len(c.Cues) || q > image.Cue+2 {
				return nil, errors.New("unapproved cross-topic visual hold")
			}
			if len(holds) > 0 {
				holds[0][i+1] = *image.HoldThrough
			}
		}
		if p.Start != cue.StartFrame || p.End != cue.EndFrame || p.Text != cue.Text {
			return nil, fmt.Errorf("image reveal approval binds a different cue at index %d", i+1)
		}
		first := p.Start
		switch image.Mode {
		case "no_timed_claim":
			if len(image.Anchors) != 0 || image.Photo != nil {
				return nil, errors.New("non-factual image reveal approval may not contain claim anchors")
			}
		case "illustrative_photo", "facts":
			if (image.Mode == "illustrative_photo") != (image.Photo != nil) {
				return nil, errors.New("photo metadata must use isolated illustrative mode")
			}
			if len(image.Anchors) == 0 || len(image.Anchors) > 8 {
				return nil, errors.New("fact-bearing image reveal approval requires 1..8 anchored observations")
			}
			for _, anchor := range image.Anchors {
				if !matchPrivateCarryWord(cue, c.Words, privateCarryReveal{
					Claim: anchor.Claim, Anchor: anchor.Words, FirstWord: anchor.First, LastWord: anchor.Last, Frame: anchor.Frame,
				}) {
					return nil, fmt.Errorf("image reveal for index %d lacks an exact verified word span", i+1)
				}
				first = max(first, anchor.Frame)
			}
		default:
			return nil, errors.New("unknown image reveal approval mode")
		}
		if first >= p.End {
			return nil, errors.New("image reveal has no usable interval")
		}
		limits[i+1] = first
	}
	return limits, nil
}

func checkAssetReveals(s videoingest.Scene, limits map[int]int64) error {
	if limits == nil {
		return nil
	}
	for _, l := range s.Layers {
		if l.Kind != "image" {
			continue
		}
		minimum, ok := limits[l.Asset]
		first := s.StartFrame + int64(l.Delay)
		if !ok || first < minimum {
			return fmt.Errorf("image %d enters at frame %d before its verified reveal frame %d or lacks approval", l.Asset, first, minimum)
		}
	}
	return nil
}
