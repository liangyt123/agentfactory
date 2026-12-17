package fineassets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"sort"
	"strings"
)

// GenerateConcepts draws a deliberately abstract editorial pictogram for a
// recognized topic. It cannot invent a chart, quote, photograph or data value.
// The renderer labels these pictures as illustrations, not actual footage.
func GenerateConcepts(ctx context.Context, q []Query, base Library, acquired []Acquisition) (Library, []Acquisition, error) {
	if len(q) > MaxQueries || len(base.Assets) > MaxAssets {
		return base, nil, errors.New("generation budget exceeded")
	}
	base.Schema = Schema
	base.Assets = append([]Asset{}, base.Assets...)
	covered := map[string]bool{}
	for _, a := range acquired {
		covered[a.Topic] = len(a.Items) > 0
	}
	log := []Acquisition{}
	for i, topic := range publicTopics(q) {
		if err := ctx.Err(); err != nil {
			return base, log, err
		}
		if len(base.Assets) == MaxAssets {
			break
		}
		if covered[topic.Search] {
			continue
		}
		// Prefer existing local assets if they already describe this concept.
		found := false
		for _, a := range base.Assets {
			for _, term := range topic.Terms {
				found = found || strings.Contains(strings.ToLower(a.Description), term)
			}
		}
		if found {
			continue
		}
		art, err := conceptImage(topic.Search)
		if err != nil {
			return base, log, err
		}
		sha := Digest(art)
		id := fmt.Sprintf("concept-%02d", i+1)
		duplicate := false
		for _, a := range base.Assets {
			duplicate = duplicate || a.SHA == sha || a.ID == id
		}
		if duplicate {
			continue
		}
		desc := strings.Join(topic.Terms, " ")
		base.Assets = append(base.Assets, Asset{ID: id, Description: desc, OriginalSHA: sha, SHA: sha, JPEG: art, Synthetic: true})
		log = append(log, Acquisition{Topic: topic.Search, Status: "generated", Items: []Origin{{AssetID: id, AssetSHA: sha, Provider: "programmatic-concept-v1", Query: topic.Search}}})
	}
	sort.Slice(base.Assets, func(i, j int) bool { return base.Assets[i].ID < base.Assets[j].ID })
	if len(base.Assets) > 0 {
		return base, log, base.Validate()
	}
	return base, log, nil
}

func conceptImage(topic string) ([]byte, error) {
	im := image.NewRGBA(image.Rect(0, 0, Width, Height))
	for y := 0; y < Height; y++ {
		for x := 0; x < Width; x++ {
			im.SetRGBA(x, y, color.RGBA{uint8(17 + x/45), uint8(29 + y/20), uint8(46 + x/24), 255})
		}
	}
	ink, accent, gold := color.RGBA{222, 233, 243, 255}, color.RGBA{88, 206, 190, 255}, color.RGBA{238, 190, 91, 255}
	rect := func(x, y, w, h int, c color.RGBA) {
		draw.Draw(im, image.Rect(x, y, x+w, y+h), image.NewUniform(c), image.Point{}, draw.Src)
	}
	ellipse := func(cx, cy, rx, ry int, c color.RGBA) {
		for y := cy - ry; y <= cy+ry; y++ {
			for x := cx - rx; x <= cx+rx; x++ {
				if float64((x-cx)*(x-cx))/float64(rx*rx)+float64((y-cy)*(y-cy))/float64(ry*ry) <= 1 {
					im.SetRGBA(x, y, c)
				}
			}
		}
	}
	line := func(x1, y1, x2, y2, width int, c color.RGBA) {
		n := max(1, max(absInt(x2-x1), absInt(y2-y1)))
		for i := 0; i <= n; i++ {
			ellipse(x1+(x2-x1)*i/n, y1+(y2-y1)*i/n, width, width, c)
		}
	}
	switch topic {
	case "United States Treasury building", "United States Federal Reserve building", "United States Capitol building":
		for y := 66; y < 122; y++ {
			w := (y - 66) * 4
			rect(288-w/2, y, w, 1, accent)
		}
		rect(164, 123, 248, 12, ink)
		for x := 180; x <= 380; x += 50 {
			rect(x, 141, 18, 81, ink)
		}
		rect(157, 228, 262, 10, accent)
		rect(143, 244, 290, 9, ink)
		if strings.Contains(topic, "Treasury") {
			ellipse(426, 190, 35, 35, gold)
		} else if strings.Contains(topic, "Capitol") {
			ellipse(288, 70, 31, 25, gold)
		}
	case "Container cargo ship":
		for row := 0; row < 2; row++ {
			for col := 0; col < 4-row; col++ {
				rect(174+col*58, 115+row*38, 50, 30, []color.RGBA{accent, ink, gold}[col%3])
			}
		}
		for y := 191; y < 236; y++ {
			rect(127+(y-191), y, 322-2*(y-191), 1, ink)
		}
		line(97, 250, 479, 250, 3, accent)
	case "Solar panels":
		ellipse(412, 72, 34, 34, gold)
		for row := 0; row < 3; row++ {
			for col := 0; col < 5; col++ {
				rect(136+col*59, 103+row*36, 54, 31, accent)
			}
		}
		line(219, 216, 193, 255, 5, ink)
		line(357, 216, 383, 255, 5, ink)
	case "Wind turbine":
		line(288, 119, 288, 258, 7, ink)
		for i := 0; i < 3; i++ {
			a := float64(i)*2*math.Pi/3 - math.Pi/2
			line(288, 119, 288+int(87*math.Cos(a)), 119+int(87*math.Sin(a)), 8, accent)
		}
		ellipse(288, 119, 13, 13, gold)
	case "Rabbit animal":
		ellipse(274, 211, 91, 43, ink)
		ellipse(344, 163, 44, 38, ink)
		ellipse(330, 97, 13, 42, ink)
		ellipse(360, 91, 14, 48, ink)
		ellipse(369, 155, 5, 5, gold)
		ellipse(183, 190, 19, 18, accent)
	default:
		return nil, errors.New("no approved concept drawing")
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, im, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	if buf.Len() > maxJPEG {
		return nil, errors.New("generated image exceeds budget")
	}
	return buf.Bytes(), nil
}
func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
