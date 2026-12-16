package videoingest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/fineedit"
)

func EditingAssetQueries(p EditingPlan) ([]fineassets.Query, error) {
	if !editingSemantic(p.Layout) {
		return nil, errors.New("assets require a semantic explanatory layout")
	}
	cards := []fineedit.Cue{}
	for _, c := range p.Cards {
		cards = append(cards, fineedit.Cue{Start: c.StartFrame, End: c.EndFrame, Text: c.Text})
	}
	return fineassets.Queries(p.Frames, editingCaptionCues(p), cards)
}
func validateEditingAssets(p EditingPlan) error {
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
func editingAssetFilename(i int) string { return fmt.Sprintf("illustration-%03d.jpg", i+1) }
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
	for i, a := range p.Assets {
		if err := os.WriteFile(filepath.Join(dir, editingAssetFilename(i)), a.JPEG, 0600); err != nil {
			return err
		}
	}
	return nil
}
func verifyEditingAssets(ctx context.Context, ffmpeg, output, video string, p EditingPlan) ([]fineassets.Observation, error) {
	for i, a := range p.Assets {
		path := filepath.Join(output, "assets", editingAssetFilename(i))
		h, _, err := hashSource(path, 96<<10)
		if err != nil || h != a.SHA {
			return nil, errors.New("staged illustration changed")
		}
	}
	placements := p.Assets
	if p.SceneImagesOnly {
		if p.SceneProgram == nil {
			return nil, errors.New("scene-bound images require a validated scene program")
		}
		placements = nil
		for _, s := range p.SceneProgram.Scenes {
			for _, l := range s.Layers {
				if l.Kind != "image" {
					continue
				}
				a := p.Assets[l.Asset-1]
				a.Start, a.End = s.StartFrame+int64(l.Delay), s.StartFrame+sceneLayerEnd(l, s.EndFrame-s.StartFrame)
				placements = append(placements, a)
			}
		}
	}
	x, y := 72, 300
	if p.SceneImagesOnly {
		x, y = privatePhotoBox.X, privatePhotoBox.Y
	}
	obs, err := fineassets.MeasureAt(ctx, ffmpeg, video, placements, x, y)
	if err != nil {
		return nil, err
	}
	for _, o := range obs {
		if !o.Passed {
			return obs, errors.New("rendered illustration differs from staged image")
		}
	}
	return obs, nil
}
