package videoingest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type PaddleOCR struct{ Python, Script string }

func (p PaddleOCR) Identity() string { return "paddle-cpu/ppocr-v4/subtitle-overlay-v1" }

type PaddleOverlay struct {
	Text       string  `json:"text"`
	Confidence float64 `json:"confidence"`
	Box        []int   `json:"box"`
}
type PaddleResult struct {
	Overlays   []PaddleOverlay `json:"overlay_candidates,omitempty"`
	SHA        string          `json:"sha256"`
	Text       string          `json:"text"`
	Confidence float64         `json:"confidence"`
	Box        []int           `json:"box"`
}

func (p PaddleOCR) Read(ctx context.Context, b []byte) (string, error) {
	r, e := p.Batch(ctx, [][]byte{b})
	if e != nil {
		return "", e
	}
	return r[0].Text, nil
}
func (p PaddleOCR) Batch(ctx context.Context, images [][]byte) ([]PaddleResult, error) {
	if !filepath.IsAbs(p.Python) || !filepath.IsAbs(p.Script) || len(images) < 1 || len(images) > 64 {
		return nil, errors.New("paddle requires absolute Python and script paths and 1..64 frames")
	}
	input, e := json.Marshal(images)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	raw, e := mediaCommand(ctx, p.Python, []string{p.Script}, input)
	if e != nil {
		return nil, fmt.Errorf("paddle OCR failed, verify local weights and Python installation: %w", e)
	}
	return validatePaddle(raw, images)
}
func validatePaddle(raw []byte, images [][]byte) ([]PaddleResult, error) {
	var rows []PaddleResult
	if json.Unmarshal(raw, &rows) != nil || len(rows) != len(images) {
		return nil, errors.New("paddle response count or format mismatch")
	}
	for i, row := range rows {
		if row.SHA != fmt.Sprintf("%x", sha256.Sum256(images[i])) || len(row.Text) > 512 || strings.TrimSpace(row.Text) != row.Text || row.Confidence < 0 || row.Confidence > 1 || len(row.Box) != 4 {
			return nil, errors.New("invalid or unbound paddle result")
		}
		if len(row.Overlays) > 4 {
			return nil, errors.New("too many overlay candidates")
		}
		for _, o := range row.Overlays {
			if len(o.Box) != 4 || o.Box[0] < 0 || o.Box[1] < 0 || o.Box[2] <= o.Box[0] || o.Box[3] <= o.Box[1] || strings.TrimSpace(o.Text) == "" || len(o.Text) > 128 || o.Confidence < 0 || o.Confidence > 1 {
				return nil, errors.New("invalid overlay candidate")
			}
		}
		b := row.Box
		if row.Text == "" {
			if row.Confidence != 0 || b[0] != 0 || b[1] != 0 || b[2] != 0 || b[3] != 0 {
				return nil, errors.New("inconsistent empty paddle result")
			}
		} else if b[0] < 0 || b[1] < 0 || b[2] <= b[0] || b[3] <= b[1] {
			return nil, errors.New("bad paddle bounds")
		}
	}
	return rows, nil
}
