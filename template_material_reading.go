package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Issued by the independent asset provider in the same hash-pinned reveal manifest.
// HeadingOnlyCues attests that the unchanged source crop contains no time-specific
// or numeric claim (a table identifier is not a quantity). The director cannot issue it.
type assetReadingRevision struct {
	Previous        string `json:"previous_prepared_sha256"`
	HeadingOnlyCues []int  `json:"heading_only_cues,omitempty"`
}
type materialReadWindow struct {
	Cue      int   `json:"cue"`
	Start    int64 `json:"earliest_word_frame"`
	End      int64 `json:"authorized_end_exclusive"`
	Focus    int64 `json:"minimum_focus_frames"`
	Fields   int64 `json:"source_field_frames"`
	Captions int64 `json:"visible_caption_frames"`
}

func (x materialReadWindow) short() bool { return x.End-x.Start < max(x.Focus, x.Fields+x.Captions) }

type shortMaterialWindows []materialReadWindow

func (s shortMaterialWindows) Error() string {
	var a []string
	for _, x := range s {
		a = append(a, fmt.Sprintf("cue %d: %d available, %d required", x.Cue, x.End-x.Start, max(x.Focus, x.Fields+x.Captions)))
	}
	return "material reading preflight: " + strings.Join(a, "; ")
}
func (s shortMaterialWindows) failed(cue int) bool {
	return slices.ContainsFunc(s, func(x materialReadWindow) bool { return x.Cue == cue })
}

// These are the longest already-authorized windows, before optional director motion.
// If even a hard cut cannot fit, no director request or immutable ready file is issued.
// The actual authored stable window is rechecked with the very same caption/field budget.
func materialReadingWindows(ctx context.Context, store artifact.Store, b hfPlanRecord, a assetRevealApproval, carried []privateCarryWindow) ([]materialReadWindow, error) {
	displays, err := b.Plan.DisplayCaptions()
	if err != nil {
		return nil, err
	}
	var out []materialReadWindow
	for _, im := range a.Images {
		if im.Cue < 0 || im.Cue >= len(b.Plan.Captions) {
			return nil, errors.New("unbound material reading cue")
		}
		c := b.Plan.Captions[im.Cue]
		w := materialReadWindow{Cue: im.Cue, Start: c.StartFrame, End: c.EndFrame}
		for _, anchor := range im.Anchors {
			w.Start = max(w.Start, anchor.Frame)
		}
		if im.HoldThrough != nil {
			if q := *im.HoldThrough; q > im.Cue && q < len(b.Plan.Captions) {
				w.End = b.Plan.Captions[q].EndFrame
			} else {
				return nil, errors.New("invalid material hold")
			}
		}
		if im.PauseTail {
			if im.Cue+1 >= len(b.Plan.Captions) {
				return nil, errors.New("missing pause boundary")
			}
			w.End = b.Plan.Captions[im.Cue+1].StartFrame
		}
		var m audienceMoment
		switch {
		case im.SourceEvidence != nil:
			m.Treatment = "evidence"
			d := im.SourceEvidence.Display
			// Use the common focus floor. The exact chosen focus is checked again when authored.
			w.Fields, w.Captions, err = sourceReadingFrames(d, displays, w.Start, w.End)
			if err != nil {
				return nil, err
			}
		case im.Photo != nil:
			m.Treatment = licensedPhoto
			m.Readable = im.Photo.Subject
		case im.StandaloneDiagram != nil:
			rev, err := readPrivateCarryJSON[standaloneDiagramReview](ctx, store, *im.StandaloneDiagram, 32<<10)
			if err != nil {
				return nil, err
			}
			m.Treatment = "diagram"
			m.Readable = rev.Target
		default:
			m.Treatment = "diagram"
			k := slices.IndexFunc(carried, func(x privateCarryWindow) bool { return x.Cue == im.Cue })
			if k < 0 {
				return nil, errors.New("unverified material family window")
			}
			w.Start, w.End = carried[k].Start, carried[k].End
		}
		w.Focus = briefReadFrames(m)
		out = append(out, w)
	}
	return out, nil
}
func shortReadings(ws []materialReadWindow) shortMaterialWindows {
	var s shortMaterialWindows
	for _, w := range ws {
		if w.short() {
			s = append(s, w)
		}
	}
	return s
}

func numericReading(s string) bool {
	return strings.IndexFunc(s, unicode.IsNumber) >= 0 || strings.ContainsAny(s, "零〇一二三四五六七八九十百千万亿两半兆％%") || captionAmount.MatchString(s)
}

// Compare the independent, fully verified old and new offers. A candidate may
// never change passing cues, source rows, source metadata/units, quantities,
// original bitmaps, caption subjects, family bindings or protected numeric anchors.
func checkReadingRevision(old, new assetRevealApproval, parent artifact.Ref, failed shortMaterialWindows) error {
	rev := new.ReadingRevision
	if rev == nil || rev.Previous != parent.SHA256 || len(failed) == 0 || len(old.Images) != len(new.Images) {
		return errors.New("missing exact failed prepared parent")
	}
	oldImages, newImages := old.Images, new.Images
	old.Images, new.Images = nil, nil
	old.ReadingRevision, new.ReadingRevision = nil, nil
	if !sameRecipeJSON(old, new) {
		return errors.New("reading revision changed source or caption/library identity")
	}
	leads := map[int]bool{}
	for j, oi := range oldImages {
		ni := newImages[j]
		if oi.SourceEvidence != nil && ni.SourceEvidence != nil && !slices.Equal(oi.SourceEvidence.VisibleRows, ni.SourceEvidence.VisibleRows) {
			od, nd := *oi.SourceEvidence, *ni.SourceEvidence
			if len(nd.VisibleRows) != len(od.Rows) || len(nd.Rows) != len(od.Rows) || len(nd.VisibleRows) == 0 {
				return errors.New("reframing must narrow original source rows")
			}
			for k, band := range nd.VisibleRows {
				lo, hi := od.Rows[k].Crop[1], od.Rows[k].Crop[1]+od.Rows[k].Crop[3]
				if len(od.VisibleRows) > 0 {
					lo, hi = od.VisibleRows[k][0], od.VisibleRows[k][1]
				}
				if band[0] < lo || band[1] > hi || band[1]-band[0] < 10 {
					return errors.New("cannot expand or replace the visible original source row")
				}
			}
			nd.VisibleRows = od.VisibleRows
			ni.SourceEvidence = &nd
		}
		if oi.SourceEvidence != nil && ni.SourceEvidence != nil && failed.failed(oi.Cue) {
			od, nd := *oi.SourceEvidence, *ni.SourceEvidence
			// Newly submitted title/context copy is independently reviewed; do not
			// permit a new numeric claim, a missing negation, or extra display text.
			for _, pair := range [][2]string{{od.Display.Title, nd.Display.Title}, {od.Display.Context, nd.Display.Context}} {
				if pair[0] != pair[1] && !shorterVerifiedCopy(pair[0], pair[1]) {
					return fmt.Errorf("cue %d: reading revision may only condense nonessential wording", oi.Cue)
				}
			}
			nd.Display.Title, nd.Display.Context = od.Display.Title, od.Display.Context
			if !sameRecipeJSON(od, nd) {
				return errors.New("reading revision altered source, unit, amount, period or crop")
			}
			ni.SourceEvidence = oi.SourceEvidence
			if !sameRecipeJSON(ni.Anchors, oi.Anchors) {
				if !slices.Contains(rev.HeadingOnlyCues, oi.Cue) || len(oi.Anchors) != 1 || len(ni.Anchors) != 1 || ni.Anchors[0].Frame >= oi.Anchors[0].Frame || !strings.Contains(ni.Anchors[0].Words, oi.Anchors[0].Words) {
					return errors.New("only reviewed source headings may enter earlier at a verified expanded word span")
				}
				fs, err := sourceReadingFields(od.Display)
				if err != nil {
					return err
				}
				for _, v := range append(fs, oi.Anchors[0].Claim, ni.Anchors[0].Claim) {
					if numericReading(v) {
						return errors.New("cannot advance a numeric or dated source")
					}
				}
				leads[oi.Cue] = true
				ni.Anchors = oi.Anchors
			}
			ni.PauseTail = oi.PauseTail
		}
		if !sameRecipeJSON(oi, ni) {
			return fmt.Errorf("cue %d: immutable material changed outside its failed reading window", oi.Cue)
		}
	}
	for _, i := range rev.HeadingOnlyCues {
		if !leads[i] {
			return errors.New("unbound or duplicate heading-only attestation")
		}
		delete(leads, i)
	}
	return nil
}
func shorterVerifiedCopy(old, new string) bool {
	if strings.TrimSpace(new) == "" || len([]rune(new)) >= len([]rune(old)) || numericReading(old) || numericReading(new) {
		return false
	}
	// Attenuation, polarity and conditionality are evidence, not decoration.
	for _, s := range []string{"不", "无", "未", "仅", "约", "可能", "非", "no ", "not ", "only", "may "} {
		if strings.Contains(strings.ToLower(old), s) != strings.Contains(strings.ToLower(new), s) {
			return false
		}
	}
	// Permit omissions, not new words or assertions.
	remain := []rune(new)
	for _, r := range old {
		if len(remain) > 0 && r == remain[0] {
			remain = remain[1:]
		}
	}
	return len(remain) == 0
}

// A second immutable slot links the old receipt to the corrected release. No
// supplied resource, poll or process can silently replace an already good selection.
type readingRelease struct {
	Parent artifact.Ref `json:"previous_prepared"`
	Next   artifact.Ref `json:"revised_prepared"`
}

func readRelease(path string, parent artifact.Ref) (*readingRelease, error) {
	raw, err := readDecision(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var x readingRelease
	if decodeDecision(raw, &x) != nil || x.Parent != parent || x.Next.Validate() != nil || x.Next == parent {
		return nil, errors.New("invalid immutable reading revision lineage")
	}
	return &x, nil
}

func readingSelection(ctx context.Context, store artifact.Store, b hfPlanRecord) (assetRevealApproval, []materialReadWindow, error) {
	var a assetRevealApproval
	if b.AssetEvidence == nil {
		return a, nil, errors.New("reading preflight needs staged materials")
	}
	e, err := readFineAssetEvidence(ctx, store, *b.AssetEvidence)
	if err != nil {
		return a, nil, err
	}
	if e.RevealApproval == nil {
		return a, nil, errors.New("missing independent reading/reveal input")
	}
	a, err = readPrivateCarryJSON[assetRevealApproval](ctx, store, *e.RevealApproval, 32<<10)
	if err != nil {
		return a, nil, err
	}
	var carried []privateCarryWindow
	if e.CarryApproval != nil {
		approval, err := readPrivateCarryJSON[privateCarryApproval](ctx, store, *e.CarryApproval, 24<<10)
		if err != nil {
			return a, nil, err
		}
		lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, e.Library, maxArtifact)
		if err != nil {
			return a, nil, err
		}
		rule, err := readRuleResolution(ctx, store, *b.TemplateRule)
		if err != nil {
			return a, nil, err
		}
		inv, err := readFilmCoverage(ctx, store, b)
		if err != nil {
			return a, nil, err
		}
		clock, err := loadDirectorClock(ctx, store, b)
		if err != nil {
			return a, nil, err
		}
		carried, err = compilePrivateCarry(approval, b, clock, lib, rule.Selection.Digest, e.Library, inv.CueIntents)
		if err != nil {
			return a, nil, err
		}
	}
	ws, err := materialReadingWindows(ctx, store, b, a, carried)
	return a, ws, err
}

func resumeReadingSelection(ctx context.Context, store artifact.Store, readyPath string, prepared productionValues, parent artifact.Ref, prior hfPlanRecord, r productionResources, prepare func() (productionValues, error)) (productionValues, error) {
	old, ws, err := readingSelection(ctx, store, prior)
	if err != nil {
		return nil, err
	}
	failed := shortReadings(ws)
	path := readyPath + ".reading-revision.json"
	released, err := readRelease(path, parent)
	if err != nil {
		return nil, err
	}
	if len(failed) == 0 {
		if released != nil {
			return nil, errors.New("unexpected reading revision on a passing parent")
		}
		return prepared, nil
	}
	verify := func(newRef artifact.Ref) error {
		b, err := artifact.ReadJSON[hfPlanRecord](ctx, store, newRef, maxArtifact)
		if err != nil {
			return err
		}
		// Only the asset-evidence pointer may vary. The plan (including actual staged pixels), caption, clock, original upstream transcript and all other identities are identical.
		oldB, newB := prior, b
		oldB.AssetEvidence, newB.AssetEvidence = nil, nil
		if !sameRecipeJSON(oldB, newB) {
			return errors.New("revised release changes immutable planning or media")
		}
		oldE, err := readFineAssetEvidence(ctx, store, *prior.AssetEvidence)
		if err != nil {
			return err
		}
		if b.AssetEvidence == nil {
			return errors.New("revision lacks evidence")
		}
		newE, err := readFineAssetEvidence(ctx, store, *b.AssetEvidence)
		if err != nil {
			return err
		}
		oldE.RevealApproval, newE.RevealApproval = nil, nil
		if !sameRecipeJSON(oldE, newE) {
			return errors.New("reading revision changed non-reading asset history")
		}
		updated, windows, err := readingSelection(ctx, store, b)
		if err != nil {
			return err
		}
		if err = checkReadingRevision(old, updated, parent, failed); err != nil {
			return err
		}
		if sh := shortReadings(windows); len(sh) > 0 {
			return sh
		}
		return nil
	}
	if released == nil {
		if r.FineAssets == nil || r.FineAssets.RevealApproval == nil {
			return nil, failed
		}
		submitted, err := readPrivateCarryJSON[assetRevealApproval](ctx, store, *r.FineAssets.RevealApproval, 32<<10)
		if err != nil {
			return nil, err
		}
		if submitted.ReadingRevision == nil {
			return nil, failed
		}
		if err = checkReadingRevision(old, submitted, parent, failed); err != nil {
			return nil, err
		}
		v, err := prepare()
		if err != nil {
			return nil, err
		}
		n, err := capabilityRef(v, "prepared_assets")
		if err != nil {
			return nil, err
		}
		if err = verify(n); err != nil {
			return nil, err
		}
		x := readingRelease{Parent: parent, Next: n}
		err = writeDecision(path, x)
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		released, err = readRelease(path, parent)
		if err != nil {
			return nil, err
		}
		if released == nil {
			return nil, errors.New("reading publication lost during race")
		}
	}
	if err = verify(released.Next); err != nil {
		return nil, err
	}
	return capabilityOutput("prepared_assets", released.Next)
}
