package videoingest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/fineassets"
)

const OpeningLedgerExhibitSchema = "agentfactory.opening-ledger-exhibit/v1"
const openingLedgerExhibitFilename = "opening-ledger-prop.png"
const MaxOpeningLedgerProjection = 512 << 10

// OpeningLedgerSpec authorizes one sourced illustrative object. It cannot
// add captions, scene code, new evidence, or an independent presenter clock.
type OpeningLedgerSpec struct {
	Schema     string                 `json:"schema"`
	Roughcut   string                 `json:"roughcut_sha256"`
	Rule       string                 `json:"rule_sha256"`
	Placement  string                 `json:"placement"`
	Photo      NativeRoutePhotoSource `json:"photo"`
	Projection NativeRoutePhotoFile   `json:"projection"`
}

type OpeningLedgerExhibit struct {
	Spec OpeningLedgerSpec `json:"spec"`
	PNG  []byte            `json:"verified_png"`

	// Host-only after the private prefix's original A/V has been verified.
	previewParent string
}

var openingLedgerPropBox = SceneBox{X: 512, Y: 316, W: 204, H: 172}

func (s OpeningLedgerSpec) Validate() error {
	u, err := url.Parse(s.Photo.Page)
	if s.Schema != OpeningLedgerExhibitSchema || !nativeRouteSHA.MatchString(s.Roughcut) || !nativeRouteSHA.MatchString(s.Rule) ||
		s.Placement != "right_room_shelf" || s.Photo.Use != "generic_illustration_not_supplier" ||
		err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		!routePhotoRef(s.Photo.Original, MaxNativeRoutePhotoOriginal) ||
		s.Photo.License != "CC0-1.0" || s.Photo.LicenseURL != "https://creativecommons.org/publicdomain/zero/1.0/" ||
		!evidenceText(s.Photo.Title, 120) || !evidenceText(s.Photo.Author, 100) || !evidenceText(s.Photo.Changes, 190) ||
		s.Photo.Crop[0] < 0 || s.Photo.Crop[1] < 0 || s.Photo.Crop[2] < 160 || s.Photo.Crop[3] < 160 ||
		s.Projection.Ref().Validate() != nil || s.Projection.MediaType != "image/png" || s.Projection.Size < 1 ||
		s.Projection.Size > MaxOpeningLedgerProjection || s.Projection.SHA256 == s.Photo.Original.SHA256 {
		return errors.New("opening shelf prop requires the exact source, rule, approved CC0 crop and illustrative transparent projection")
	}
	return nil
}

func (e *OpeningLedgerExhibit) window(p EditingPlan) (int64, error) {
	if !p.LedgerContinuity || !p.SceneImagesOnly || p.SceneProgram == nil || !EditingLayoutValid(p.Layout) ||
		(p.SourceSHA256 != e.Spec.Roughcut && (e.previewParent != e.Spec.Roughcut || p.Frames != openingLedgerSampleFrames)) || len(p.SourceTables) == 0 ||
		len(p.SourceTables[0].Rows) == 0 || p.OpeningBackdrop != nil || p.ChapterPreview != nil || p.DataCardPreview != nil {
		return 0, errors.New("opening prop requires the matching private same-camera native first table")
	}
	rows := p.SourceTables[0].Rows
	clear := rows[len(rows)-1].Until
	if p.SourceTables[0].Open < 0 || rows[0].Reveal <= p.SourceTables[0].Open || clear > 150 || clear >= p.Frames {
		return 0, errors.New("opening prop cannot extend beyond the approved first five seconds or move its table clock")
	}
	for _, s := range p.SceneProgram.Scenes {
		if s.StartFrame >= clear {
			break
		}
		visual := privateImageRangeScene(p, s)
		if s.Presenter != FullScenePresenter() || s.PresenterContinuity != nil || s.StylePresenterFit ||
			len(s.PresenterMotion) != 0 || s.FlashFrames != 0 || s.BackdropBlur != 0 || s.PrivatePresenterDuringVisual ||
			(visual.Asset != 0 && !p.IsTableAsset(visual.Asset)) {
			return 0, errors.New("opening prop cannot share a cutaway, replaced room or second presenter")
		}
		for _, l := range s.Layers {
			if !p.IsTableAsset(l.Asset) {
				return 0, errors.New("opening prop cannot displace another required visual layer")
			}
		}
	}
	return clear, nil
}

type openingLedgerPixel struct {
	offset int
	want   [3]byte
}

func (e *OpeningLedgerExhibit) witness() ([]openingLedgerPixel, error) {
	if err := e.Spec.Validate(); err != nil {
		return nil, err
	}
	box := openingLedgerPropBox
	if int64(len(e.PNG)) != e.Spec.Projection.Size || fineassets.Digest(e.PNG) != e.Spec.Projection.SHA256 {
		return nil, errors.New("opening physical projection differs from its pin")
	}
	info, err := png.DecodeConfig(bytes.NewReader(e.PNG))
	if err != nil || info.Width != box.W || info.Height != box.H {
		return nil, errors.New("opening physical projection needs the bounded shelf raster")
	}
	im, err := png.Decode(bytes.NewReader(e.PNG))
	if err != nil {
		return nil, err
	}
	var out []openingLedgerPixel
	x0, y0, x1, y1 := box.W/4, box.H/4, -1, -1
	for y := 0; y < box.H/4; y++ {
		for x := 0; x < box.W/4; x++ {
			var rgb [3]uint32
			opaque := true
			for dy := range 4 {
				for dx := range 4 {
					r, g, b, a := im.At(4*x+dx, 4*y+dy).RGBA()
					opaque = opaque && a == 65535
					rgb[0], rgb[1], rgb[2] = rgb[0]+r, rgb[1]+g, rgb[2]+b
				}
			}
			if opaque {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
				out = append(out, openingLedgerPixel{
					offset: 3 * ((box.Y/4+y)*routeMotionWidth + box.X/4 + x),
					want:   [3]byte{byte(rgb[0] >> 12), byte(rgb[1] >> 12), byte(rgb[2] >> 12)},
				})
			}
		}
	}
	frameArea := (x1 - x0 + 1) * (y1 - y0 + 1)
	if len(out) < 100 || len(out) > box.W*box.H/32 || x1-x0 < 19 || y1-y0 < 7 || len(out)*100 > frameArea*90 {
		return nil, errors.New("opening prop must have real subject pixels and a substantial transparent exterior, not an opaque card")
	}
	return out, nil
}

func (e *OpeningLedgerExhibit) validate(p EditingPlan) error {
	if e == nil {
		return nil
	}
	if _, err := e.window(p); err != nil {
		return err
	}
	_, err := e.witness()
	return err
}

func (e *OpeningLedgerExhibit) stage(dir string, verify bool) error {
	if e == nil {
		return nil
	}
	name := filepath.Join(dir, openingLedgerExhibitFilename)
	if !verify {
		return os.WriteFile(name, e.PNG, 0600)
	}
	got, _, err := hashSource(name, MaxOpeningLedgerProjection)
	if err != nil || got != e.Spec.Projection.SHA256 {
		return errors.New("opening prop changed during the authorized native render")
	}
	return nil
}

func compileOpeningLedgerExhibit(b io.Writer, p EditingPlan) {
	if e := p.OpeningLedgerExhibit; e != nil {
		clear, _ := e.window(p) // CompileHyperFrames already validated this exact plan.
		box := openingLedgerPropBox
		fmt.Fprintf(b, `<img id="opening-ledger-exhibit" class="clip" data-start="0" data-duration="%s" data-track-index="72" data-layout-allow-overlap="true" src="assets/%s" alt="实物示意，非所述厂商" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:28">`,
			hfSeconds(clear), openingLedgerExhibitFilename, box.X, box.Y, box.W, box.H)
		fmt.Fprintf(b, `<div id="opening-ledger-illustration-note" class="clip" data-start="0" data-duration="%s" data-track-index="73" data-layout-allow-overlap="true" style="right:94px;top:493px;width:124px;z-index:29;color:#FFFFFF;background:#1B201F;border-radius:4px;padding:3px 4px;line-height:1.1;font-size:20px;text-align:center">实物示意<br>非所述厂商</div>`, hfSeconds(clear))
	}
}

func openingLedgerExhibitFrame(actual, source []byte, subject []openingLedgerPixel, active bool) bool {
	// This geometric probe protects the single original speaker and is not a detector.
	if ledgerContinuityDistance(actual, source, ledgerContinuityArea{43, 104, 124, 193}) > 9 {
		return false
	}
	if !active {
		return ledgerContinuityDistance(actual, source, ledgerContinuityArea{128, 79, 179, 130}) <= 8
	}
	var hit, visible int
	for _, w := range subject {
		k := w.offset
		as := [3]int{int(actual[k]), int(actual[k+1]), int(actual[k+2])}
		if matteColorDistance(actual[k:k+3], [3]int{int(w.want[0]), int(w.want[1]), int(w.want[2])}) <= 40*40 {
			hit++
		}
		if matteColorDistance(source[k:k+3], as) >= 26*26 {
			visible++
		}
	}
	return hit*10 >= 8*len(subject) && visible*4 >= len(subject)
}

func verifyOpeningLedgerExhibit(ctx context.Context, ffmpeg, video, source string, p EditingPlan) error {
	e := p.OpeningLedgerExhibit
	if e == nil {
		return nil
	}
	clear, err := e.window(p)
	if err != nil {
		return err
	}
	subject, err := e.witness()
	if err != nil {
		return err
	}
	filter := fmt.Sprintf("select='between(n,0,%d)'", clear)
	ref, err := startRouteMotionDecode(ctx, ffmpeg, source, filter+",scale=720:1280:force_original_aspect_ratio=increase,crop=720:1280")
	if err != nil {
		return err
	}
	defer ref.stop()
	got, err := startRouteMotionDecode(ctx, ffmpeg, video, filter)
	if err != nil {
		return err
	}
	defer got.stop()
	a, b := make([]byte, routeMotionFrameBytes), make([]byte, routeMotionFrameBytes)
	for n := int64(0); n <= clear; n++ {
		if _, err := io.ReadFull(ref.out, a); err != nil {
			return fmt.Errorf("opening same-camera source frame %d: %w", n, err)
		}
		if _, err := io.ReadFull(got.out, b); err != nil {
			return fmt.Errorf("opening shelf output frame %d: %w", n, err)
		}
		if !openingLedgerExhibitFrame(b, a, subject, n < clear) {
			return fmt.Errorf("opening phone frame %d lost source presenter or physical prop, or retained a stale prop after the table", n)
		}
	}
	return errors.Join(ref.done(), got.done())
}
