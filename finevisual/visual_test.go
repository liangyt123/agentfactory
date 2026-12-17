package finevisual

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
)

func frame(r, g, b byte) []byte {
	p := make([]byte, Width*Height*3)
	for i := 0; i < len(p); i += 3 {
		p[i], p[i+1], p[i+2] = r, g, b
	}
	return p
}
func TestSamples(t *testing.T) {
	cs := []Interval{}
	for i := int64(0); i < 100; i++ {
		cs = append(cs, Interval{i * 30, i*30 + 20})
	}
	s, err := Samples(3000, cs)
	if err != nil || len(s) > MaxSamples || len(s) < 12 {
		t.Fatal(s, err)
	}
	if _, err := Samples(100, []Interval{{5, 20}, {10, 22}}); err == nil {
		t.Fatal("overlapping caption accepted")
	}
}
func TestPixels(t *testing.T) {
	src := frame(110, 90, 70)
	dst := frame(16, 23, 34)
	s := Sample{15, true}
	o, err := Inspect(s, src, dst)
	if err != nil || len(o.Issues) != 1 {
		t.Fatal(o, err)
	}
	for x := 100; x < 120; x++ {
		for y := 530; y < 540; y++ {
			i := (y*Width + x) * 3
			dst[i], dst[i+1], dst[i+2] = 255, 255, 255
		}
	}
	o, err = Inspect(s, src, dst)
	if err != nil || len(o.Issues) != 0 {
		t.Fatal(o, err)
	}
	o, err = Inspect(s, src, frame(0, 0, 0))
	if err != nil || len(o.Issues) != 2 {
		t.Fatal(o, err)
	}
	if _, err := Inspect(s, src, []byte{1}); err == nil {
		t.Fatal("short frame accepted")
	}
}
func TestRealFFmpeg(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ctx := context.Background()
	d := t.TempDir()
	makeClip := func(name, color, filter string) string {
		t.Helper()
		p := filepath.Join(d, name+".mp4")
		args := []string{"-v", "error", "-f", "lavfi", "-i", "color=c=" + color + ":s=360x640:r=30:d=1"}
		if filter != "" {
			args = append(args, "-vf", filter)
		}
		args = append(args, "-c:v", "mpeg4", "-q:v", "2", "-threads", "1", p)
		if o, err := exec.Command(ff, args...).CombinedOutput(); err != nil {
			t.Fatalf("fixture: %v %s", err, o)
		}
		return p
	}
	source := makeClip("source", "red", "")
	good := makeClip("good", "0x101722", "drawbox=x=100:y=530:w=20:h=10:color=white:t=fill")
	bad := makeClip("bad", "black", "")
	a, _ := fileHash(source)
	for _, item := range []struct {
		p    string
		pass bool
	}{{good, true}, {bad, false}} {
		b, _ := fileHash(item.p)
		r, err := MeasureWithCards(ctx, ff, source, item.p, a, b, 30, []Interval{{0, 30}}, nil)
		if err != nil || r.Passed != item.pass {
			t.Fatal(r, err)
		}
		if _, err := MeasureWithCards(ctx, ff, source, item.p, a, a, 30, []Interval{{0, 30}}, nil); err == nil {
			t.Fatal("wrong hash accepted")
		}
	}
}

func TestCardPixels(t *testing.T) {
	p := frame(27, 48, 66)
	o, err := InspectCard(30, p)
	if err != nil || len(o.Issues) != 2 {
		t.Fatal(o, err)
	}
	for y := 155; y < 230; y++ {
		for x := 36; x < 40; x++ {
			i := (y*Width + x) * 3
			p[i], p[i+1], p[i+2] = 93, 210, 189
		}
	}
	for y := 170; y < 180; y++ {
		for x := 80; x < 90; x++ {
			i := (y*Width + x) * 3
			p[i], p[i+1], p[i+2] = 255, 255, 255
		}
	}
	o, err = InspectCard(30, p)
	if err != nil || len(o.Issues) != 0 {
		t.Fatal(o, err)
	}
	if _, err := CardSamples(100, []Interval{{0, 20}, {10, 40}}); err == nil {
		t.Fatal("overlap accepted")
	}
}
func TestRealFFmpegCards(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	d := t.TempDir()
	p := filepath.Join(d, "card.mp4")
	filter := "drawbox=x=36:y=150:w=4:h=90:color=0x5dd2bd:t=fill,drawbox=x=80:y=170:w=20:h=10:color=white:t=fill,drawbox=x=100:y=530:w=20:h=10:color=white:t=fill"
	args := []string{"-v", "error", "-f", "lavfi", "-i", "color=c=0x101722:s=360x640:r=30:d=1", "-vf", filter, "-c:v", "mpeg4", "-q:v", "2", "-threads", "1", p}
	if b, err := exec.Command(ff, args...).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	sha, err := fileHash(p)
	if err != nil {
		t.Fatal(err)
	}
	got, err := MeasureWithCards(context.Background(), ff, p, p, sha, sha, 30, []Interval{{0, 30}}, []Interval{{0, 30}})
	if err != nil || !got.Passed || len(got.Cards) != 1 {
		t.Fatal(got, err)
	}
}
