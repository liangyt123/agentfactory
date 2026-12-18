package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
)

const licensedPhoto = "licensed_photo"

// A pinned operator approval, not a model-supplied assertion of licensing.
// Preserve both original-file identity and the exact derived renderer bytes.
func checkLicensedPhoto(im assetRevealImage, p fineassets.Placement, a []fineassets.Asset, anchor string) error {
	x := im.Photo
	if x == nil || x.Validate() != nil || im.Mode != "illustrative_photo" || p.Synthetic || p.Motion || p.ID != im.ID || p.SHA != im.SHA || !fineassets.ValidImage(p.SHA, p.JPEG) ||
		im.SourceEvidence != nil || im.StandaloneDiagram != nil || len(im.Documentary) != 0 || im.HoldThrough != nil || len(im.Anchors) != 1 {
		return errors.New("licensed photo requires exact rights-reviewed still bytes without a factual source, diagram or carry")
	}
	intake := x.OriginalSHA
	if x.IntakeSHA != "" {
		intake = x.IntakeSHA
	}
	k := slices.IndexFunc(a, func(v fineassets.Asset) bool { return v.ID == p.ID })
	if k < 0 || a[k].SHA != p.SHA || a[k].OriginalSHA != intake || a[k].Synthetic {
		return errors.New("licensed photo original and renderer derivative differ from the pinned library")
	}
	word := im.Anchors[0]
	if !strings.Contains(normalizedOnset(word.Claim), normalizedOnset(x.Subject)) ||
		!strings.Contains(normalizedOnset(word.Claim), normalizedOnset(word.Words)) ||
		!strings.Contains(normalizedOnset(word.Words), normalizedOnset(anchor)) {
		return errors.New("licensed example must match the exact approved spoken subject and inventory anchor")
	}
	return nil
}

func bindLicensedPhotoMoments(p paragraphVisualPlan, approved map[int]assetRevealImage) error {
	for _, b := range p.Beats {
		for _, m := range b.Audience.Moments {
			a, ok := approved[m.Cue]
			if m.Treatment == licensedPhoto && (!ok || a.Photo == nil || m.Readable != a.Photo.Subject) {
				return fmt.Errorf("cue %d: match the offer's verified plain photo subject exactly", m.Cue)
			}
		}
	}
	return nil
}

func attachPhotoWindows(ws []privateCarryWindow, a assetRevealApproval) {
	for _, im := range a.Images {
		if im.Photo == nil {
			continue
		}
		for i := range ws {
			if ws[i].Cue == im.Cue && ws[i].AssetSHA == im.SHA {
				ws[i].Photo = im.Photo
				ws[i].Family = licensedPhoto
			}
		}
	}
}

func adjacentReplacement(old, next privateCarryWindow, channel string) bool {
	if channel == licensedPhoto {
		return old.Photo != nil && next.Photo != nil && old.ExhibitGroup == "" && next.ExhibitGroup == "" && old.Photo.OriginalSHA != next.Photo.OriginalSHA
	}
	return old.Photo == nil && next.Photo == nil && next.ExhibitGroup != "" && next.ExhibitGroup == old.ExhibitGroup
}
