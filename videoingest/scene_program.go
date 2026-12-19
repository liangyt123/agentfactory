package videoingest

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/fineassets"
)

// SceneProgram is a task-local declarative composition, not an admitted skill.
// It allows new arrangements of bounded primitives without executing model code.
type SceneProgram struct {
	Scenes []Scene `json:"scenes"`
}

type Scene struct {
	StartFrame                   int64                `json:"start_frame"`
	EndFrame                     int64                `json:"end_frame"`
	Presenter                    SceneBox             `json:"presenter"`
	Background                   string               `json:"background"`
	Layers                       []SceneLayer         `json:"layers"`
	BackdropBlur                 int                  `json:"backdrop_blur,omitempty"`
	FlashFrames                  int                  `json:"flash_frames,omitempty"`
	StylePresenterFit            bool                 `json:"style_presenter_fit,omitempty"`
	PresenterContinuity          *PresenterContinuity `json:"presenter_continuity,omitempty"`
	PresenterMotion              []SceneKey           `json:"presenter_motion,omitempty"`
	PrivatePresenterDuringVisual bool                 `json:"private_presenter_during_visual,omitempty"`
}

type SceneBox struct {
	X        int `json:"x"`
	Y        int `json:"y"`
	W        int `json:"width"`
	H        int `json:"height"`
	Radius   int `json:"radius"`
	Rotation int `json:"entry_rotation"`
	Entry    int `json:"entry_frames"`
}

type SceneLayer struct {
	AssetRole string        `json:"asset_role,omitempty"`
	Kind      string        `json:"kind"`
	Box       SceneBox      `json:"box"`
	Color     string        `json:"color"`
	Text      string        `json:"text"`
	Delay     int           `json:"delay_frames"`
	MoveX     int           `json:"entry_x"`
	MoveY     int           `json:"entry_y"`
	End       int           `json:"end_offset,omitempty"`
	Depth     int           `json:"depth,omitempty"`
	Shadow    bool          `json:"shadow,omitempty"`
	Asset     int           `json:"asset_index,omitempty"`
	Keyframes []SceneKey    `json:"keyframes,omitempty"`
	Graphic   *SceneGraphic `json:"graphic,omitempty"`
}

// SceneGraphic is a bounded, declarative SVG scene. Coordinates use a 0..1000
// viewBox so the same source-bound diagram scales to any layer box. It contains
// no SVG, CSS, path data, URLs or executable markup from the planner.
type SceneGraphic struct {
	Elements []SceneGraphicElement `json:"elements"`
}

type SceneGraphicElement struct {
	Kind        string `json:"kind"`
	X           int    `json:"x"`
	Y           int    `json:"y"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
	Color       string `json:"color,omitempty"`
	Stroke      string `json:"stroke,omitempty"`
	StrokeWidth int    `json:"stroke_width,omitempty"`
	Text        string `json:"text,omitempty"`
	FontSize    int    `json:"font_size,omitempty"`
}

// SceneGeometryLimits is the renderer's current per-scene geometry contract.
type SceneGeometryLimits struct {
	CanvasWidth          int                 `json:"canvas_width"`
	CanvasHeight         int                 `json:"canvas_height"`
	LayerMaxY            int                 `json:"layer_max_y"`
	MinBoxSize           int                 `json:"minimum_box_size"`
	MinAccentWidth       int                 `json:"minimum_accent_thickness"`
	MinAccentLength      int                 `json:"minimum_accent_length"`
	MinAccentRatio       int                 `json:"minimum_accent_aspect_ratio"`
	MaxLayers            int                 `json:"max_layers"`
	MaxEntryFrames       int                 `json:"max_entry_frames"`
	MaxGraphicElements   int                 `json:"max_graphic_elements"`
	GraphicCoordinateMax int                 `json:"graphic_coordinate_max"`
	GraphicKinds         []string            `json:"graphic_kinds"`
	Keyframes            SceneKeyframeLimits `json:"keyframes"`
}

type SceneKeyframeLimits struct {
	MinCount           int      `json:"min_count"`
	MaxCount           int      `json:"max_count"`
	FirstFrame         int      `json:"first_frame"`
	MaxX               int      `json:"max_abs_x"`
	MaxY               int      `json:"max_abs_y"`
	MaxZ               int      `json:"max_abs_z"`
	MaxRotateX         int      `json:"max_abs_rotate_x"`
	MaxRotateY         int      `json:"max_abs_rotate_y"`
	MaxRotateZ         int      `json:"max_abs_rotate_z"`
	MinScalePercent    int      `json:"min_scale_percent"`
	MaxScalePercent    int      `json:"max_scale_percent"`
	MinOpacityPercent  int      `json:"min_opacity_percent"`
	MaxOpacityPercent  int      `json:"max_opacity_percent"`
	EntryFramesMustBe0 bool     `json:"entry_frames_must_be_zero"`
	AllowedEase        []string `json:"allowed_ease"`
}

func SceneGeometryContract() SceneGeometryLimits {
	return SceneGeometryLimits{
		CanvasWidth: 720, CanvasHeight: 1280, LayerMaxY: 1000, MinBoxSize: 20,
		MinAccentWidth: 4, MinAccentLength: 20, MinAccentRatio: 4, MaxLayers: 12, MaxEntryFrames: 30,
		MaxGraphicElements: 24, GraphicCoordinateMax: 1000, GraphicKinds: []string{"rect", "circle", "line", "arrow", "text"},
		Keyframes: SceneKeyframeLimits{
			MinCount: 2, MaxCount: 12, FirstFrame: 0, MaxX: 1000, MaxY: 1280, MaxZ: 400,
			MaxRotateX: 180, MaxRotateY: 180, MaxRotateZ: 360,
			MinScalePercent: 10, MaxScalePercent: 250, MinOpacityPercent: 0, MaxOpacityPercent: 100,
			EntryFramesMustBe0: true, AllowedEase: []string{"none", "power2.out", "power2.inOut", "power3.out"},
		},
	}
}

var sceneColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func validSceneBox(b SceneBox, height int, frames int64) bool {
	limits := SceneGeometryContract()
	return validSceneBoxWithSizeRule(b, height, frames, b.W >= limits.MinBoxSize && b.H >= limits.MinBoxSize)
}

func validSceneLayerBox(b SceneBox, height int, frames int64, kind string) bool {
	limits := SceneGeometryContract()
	minimumSizeOK := b.W >= limits.MinBoxSize && b.H >= limits.MinBoxSize
	if !minimumSizeOK && (kind == "shape" || kind == "beam") {
		shortSide, longSide := min(b.W, b.H), max(b.W, b.H)
		minimumSizeOK = shortSide >= limits.MinAccentWidth && longSide >= limits.MinAccentLength && longSide >= shortSide*limits.MinAccentRatio
	}
	return validSceneBoxWithSizeRule(b, height, frames, minimumSizeOK)
}

func validSceneBoxWithSizeRule(b SceneBox, height int, frames int64, minimumSizeOK bool) bool {
	limits := SceneGeometryContract()
	return b.X >= 0 && b.Y >= 0 && minimumSizeOK &&
		b.W <= limits.CanvasWidth && b.H <= height && b.X <= limits.CanvasWidth-b.W && b.Y <= height-b.H &&
		b.Radius >= 0 && b.Radius <= min(b.W, b.H)/2 &&
		b.Rotation >= -180 && b.Rotation <= 180 && b.Entry >= 0 &&
		b.Entry <= limits.MaxEntryFrames && int64(b.Entry) < frames
}

// Report numerical evidence from the same limits used by validation. No
// source text or media contents are included in errors.
func sceneBoxError(scene, layer int, b SceneBox, height int, frames int64) error {
	limits := SceneGeometryContract()
	return fmt.Errorf("scene %d layer %d invalid box x=%d y=%d width=%d height=%d radius=%d rotation=%d entry=%d; bounds min_size=%d max_width=%d max_height=%d max_x=%d max_y=%d max_radius=%d rotation_range=-180..180 max_entry=%d available_frames=%d",
		scene, layer, b.X, b.Y, b.W, b.H, b.Radius, b.Rotation, b.Entry, limits.MinBoxSize,
		limits.CanvasWidth, height, limits.CanvasWidth-b.W, height-b.H, min(b.W, b.H)/2, limits.MaxEntryFrames, frames)
}

func sceneLayerBoxError(scene, layer int, b SceneBox, height int, frames int64, kind string) error {
	limits := SceneGeometryContract()
	return fmt.Errorf("scene %d layer %d invalid %s box x=%d y=%d width=%d height=%d radius=%d rotation=%d entry=%d; minimum is %dx%d, except shape/beam accent lines require short_side>=%d long_side>=%d aspect_ratio>=%d; bounds max_width=%d max_height=%d max_x=%d max_y=%d max_radius=%d rotation_range=-180..180 max_entry=%d available_frames=%d",
		scene, layer, kind, b.X, b.Y, b.W, b.H, b.Radius, b.Rotation, b.Entry,
		limits.MinBoxSize, limits.MinBoxSize, limits.MinAccentWidth, limits.MinAccentLength, limits.MinAccentRatio,
		limits.CanvasWidth, height, limits.CanvasWidth-b.W, height-b.H, min(b.W, b.H)/2, limits.MaxEntryFrames, frames)
}

func validateSceneGraphic(g SceneGraphic, plan EditingPlan, startFrame, endFrame int64) error {
	if len(g.Elements) == 0 || len(g.Elements) > 24 {
		return errors.New("infographic must contain 1..24 typed elements")
	}
	for i, e := range g.Elements {
		if e.X < 0 || e.X > 1000 || e.Y < 0 || e.Y > 1000 || e.StrokeWidth < 0 || e.StrokeWidth > 40 ||
			(e.Color != "" && !sceneColor.MatchString(e.Color)) || (e.Stroke != "" && !sceneColor.MatchString(e.Stroke)) {
			return fmt.Errorf("infographic element %d has invalid coordinates, stroke width, or color", i)
		}
		switch e.Kind {
		case "rect", "circle":
			if e.Width < 1 || e.Width > 1000-e.X || e.Height < 1 || e.Height > 1000-e.Y || e.Color == "" || e.Text != "" || e.FontSize != 0 {
				return fmt.Errorf("infographic element %d has invalid %s geometry or fields", i, e.Kind)
			}
		case "line", "arrow":
			if (e.Width == 0 && e.Height == 0) || e.X+e.Width < 0 || e.X+e.Width > 1000 || e.Y+e.Height < 0 || e.Y+e.Height > 1000 ||
				e.Color == "" || e.StrokeWidth < 1 || e.Text != "" || e.FontSize != 0 {
				return fmt.Errorf("infographic element %d has invalid %s geometry or fields", i, e.Kind)
			}
		case "text":
			if e.Width < 1 || e.Height < 1 || e.Width > 1000-e.X || e.Height > 1000-e.Y || e.FontSize < 12 || e.FontSize > 80 ||
				e.Color == "" || e.Stroke != "" || strings.TrimSpace(e.Text) == "" || utf8.RuneCountInString(e.Text) > 28 {
				return fmt.Errorf("infographic text element %d has invalid geometry, style, or text length", i)
			}
			if caption, ok := sceneCaptionExactMatch(plan, startFrame, endFrame, e.Text); ok {
				return fmt.Errorf("infographic text element %d text %q duplicates complete overlapping source caption %q (start_frame=%d,end_frame=%d) in active_text_interval={start_frame:%d,end_frame:%d}; use a meaningful strict shorter exact substring, omit the text element, or remove the infographic if no source-grounded visual remains", i, e.Text, caption.Text, caption.StartFrame, caption.EndFrame, startFrame, endFrame)
			}
			if !sceneCaptionContains(plan, startFrame, endFrame, e.Text) && !plan.allowsSourceDisplay(startFrame, endFrame, e.Text) {
				captions, omitted := sceneOverlappingCaptions(plan, startFrame, endFrame, 8)
				encoded, _ := json.Marshal(captions)
				return fmt.Errorf("infographic text element %d text %q is not an exact substring of any overlapping source caption; active_text_interval={start_frame:%d,end_frame:%d} overlapping_source_captions=%s omitted_caption_count=%d. Choose a meaningful strict shorter exact excerpt from one listed caption, omit the text element, or remove the infographic if no source-grounded visual remains", i, e.Text, startFrame, endFrame, encoded, omitted)
			}
		default:
			return fmt.Errorf("infographic element %d has unsupported kind %q", i, e.Kind)
		}
	}
	return nil
}

func sceneCaptionContains(plan EditingPlan, startFrame, endFrame int64, text string) bool {
	for _, c := range plan.Captions {
		if c.StartFrame < endFrame && c.EndFrame > startFrame && strings.Contains(c.Text, text) {
			return true
		}
	}
	return false
}

func sceneCaptionIsExact(plan EditingPlan, startFrame, endFrame int64, text string) bool {
	_, ok := sceneCaptionExactMatch(plan, startFrame, endFrame, text)
	return ok
}

func sceneCaptionExactMatch(plan EditingPlan, startFrame, endFrame int64, text string) (EditingCaption, bool) {
	for _, c := range plan.Captions {
		if c.StartFrame < endFrame && c.EndFrame > startFrame && c.Text == text {
			return c, true
		}
	}
	return EditingCaption{}, false
}

func sceneOverlappingCaptions(plan EditingPlan, startFrame, endFrame int64, limit int) ([]map[string]any, int) {
	captions := []map[string]any{}
	total := 0
	for _, c := range plan.Captions {
		if c.StartFrame >= endFrame || c.EndFrame <= startFrame {
			continue
		}
		total++
		if len(captions) < limit {
			captions = append(captions, map[string]any{"start_frame": c.StartFrame, "end_frame": c.EndFrame, "text": c.Text})
		}
	}
	return captions, total - len(captions)
}

var privatePhotoBox = SceneBox{X: 72, Y: 650, W: 576, H: 300}
var privatePhotoPresenter = SceneBox{X: 207, Y: 72, W: 306, H: 544}

// Enlarged but still 48:25 like the staged 576×300 image. Its centered
// geometry stays parallel to, and clear of, the independent lower caption.
func PrivateFullGraphicBox() SceneBox { return SceneBox{X: 24, Y: 464, W: 672, H: 350} }

// Stacked source crops use the caption-independent lower graphic area.
func PrivateDocumentaryComparisonBoxes() (image, presenter SceneBox) {
	return SceneBox{X: 60, Y: 350, W: 600, H: 600}, SceneBox{X: 279, Y: 20, W: 162, H: 288}
}

var privateChapterDocumentImage = SceneBox{X: 58, Y: 250, W: 600, H: 600}
var privateChapterHeroImage = SceneBox{X: 24, Y: 84, W: 672, H: 350}
var privateChapterHeroPresenter = SceneBox{X: 243, Y: 468, W: 234, H: 416}

// PrivateChapterDocumentBox is the fixed stage for a host-approved document.
// It ends above the existing caption area without altering caption timing.
func PrivateChapterDocumentBox() SceneBox { return privateChapterDocumentImage }

// PrivateChapterHeroBoxes is an opt-in host layout for a verified chapter range.
// The image keeps the staged asset's aspect ratio and stays clear of the small
// presenter and lower caption area. The model's private image boxes never change.
func PrivateChapterHeroBoxes() (image, presenter SceneBox) {
	return privateChapterHeroImage, privateChapterHeroPresenter
}

// PrivateScenePhotoBoxes keeps the planner input and renderer on identical coordinates.
func PrivateScenePhotoBoxes() (image, presenter SceneBox) {
	return privatePhotoBox, privatePhotoPresenter
}

// CompilePrivateSceneLayout owns placement in new private-library mode.
// It never changes captions, layer timing, image identity or graphic content.
func CompilePrivateSceneLayout(s Scene) (Scene, error) {
	if len(s.Layers) > 1 {
		return s, errors.New("private-library scene permits at most one independent graphic layer")
	}
	s.PresenterMotion, s.PresenterContinuity = nil, nil
	s.FlashFrames, s.BackdropBlur, s.StylePresenterFit = 0, 0, false
	if len(s.Layers) == 0 {
		s.Presenter = FullScenePresenter()
		return s, nil
	}
	s.Presenter = privatePhotoPresenter
	s.Layers = append([]SceneLayer(nil), s.Layers...)
	l := &s.Layers[0]
	l.Box = privatePhotoBox
	l.MoveX, l.MoveY, l.Depth, l.Shadow, l.Keyframes = 0, 0, 0, false, nil
	if !PrivateScenePresenterClear(s) {
		return s, errors.New("unsupported graphic kind or unproved relation in private-library scene")
	}
	return s, nil
}

// PrivateScenePresenterClear is only for unreserved, model-authored shots.
// Clean speaker-only scenes need no separate graphics area.
// BindPrivatePresenterToVisual lets the trusted renderer hold full framing
// until the approved layer starts and return when it ends. It never moves a
// cue, changes material, relies on model motion, or introduces overlapping faces.
func BindPrivatePresenterToVisual(s Scene) (Scene, error) {
	if !PrivateScenePresenterClear(s) {
		return s, errors.New("private visual timing requires the trusted separated layout")
	}
	if len(s.Layers) == 1 {
		n := s.EndFrame - s.StartFrame
		l := s.Layers[0]
		end := sceneLayerEnd(l, n)
		if l.Delay < 0 || int64(l.Delay) >= end || end > n {
			return s, errors.New("invalid timed private visual")
		}
		s.PrivatePresenterDuringVisual = l.Delay > 0 || end < n
	}
	return s, nil
}

func PrivateScenePresenterClear(s Scene) bool {
	if len(s.Layers) == 0 {
		return !s.PrivatePresenterDuringVisual && s.Presenter == FullScenePresenter() && len(s.PresenterMotion) == 0 && s.PresenterContinuity == nil && !s.StylePresenterFit && s.FlashFrames == 0 && s.BackdropBlur == 0
	}
	if len(s.Layers) != 1 || s.Presenter != privatePhotoPresenter || len(s.PresenterMotion) != 0 || s.PresenterContinuity != nil || s.StylePresenterFit || s.FlashFrames != 0 || s.BackdropBlur != 0 {
		return false
	}
	for _, l := range s.Layers {
		if l.Box != privatePhotoBox || l.MoveX != 0 || l.MoveY != 0 || l.Depth != 0 || l.Shadow || len(l.Keyframes) > 0 {
			return false
		}
		switch l.Kind {
		case "image", "text", "document", "infographic":
		default:
			return false
		}
		if l.Graphic != nil {
			for _, e := range l.Graphic.Elements {
				if e.Kind == "line" || e.Kind == "arrow" {
					return false
				}
			}
		}
	}
	return true
}

// LockedImageBoxes is the layout contract shared by scene acceptance and
// decoded pixel verification. A styled material may not inherit a legacy crop.
func (r PrivateImageRange) LockedImageBoxes() (image, presenter SceneBox) {
	image, presenter = PrivateScenePhotoBoxes()
	if r.Stage != nil {
		image, presenter = r.Stage.Boxes()
	} else if r.EvidenceScene != nil {
		image, presenter = SourceEvidenceBoxes(r.ExhibitInset)
	} else if r.CenteredExhibit {
		image, presenter = CenteredExhibitBoxes()
	} else if r.ExhibitInset {
		image, presenter = PrivateExhibitInsetBoxes(r.Comparison)
	} else if r.FullGraphic {
		image, presenter = PrivateFullGraphicBox(), FullScenePresenter()
	} else if r.Hero {
		image, presenter = PrivateChapterHeroBoxes()
	} else if r.Comparison {
		image, presenter = PrivateDocumentaryComparisonBoxes()
	} else if r.Document != nil {
		image, presenter = PrivateChapterDocumentBox(), FullScenePresenter()
	}
	return image, presenter
}

func scenePrivateImageFits(s Scene, l SceneLayer, r PrivateImageRange) bool {
	image, presenter := r.LockedImageBoxes()
	if (r.ExhibitInset || r.EvidenceScene != nil || r.FullGraphic || r.Hero || r.Document != nil) && (s.BackdropBlur != 0 || l.Depth != 0 || s.PrivatePresenterDuringVisual) {
		return false
	}
	return l.Box == image && l.MoveX == 0 && l.MoveY == 0 &&
		len(l.Keyframes) == 0 && !l.Shadow && len(s.Layers) == 1 && len(s.PresenterMotion) == 0 &&
		s.Presenter == presenter && s.PresenterContinuity == nil &&
		s.FlashFrames == 0 && !s.StylePresenterFit
}

// PrivateScenePhotoEnd binds display to the source caption that justified the placement.
func PrivateScenePhotoEnd(plan EditingPlan, a fineassets.Placement) int64 {
	for _, c := range plan.Captions {
		if c.StartFrame == a.Start && c.Text == a.Text {
			return min(c.EndFrame, a.End)
		}
	}
	return a.Start
}

// PrivateImageRange is a render projection, not an authorization. The
// production entry point reconstructs it from pinned evidence before rendering.
type PrivateImageRange struct {
	CenteredExhibit bool `json:"centered_exhibit,omitempty"`

	NativeRoute *NativeRouteDiagram `json:"verified_native_route,omitempty"`
	Matte       *PhotoMatte         `json:"verified_photo_matte,omitempty"`
	Stage       *PhotoStage         `json:"comparison_stage,omitempty"`

	Focus *SemanticFocus `json:"semantic_focus,omitempty"`

	Photo         *LicensedPhoto          `json:"licensed_photo,omitempty"`
	EvidenceScene *SourceEvidenceScene    `json:"source_evidence,omitempty"`
	ExhibitTiming *PrivateExhibitTiming   `json:"exhibit_timing,omitempty"`
	ExhibitGroup  string                  `json:"exhibit_group,omitempty"`
	ExhibitInset  bool                    `json:"exhibit_inset,omitempty"`
	Asset         int                     `json:"asset_index"`
	Start         int64                   `json:"start_frame"`
	End           int64                   `json:"end_exclusive"`
	Hero          bool                    `json:"hero,omitempty"`
	FullGraphic   bool                    `json:"full_graphic,omitempty"`
	Comparison    bool                    `json:"documentary_comparison,omitempty"`
	Document      *PrivateChapterDocument `json:"document,omitempty"`
}

// PrivateChapterDocument is an independently approved, separately staged
// visual derivative. It does not replace the source placement or its evidence.
type PrivateChapterDocument struct {
	SHA256 string `json:"sha256"`
	JPEG   []byte `json:"jpeg"`
}

func privateImageRangeAt(p EditingPlan, asset int, start, end int64) PrivateImageRange {
	for _, r := range p.PrivateImageRanges {
		if r.Asset == asset && r.Start == start && r.End == end {
			return r
		}
	}
	return PrivateImageRange{}
}

func privateChapterDocumentAt(p EditingPlan, asset int, start, end int64) *PrivateChapterDocument {
	return privateImageRangeAt(p, asset, start, end).Document
}

func privateImageRangeScene(p EditingPlan, s Scene) PrivateImageRange {
	if len(s.Layers) != 1 || s.Layers[0].Kind != "image" {
		return PrivateImageRange{}
	}
	return privateImageRangeAt(p, s.Layers[0].Asset, s.StartFrame, s.EndFrame)
}

func (p SceneProgram) Validate(plan EditingPlan) error {
	if _, err := plan.TableStates(); err != nil {
		return err
	}
	ranges := map[int]PrivateImageRange{}
	usedRanges := map[int]bool{}
	var lastRange int64
	if err := validatePhotoStages(plan); err != nil {
		return err
	}
	if err := validateNativeRouteDiagrams(plan); err != nil {
		return err
	}
	if err := validateSemanticFocus(plan); err != nil {
		return err
	}
	if err := validateExhibitProgressions(plan); err != nil {
		return err
	}
	for _, r := range plan.PrivateImageRanges {
		if !plan.SceneImagesOnly || plan.SceneAssetQueryPolicy != fineassets.SceneCaptionRanker ||
			r.Asset < 1 || r.Asset > len(plan.Assets) || ranges[r.Asset].Asset != 0 ||
			r.Start < lastRange || r.Start >= r.End || r.End > plan.Frames {
			return errors.New("invalid private image range")
		}
		if r.Document != nil && (r.Hero || !fineassets.ValidChapterDocumentJPEG(r.Document.SHA256, r.Document.JPEG)) {
			return errors.New("private document requires exclusive mode and a verified square JPEG")
		}
		if r.ExhibitInset && (r.FullGraphic || r.Hero || r.Document != nil && !r.Comparison || r.ExhibitGroup == "" && !r.ExhibitTiming.valid(r.End-r.Start)) {
			return errors.New("exhibit inset requires an exclusive cue and a readable hold")
		}
		if r.CenteredExhibit && (!r.ExhibitInset || r.ExhibitGroup == "" || r.EvidenceScene != nil || r.Photo != nil) {
			return errors.New("centered exhibit needs an approved continuous illustration")
		}
		if !r.ExhibitInset && r.ExhibitTiming != nil {
			return errors.New("timing not attached to an approved exhibit")
		}
		if r.FullGraphic && (r.Hero || r.Document != nil) {
			return errors.New("full graphic cannot share a range with chapter hero or document")
		}
		a := plan.Assets[r.Asset-1]
		if r.EvidenceScene != nil && (r.EvidenceScene.Validate() != nil || a.Synthetic || r.Document != nil || r.Hero || r.FullGraphic || r.ExhibitGroup != "" || r.ExhibitTiming != nil && r.ExhibitTiming.Exit != 0) {
			return errors.New("evidence scene must use verified original pixels, a standalone scene and a hard return")
		}
		if r.Photo != nil && (r.Photo.Validate() != nil || a.Synthetic || r.EvidenceScene != nil || r.Document != nil || r.Comparison || r.Hero || r.FullGraphic || r.ExhibitInset || r.ExhibitGroup != "") {
			return errors.New("licensed photo must retain exact credit on its standalone view")
		}
		if r.Comparison && (r.Document == nil || a.Synthetic) {
			return errors.New("documentary comparison needs a verified non-synthetic source projection")
		}
		if (r.FullGraphic || r.ExhibitInset) && !fineassets.ValidImage(a.SHA, a.JPEG) {
			return errors.New("immersive exhibit requires the exact staged 576×300 image")
		}
		if a.Motion || r.Start < a.Start || r.Start >= PrivateScenePhotoEnd(plan, a) || r.End < a.End {
			return errors.New("private image range differs from its source placement")
		}
		ranges[r.Asset] = r
		lastRange = r.End
	}

	if len(p.Scenes) == 0 || len(p.Scenes) > 300 {
		return errors.New("invalid scene coverage")
	}
	var end int64
	limits := SceneGeometryContract()
	privatePhotographs := 0
	for sceneIndex, s := range p.Scenes {
		n := s.EndFrame - s.StartFrame
		if s.StartFrame != end || n <= 0 || n > 900 || s.EndFrame > plan.Frames {
			return fmt.Errorf("scene %d invalid interval start=%d end=%d previous_end=%d plan_frames=%d", sceneIndex, s.StartFrame, s.EndFrame, end, plan.Frames)
		}
		if !validSceneBox(s.Presenter, limits.CanvasHeight, n) {
			return sceneBoxError(sceneIndex, -1, s.Presenter, limits.CanvasHeight, n)
		}
		if s.PrivatePresenterDuringVisual && (!plan.SceneImagesOnly || !PrivateScenePresenterClear(s) || len(s.Layers) != 1 ||
			(s.Layers[0].Delay == 0 && sceneLayerEnd(s.Layers[0], n) == n)) {
			return fmt.Errorf("scene %d invalid host-timed private presenter", sceneIndex)
		}
		if !sceneColor.MatchString(s.Background) {
			return fmt.Errorf("scene %d invalid background color", sceneIndex)
		}
		if len(s.Layers) > limits.MaxLayers {
			return fmt.Errorf("scene %d layer count=%d exceeds maximum=%d", sceneIndex, len(s.Layers), limits.MaxLayers)
		}
		if s.BackdropBlur < 0 || s.BackdropBlur > 24 {
			return fmt.Errorf("scene %d backdrop_blur=%d outside 0..24", sceneIndex, s.BackdropBlur)
		}
		if s.FlashFrames < 0 || s.FlashFrames > 12 || int64(s.FlashFrames) >= n {
			return fmt.Errorf("scene %d flash_frames=%d invalid for duration=%d", sceneIndex, s.FlashFrames, n)
		}
		var prior *Scene
		if sceneIndex > 0 {
			prior = &p.Scenes[sceneIndex-1]
		}
		if s.StylePresenterFit && !circularScenePresenter(s.Presenter) {
			return fmt.Errorf("scene %d invalid contained presenter", sceneIndex)
		}
		if !presenterContinuityValid(s, prior) {
			return fmt.Errorf("scene %d invalid single presenter continuity", sceneIndex)
		}
		if len(s.PresenterMotion) > 0 && s.Presenter.Entry != 0 {
			return fmt.Errorf("scene %d presenter_motion requires presenter.entry_frames=0 when keyframes are present; got %d", sceneIndex, s.Presenter.Entry)
		}
		if !validSceneKeys(s.PresenterMotion, n, s.Presenter.Entry) {
			return fmt.Errorf("scene %d presenter motion keyframes invalid count=%d duration=%d entry=%d", sceneIndex, len(s.PresenterMotion), n, s.Presenter.Entry)
		}
		for layerIndex, l := range s.Layers {
			endOffset := sceneLayerEnd(l, n)
			if !validSceneLayerBox(l.Box, limits.LayerMaxY, endOffset-int64(l.Delay), l.Kind) {
				return sceneLayerBoxError(sceneIndex, layerIndex, l.Box, limits.LayerMaxY, endOffset-int64(l.Delay), l.Kind)
			}
			if l.Delay < 0 || int64(l.Delay) >= n || endOffset <= int64(l.Delay) || endOffset > n {
				return fmt.Errorf("scene %d layer %d invalid timing delay=%d end_offset=%d scene_duration=%d", sceneIndex, layerIndex, l.Delay, endOffset, n)
			}
			layerStart, layerEnd := s.StartFrame+int64(l.Delay), s.StartFrame+endOffset
			keyframeDuration := endOffset - int64(l.Delay)
			if len(l.Keyframes) > 0 && l.Box.Entry != 0 {
				return fmt.Errorf("scene %d layer %d keyframes require box.entry_frames=0 when keyframes are present; got %d", sceneIndex, layerIndex, l.Box.Entry)
			}
			if !validSceneKeys(l.Keyframes, keyframeDuration, l.Box.Entry) {
				return fmt.Errorf("scene %d layer %d keyframes invalid count=%d duration=%d entry=%d", sceneIndex, layerIndex, len(l.Keyframes), keyframeDuration, l.Box.Entry)
			}
			if l.Depth < -15 || l.Depth > 30 {
				return fmt.Errorf("scene %d layer %d depth=%d outside -15..30", sceneIndex, layerIndex, l.Depth)
			}
			if !sceneColor.MatchString(l.Color) {
				return fmt.Errorf("scene %d layer %d invalid color", sceneIndex, layerIndex)
			}
			if l.MoveX < -720 || l.MoveX > 720 || l.MoveY < -1000 || l.MoveY > 1000 {
				return fmt.Errorf("scene %d layer %d entry offset out of bounds x=%d y=%d", sceneIndex, layerIndex, l.MoveX, l.MoveY)
			}
			if l.AssetRole != "" && (l.AssetRole != "subject-evidence" || l.Kind != "infographic" || l.Graphic == nil) {
				return errors.New("invalid host subject evidence role")
			}
			if l.Kind != "image" && l.Asset != 0 {
				return errors.New("asset index only valid for image layer")
			}
			if (l.Kind == "infographic") != (l.Graphic != nil) {
				return fmt.Errorf("scene %d layer %d infographic requires exactly one typed graphic", sceneIndex, layerIndex)
			}
			switch l.Kind {
			case "shape", "plate", "beam":
				if l.Text != "" {
					return errors.New("shape cannot contain text")
				}
			case "image":
				if l.Text != "" || l.Asset < 1 || l.Asset > len(plan.Assets) {
					return errors.New("image must reference a staged source-bound asset")
				}
				a := plan.Assets[l.Asset-1]
				if plan.SceneImagesOnly {
					privatePhotographs++
					if privatePhotographs > fineassets.MaxPlacements {
						return errors.New("private photo usage exceeds the objective verification budget")
					}
				}

				if r, ok := ranges[l.Asset]; ok {
					if usedRanges[l.Asset] || !scenePrivateImageFits(s, l, r) || layerStart != r.Start || layerEnd != r.End ||
						s.StartFrame != r.Start || s.EndFrame != r.End {
						return errors.New("private image carry must cover its exact authorized scene, once")
					}
					usedRanges[l.Asset] = true
					break
				}
				if plan.SceneImagesOnly && (!scenePrivateImageFits(s, l, PrivateImageRange{}) || layerEnd > PrivateScenePhotoEnd(plan, a)) {
					return errors.New("private image requires the fixed photo area, separate presenter and no competing layers or motion")
				}
				if s.StartFrame+int64(l.Delay) < a.Start || s.StartFrame+endOffset > a.End {
					return errors.New("image layer outside its approved placement interval")
				}
			case "infographic":
				if l.Text != "" {
					return fmt.Errorf("scene %d layer %d infographic must keep text in typed graphic elements", sceneIndex, layerIndex)
				}
				if err := validateSceneGraphic(*l.Graphic, plan, layerStart, layerEnd); err != nil {
					return fmt.Errorf("scene %d layer %d: %w", sceneIndex, layerIndex, err)
				}
			case "text", "document":
				if !utf8.ValidString(l.Text) || strings.TrimSpace(l.Text) == "" || utf8.RuneCountInString(l.Text) > 28 ||
					strings.ContainsAny(l.Text, "\r\n") {
					return errors.New("invalid scene layer text")
				}
				found := false
				found = sceneCaptionContains(plan, layerStart, layerEnd, l.Text) || l.Kind == "text" && plan.allowsStoryboardText(layerStart, layerEnd, l.Text)
				if !found {
					return errors.New("scene text must quote overlapping source captions")
				}
				if sceneCaptionIsExact(plan, layerStart, layerEnd, l.Text) {
					return fmt.Errorf("scene %d layer %d repeats a complete subtitle; use one short visual label", sceneIndex, layerIndex)
				}
			default:
				return errors.New("unknown scene primitive")
			}
		}
		end = s.EndFrame
	}
	if end != plan.Frames {
		return errors.New("scene program must cover complete timeline")
	}
	if len(usedRanges) != len(ranges) {
		return errors.New("private image carry scene is missing")
	}
	return nil
}

// Keep a continuous presenter and its audio. Animate its containing box and
// independent timed foreground objects; the renderer owns the timeline clock.
func compileSceneProgram(b *strings.Builder, p EditingPlan) {
	var js strings.Builder
	js.WriteString("const tl=gsap.timeline({paused:true});")
	compileSceneBackdrop(b, &js, p)
	compilePhotoStages(b, p)
	fit, exhibitInset, photoStage := false, false, false
	for _, r := range p.PrivateImageRanges {
		exhibitInset = exhibitInset || r.ExhibitInset
		photoStage = photoStage || r.Stage != nil
	}
	for _, s := range p.SceneProgram.Scenes {
		fit = fit || s.PresenterContinuity != nil || s.StylePresenterFit
	}
	groupEnds := exhibitProgressionEnds(p.PrivateImageRanges)
	for i, s := range p.SceneProgram.Scenes {
		t := gsapFrameTime(s.StartFrame)
		box := s.Presenter
		fmt.Fprintf(&js, "tl.set('#root',{backgroundColor:'%s'},%s);", s.Background, t)
		setPresenter := func(b SceneBox, at int64) {
			fmt.Fprintf(&js, "tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,x:0,y:0,z:0,rotationX:0,rotationY:0,rotation:0,scale:1,opacity:1},%s);", b.X, b.Y, b.W, b.H, b.Radius, gsapFrameTime(at))
		}
		visual := privateImageRangeScene(p, s)
		if p.IsTableAsset(visual.Asset) {
			setPresenter(FullScenePresenter(), s.StartFrame)
		} else if visual.Stage != nil {
			setPresenter(box, s.StartFrame)
			if visual.Stage.Treatment == "subject_takeover" {
				fmt.Fprintf(&js, "tl.set('#presenter-wrap',{opacity:0},%s);", t)
			} else {
				fmt.Fprintf(&js, "tl.set('#presenter',{left:'0%%',top:'0%%',width:'100%%',height:'100%%',objectFit:'cover',objectPosition:'50%% 48%%'},%s);", t)
			}
		} else if visual.EvidenceScene != nil {
			compileSourceEvidenceScene(b, visual, i)
			if visual.ExhibitInset {
				setPresenter(box, s.StartFrame)
				compilePrivateExhibitInset(b, &js, visual, i)
			} else {
				fmt.Fprintf(&js, "tl.set('#presenter-wrap',{opacity:0},%s);", t)
			}
		} else if visual.ExhibitInset {
			if visual.ExhibitTiming != nil {
				setPresenter(box, s.StartFrame)
				if visual.ExhibitGroup != "" {
					visual.End = groupEnds[visual.ExhibitGroup]
				}
				compilePrivateExhibitInset(b, &js, visual, i)
				if visual.NativeRoute != nil {
					compileNativeRouteDiagram(b, *visual.NativeRoute)
				}
			}
		} else if visual.FullGraphic || visual.Document != nil && !visual.Comparison {
			// Hide only the visual wrapper. The one continuous presenter
			// clip and its narration still own the source clock.
			fmt.Fprintf(&js, "tl.set('#presenter-wrap',{opacity:0},%s);", t)
		} else if s.PrivatePresenterDuringVisual {
			l := s.Layers[0]
			at := s.StartFrame + int64(l.Delay)
			until := s.StartFrame + sceneLayerEnd(l, s.EndFrame-s.StartFrame)
			if at > s.StartFrame {
				setPresenter(FullScenePresenter(), s.StartFrame)
			}
			setPresenter(box, at)
			if until < s.EndFrame {
				setPresenter(FullScenePresenter(), until)
			}
		} else {
			setPresenter(box, s.StartFrame)
		}
		if box.Entry > 0 {
			fmt.Fprintf(&js, "tl.fromTo('#presenter-wrap',{rotation:%d,scale:0.8},{rotation:0,scale:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
				box.Rotation, hfSeconds(int64(box.Entry)), t)
		}
		// This stage owns its fit. An unrelated circular inset elsewhere in
		// the film must not shrink this presenter back into a rectangle.
		if !visual.ExhibitInset && visual.Stage == nil {
			if exhibitInset || photoStage {
				fmt.Fprintf(&js, "tl.set('#presenter',{objectPosition:'50%% 50%%'},%s);", t)
			}
			if fit {
				compilePresenterContinuity(&js, s)
			} else if exhibitInset {
				fmt.Fprintf(&js, "tl.set('#presenter-wrap',{backgroundColor:'transparent'},%s);", t)
			}
		}
		compileSceneKeys(&js, "presenter-wrap", s.StartFrame, s.PresenterMotion)
		compileSceneFlash(b, &js, i, s)
		for j, l := range s.Layers {
			if p.IsTableAsset(l.Asset) || visual.NativeRoute != nil && l.Kind == "image" {
				continue
			}
			id := fmt.Sprintf("scene-%03d-layer-%02d", i, j)
			start := s.StartFrame + int64(l.Delay)
			box := l.Box
			end := s.StartFrame + sceneLayerEnd(l, s.EndFrame-s.StartFrame)
			roleAttr := ""
			if l.AssetRole != "" {
				roleAttr = fmt.Sprintf(` data-asset-role="%s"`, l.AssetRole)
			}
			fmt.Fprintf(b, "<div id=\"%s\" class=\"clip\"%s style=\"left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:%d;perspective:800px\" data-start=\"%s\" data-duration=\"%s\" data-track-index=\"%d\" data-layout-allow-overlap=\"true\"><div id=\"%s-inner\" style=\"width:100%%;height:100%%;border-radius:%dpx;transform-origin:center;transform-style:preserve-3d;",
				id, roleAttr, box.X, box.Y, box.W, box.H, 20+l.Depth, hfSeconds(start), hfSeconds(end-start), j+5, id, box.Radius)
			if visual.EvidenceScene != nil {
				compileSourceEvidencePixels(b, visual.EvidenceScene)
			} else if visual.Photo != nil && visual.Matte != nil {
				fmt.Fprintf(b, `overflow:visible"><div style="width:100%%;height:100%%;filter:drop-shadow(8px 13px 13px #020606c0)"><img src="assets/%s" style="width:100%%;height:100%%;object-fit:contain;clip-path:%s" alt="%s"></div>%s</div></div>`, editingAssetFilename(l.Asset-1), visual.Matte.polygon(), html.EscapeString(visual.Photo.Subject), visual.Photo.renderCredit(true))
			} else if visual.Photo != nil {
				fmt.Fprintf(b, `overflow:visible"><img src="assets/%s" style="width:100%%;height:100%%;object-fit:contain" alt="%s">%s</div></div>`, editingAssetFilename(l.Asset-1), html.EscapeString(visual.Photo.Subject), visual.Photo.credit())
			} else if visual.Comparison {
				fmt.Fprintf(b, "overflow:visible\"><span data-documentary-comparison=\"true\" style=\"position:absolute;top:-30px;left:16px;color:#fff;font-size:26px;line-height:30px;white-space:nowrap\">资料对照</span><img src=\"assets/%s\" style=\"width:100%%;height:100%%;object-fit:contain\" alt=\"资料对照\"></div></div>", editingDocumentFilename(l.Asset-1))
			} else if visual.Document != nil {
				fmt.Fprintf(b, "overflow:hidden\"><img src=\"assets/%s\" style=\"width:100%%;height:100%%;object-fit:cover\" alt=\"资料图\"></div></div>", editingDocumentFilename(l.Asset-1))
			} else {
				compileSceneLayerBody(b, l, l.Kind == "image" && p.Assets[l.Asset-1].Synthetic)
			}
			if box.Entry > 0 {
				fmt.Fprintf(&js, "tl.fromTo('#%s-inner',{x:%d,y:%d,rotation:%d,opacity:0},{x:0,y:0,rotation:0,opacity:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
					id, l.MoveX, l.MoveY, box.Rotation, hfSeconds(int64(box.Entry)), gsapFrameTime(start))
			}
			compileSceneKeys(&js, id+"-inner", start, l.Keyframes)
		}
	}
	compileSemanticFocus(b, p)
	compilePhoneLedgerFraming(b, &js, p)
	compileSourceTables(b, &js, p)
	fmt.Fprintf(b, "<script src=\"assets/gsap.min.js\"></script><script>window.__timelines=window.__timelines||{};%swindow.__timelines.root=tl;</script>", js.String())
}
