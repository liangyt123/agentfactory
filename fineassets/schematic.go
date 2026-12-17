package fineassets

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
)

// DiagramShape is a bounded illustration primitive, not a file path, script or
// claim. Coordinates use a 100x50 grid. No fonts, numbers, brands or photos.
type DiagramShape struct {
	Kind  string `json:"kind"`
	Color string `json:"color"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	U     int    `json:"u"`
	V     int    `json:"v"`
}

const (
	diagramGridW, diagramGridH         = 100, 50
	diagramMinX, diagramMaxX           = 3, 97
	diagramMinY, diagramMaxY           = 3, 47
	diagramMinShapes, diagramMaxShapes = 3, 32
	diagramMinSize                     = 16
)

// EditorialDiagramGeometry exposes the drawing validator's actual limits to
// the author before generating. Size checks apply after integer pixel scaling.
func EditorialDiagramGeometry() string {
	return fmt.Sprintf("%d–%d shapes; grid %d×%d with x/u=%d..%d and y/v=%d..%d; x_px=floor(x*%d/%d), y_px=floor(y*%d/%d); box and ellipse require x<u and y<v and both scaled side lengths >=%d px; line needs max(abs(dx_px), abs(dy_px)) >=%d px. Kinds: box, ellipse, line. Colors: light, accent, support.",
		diagramMinShapes, diagramMaxShapes, diagramGridW, diagramGridH, diagramMinX, diagramMaxX, diagramMinY, diagramMaxY,
		Width, diagramGridW, Height, diagramGridH, diagramMinSize, diagramMinSize)
}

func DrawEditorialDiagram(shapes []DiagramShape) ([]byte, error) {
	if len(shapes) < diagramMinShapes || len(shapes) > diagramMaxShapes {
		return nil, errors.New("diagram requires 3–32 shapes")
	}
	palette := map[string]color.RGBA{
		"light":   {R: 230, G: 239, B: 248, A: 255},
		"accent":  {R: 252, G: 179, B: 72, A: 255},
		"support": {R: 46, G: 151, B: 196, A: 255},
	}
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{R: 20, G: 33, B: 53, A: 255}), image.Point{}, draw.Src)
	fill := func(r image.Rectangle, c color.Color) {
		draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	for _, s := range shapes {
		c, ok := palette[s.Color]
		if !ok || min(s.X, s.U) < diagramMinX || max(s.X, s.U) > diagramMaxX || min(s.Y, s.V) < diagramMinY || max(s.Y, s.V) > diagramMaxY {
			return nil, errors.New("diagram primitive outside safe area or palette")
		}
		x, y, u, v := s.X*Width/diagramGridW, s.Y*Height/diagramGridH, s.U*Width/diagramGridW, s.V*Height/diagramGridH
		switch s.Kind {
		case "box", "ellipse":
			if u-x < diagramMinSize || v-y < diagramMinSize {
				return nil, errors.New("diagram primitive too small")
			}
			if s.Kind == "box" {
				fill(image.Rect(x, y, u, v), c)
				continue
			}
			w, h := u-x, v-y
			for j := y; j < v; j++ {
				for i := x; i < u; i++ {
					dx, dy := 2*(i-x)-w, 2*(j-y)-h
					if int64(dx*dx)*int64(h*h)+int64(dy*dy)*int64(w*w) <= int64(w*w)*int64(h*h) {
						img.SetRGBA(i, j, c)
					}
				}
			}
		case "line":
			n := max(absDiagram(u-x), absDiagram(v-y))
			if n < diagramMinSize {
				return nil, errors.New("diagram line too short")
			}
			for j := 0; j <= n; j++ {
				i, k := x+(u-x)*j/n, y+(v-y)*j/n
				fill(image.Rect(i-3, k-3, i+4, k+4), c)
			}
		default:
			return nil, errors.New("unknown diagram primitive")
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	raw := buf.Bytes()
	if !ImageQuality(raw) {
		return nil, errors.New("diagram fails existing image quality checks")
	}
	return raw, nil
}

func absDiagram(n int) int { return max(n, -n) }
