package videoingest

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
)

func TestContinuousLedgerArtworkRetainsFactsAndCaptionClearance(t *testing.T) {
	p := templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4"}
	d := SourceEvidenceScene{Title: "供给合同", Metric: "合同底价", Value: "42亿美元", Period: "FY28", Context: "非当期收入", Source: "审定来源第 5 页"}
	lead := continuousLedgerSVG(d.Title, nil, p, d.Source)
	row := continuousLedgerSVG(d.Title, &d, p, d.Source)
	for _, word := range []string{d.Title, d.Metric, d.Value, d.Period, d.Context, d.Source} {
		if !strings.Contains(row, word) {
			t.Fatalf("missing exact verified copy %q", word)
		}
	}
	for _, future := range []string{d.Metric, d.Value, d.Period, d.Context} {
		if strings.Contains(lead, future) {
			t.Fatalf("lead exposes premature %q", future)
		}
	}
	if !strings.Contains(lead, d.Source) {
		t.Fatal("authored source lead was lost")
	}
	box := (TableState{Ledger: true, Continuous: true, Asset: 1}).Box()
	if box != (SceneBox{X: 24, Y: 804, W: 672, H: 208}) || box.Y+box.H > 1012 {
		t.Fatalf("foreground fixture leaves speaker/untouched subtitle reservation: %+v", box)
	}
}

func TestContinuousLedgerPixelGuardRejectsSplitLostPresenterAndLingeringGap(t *testing.T) {
	source := bytes.Repeat([]byte{100}, routeMotionFrameBytes)
	actual := bytes.Clone(source)
	fill := func(a []byte, x0, y0, x1, y1 int, value byte) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				i := (y*routeMotionWidth + x) * 3
				a[i], a[i+1], a[i+2] = value, value, value
			}
		}
	}
	fill(actual, 8, 201, 170, 251, 25) // A legitimate active foreground band.
	if !verifiedLedgerContinuityFrame(actual, source, false) {
		t.Fatal("local lower evidence incorrectly obscures optical source proof")
	}
	if verifiedLedgerContinuityFrame(actual, source, true) {
		t.Fatal("an empty-data gap retained the foreground panel")
	}
	for _, bad := range []struct {
		name           string
		x0, y0, x1, y1 int
	}{
		{"split the frame", 0, 146, 180, 320},
		{"reframe away from speaker", 42, 96, 139, 192},
		{"vignette the stable room", 12, 32, 168, 95},
	} {
		t.Run(bad.name, func(t *testing.T) {
			mutated := bytes.Clone(source)
			fill(mutated, bad.x0, bad.y0, bad.x1, bad.y1, 24)
			if verifiedLedgerContinuityFrame(mutated, source, false) {
				t.Fatal("render lost the original shot but still passed")
			}
		})
	}
}

func TestContinuousLedgerReferenceUsesTheSamePhysicalPhoneSampling(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	p := templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4"}
	s := TableState{Continuous: true, Ledger: true, LedgerLead: true, SVG: continuousLedgerSVG("来源", nil, p, "准确资料第 5 页")}
	ctx := context.Background()
	jpeg, err := s.ReferenceJPEG(ctx, ffmpeg)
	if err != nil {
		t.Fatal(err)
	}
	phone, err := s.ForegroundLedgerReference(ctx, ffmpeg, jpeg)
	if err != nil {
		t.Fatal(err)
	}
	b := s.Box()
	c := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-f", "mjpeg", "-i", "pipe:0", "-vf", "scale=144:75:flags=area", "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	c.Stdin = bytes.NewReader(jpeg)
	direct, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	if b.H != 88 || len(phone) != 144*75*3 || bytes.Equal(phone, direct) {
		t.Fatal("phone probe skipped the real first-stage scale of the short evidence lead")
	}
	if !ForegroundLedgerWordsVisible(phone, phone, true, true) {
		t.Fatal("lead reference lacks independent title and full attribution ink")
	}
}
