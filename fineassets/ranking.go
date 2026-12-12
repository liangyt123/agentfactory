package fineassets

import (
	"bytes"
	"image/jpeg"
	"math"
	"strings"
)

const VisualRanker = "visual-v1"

// QualityScore measures contrast and local detail. It does not certify
// aesthetics, truth, composition or semantic agreement with the transcript.
func QualityScore(b []byte) int {
	im, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil || im.Bounds().Dx() != Width || im.Bounds().Dy() != Height {
		return 0
	}
	luma := func(x, y int) float64 {
		r, g, bl, _ := im.At(x, y).RGBA()
		return float64((299*r + 587*g + 114*bl) / 1000 >> 8)
	}
	var sum, sum2, detail, n float64
	for y := 0; y < Height-4; y += 4 {
		for x := 0; x < Width-4; x += 4 {
			v := luma(x, y)
			sum += v
			sum2 += v * v
			detail += (math.Abs(v-luma(x+4, y)) + math.Abs(v-luma(x, y+4))) / 2
			n++
		}
	}
	contrast := math.Sqrt(max(0, sum2/n-(sum/n)*(sum/n)))
	return int(math.Round(600*min(1, contrast/64) + 400*min(1, detail/n/28)))
}

// Only compare quality inside a near-tied group with exactly the same
// normalized description and synthetic status. Other ambiguity still abstains.
func rankVisual(assets []Asset, scores []float64, best int, threshold float64) int {
	if best < 0 || scores[best] < threshold {
		return -1
	}
	winner := best
	desc := strings.ToLower(strings.TrimSpace(assets[best].Description))
	quality := QualityScore(assets[best].JPEG)
	for j, s := range scores {
		if j == best || scores[best]-s >= .06 {
			continue
		}
		if strings.ToLower(strings.TrimSpace(assets[j].Description)) != desc || assets[j].Synthetic != assets[best].Synthetic {
			return -1
		}
		if s < threshold {
			continue
		}
		v := QualityScore(assets[j].JPEG)
		if v > quality {
			winner, quality = j, v
		}
	}
	return winner
}
