package videoingest

import "errors"

// ComparisonRasterSchema is the deliberately bounded, backend-neutral draw
// input for the approved comparison mechanism. It is not a storyboard.
const ComparisonRasterSchema = "agentfactory.comparison-raster/v1"

type ComparisonRaster struct {
	Schema       string              `json:"schema"`
	SourceSHA256 string              `json:"source_sha256"`
	Frames       int64               `json:"frames"`
	FPS          int                 `json:"fps"`
	Width        int                 `json:"width"`
	Height       int                 `json:"height"`
	CaptionBox   RasterBox           `json:"caption_box"`
	Captions     []EditingCaption    `json:"captions"`
	Scenes       []ComparisonPicture `json:"scenes"`
}

type RasterBox struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"width"`
	H int `json:"height"`
}

type ComparisonPicture struct {
	Start      int64           `json:"start_frame"`
	End        int64           `json:"end_frame"`
	Background string          `json:"background"`
	Presenter  RasterBox       `json:"presenter"`
	Layers     []ComparisonInk `json:"layers"`
}

type ComparisonInk struct {
	Kind    string                `json:"kind"`
	Start   int64                 `json:"start_frame"`
	End     int64                 `json:"end_frame"`
	Box     RasterBox             `json:"box"`
	Color   string                `json:"color"`
	Text    string                `json:"text"`
	Graphic []SceneGraphicElement `json:"graphic"`
	Entry   []ComparisonPose      `json:"entry"`
}

type ComparisonPose struct {
	DX    float64 `json:"dx"`
	DY    float64 `json:"dy"`
	Alpha float64 `json:"alpha"`
}

func rasterBox(b SceneBox) RasterBox {
	return RasterBox{b.X, b.Y, b.W, b.H}
}

// CompileComparisonRaster projects an already approved, validated comparison
// EditingPlan. It owns geometry and frame easing, not source/scene approval;
// callers must replay that evidence before using this bounded backend.
func CompileComparisonRaster(p EditingPlan) (ComparisonRaster, error) {
	var out ComparisonRaster
	if err := p.Validate(); err != nil {
		return out, err
	}
	if p.SceneProgram == nil || p.Frames > 900 || p.Layout != "full" || p.Title != "" ||
		p.OpeningBackdrop != nil || p.ChapterPreview != nil || p.DataCardPreview != nil ||
		len(p.Assets)+len(p.Cards)+len(p.PrivateImageRanges)+len(p.SourceDisplay)+len(p.CaptionTailJoins)+len(p.StoryboardCarries) != 0 ||
		p.SceneImagesOnly || p.SceneAssetQueryPolicy != "" {
		return out, errors.New("unsupported comparison raster plan")
	}
	out = ComparisonRaster{
		Schema: ComparisonRasterSchema, SourceSHA256: p.SourceSHA256, Frames: p.Frames, FPS: p.FPS,
		Width: p.Width, Height: p.Height, CaptionBox: RasterBox{72, 1070, 576, 70}, Captions: p.Captions,
	}
	for _, s := range p.SceneProgram.Scenes {
		if s.BackdropBlur != 0 || s.FlashFrames != 0 || s.StylePresenterFit || s.PresenterContinuity != nil ||
			s.PrivatePresenterDuringVisual || len(s.PresenterMotion) != 0 ||
			s.Presenter.Radius != 0 || s.Presenter.Rotation != 0 || s.Presenter.Entry != 0 || len(s.Layers) > 2 {
			return ComparisonRaster{}, errors.New("unsupported comparison presenter, transition or layer count")
		}
		picture := ComparisonPicture{Start: s.StartFrame, End: s.EndFrame,
			Background: s.Background, Presenter: rasterBox(s.Presenter), Layers: []ComparisonInk{}}
		for _, l := range s.Layers {
			if (l.Kind != "text" && l.Kind != "infographic") || l.AssetRole != "" || l.Asset != 0 ||
				l.Depth != 0 || l.Shadow || len(l.Keyframes) != 0 || l.Box.Radius != 0 || l.Box.Rotation != 0 {
				return ComparisonRaster{}, errors.New("unsupported comparison layer")
			}
			span := playbackForLayer(s, l)
			if span.entry == 0 && (span.fromX != 0 || span.fromY != 0) {
				return ComparisonRaster{}, errors.New("comparison offsets without an entry")
			}
			ink := ComparisonInk{Kind: l.Kind, Start: span.start, End: span.end,
				Box: rasterBox(l.Box), Color: l.Color, Text: l.Text,
				Graphic: []SceneGraphicElement{}, Entry: []ComparisonPose{}}
			if l.Graphic != nil {
				if span.entry != 0 {
					return ComparisonRaster{}, errors.New("unsupported animated comparison subject")
				}
				for _, e := range l.Graphic.Elements {
					if e.Kind != "rect" || e.Stroke != "" || e.StrokeWidth != 0 {
						return ComparisonRaster{}, errors.New("unsupported comparison graphic primitive")
					}
					ink.Graphic = append(ink.Graphic, e)
				}
			}
			for f := int64(0); f < span.entry; f++ {
				left := 1 - float64(f)/float64(span.entry)
				// GSAP power2.out uses a cubic remainder. Emit the actual
				// per-frame pose so Android does not choose its own timings.
				left *= left * left
				ink.Entry = append(ink.Entry, ComparisonPose{
					DX: float64(span.fromX) * left, DY: float64(span.fromY) * left, Alpha: 1 - left,
				})
			}
			picture.Layers = append(picture.Layers, ink)
		}
		out.Scenes = append(out.Scenes, picture)
	}
	return out, nil
}
