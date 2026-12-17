package videoingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
)

// OpeningBackdrop is a host-only rendering lane for a verified preview.
// It is intentionally not part of a model Scene or serialized editing plan.
type OpeningBackdrop struct {
	Intro, Foreground, Pivot, Release int64
	ImageSHA256                       string
	Image                             []byte
	Style                             *OpeningForegroundStyle
}

// OpeningForegroundStyle is passed only after the host verifies a versioned
// reference witness and a separate approval of a crop on this new source.
type OpeningForegroundStyle struct {
	CenterX      int              `json:"center_x_permille"`
	CenterY      int              `json:"center_y_permille"`
	Diameter     int              `json:"diameter_width_permille"`
	Blur         int              `json:"blur_px"`
	Brightness   int              `json:"brightness_percent"`
	Crop         OpeningInputCrop `json:"input_crop"`
	SourceWidth  int              `json:"-"`
	SourceHeight int              `json:"-"`
}
type OpeningInputCrop struct {
	X    int `json:"x"`
	Y    int `json:"y"`
	Size int `json:"size"`
}

func (s *OpeningForegroundStyle) valid() bool {
	if s == nil {
		return true
	}
	r := s.Crop
	d := 720 * s.Diameter / 1000
	cx, cy := 720*s.CenterX/1000, 1280*s.CenterY/1000
	return s.CenterX >= 300 && s.CenterX <= 700 && s.CenterY >= 300 && s.CenterY <= 570 &&
		s.Diameter >= 350 && s.Diameter <= 580 && cx-d/2 >= 0 && cx+d/2 <= 720 && cy-d/2 >= 0 && cy+d/2 <= 1000 &&
		s.Blur >= 1 && s.Blur <= 24 && s.Brightness >= 45 && s.Brightness <= 95 &&
		r.X >= 0 && r.Y >= 0 && r.Size >= 160 && r.Size <= s.SourceWidth &&
		r.X <= s.SourceWidth-r.Size && r.Y <= s.SourceHeight-r.Size
}

func (a *OpeningBackdrop) validate(p EditingPlan) error {
	if a == nil {
		return nil
	}
	if p.SceneProgram != nil || p.SceneImagesOnly || len(p.Assets) != 0 || len(p.Cards) != 0 || p.Layout != "full" ||
		a.Intro < 6 || a.Foreground-a.Intro < 6 || a.Pivot-a.Foreground < 6 || a.Release-a.Pivot < 6 ||
		a.Release > p.Frames-6 || a.Release-a.Intro > 360 || len(a.Image) == 0 || len(a.Image) > 24<<20 || !a.Style.valid() {
		return errors.New("unsupported or overlapping host opening lane")
	}
	sum := sha256.Sum256(a.Image)
	cfg, codec, e := image.DecodeConfig(bytes.NewReader(a.Image))
	if hex.EncodeToString(sum[:]) != a.ImageSHA256 || e != nil || (codec != "png" && codec != "jpeg") ||
		cfg.Width < 160 || cfg.Height < 160 || cfg.Width > 4096 || cfg.Height > 4096 {
		return errors.New("host opening backdrop pixels are missing, changed or unsupported")
	}
	return nil
}
func (a *OpeningBackdrop) filename() string {
	if len(a.Image) > 0 && a.Image[0] == 0x89 {
		return "opening-approved-backdrop.png"
	}
	return "opening-approved-backdrop.jpg"
}
func (a *OpeningBackdrop) stage(dir string) error {
	if a == nil {
		return nil
	}
	return os.WriteFile(filepath.Join(dir, a.filename()), a.Image, 0600)
}
func (a *OpeningBackdrop) verifyStaged(dir string) error {
	if a == nil {
		return nil
	}
	sha, _, e := hashSource(filepath.Join(dir, a.filename()), 24<<20)
	if e != nil || sha != a.ImageSHA256 {
		return errors.New("host opening backdrop changed during rendering")
	}
	return nil
}

func compileOpeningBackdrop(b *strings.Builder, p EditingPlan) {
	var timeline strings.Builder
	emitOpeningBackdrop(b, &timeline, p.OpeningBackdrop, "opening-backdrop")
	emitHostTimeline(b, &timeline)
}
func emitOpeningBackdrop(b, timeline *strings.Builder, a *OpeningBackdrop, id string) {
	fmt.Fprintf(b, `<img id="%s" class="clip" src="assets/%s" style="left:0;top:0;width:720px;height:1280px;object-fit:cover;z-index:0" data-start="%s" data-duration="%s" data-track-index="32" data-layout-allow-overlap="true" alt="">`,
		id, a.filename(), hfSeconds(a.Intro), hfSeconds(a.Release-a.Intro))
	// No layer changes at the spoken pivot. Ownership is one presenter clip,
	// gated by visibility only, so there is exactly one continuous source audio.
	fmt.Fprintf(timeline, `tl.set('#presenter-wrap',{opacity:0},%s);`, gsapFrameTime(a.Intro))
	if a.Style == nil {
		compileOpeningPresenterBox(timeline, SceneBox{X: 207, Y: 145, W: 306, H: 544}, a.Foreground)
		compileOpeningPresenterBox(timeline, FullScenePresenter(), a.Release)
	} else {
		s := a.Style
		d := 720 * s.Diameter / 1000
		cx, cy := 720*s.CenterX/1000, 1280*s.CenterY/1000
		q := float64(d) / float64(s.Crop.Size)
		enter, exit := gsapFrameTime(a.Foreground), gsapFrameTime(a.Release)
		compileOpeningPresenterBox(timeline, SceneBox{X: cx - d/2, Y: cy - d/2, W: d, H: d, Radius: d / 2}, a.Foreground)
		fmt.Fprintf(timeline, "tl.set('#presenter',{left:%.4f,top:%.4f,width:%.4f,height:%.4f,objectFit:'fill'},%s);",
			-float64(s.Crop.X)*q, -float64(s.Crop.Y)*q, float64(s.SourceWidth)*q, float64(s.SourceHeight)*q, enter)
		fmt.Fprintf(timeline, "tl.set('#%s',{filter:'blur(%dpx) brightness(%.2f)'},%s);", id, s.Blur, float64(s.Brightness)/100, enter)
		compileOpeningPresenterBox(timeline, FullScenePresenter(), a.Release)
		fmt.Fprintf(timeline, "tl.set('#presenter',{left:0,top:0,width:'100%%',height:'100%%',objectFit:'cover'},%s);", exit)
	}
}

func compileOpeningPresenterBox(b *strings.Builder, box SceneBox, frame int64) {
	fmt.Fprintf(b, "tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,opacity:1},%s);", box.X, box.Y, box.W, box.H, box.Radius, gsapFrameTime(frame))
}
