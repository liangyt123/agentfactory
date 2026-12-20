package frameproof

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
)

type frameRange struct {
	Start int `json:"start_frame"`
	End   int `json:"end_exclusive"`
}

type Observation struct {
	ID      string `json:"id"`
	Check   string `json:"check"`
	Start   int    `json:"start"`
	End     int    `json:"end"`
	Matches int    `json:"matching_frames"`
	Stable  int    `json:"longest_match"`
	Motion  int    `json:"longest_motion"`
	Passed  bool   `json:"passed"`
}
type Report struct {
	Schema    string        `json:"schema"`
	Contract  string        `json:"contract_sha256"`
	Source    string        `json:"source_sha256"`
	Rule      string        `json:"rule_sha256"`
	Video     string        `json:"video_sha256"`
	Frames    int           `json:"decoded_frames"`
	WholeFilm *filmReport   `json:"whole_film_style,omitempty"`
	Cases     []Observation `json:"cases"`
	Passed    bool          `json:"passed"`
}
type progress struct {
	run, moving int
	first, last bool
}

func distance(a, b []byte) int {
	sum := 0
	for i := 0; i < 3; i++ {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return sum
}

// RGB L1 <=48 in at least 92% of masked pixels is an endpoint match.
// Motion requires at least 2% of masked pixels changing (L1 >=32) on each adjacent frame.
func matches(p []point, f []byte) bool {
	var n int
	for _, q := range p {
		if distance(q.rgb[:], f[q.off:q.off+3]) <= 48 {
			n++
		}
	}
	return n*100 >= len(p)*92
}
func changed(p []point, a, b []byte) bool {
	var n int
	for _, q := range p {
		if distance(a[q.off:q.off+3], b[q.off:q.off+3]) >= 32 {
			n++
		}
	}
	return n*100 >= len(p)*2
}
func fileSHA(f *os.File) (string, error) {
	if _, e := f.Seek(0, 0); e != nil {
		return "", e
	}
	h := sha256.New()
	if _, e := io.Copy(h, f); e != nil {
		return "", e
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// Verify can reuse only its own successful measurement of these exact file bytes
// under the same immutable contract. Never memoize a producer-supplied receipt.
func (l *Locked) Verify(ctx context.Context, path string) (Report, error) {
	var r Report
	f, e := os.Open(path)
	if e != nil {
		return r, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return r, e
	}
	if !info.Mode().IsRegular() {
		return r, errors.New("candidate not regular")
	}
	sha, e := fileSHA(f)
	if e != nil {
		return r, e
	}
	l.mu.Lock()
	if last := l.last; last != nil && last.Video == sha {
		cached := *last
		cached.Cases = append([]Observation(nil), last.Cases...)
		cached.WholeFilm = cloneFilmReport(last.WholeFilm)
		l.mu.Unlock()
		return cached, nil
	}
	l.mu.Unlock()
	cmd := func(name string, args ...string) (*exec.Cmd, error) {
		if _, e := f.Seek(0, 0); e != nil {
			return nil, e
		}
		c := exec.CommandContext(ctx, name, args...)
		c.ExtraFiles = []*os.File{f}
		return c, nil
	}
	probe, e := cmd("ffprobe", "-v", "error", "-f", "mov", "-protocol_whitelist", "file,pipe", "-select_streams", "v:0", "-show_entries", "stream=width,height,avg_frame_rate,r_frame_rate,time_base:packet=pts", "-of", "json", "/dev/fd/3")
	if e != nil {
		return r, e
	}
	var metadata probeOutput
	probe.Stdout = &metadata
	e = probe.Run()
	b := metadata.data.Bytes()
	if e != nil {
		return r, fmt.Errorf("frame probe: %w", e)
	}
	var v struct {
		Packets []struct {
			PTS *int64 `json:"pts"`
		}
		Streams []struct {
			Width, Height int
			TimeBase      string `json:"time_base"`
			Avg           string `json:"avg_frame_rate"`
			Rate          string `json:"r_frame_rate"`
		}
	}
	if e = json.Unmarshal(b, &v); e != nil || len(v.Streams) != 1 {
		return r, errors.New("invalid video stream")
	}
	st := v.Streams[0]
	if st.Width*16 != st.Height*9 || st.Avg != "30/1" || st.Rate != "30/1" {
		return r, errors.New("expected 9:16 at 30fps")
	}
	if len(v.Packets) != l.s.Frames {
		return r, errors.New("packet count differs from locked 30fps sequence")
	}
	parts := strings.Split(st.TimeBase, "/")
	if len(parts) != 2 {
		return r, errors.New("invalid video timebase")
	}
	num, e1 := strconv.ParseInt(parts[0], 10, 32)
	den, e2 := strconv.ParseInt(parts[1], 10, 32)
	if e1 != nil || e2 != nil || num <= 0 || den <= 0 || den%(30*num) != 0 {
		return r, errors.New("video timebase cannot represent exact 30fps frames")
	}
	step := den / (30 * num)
	times := make([]int64, len(v.Packets))
	for i, p := range v.Packets {
		if p.PTS == nil || *p.PTS < 0 || *p.PTS > 1<<50 {
			return r, errors.New("invalid video timestamp")
		}
		times[i] = *p.PTS
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	origin := int64(0)
	if spec := l.s.WholeFilm; spec != nil {
		if spec.TimeBase != st.TimeBase {
			return r, errors.New("film style contract does not bind the video timebase")
		}
		origin = *spec.StartPTS
	}
	if times[0] != origin {
		return r, errors.New("candidate begins after the locked timeline origin")
	}
	for i := 1; i < len(times); i++ {
		if times[i]-times[i-1] != step {
			return r, errors.New("nonuniform presentation timing")
		}
	}
	c, e := cmd("ffmpeg", "-nostdin", "-v", "error", "-xerror", "-threads", "1", "-f", "mov", "-protocol_whitelist", "file,pipe", "-i", "/dev/fd/3", "-map", "0:v:0", "-an", "-filter_threads", "1", "-vf", "scale=180:320:flags=area,format=rgb24", "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	if e != nil {
		return r, e
	}
	out, e := c.StdoutPipe()
	if e != nil {
		return r, e
	}
	c.Stderr = os.Stderr
	if e = c.Start(); e != nil {
		return r, e
	}
	defer func() {
		out.Close()
		if c.ProcessState == nil {
			c.Process.Kill()
			c.Wait()
		}
	}()
	s := l.s
	r = Report{Schema: "agentfactory.frame-proof/v1", Contract: l.digest, Source: s.Source, Rule: s.Rule, Video: sha, Passed: true}
	p := make([]progress, len(s.Cases))
	failedWindows := map[string][]frameRange{}
	for _, a := range s.Cases {
		r.Cases = append(r.Cases, Observation{ID: a.ID, Check: a.Check, Start: a.Start, End: a.End})
	}
	now, prev := make([]byte, Width*Height*3), make([]byte, Width*Height*3)
	for {
		_, err := io.ReadFull(out, now)
		if err == io.EOF {
			break
		}
		if err != nil {
			return r, fmt.Errorf("incomplete frame: %w", err)
		}
		n := r.Frames
		if n >= s.Frames {
			return r, errors.New("extra candidate frames")
		}
		r.Frames++
		for i, a := range s.Cases {
			if n < a.Start || n >= a.End {
				continue
			}
			o, g := &r.Cases[i], &p[i]
			hit := matches(a.pixels, now)
			if s.WholeFilm != nil && ((a.Check == "absent" && hit) || (a.Check == "visible" && a.MinFrames == a.End-a.Start && !hit)) {
				runs := failedWindows[a.ID]
				k := len(runs)
				if k > 0 && runs[k-1].End == n {
					runs[k-1].End++
				} else {
					failedWindows[a.ID] = append(runs, frameRange{n, n + 1})
				}
			}
			if hit {
				o.Matches++
				g.run++
				o.Stable = max(o.Stable, g.run)
			} else {
				g.run = 0
			}
			if a.Check == "motion" {
				if n == a.Start {
					g.first = hit
				}
				if n == a.End-1 {
					g.last = matches(a.last, now)
				}
				if n > a.Start && changed(a.pixels, now, prev) {
					g.moving++
					o.Motion = max(o.Motion, g.moving)
				} else {
					g.moving = 0
				}
			}
		}
		now, prev = prev, now
	}
	if e = c.Wait(); e != nil {
		return r, fmt.Errorf("decode: %w", e)
	}
	if r.Frames != s.Frames {
		return r, fmt.Errorf("decoded %d frames, locked %d", r.Frames, s.Frames)
	}
	end, e := fileSHA(f)
	if e != nil || end != sha {
		return r, errors.New("candidate changed during decode")
	}
	for i, a := range s.Cases {
		o, g := &r.Cases[i], p[i]
		switch a.Check {
		case "visible":
			o.Passed = o.Stable >= a.MinFrames
		case "absent":
			o.Passed = o.Matches == 0
		case "motion":
			o.Passed = g.first && g.last && o.Motion >= a.MinFrames
		}
		r.Passed = r.Passed && o.Passed
	}
	if l.s.WholeFilm != nil {
		r.WholeFilm = l.s.WholeFilm.summarize(r, times[0], num, den, failedWindows)
	}
	if r.Passed {
		cached := r
		cached.Cases = append([]Observation(nil), r.Cases...)
		cached.WholeFilm = cloneFilmReport(r.WholeFilm)
		l.mu.Lock()
		l.last = &cached
		l.mu.Unlock()
	}
	return r, nil
}

// Drain a bounded packet table; poisoned or radically out-of-scope media cannot allocate arbitrary diagnostics.
type probeOutput struct{ data bytes.Buffer }

func (p *probeOutput) Write(b []byte) (int, error) {
	if p.data.Len()+len(b) > 4<<20 {
		return 0, errors.New("packet table exceeds frame domain")
	}
	return p.data.Write(b)
}
