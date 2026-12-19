package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type privateRevealSelection struct {
	Primary   artifact.Ref `json:"primary"`
	Alternate artifact.Ref `json:"alternate"`
	Cues      []int        `json:"cues"`
}

// A selection is a projection, not a new approval. Every unchanged slot stays
// with the primary manifest; selected exact photos use an independently
// approved longer spoken phrase from the same verified narration and library.
func selectedLicensedReveal(base, alt assetRevealApproval, selection privateRevealSelection) (assetRevealApproval, error) {
	bad := errors.New("private reveal selection requires two independent originals for the same source, speech, captions and asset library")
	if base.Schema != assetRevealSchema || alt.Schema != assetRevealSchema || base.PrivateSelection != nil ||
		alt.PrivateSelection != nil || base.ReadingRevision != nil || alt.ReadingRevision != nil ||
		base.Source != alt.Source || base.Speech != alt.Speech || base.Caption != alt.Caption || base.Library != alt.Library ||
		len(selection.Cues) == 0 || len(selection.Cues) > 8 || selection.Primary == selection.Alternate {
		return base, bad
	}
	base.Images = append([]assetRevealImage(nil), base.Images...)
	last := -1
	for _, cue := range selection.Cues {
		if cue <= last {
			return base, errors.New("alternate material cues must be unique and strictly ordered")
		}
		last = cue
		i, j := -1, -1
		for n, x := range base.Images {
			if x.Cue == cue {
				if i >= 0 {
					return base, bad
				}
				i = n
			}
		}
		for n, x := range alt.Images {
			if x.Cue == cue {
				if j >= 0 {
					return base, bad
				}
				j = n
			}
		}
		if i < 0 || j < 0 {
			return base, fmt.Errorf("cue %d is missing its independently approved alternate photo", cue)
		}
		a, b := base.Images[i], alt.Images[j]
		if a.Photo == nil || b.Photo == nil || a.Mode != "illustrative_photo" || b.Mode != a.Mode ||
			len(a.Anchors) != 1 || len(b.Anchors) != 1 || a.SourceEvidence != nil || b.SourceEvidence != nil {
			return base, fmt.Errorf("cue %d: alternate timing cannot switch channel or rewrite documentary approval", cue)
		}
		before, after := a.Anchors[0], b.Anchors[0]
		b.Anchors = a.Anchors
		prefix, expands := strings.CutSuffix(after.Words, before.Words)
		sameClaim := after.Claim == before.Claim || (before.Claim == before.Words && after.Claim == after.Words)
		if !sameRecipeJSON(a, b) || !sameClaim || !expands || !photoTransitionConnector(prefix) || before.Words == "" ||
			after.Frame >= before.Frame || after.First >= before.First || after.Last != before.Last {
			return base, fmt.Errorf("cue %d: alternate is not a verified expansion of the same exact licensed photo and claim", cue)
		}
		base.Images[i] = alt.Images[j]
	}
	base.PrivateSelection = &selection
	return base, nil
}

// An exact conjunction can lead an illustrated example. Never accept a
// new proposition, negation, quantity, supplier name or qualifier as a lead.
func photoTransitionConnector(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "而是", "比如", "例如", "rather,", "rather", "instead,", "instead", "such as", "for example,":
		return true
	}
	return false
}

func privatePhotoAlternate(ctx context.Context, store artifact.Store, primaryPath, primaryPin, altPath, altPin, cues string) (artifact.Ref, error) {
	var sel privateRevealSelection
	for _, v := range strings.Split(cues, ",") {
		n, err := strconv.Atoi(v)
		if err != nil || strconv.Itoa(n) != v || n < 0 || n > 149 || len(sel.Cues) >= 8 {
			return artifact.Ref{}, errors.New("list 1–8 nonnegative alternate photo cues as comma-separated indices")
		}
		sel.Cues = append(sel.Cues, n)
	}
	for _, input := range []struct {
		Path, Pin string
		Ref       *artifact.Ref
	}{{primaryPath, primaryPin, &sel.Primary}, {altPath, altPin, &sel.Alternate}} {
		raw, err := readScopedAssetLocal(input.Path, 24<<10)
		if err != nil || !canonicalEditorialHash(input.Pin) || digest(raw) != input.Pin {
			return artifact.Ref{}, errors.New("alternate material source differs from its exact independently approved raw pin")
		}
		ref, err := store.Put(ctx, bytes.NewReader(raw), "application/json")
		if err != nil {
			return artifact.Ref{}, err
		}
		*input.Ref = ref
	}
	a, err := readOriginalRevealSelection(ctx, store, sel)
	if err != nil {
		return artifact.Ref{}, err
	}
	return saveJSON(ctx, store, a)
}

func readOriginalRevealSelection(ctx context.Context, store artifact.Store, sel privateRevealSelection) (assetRevealApproval, error) {
	var base, alt assetRevealApproval
	for _, v := range []struct {
		Ref artifact.Ref
		Out *assetRevealApproval
	}{{sel.Primary, &base}, {sel.Alternate, &alt}} {
		if v.Ref.MediaType != "application/json" {
			return base, errors.New("invalid original photo approval reference")
		}
		raw, err := readProductionBlob(ctx, store, v.Ref, 24<<10)
		if err != nil || digest(raw) != v.Ref.SHA256 || decodeNarrative(raw, v.Out) != nil {
			return base, errors.New("missing or changed original photo approval")
		}
	}
	return selectedLicensedReveal(base, alt, sel)
}

func readVerifiedAssetReveals(ctx context.Context, store artifact.Store, ref artifact.Ref) (assetRevealApproval, error) {
	a, err := readPrivateCarryJSON[assetRevealApproval](ctx, store, ref, 32<<10)
	if err != nil || a.PrivateSelection == nil {
		return a, err
	}
	b, err := readOriginalRevealSelection(ctx, store, *a.PrivateSelection)
	if err != nil || !sameRecipeJSON(a, b) {
		return a, errors.New("derived private photo selection differs from its exact independent sources")
	}
	return a, nil
}
