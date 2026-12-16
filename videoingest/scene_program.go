package videoingest

import (
	"encoding/json"
	"errors"
	"fmt"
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
	StartFrame          int64                `json:"start_frame"`
	EndFrame            int64                `json:"end_frame"`
	Presenter           SceneBox             `json:"presenter"`
	Background          string               `json:"background"`
	Layers              []SceneLayer         `json:"layers"`
	BackdropBlur        int                  `json:"backdrop_blur,omitempty"`
	FlashFrames         int                  `json:"flash_frames,omitempty"`
	StylePresenterFit   bool                 `json:"style_presenter_fit,omitempty"`
	PresenterContinuity *PresenterContinuity `json:"presenter_continuity,omitempty"`
	PresenterMotion     []SceneKey           `json:"presenter_motion,omitempty"`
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
			if !sceneCaptionContains(plan, startFrame, endFrame, e.Text) {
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
func PrivateScenePresenterClear(s Scene) bool {
	if len(s.Layers) == 0 {
		return s.Presenter == FullScenePresenter() && len(s.PresenterMotion) == 0 && s.PresenterContinuity == nil && !s.StylePresenterFit && s.FlashFrames == 0 && s.BackdropBlur == 0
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

func scenePrivateImageFits(s Scene, l SceneLayer) bool {
	return l.Box == privatePhotoBox && l.MoveX == 0 && l.MoveY == 0 &&
		len(l.Keyframes) == 0 && !l.Shadow && len(s.Layers) == 1 && len(s.PresenterMotion) == 0 &&
		s.Presenter == privatePhotoPresenter && s.PresenterContinuity == nil &&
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

func (p SceneProgram) Validate(plan EditingPlan) error {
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

				if plan.SceneImagesOnly && (!scenePrivateImageFits(s, l) || layerEnd > PrivateScenePhotoEnd(plan, a)) {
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
	return nil
}

// Keep a continuous presenter and its audio. Animate its containing box and
// independent timed foreground objects; the renderer owns the timeline clock.
func compileSceneProgram(b *strings.Builder, p EditingPlan) {
	var js strings.Builder
	js.WriteString("const tl=gsap.timeline({paused:true});")
	compileSceneBackdrop(b, &js, p)
	fit := false
	for _, s := range p.SceneProgram.Scenes {
		fit = fit || s.PresenterContinuity != nil || s.StylePresenterFit
	}
	for i, s := range p.SceneProgram.Scenes {
		t := gsapFrameTime(s.StartFrame)
		box := s.Presenter
		fmt.Fprintf(&js, "tl.set('#root',{backgroundColor:'%s'},%s);tl.set('#presenter-wrap',{left:%d,top:%d,width:%d,height:%d,borderRadius:%d,x:0,y:0,z:0,rotationX:0,rotationY:0,rotation:0,scale:1,opacity:1},%s);",
			s.Background, t, box.X, box.Y, box.W, box.H, box.Radius, t)
		if box.Entry > 0 {
			fmt.Fprintf(&js, "tl.fromTo('#presenter-wrap',{rotation:%d,scale:0.8},{rotation:0,scale:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
				box.Rotation, hfSeconds(int64(box.Entry)), t)
		}
		if fit {
			compilePresenterContinuity(&js, s)
		}
		compileSceneKeys(&js, "presenter-wrap", s.StartFrame, s.PresenterMotion)
		compileSceneFlash(b, &js, i, s)
		for j, l := range s.Layers {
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
			compileSceneLayerBody(b, l)
			if box.Entry > 0 {
				fmt.Fprintf(&js, "tl.fromTo('#%s-inner',{x:%d,y:%d,rotation:%d,opacity:0},{x:0,y:0,rotation:0,opacity:1,duration:%s,ease:'power2.out',immediateRender:false},%s);",
					id, l.MoveX, l.MoveY, box.Rotation, hfSeconds(int64(box.Entry)), gsapFrameTime(start))
			}
			compileSceneKeys(&js, id+"-inner", start, l.Keyframes)
		}
	}
	fmt.Fprintf(b, "<script src=\"assets/gsap.min.js\"></script><script>window.__timelines=window.__timelines||{};%swindow.__timelines.root=tl;</script>", js.String())
}
