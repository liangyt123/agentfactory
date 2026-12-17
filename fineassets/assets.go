// Package fineassets indexes operator-authorized local illustrations and
// builds replayable, bounded placements. Text similarity is not image truth.
package fineassets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/fineedit"
)

const Width, Height = 576, 300
const MaxAssets, MaxQueries, MaxPlacements = 24, 48, 8
const maxJPEG = 96 << 10
const Schema = "agentfactory.fineassets/v1"

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func Digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

type Input struct {
	ID          string `json:"id"`
	File        string `json:"file"`
	Description string `json:"description"`
}
type Asset struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	OriginalSHA string `json:"original_sha256"`
	SHA         string `json:"sha256"`
	JPEG        []byte `json:"jpeg"`
	Synthetic   bool   `json:"synthetic,omitempty"`
}
type Library struct {
	Schema string  `json:"schema"`
	Assets []Asset `json:"assets"`
}
type Query struct {
	Start int64  `json:"start_frame"`
	End   int64  `json:"end_frame"`
	Text  string `json:"text"`
}
type Placement struct {
	Query
	ID        string `json:"asset_id"`
	SHA       string `json:"sha256"`
	JPEG      []byte `json:"jpeg"`
	Score     int    `json:"similarity_milli"`
	Synthetic bool   `json:"synthetic,omitempty"`
	Motion    bool   `json:"motion,omitempty"`
	Quality   int    `json:"quality,omitempty"`
}
type Assignment struct {
	Query int    `json:"query"`
	ID    string `json:"asset_id"`
}

type Ledger struct {
	Schema      string       `json:"schema"`
	Method      string       `json:"method"`
	Ranker      string       `json:"ranker,omitempty"`
	Motion      bool         `json:"motion,omitempty"`
	Model       string       `json:"model,omitempty"`
	ModelDigest string       `json:"model_digest,omitempty"`
	Queries     []Query      `json:"queries"`
	Assignments []Assignment `json:"assignments,omitempty"`
	Vectors     [][]float32  `json:"vectors,omitempty"`
}

func validDescription(s string) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) == s && len(s) > 0 && len(s) <= 512 && !strings.ContainsAny(s, "\r\n\x00")
}
func normalize(raw []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 16 || cfg.Height < 16 || cfg.Width > 4096 || cfg.Height > 4096 || int64(cfg.Width)*int64(cfg.Height) > 12_000_000 {
		return nil, errors.New("unsupported or oversized JPEG/PNG")
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, Width, Height))
	b := src.Bounds()
	ratio := math.Min(float64(Width)/float64(b.Dx()), float64(Height)/float64(b.Dy()))
	w, h := max(1, int(float64(b.Dx())*ratio)), max(1, int(float64(b.Dy())*ratio))
	x0, y0 := (Width-w)/2, (Height-h)/2
	for y := 0; y < Height; y++ {
		for x := 0; x < Width; x++ {
			dst.SetRGBA(x, y, color.RGBA{16, 23, 34, 255})
			if x >= x0 && x < x0+w && y >= y0 && y < y0+h {
				r, g, bl, a := src.At(b.Min.X+(x-x0)*b.Dx()/w, b.Min.Y+(y-y0)*b.Dy()/h).RGBA() // RGBA components are premultiplied.
				dst.SetRGBA(x, y, color.RGBA{uint8((r + 16*(65535-a)/255) >> 8), uint8((g + 23*(65535-a)/255) >> 8), uint8((bl + 34*(65535-a)/255) >> 8), 255})
			}
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 75}); err != nil {
		return nil, err
	}
	if out.Len() > maxJPEG {
		return nil, errors.New("normalized asset exceeds byte budget")
	}
	return out.Bytes(), nil
}
func Index(root string, in []Input) (Library, error) {
	l := Library{Schema: Schema, Assets: []Asset{}}
	if len(in) < 1 || len(in) > MaxAssets {
		return l, errors.New("require 1..24 assets")
	}
	for _, v := range in {
		if !idPattern.MatchString(v.ID) || !validDescription(v.Description) || v.File == "" || v.File == "." || v.File == ".." || filepath.Base(v.File) != v.File || strings.ContainsAny(v.File, "/\\:\x00") {
			return l, errors.New("asset must use a safe ID, description and local filename")
		}
		path := filepath.Join(root, v.File)
		st, err := os.Lstat(path)
		if err != nil || !st.Mode().IsRegular() || st.Size() > 8<<20 {
			return l, errors.New("asset is not a bounded regular file")
		}
		f, err := os.Open(path)
		if err != nil {
			return l, err
		}
		fst, err := f.Stat()
		if err != nil || !os.SameFile(st, fst) {
			f.Close()
			return l, errors.New("asset changed before open")
		}
		raw, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
		f.Close()
		if err != nil || int64(len(raw)) != st.Size() {
			return l, errors.New("asset changed or exceeded limit")
		}
		norm, err := normalize(raw)
		if err != nil {
			return l, err
		}
		l.Assets = append(l.Assets, Asset{ID: v.ID, Description: v.Description, OriginalSHA: Digest(raw), SHA: Digest(norm), JPEG: norm})
	}
	sort.Slice(l.Assets, func(i, j int) bool { return l.Assets[i].ID < l.Assets[j].ID })
	return l, l.Validate()
}
func ValidImage(sha string, b []byte) bool {
	if !hashPattern.MatchString(sha) || len(b) == 0 || len(b) > maxJPEG || Digest(b) != sha {
		return false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != Width || cfg.Height != Height {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(b))
	return err == nil
}
func (l Library) Validate() error {
	if l.Schema != Schema || len(l.Assets) < 1 || len(l.Assets) > MaxAssets {
		return errors.New("invalid asset library")
	}
	last := ""
	seen := map[string]bool{}
	for _, a := range l.Assets {
		if !idPattern.MatchString(a.ID) || a.ID <= last || !validDescription(a.Description) || !hashPattern.MatchString(a.OriginalSHA) || seen[a.SHA] || !ValidImage(a.SHA, a.JPEG) {
			return errors.New("invalid or duplicate asset")
		}
		last = a.ID
		seen[a.SHA] = true
	}
	return nil
}

// Only unused explanatory-card slots are eligible: preserve the speaker,
// subtitle and text-card regions. Never borrow a quote's timing.
func Queries(frames int64, captions, cards []fineedit.Cue) ([]Query, error) {
	if _, err := fineedit.Assess(frames, captions, cards); err != nil {
		return nil, err
	}
	out := []Query{}
	ci := 0
	var next int64
	for _, c := range captions {
		if c.Start < next || c.End-c.Start < 30 || len([]rune(c.Text)) < 4 {
			continue
		}
		for ci < len(cards) && cards[ci].End <= c.Start {
			ci++
		}
		end := min(frames, c.Start+90)
		if ci < len(cards) {
			if cards[ci].Start <= c.Start {
				continue
			}
			end = min(end, cards[ci].Start)
		}
		if end-c.Start < 60 {
			continue
		}
		out = append(out, Query{c.Start, end, c.Text})
		next = c.Start + 180
		if len(out) == MaxQueries {
			break
		}
	}
	return out, nil
}

// SceneCaptionRanker is opt-in. Its candidates are the exact complete
// approved captions, not a decoration cadence or an extra display interval.
const SceneCaptionRanker = "scene-caption-visual/v1"
const MaxSceneQueries = 6000

func SceneCaptionQueries(frames int64, captions []fineedit.Cue) ([]Query, error) {
	if _, err := fineedit.Assess(frames, captions, nil); err != nil {
		return nil, err
	}
	out := make([]Query, 0, len(captions))
	for _, c := range captions {
		if !validDescription(c.Text) {
			return nil, errors.New("invalid source-bound scene cue")
		}
		out = append(out, Query{c.Start, c.End, c.Text})
	}
	return out, nil
}

func Texts(l Library, q []Query) []string {
	out := []string{}
	for _, a := range l.Assets {
		out = append(out, a.Description)
	}
	for _, x := range q {
		out = append(out, x.Text)
	}
	return out
}
func grams(s string) map[string]float64 {
	m := map[string]float64{}
	var word []rune
	flush := func() {
		if len(word) > 0 {
			m[string(word)]++
			word = nil
		}
	}
	var prev rune
	for _, r := range strings.ToLower(s) {
		if unicode.Is(unicode.Han, r) {
			flush()
			if prev != 0 {
				m[string([]rune{prev, r})]++
			}
			prev = r
			continue
		}
		prev = 0
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			word = append(word, r)
		} else {
			flush()
		}
	}
	flush()
	return m
}
func lexical(a, b string) float64 {
	x, y := grams(a), grams(b)
	var aa, bb, d float64
	keys := make([]string, 0, len(x))
	for k := range x {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := x[k]
		aa += v * v
		d += v * y[k]
	}
	for _, v := range y {
		bb += v * v
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return d / math.Sqrt(aa*bb)
}
func cosine(a, b []float32) (float64, error) {
	if len(a) < 2 || len(a) > 2048 || len(a) != len(b) {
		return 0, errors.New("invalid vector dimensions")
	}
	var aa, bb, d float64
	for i, x := range a {
		v, w := float64(x), float64(b[i])
		if math.IsNaN(v) || math.IsNaN(w) || math.IsInf(v, 0) || math.IsInf(w, 0) {
			return 0, errors.New("nonfinite vector")
		}
		aa += v * v
		bb += w * w
		d += v * w
	}
	if aa <= 1e-20 || bb <= 1e-20 {
		return 0, errors.New("zero vector")
	}
	return min(1, max(-1, d/math.Sqrt(aa*bb))), nil
}
func Match(l Library, q []Query, e Ledger) ([]Placement, error) {
	if err := l.Validate(); err != nil {
		return nil, err
	}
	dense := e.Ranker == SceneCaptionRanker
	visual := e.Ranker == VisualRanker || dense
	maxQueries := MaxQueries
	if dense {
		maxQueries = MaxSceneQueries
	}
	if e.Schema != Schema || e.Ranker != "" && !visual || len(q) > maxQueries || len(q) != len(e.Queries) ||
		dense && (e.Method != "lexical" || e.Motion) {
		return nil, errors.New("invalid query ledger")
	}
	var last int64
	for i, v := range q {
		if v != e.Queries[i] || v.Start < last || v.End <= v.Start || !dense && (v.End-v.Start < 60 || v.End-v.Start > 90) || !validDescription(v.Text) {
			return nil, errors.New("query ledger differs from source")
		}
		last = v.End
	}
	threshold := 0.24
	switch e.Method {
	case "lexical":
		if e.Model != "" || e.ModelDigest != "" || len(e.Vectors) != 0 {
			return nil, errors.New("unexpected lexical model")
		}
	case "ollama-local":
		threshold = 0.72
		if e.Model == "" || !hashPattern.MatchString(e.ModelDigest) || len(e.Vectors) != len(l.Assets)+len(q) {
			return nil, errors.New("invalid embedding ledger")
		}
		for _, v := range e.Vectors {
			if _, err := cosine(v, e.Vectors[0]); err != nil {
				return nil, err
			}
		}
	default:
		return nil, errors.New("unknown asset retrieval method")
	}
	if len(e.Assignments) > 0 {
		if !dense || len(e.Assignments) > MaxPlacements || len(e.Assignments) != len(l.Assets) {
			return nil, errors.New("invalid exact editorial assignments")
		}
		assets := make(map[string]Asset, len(l.Assets))
		for _, a := range l.Assets {
			assets[a.ID] = a
		}
		previous := -1
		out := make([]Placement, 0, len(e.Assignments))
		for _, item := range e.Assignments {
			a, ok := assets[item.ID]
			if !ok || item.Query <= previous || item.Query >= len(q) || (a.Synthetic && !ImageQuality(a.JPEG)) {
				return nil, errors.New("invalid exact editorial assignment")
			}
			out = append(out, makePlacement(q[item.Query], a, 1, false, true))
			delete(assets, item.ID)
			previous = item.Query
		}
		return out, nil
	}
	out := []Placement{}
	used := map[string]bool{}
	type candidate struct {
		q     Query
		index int
		score float64
	}
	var candidates []candidate
	for i, v := range q {
		best, second := -1.0, -1.0
		idx := -1
		scores := make([]float64, len(l.Assets))
		for j, a := range l.Assets {
			s := lexical(a.Description, v.Text)
			if e.Method == "ollama-local" {
				s, _ = cosine(e.Vectors[j], e.Vectors[len(l.Assets)+i])
			}
			if visual && a.Synthetic && !ImageQuality(a.JPEG) {
				s = -1
			}
			scores[j] = s
			if s > best {
				second = best
				best, idx = s, j
			} else if s > second {
				second = s
			}
		}
		if visual {
			idx = rankVisual(l.Assets, scores, idx, threshold)
		} else if best-second < .06 {
			idx = -1
		}
		if idx < 0 || scores[idx] < threshold {
			continue
		}
		c := candidate{q: v, index: idx, score: scores[idx]}
		if dense {
			candidates = append(candidates, c)
			continue
		}
		a := l.Assets[idx]
		if used[a.ID] {
			continue
		}
		placement := makePlacement(v, a, c.score, e.Motion, visual)
		out = append(out, placement)
		used[a.ID] = true
		if len(out) == MaxPlacements {
			break
		}
	}
	if dense {
		// Never let a weaker early mention consume an asset whose own caption
		// matches much more closely. Retain the strict ambiguity threshold,
		// and return chronological order for repeatable scene IDs.
		sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
		for _, c := range candidates {
			a := l.Assets[c.index]
			if used[a.ID] {
				continue
			}
			out = append(out, makePlacement(c.q, a, c.score, false, true))
			used[a.ID] = true
			if len(out) == MaxPlacements {
				break
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	}
	return out, nil
}
func makePlacement(q Query, a Asset, score float64, motion, visual bool) Placement {
	p := Placement{Query: q, ID: a.ID, SHA: a.SHA, JPEG: a.JPEG, Score: int(math.Round(score * 1000)), Synthetic: a.Synthetic, Motion: motion}
	if visual {
		p.Quality = QualityScore(a.JPEG)
	}
	return p
}

func ValidatePlacements(frames int64, captions, cards []fineedit.Cue, p []Placement) error {
	if len(p) == 0 {
		return nil
	}
	q, err := Queries(frames, captions, cards)
	if err != nil {
		return err
	}
	return validatePlacements(q, p, false)
}

func ValidateSceneCaptionPlacements(frames int64, captions []fineedit.Cue, p []Placement) error {
	q, err := SceneCaptionQueries(frames, captions)
	if err != nil {
		return err
	}
	return validatePlacements(q, p, true)
}

func validatePlacements(q []Query, p []Placement, dense bool) error {
	allowed := map[Query]bool{}
	for _, v := range q {
		allowed[v] = true
	}
	if len(p) > MaxPlacements {
		return errors.New("too many assets")
	}
	var last int64
	seen := map[string]bool{}
	for _, a := range p {
		if dense && a.Motion || !allowed[a.Query] || a.Start < last || !idPattern.MatchString(a.ID) || seen[a.ID] || a.Score < 240 || a.Score > 1000 || a.Quality < 0 || a.Quality > 1000 || !ValidImage(a.SHA, a.JPEG) {
			return errors.New("invalid source-bound asset placement")
		}
		last = a.End
		seen[a.ID] = true
	}
	return nil
}
