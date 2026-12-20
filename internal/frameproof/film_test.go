package frameproof

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

func filmWitnessForTest(t *testing.T, dir, src string, b filmBeat) filmEvidence {
	t.Helper()
	v := observedFilmBasis{Schema: "agentfactory.film-witness/v1", Source: src, Role: b.Role, Family: b.Family, Start: 12, End: 16, Method: "original_template_observation", Note: "Synthetic fixture: stable stage shape and role markers only."}
	raw, e := strictyaml.Encode(v)
	if e != nil {
		t.Fatal(e)
	}
	sha := digest(raw)
	if e = os.WriteFile(filepath.Join(dir, sha+".yaml"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	return filmEvidence{Start: 12, End: 16, SHA: sha}
}

func filmFixture(t *testing.T) (suite, string) {
	t.Helper()
	dir := t.TempDir()
	pts := int64(328)
	f := &filmContract{Scope: "whole_film", Reference: strings.Repeat("a", 64), StartPTS: &pts, TimeBase: "1/15360"}
	s := suite{Frames: 36, FPS: 30, WholeFilm: f}
	put := func(b *filmBeat, kind, typ string, a, z int) {
		id := b.ID + "_" + kind
		if kind == "reveal" {
			id += string(rune('0' + len(b.Checks)))
		}
		dwell := z - a
		if typ == "absent" {
			dwell = 0
		}
		s.Cases = append(s.Cases, condition{ID: id, Check: typ, Start: a, End: z, MinFrames: dwell})
		b.Checks = append(b.Checks, filmCheck{Kind: kind, Case: id})
	}
	for n, p := range []struct{ id, ch, role, family string }{{"first", "early", "parallel", "board"}, {"second", "middle", "causal", "conveyor"}, {"last", "late", "parallel", "board"}} {
		a := n * 10
		b := filmBeat{ID: p.id, Chapter: p.ch, Role: p.role, Family: p.family, Start: a, End: a + 10, Purpose: "Show a supported relation", Obligation: "Same stage with two distinct approved reveals"}
		put(&b, "shared_scene", "visible", a, a+10)
		put(&b, "reveal", "visible", a+2, a+4)
		put(&b, "reveal", "visible", a+7, a+9)
		b.Evidence = filmWitnessForTest(t, dir, f.Reference, b)
		f.Beats = append(f.Beats, b)
	}
	b := filmBeat{ID: "return", Chapter: "late", Role: "presenter_return", Family: "contained_presenter", Start: 30, End: 36, Purpose: "Return attention to the conclusion", Presenter: "No new visual meaning at this speech boundary"}
	put(&b, "crown_visible", "visible", 30, 36)
	put(&b, "crown_clear", "absent", 30, 36)
	put(&b, "gesture_absent", "absent", 30, 36)
	b.Evidence = filmWitnessForTest(t, dir, f.Reference, b)
	f.Beats = append(f.Beats, b)
	return s, dir
}

func TestWholeFilmBeatEnterFrameIsNotImplicit(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{{"id: a\nrelease_frame: 9\n", false}, {"id: a\nenter_frame: 0\nrelease_frame: 9\n", true}} {
		var b filmBeat
		if e := strictyaml.Decode([]byte(tc.raw), 1024, &b); (e == nil) != tc.want {
			t.Fatal(e)
		}
	}
}

func TestWholeFilmStyleDeclaredCases(t *testing.T) {
	var fixture struct {
		Schema string `json:"schema"`
		Scope  string `json:"scope"`
		Cases  []struct {
			ID       string `json:"id"`
			Change   string `json:"change"`
			Expected string `json:"expected"`
		} `json:"cases"`
	}
	raw, e := os.ReadFile("../../testdata/frame-behavior/whole-film-cases.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if e = strictyaml.Decode(raw, 32<<10, &fixture); e != nil || fixture.Schema != "agentfactory.whole-film-style-regressions/v1" || len(fixture.Cases) != 10 {
		t.Fatal(e)
	}
	for _, v := range fixture.Cases {
		t.Run(v.ID, func(t *testing.T) {
			s, dir := filmFixture(t)
			f := s.WholeFilm
			switch v.Change {
			case "none":
			case "omit_middle":
				f.Beats = append(f.Beats[:1], f.Beats[2:]...)
			case "unrelated_family":
				f.Beats[2].Family = "unrelated"
				f.Beats[2].Evidence = filmWitnessForTest(t, dir, f.Reference, f.Beats[2])
			case "reverse_parallel_reveals":
				q := f.Beats[0].Checks
				q[1], q[2] = q[2], q[1]
			case "shortened_causal_stage":
				s.Cases[3].Start++
			case "omit_causal_reveal":
				f.Beats[1].Checks = f.Beats[1].Checks[:2]
			case "omit_crown_visibility":
				f.Beats[3].Checks = f.Beats[3].Checks[1:]
			case "shorten_gesture_guard":
				s.Cases[11].End--
			case "wrong_reference":
				f.Reference = strings.Repeat("b", 64)
			case "no_disposition":
				f.Beats[1].Obligation = ""
			default:
				t.Fatal("unknown fixture")
			}
			e := f.bind(s, dir)
			if v.Expected == "pass" && e != nil || v.Expected != "pass" && (e == nil || !strings.Contains(e.Error(), v.Expected)) {
				t.Fatalf("expect %q, got %v", v.Expected, e)
			}
		})
	}
}

func TestWholeFilmLocalizedFailuresNotPublication(t *testing.T) {
	s, _ := filmFixture(t)
	r := Report{}
	for i, c := range s.Cases {
		r.Cases = append(r.Cases, Observation{ID: c.ID, Start: c.Start, End: c.End, Passed: i != 7 && i != 9 && i != 11})
	}
	out := s.WholeFilm.summarize(r, 328, 1, 15360, nil)
	if out.Publish || len(out.Dirty) != 3 || out.Dirty[0].Rule != "film_reveal" || out.Dirty[0].Start != 22 || out.Dirty[0].End != 24 || out.Dirty[0].StartMS != 754 || out.Dirty[0].EndMS != 822 || out.Dirty[1].Rule != "film_crown_visible" || out.Dirty[2].Rule != "film_gesture_absent" {
		t.Fatalf("%+v", out)
	}
	if !out.Beats[0].Passed || !out.Beats[1].Passed || out.Beats[2].Passed || out.Beats[3].Passed {
		t.Fatal(out.Beats)
	}
}

func TestWholeFilmDecodedPresenterReturn(t *testing.T) {
	dir := t.TempDir()
	src, rule, reference := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	pts := int64(0)
	f := &filmContract{Scope: "whole_film", Reference: reference, StartPTS: &pts, TimeBase: "1/15360"}
	s := suite{Schema: "agentfactory.frame-contract/v1", Source: src, Rule: rule, Frames: 18, FPS: 30, WholeFilm: f}
	for i, c := range []string{"early", "middle", "late"} {
		b := filmBeat{ID: c, Chapter: c, Role: "setup", Family: "contained", Start: i * 4, End: (i + 1) * 4, Purpose: "Bounded setup.", Presenter: "No new visual burden."}
		b.Evidence = filmWitnessForTest(t, dir, reference, b)
		f.Beats = append(f.Beats, b)
	}
	b := filmBeat{ID: "return", Chapter: "late", Role: "presenter_return", Family: "contained", Start: 12, End: 18, Purpose: "Restore it.", Presenter: "Conclusion is spoken."}
	b.Evidence = filmWitnessForTest(t, dir, reference, b)
	points := []struct {
		kind, assertion string
		y               int
		col             color.NRGBA
	}{
		{"crown_visible", "visible", 20, color.NRGBA{R: 230, B: 232, A: 255}},
		{"crown_clear", "absent", 0, color.NRGBA{R: 240, G: 185, A: 255}},
		{"gesture_absent", "absent", 120, color.NRGBA{G: 210, B: 230, A: 255}},
	}
	for _, p := range points {
		var buf bytes.Buffer
		im := image.NewNRGBA(image.Rect(0, 0, 14, 14))
		draw.Draw(im, im.Bounds(), &image.Uniform{C: p.col}, image.Point{}, draw.Src)
		if e := png.Encode(&buf, im); e != nil {
			t.Fatal(e)
		}
		sha := digest(buf.Bytes())
		if e := os.WriteFile(filepath.Join(dir, sha+".png"), buf.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
		dwell := 0
		if p.assertion == "visible" {
			dwell = 6
		}
		s.Cases = append(s.Cases, condition{ID: p.kind, Check: p.assertion, Start: 12, End: 18, ROI: []int{32, p.y, 14, 14}, Witness: sha, MinFrames: dwell})
		b.Checks = append(b.Checks, filmCheck{Kind: p.kind, Case: p.kind})
	}
	f.Beats = append(f.Beats, b)
	enc, e := strictyaml.Encode(s)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "spec.yaml")
	if e = os.WriteFile(path, enc, 0600); e != nil {
		t.Fatal(e)
	}
	pin := digest(enc)
	if _, e = Lock(path, pin, src, rule); e == nil {
		t.Fatal("production API must not accept a standalone film review")
	}
	locked, e := LockFilmReview(path, pin, src, rule)
	if e != nil {
		t.Fatal(e)
	}
	for _, variant := range []string{"good", "crown_clip", "hand_interrupt"} {
		t.Run(variant, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			var frames bytes.Buffer
			for n := 0; n < 18; n++ {
				frame := make([]byte, Width*Height*3)
				for j, p := range points {
					active := j == 0 && !(variant == "crown_clip" && n == 14) || j == 1 && variant == "crown_clip" && n == 14 || j == 2 && variant == "hand_interrupt" && n == 15
					if !active {
						continue
					}
					for y := p.y; y < p.y+14; y++ {
						for x := 32; x < 46; x++ {
							o := (y*Width + x) * 3
							copy(frame[o:o+3], []byte{p.col.R, p.col.G, p.col.B})
						}
					}
				}
				frames.Write(frame)
			}
			dest := filepath.Join(dir, variant+".mp4")
			cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "rawvideo", "-pixel_format", "rgb24", "-video_size", "180x320", "-framerate", "30", "-i", "pipe:0", "-pix_fmt", "yuv420p", "-c:v", "libx264", "-threads", "1", "-video_track_timescale", "15360", dest)
			cmd.Stdin = &frames
			if data, e := cmd.CombinedOutput(); e != nil {
				t.Fatal(e, string(data))
			}
			r, e := locked.Verify(ctx, dest)
			if e != nil || r.Passed != (variant == "good") || r.WholeFilm == nil {
				t.Fatal(e, r)
			}
			dirty := r.WholeFilm.Dirty
			switch variant {
			case "good":
				if len(dirty) != 0 {
					t.Fatal(dirty)
				}
			case "crown_clip":
				if len(dirty) != 2 || dirty[0].Start != 14 || dirty[0].End != 15 || dirty[1].Start != 14 || dirty[0].Rule != "film_crown_visible" || dirty[1].Rule != "film_crown_clear" {
					t.Fatal(dirty)
				}
			case "hand_interrupt":
				if len(dirty) != 1 || dirty[0].Start != 15 || dirty[0].End != 16 || dirty[0].Rule != "film_gesture_absent" {
					t.Fatal(dirty)
				}
			}
		})
	}
}
