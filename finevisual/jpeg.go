package finevisual

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
)

// SampleJPEG returns a decoded still at the same approximate seek clock as
// the pixel observer. It does not assert frame-exact timing for VFR sources.
func SampleJPEG(ctx context.Context, path string, frame int64) ([]byte, error) {
	raw, err := decode(ctx, "", path, frame)
	if err != nil {
		return nil, err
	}
	im := image.NewRGBA(image.Rect(0, 0, Width, Height))
	for i, j := 0, 0; i < len(raw); i, j = i+3, j+4 {
		im.Pix[j], im.Pix[j+1], im.Pix[j+2], im.Pix[j+3] = raw[i], raw[i+1], raw[i+2], 255
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, im, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
