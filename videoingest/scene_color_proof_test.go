package videoingest

import (
	"bytes"
	"context"
	"github.com/liangyt123/agentfactory/templaterules"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNativeLedgerRejectsRedInsteadOfEvidenceCyan(t *testing.T) {
	ctx := context.Background()
	color := &templaterules.Style{SceneColors: &templaterules.SceneColors{Reveal: "#DC5528", Evidence: "#18A9C6"}}
	cyan := color.PaletteFor(templaterules.EvidenceMain)
	red := color.PaletteFor(templaterules.RevealAccent)
	d := SourceEvidenceScene{Job: EvidenceActual, Title: "示例统计", Metric: "本季用量", Value: "28%", Period: "本季", Context: "样例数值", Source: "合成证据"}
	s := TableState{Start: 0, End: 5, Asset: 1, Ledger: true, Continuous: true, WitnessedAccent: cyan.Accent, SVG: continuousLedgerSVG("测试表格", &d, *cyan, "")}
	r, e := s.ReferenceJPEG(ctx, "ffmpeg")
	if e != nil {
		t.Fatal(e)
	}
	oracle, e := s.ForegroundLedgerReference(ctx, "ffmpeg", r)
	if e != nil {
		t.Fatal(e)
	}
	for i, p := range []*templaterules.Palette{cyan, red} {
		s.SVG = continuousLedgerSVG("测试表格", &d, *p, "")
		raw, e := s.ReferenceJPEG(ctx, "ffmpeg")
		if e != nil {
			t.Fatal(e)
		}
		f := filepath.Join(t.TempDir(), "clip.mp4")
		cmd := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "mjpeg", "-i", "pipe:0", "-frames:v", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-threads", "1", f)
		cmd.Stdin = bytes.NewReader(raw)
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%s %v", b, e)
		}
		got, e := exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-i", f, "-vf", "scale=336:104:flags=area,scale=144:75:flags=area", "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
		if e != nil {
			t.Fatal(e)
		}
		if ledgerAccentVisible(got, oracle, cyan.Accent, foregroundLedgerValueBand) != (i == 0) {
			t.Fatalf("incorrect phone gate for palette %s", p.Accent)
		}
	}
}
