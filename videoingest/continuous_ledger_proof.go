package videoingest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
)

type ledgerPresenterWindow struct {
	start, end       int64
	gapStart, gapEnd int64
}

type ledgerContinuityArea struct{ x0, y0, x1, y1 int }

// Optical probes compare the actual source shot, not a face detector. The
// third and fourth probes catch a blanket panel even when upper skin looks
// unchanged. Captions and the actual evidence surface are never the reference
// for this independent comparison.
var ledgerContinuityAreas = []ledgerContinuityArea{
	{12, 32, 168, 95}, {42, 96, 139, 192}, {1, 154, 6, 248}, {174, 154, 179, 248},
}

func ledgerContinuityDistance(a, b []byte, r ledgerContinuityArea) float64 {
	var delta int
	for y := r.y0; y < r.y1; y++ {
		for x := r.x0; x < r.x1; x++ {
			i := (y*routeMotionWidth + x) * 3
			d := routeLuma(a[i:i+3]) - routeLuma(b[i:i+3])
			delta += max(d, -d)
		}
	}
	return float64(delta) / float64((r.y1-r.y0)*(r.x1-r.x0))
}

func verifiedLedgerContinuityFrame(actual, source []byte, dataGap bool) bool {
	for _, r := range ledgerContinuityAreas {
		if ledgerContinuityDistance(actual, source, r) > 12 {
			return false
		}
	}
	// The lead can clear before the factual row. There is no placeholder
	// anywhere in the evidence band in that interval.
	return !dataGap || ledgerContinuityDistance(actual, source, ledgerContinuityArea{15, 204, 166, 250}) <= 9
}

func verifyLedgerPresenterContinuity(ctx context.Context, ffmpeg, path, source string, p EditingPlan) error {
	if !p.LedgerContinuity {
		return nil
	}
	var windows []ledgerPresenterWindow
	var selectTerms []string
	for _, t := range p.SourceTables {
		w := ledgerPresenterWindow{start: t.Open, end: t.Rows[0].Until, gapStart: t.LeadUntil, gapEnd: t.Rows[0].Reveal}
		windows = append(windows, w)
		selectTerms = append(selectTerms, fmt.Sprintf("between(n,%d,%d)", w.start, w.end-1))
	}
	filter := "select='" + strings.Join(selectTerms, "+") + "'"
	want, err := startRouteMotionDecode(ctx, ffmpeg, source, filter+",scale=720:1280:force_original_aspect_ratio=increase,crop=720:1280")
	if err != nil {
		return err
	}
	defer want.stop()
	got, err := startRouteMotionDecode(ctx, ffmpeg, path, filter)
	if err != nil {
		return err
	}
	defer got.stop()
	ref, frame := make([]byte, routeMotionFrameBytes), make([]byte, routeMotionFrameBytes)
	for _, w := range windows {
		for n := w.start; n < w.end; n++ {
			if _, err := io.ReadFull(want.out, ref); err != nil {
				return fmt.Errorf("decode source presenter for ledger frame %d: %w", n, err)
			}
			if _, err := io.ReadFull(got.out, frame); err != nil {
				return fmt.Errorf("decode output ledger scene frame %d: %w", n, err)
			}
			if !verifiedLedgerContinuityFrame(frame, ref, w.gapStart > 0 && w.gapStart <= n && n < w.gapEnd) {
				return fmt.Errorf("presenter camera, foreground or clear data gap changed at phone frame %d", n)
			}
		}
	}
	if err := want.done(); err != nil {
		return err
	}
	return got.done()
}

const foregroundLedgerPixelW, foregroundLedgerPixelH = 144, 75

var foregroundLedgerValueBand = [4]int{80, 137, 18, 38}

func foregroundLedgerGlyphs(actual, expected []byte, b [4]int) bool {
	var want, found, both int
	ink := func(p []byte, i int) bool { return (int(p[i])+2*int(p[i+1])+int(p[i+2]))/4 > 130 }
	for y := b[2]; y < b[3]; y++ {
		for x := b[0]; x < b[1]; x++ {
			i := (y*foregroundLedgerPixelW + x) * 3
			e, a := ink(expected, i), ink(actual, i)
			if e {
				want++
			}
			if a {
				found++
			}
			if e && a {
				both++
			}
		}
	}
	return want >= 7 && both*100 >= want*56 && both*100 >= found*56
}

func ForegroundLedgerWordsVisible(actual, expected []byte, lead, attribution bool) bool {
	if len(actual) != foregroundLedgerPixelW*foregroundLedgerPixelH*3 || len(actual) != len(expected) {
		return false
	}
	bands := [][4]int{{6, 102, 5, 18}, {6, 73, 20, 38}, foregroundLedgerValueBand, {6, 139, 41, 55}, {6, 139, 55, 70}}
	if lead {
		bands = [][4]int{{6, 120, 10, 36}}
		if attribution {
			bands = append(bands, [4]int{6, 137, 41, 66})
		}
	}
	for _, band := range bands {
		if !foregroundLedgerGlyphs(actual, expected, band) {
			return false
		}
	}
	return true
}

// ForegroundLedgerValueVisible checks the same independently occupied cell
// before and after the real spoken anchor; it excludes caption track pixels.
func ForegroundLedgerValueVisible(actual, expected []byte) bool {
	return len(actual) == foregroundLedgerPixelW*foregroundLedgerPixelH*3 &&
		len(actual) == len(expected) && foregroundLedgerGlyphs(actual, expected, foregroundLedgerValueBand)
}

// ForegroundLedgerReference puts the independently rasterized glyphs through
// the same physical phone-sized chroma crop and analysis resize as the MP4.
// Resizing the native SVG directly to the analysis grid biases the glyphs in
// an 88px lead, even when the exact attribution is present and readable.
func (s TableState) ForegroundLedgerReference(ctx context.Context, ffmpeg string, refJPEG []byte) ([]byte, error) {
	if !s.Continuous {
		return nil, fmt.Errorf("requires a continuous ledger")
	}
	return s.ledgerReferencePixels(ctx, ffmpeg, refJPEG)
}
func (s TableState) ledgerReferencePixels(ctx context.Context, ffmpeg string, refJPEG []byte) ([]byte, error) {
	box := s.Box()
	if box.W%2 != 0 || box.H%2 != 0 {
		return nil, fmt.Errorf("invalid continuous ledger phone witness geometry")
	}
	vf := fmt.Sprintf("scale=%d:%d:flags=area,scale=%d:%d:flags=area", box.W/2, box.H/2, foregroundLedgerPixelW, foregroundLedgerPixelH)
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "pipe", "-f", "mjpeg", "-i", "pipe:0", "-vf", vf, "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	cmd.Stdin = bytes.NewReader(refJPEG)
	return cmd.Output()
}

func measureContinuousLedgerRow(ctx context.Context, ffmpeg, video string, s TableState, refJPEG []byte, id, sha string) (fineassets.Observation, error) {
	n := (s.Start + s.End) / 2
	o := fineassets.Observation{ID: id, SHA: sha, Frame: n}
	ref, err := s.ForegroundLedgerReference(ctx, ffmpeg, refJPEG)
	if err != nil {
		return o, err
	}
	box := s.Box()
	filter := fmt.Sprintf("scale=360:640:flags=area,crop=%d:%d:%d:%d:exact=1,scale=144:75:flags=area", box.W/2, box.H/2, box.X/2, box.Y/2)
	actual, err := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe", "-ss", fmt.Sprintf("%.9f", float64(n)/30), "-threads", "1", "-i", video, "-map", "0:v:0", "-vf", filter, "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
	if err != nil {
		return o, err
	}
	if len(actual) == len(ref) && len(actual) > 0 {
		sum := 0
		for i, v := range actual {
			d := int(v) - int(ref[i])
			sum += max(d, -d)
		}
		o.MeanError = sum / len(actual)
		o.Passed = ForegroundLedgerWordsVisible(actual, ref, false, false) && (s.WitnessedAccent == "" || ledgerAccentVisible(actual, ref, s.WitnessedAccent, foregroundLedgerValueBand))
	}
	return o, nil
}
