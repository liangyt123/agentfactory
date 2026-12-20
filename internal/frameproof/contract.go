// Package frameproof evaluates predeclared technical claims, never aesthetic completeness.
package frameproof

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

const Width, Height = 180, 320

type suite struct {
	Schema        string         `json:"schema"`
	Source        string         `json:"source_sha256"`
	Rule          string         `json:"rule_sha256"`
	Frames        int            `json:"frames"`
	FPS           int            `json:"fps"`
	DirectorBasis *DirectorBasis `json:"director_candidate_basis,omitempty"`
	WholeFilm     *filmContract  `json:"whole_film_style,omitempty"`
	Cases         []condition    `json:"cases"`
}
type condition struct {
	ID           string `json:"id"`
	Check        string `json:"check"`
	Start        int    `json:"start"`
	End          int    `json:"end"`
	ROI          []int  `json:"roi"`
	Witness      string `json:"witness"`
	EndWitness   string `json:"end_witness,omitempty"`
	MinFrames    int    `json:"min_frames"`
	pixels, last []point
}

// An omitted start is not synonymous with the first frame.
func (c *condition) UnmarshalJSON(b []byte) error {
	type plain condition
	var item struct {
		*plain
		Start *int `json:"start"`
	}
	item.plain = (*plain)(c)
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&item); err != nil {
		return err
	}
	if item.Start == nil {
		return errors.New("start frame is required")
	}
	c.Start = *item.Start
	return nil
}

type point struct {
	off int
	rgb [3]byte
}
type Locked struct {
	mu     sync.Mutex
	last   *Report
	s      suite
	digest string
}

func (l *Locked) Digest() string { return l.digest }
func valid(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && strings.ToLower(s) == s
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func read(path string, n int64) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > n {
		return nil, errors.New("expected bounded regular file")
	}
	b, e := io.ReadAll(io.LimitReader(f, n+1))
	if int64(len(b)) > n {
		return nil, errors.New("oversized input")
	}
	return b, e
}
func witness(dir, sha string, r []int) ([]point, error) {
	if !valid(sha) {
		return nil, errors.New("invalid witness digest")
	}
	b, e := read(filepath.Join(dir, sha+".png"), 1<<20)
	if e != nil {
		return nil, e
	}
	if digest(b) != sha {
		return nil, errors.New("witness digest mismatch")
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width != r[2] || cfg.Height != r[3] {
		return nil, errors.New("witness dimensions differ from region")
	}
	im, e := png.Decode(bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	var ps []point
	for y := 0; y < r[3]; y++ {
		for x := 0; x < r[2]; x++ {
			c := color.NRGBAModel.Convert(im.At(x, y)).(color.NRGBA)
			switch c.A {
			case 0:
			case 255:
				ps = append(ps, point{3 * ((r[1]+y)*Width + r[0] + x), [3]byte{c.R, c.G, c.B}})
			default:
				return nil, errors.New("witness mask must be binary")
			}
		}
	}
	if len(ps) < 16 {
		return nil, errors.New("witness requires 16+ marked phone pixels")
	}
	return ps, nil
}

// Lock loads and snapshots both the trusted spec and content-addressed witnesses before generation.
func Lock(path, pin, source, rule string) (*Locked, error) {
	return lock(path, pin, source, rule, nil, false)
}

// LockFilmReview is the standalone opt-in only. This contract must never authorize publication.
func LockFilmReview(path, pin, source, rule string) (*Locked, error) {
	return lock(path, pin, source, rule, nil, true)
}
func lock(path, pin, source, rule string, candidate *DirectorCheck, standaloneFilm bool) (*Locked, error) {
	b, e := read(path, 256<<10)
	if e != nil {
		return nil, e
	}
	if !valid(pin) || digest(b) != pin {
		return nil, errors.New("frame contract digest mismatch")
	}
	l := &Locked{digest: pin}
	s := &l.s
	if e = strictyaml.Decode(b, 256<<10, s); e != nil {
		return nil, e
	}
	if s.Schema != "agentfactory.frame-contract/v1" || !valid(source) || !valid(rule) || source != s.Source || rule != s.Rule || s.FPS != 30 || s.Frames < 2 || s.Frames > 36000 || len(s.Cases) == 0 || len(s.Cases) > 64 {
		return nil, errors.New("wrong source, rule, schema or unsupported frame domain")
	}
	seen := map[string]bool{}
	for i := range s.Cases {
		c := &s.Cases[i]
		r := c.ROI
		if len(c.ID) == 0 || len(c.ID) > 96 || seen[c.ID] || c.Start < 0 || c.Start >= c.End || c.End > s.Frames || len(r) != 4 || r[0] < 0 || r[1] < 0 || r[2] < 1 || r[3] < 1 || r[2] > Width || r[3] > Height || r[0] > Width-r[2] || r[1] > Height-r[3] {
			return nil, fmt.Errorf("invalid frame case %q", c.ID)
		}
		seen[c.ID] = true
		switch c.Check {
		case "visible":
			if c.MinFrames <= 0 || c.MinFrames > c.End-c.Start {
				return nil, errors.New("visible needs contiguous dwell")
			}
		case "absent":
			if c.MinFrames != 0 {
				return nil, errors.New("absent applies to all frames")
			}
		case "motion":
			if c.MinFrames < 2 || c.MinFrames >= c.End-c.Start {
				return nil, errors.New("motion requires two or more consecutive changes")
			}
		default:
			return nil, errors.New("unknown frame assertion")
		}
		c.pixels, e = witness(filepath.Dir(path), c.Witness, r)
		if e != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, e)
		}
		if c.Check == "motion" {
			c.last, e = witness(filepath.Dir(path), c.EndWitness, r)
			if e != nil {
				return nil, e
			}
			if len(c.last) != len(c.pixels) {
				return nil, errors.New("different motion masks")
			}
			var distinct int
			for j, p := range c.pixels {
				q := c.last[j]
				if p.off != q.off {
					return nil, errors.New("different motion masks")
				}
				if distance(p.rgb[:], q.rgb[:]) > 60 {
					distinct++
				}
			}
			if distinct*20 < len(c.pixels) {
				return nil, errors.New("motion endpoints too similar")
			}
		} else if c.EndWitness != "" {
			return nil, errors.New("unexpected end witness")
		}
	}
	if standaloneFilm != (s.WholeFilm != nil) {
		return nil, errors.New("film style contract requires stand-alone video-frame-proof -whole-film-review")
	}
	if s.WholeFilm != nil {
		if err := s.WholeFilm.bind(*s, filepath.Dir(path)); err != nil {
			return nil, err
		}
	}
	if (candidate == nil) != (s.DirectorBasis == nil) {
		return nil, errors.New("director candidate basis is required only in candidate mode")
	}
	if candidate != nil {
		if err := candidate.bind(s, filepath.Dir(path)); err != nil {
			return nil, err
		}
	}
	return l, nil
}
