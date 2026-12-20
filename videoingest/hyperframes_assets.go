package videoingest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/fineedit"
)

func EditingAssetQueries(p EditingPlan) ([]fineassets.Query, error) {
	if !editingSemantic(p.Layout) {
		return nil, errors.New("assets require a semantic explanatory layout")
	}
	if p.SceneAssetQueryPolicy != "" {
		if p.SceneAssetQueryPolicy != fineassets.SceneCaptionRanker || !p.SceneImagesOnly {
			return nil, errors.New("invalid scene asset query policy")
		}
		return fineassets.SceneCaptionQueries(p.Frames, editingCaptionCues(p))
	}
	cards := []fineedit.Cue{}
	for _, c := range p.Cards {
		cards = append(cards, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	return fineassets.Queries(p.Frames, editingCaptionCues(p), cards)
}
func validateEditingAssets(p EditingPlan) error {
	if p.SceneAssetQueryPolicy != "" {
		if !editingSemantic(p.Layout) || !p.SceneImagesOnly || p.SceneAssetQueryPolicy != fineassets.SceneCaptionRanker {
			return errors.New("invalid scene asset query policy")
		}
		return fineassets.ValidateSceneCaptionPlacements(p.Frames, editingCaptionCues(p), p.Assets)
	}
	if len(p.Assets) == 0 {
		return nil
	}
	if !editingSemantic(p.Layout) {
		return errors.New("assets require a semantic explanatory layout")
	}
	cards := []fineedit.Cue{}
	for _, c := range p.Cards {
		cards = append(cards, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	return fineassets.ValidatePlacements(p.Frames, editingCaptionCues(p), cards, p.Assets)
}
func editingAssetFilename(i int) string    { return fmt.Sprintf("illustration-%03d.jpg", i+1) }
func editingDocumentFilename(i int) string { return fmt.Sprintf("chapter-document-%03d.jpg", i+1) }
func compileEditingAssets(b *strings.Builder, p EditingPlan) {
	if p.SceneImagesOnly {
		return
	}
	for i, a := range p.Assets {
		if a.Motion {
			for j, stage := range fineassets.MotionStages(a) {
				fmt.Fprintf(b, "<img id=\"illustration-%03d-%02d\" class=\"clip\" src=\"assets/%s\" style=\"left:72px;top:300px;width:576px;height:300px;z-index:2;opacity:%.2f\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"3\" alt=\"\">", i+1, j+1, editingAssetFilename(i), float64(stage.Opacity)/100, hfSeconds(stage.Start), hfSeconds(stage.End-stage.Start))
			}
		} else {
			fmt.Fprintf(b, "<img id=\"illustration-%03d\" class=\"clip\" src=\"assets/%s\" style=\"left:72px;top:300px;width:576px;height:300px;z-index:2\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"3\" alt=\"\">", i+1, editingAssetFilename(i), hfSeconds(a.Start), hfSeconds(a.End-a.Start))
		}
		if a.Synthetic {
			fmt.Fprintf(b, "<div id=\"illustration-label-%03d\" class=\"clip\" style=\"left:72px;top:604px;width:576px;height:30px;text-align:center;color:#cbd5e1;font-size:20px;z-index:2\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"4\">示意图</div>", i+1, hfSeconds(a.Start), hfSeconds(a.End-a.Start))
		}
	}
}
func stageEditingAssets(dir string, p EditingPlan) error {
	for _, r := range p.PrivateImageRanges {
		if r.NativeRoute != nil && r.Start == r.NativeRoute.Start && r.NativeRoute.Spec.hasMotion() {
			clip, err := r.NativeRoute.motionProjection(p)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, NativeRouteMotionFilename), clip, 0600); err != nil {
				return err
			}
		}
	}
	for i, a := range p.Assets {
		if err := os.WriteFile(filepath.Join(dir, editingAssetFilename(i)), a.JPEG, 0600); err != nil {
			return err
		}
	}
	for _, r := range p.PrivateImageRanges {
		if d := r.Document; d != nil {
			if r.Hero || r.Asset < 1 || r.Asset > len(p.Assets) || !fineassets.ValidChapterDocumentJPEG(d.SHA256, d.JPEG) {
				return errors.New("invalid private document staging request")
			}
			if err := os.WriteFile(filepath.Join(dir, editingDocumentFilename(r.Asset-1)), d.JPEG, 0600); err != nil {
				return err
			}
		}
	}
	return nil
}
func verifyEditingAssets(ctx context.Context, ffmpeg, output, video string, p EditingPlan, route *nativeRouteMeasurement) ([]fineassets.Observation, error) {
	for i, a := range p.Assets {
		path := filepath.Join(output, "assets", editingAssetFilename(i))
		h, _, err := hashSource(path, 96<<10)
		if err != nil || h != a.SHA {
			return nil, errors.New("staged illustration changed")
		}
	}
	for _, r := range p.PrivateImageRanges {
		if d := r.Document; d != nil {
			path := filepath.Join(output, "assets", editingDocumentFilename(r.Asset-1))
			h, _, err := hashSource(path, fineassets.MaxChapterDocumentJPEG)
			if err != nil || h != d.SHA256 {
				return nil, errors.New("staged chapter document changed")
			}
		}
	}
	groups, err := editingAssetMeasurementGroups(p)
	if err != nil {
		return nil, err
	}
	obs, err := VerifySpatialPhotoPixels(ctx, ffmpeg, video, p)
	if err != nil {
		return nil, err
	}
	native, err := route.measure(ctx, ffmpeg, output, video, p)
	if err != nil {
		return nil, err
	}
	obs = append(obs, native...)
	states, err := p.TableStates()
	if err != nil {
		return nil, err
	}
	source := filepath.Join(output, "assets", "presenter.mp4")
	if err := verifyLedgerPresenterContinuity(ctx, ffmpeg, video, source, p); err != nil {
		return nil, err
	}
	if err := verifyOpeningLedgerExhibit(ctx, ffmpeg, video, source, p); err != nil {
		return nil, err
	}
	for _, s := range states {
		if s.Asset == 0 {
			continue
		}
		raw, err := s.ReferenceJPEG(ctx, ffmpeg)
		if err != nil {
			return nil, err
		}
		a := p.Assets[s.Asset-1]
		a.JPEG, a.SHA, a.Start, a.End = raw, fineassets.Digest(raw), s.Start, s.End
		a.Motion = false
		if s.Continuous {
			o, err := measureContinuousLedgerRow(ctx, ffmpeg, video, s, raw, a.ID, a.SHA)
			if err != nil || !o.Passed {
				return nil, fmt.Errorf("continuous foreground ledger midpoint is unreadable at frame %d: %v", o.Frame, err)
			}
			obs = append(obs, o)
			continue
		}
		if s.WitnessedAccent != "" {
			if err := checkPhoneLedgerAccent(ctx, ffmpeg, video, s, raw); err != nil {
				return nil, err
			}
		}
		box := s.Box()
		measured, err := fineassets.MeasureRect(ctx, ffmpeg, video, []fineassets.Placement{a}, box.X, box.Y, box.W, box.H)
		if err != nil {
			return nil, err
		}
		obs = append(obs, measured...)
	}
	for _, group := range groups {
		c := group.crop
		measurements, err := fineassets.MeasureRect(ctx, ffmpeg, video, group.placements, c.x, c.y, c.w, c.h)
		if err != nil {
			return nil, err
		}
		obs = append(obs, measurements...)
	}
	if p.SceneImagesOnly {
		sort.SliceStable(obs, func(i, j int) bool { return obs[i].Frame < obs[j].Frame })
	}
	for _, o := range obs {
		if !o.Passed {
			return obs, errors.New("rendered illustration differs from staged image")
		}
	}
	return obs, nil
}

// Separate render crops without resetting the global verification budget.
type editingAssetCrop struct{ x, y, w, h int }

type editingAssetMeasurementGroup struct {
	crop       editingAssetCrop
	placements []fineassets.Placement
}

func editingAssetMeasurementGroups(p EditingPlan) ([]editingAssetMeasurementGroup, error) {
	if !p.SceneImagesOnly {
		return []editingAssetMeasurementGroup{{editingAssetCrop{72, 300, 576, 300}, p.Assets}}, nil
	}
	if p.SceneProgram == nil {
		return nil, errors.New("scene-bound images require a validated scene program")
	}
	var groups []editingAssetMeasurementGroup
	byCrop := make(map[editingAssetCrop]int)
	count := 0
	for _, s := range p.SceneProgram.Scenes {
		for _, l := range s.Layers {
			if l.Kind != "image" {
				continue
			}
			count++
			if count > fineassets.MaxPlacements || l.Asset < 1 || l.Asset > len(p.Assets) {
				return nil, errors.New("invalid scene-bound image verification request")
			}
			if p.IsTableAsset(l.Asset) {
				continue
			}
			a := p.Assets[l.Asset-1]
			a.Start, a.End = s.StartFrame+int64(l.Delay), s.StartFrame+sceneLayerEnd(l, s.EndFrame-s.StartFrame)
			view := privateImageRangeAt(p, l.Asset, a.Start, a.End)
			if view.Matte != nil || view.NativeRoute != nil {
				// Validated as both exact subject and replaced exterior, not
				// as an unmodified rectangular JPEG.
				continue
			}
			c := editingAssetCrop{l.Box.X, l.Box.Y, l.Box.W, l.Box.H}
			at, ok := byCrop[c]
			if !ok {
				at = len(groups)
				byCrop[c] = at
				groups = append(groups, editingAssetMeasurementGroup{crop: c})
			}
			if e := view.EvidenceScene; e != nil {
				a.SHA, a.JPEG = e.CropSHA, e.Crop
			}
			if d := privateChapterDocumentAt(p, l.Asset, a.Start, a.End); d != nil {
				box := PrivateChapterDocumentBox()
				if privateImageRangeAt(p, l.Asset, a.Start, a.End).Comparison {
					box, _ = PrivateDocumentaryComparisonBoxes()
				}
				if l.Box != box || !fineassets.ValidChapterDocumentJPEG(d.SHA256, d.JPEG) {
					return nil, errors.New("invalid chapter document measurement request")
				}
				a.SHA, a.JPEG = d.SHA256, d.JPEG
			}
			groups[at].placements = append(groups[at].placements, a)
		}
	}
	return groups, nil
}
