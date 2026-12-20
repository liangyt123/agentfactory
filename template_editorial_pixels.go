package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const editorialPixelW, editorialPixelH = 144, 75

// Verify every required frame against the same staged image at its exact
// compile/replay-owned crop. Never substitute chapter derivatives for this gate.
func verifyEditorialImagePixels(ctx context.Context, path string, plan videoingest.EditingPlan) error {
	return verifyEditorialImagePixelsWithRoute(ctx, path, plan, nil)
}

func verifyEditorialImagePixelsWithRoute(ctx context.Context, path string, plan videoingest.EditingPlan, facts *videoingest.NativeRoutePixelFacts) error {
	if _, err := videoingest.VerifySpatialPhotoPixels(ctx, "ffmpeg", path, plan); err != nil {
		return err
	}
	if _, err := videoingest.CheckNativeRoutePixels(ctx, "ffmpeg", path, plan, facts); err != nil {
		return err
	}
	if err := verifyRenderedFocus(ctx, path, plan); err != nil {
		return err
	}
	if err := verifyCompactPublisherHeadings(ctx, path, plan); err != nil {
		return err
	}
	groups, err := editorialPixelChecks(plan)
	if err != nil {
		return err
	}
	states, err := plan.TableStates()
	if err != nil {
		return err
	}
	type pixelKey struct {
		box     videoingest.SceneBox
		absent  bool
		witness int
	}
	tableGroups := map[pixelKey]*editorialPixelCheck{}
	for i, s := range states {
		raw, err := s.ReferenceJPEG(ctx, "ffmpeg")
		if err != nil {
			return err
		}
		var ref []byte
		if s.Continuous {
			ref, err = s.ForegroundLedgerReference(ctx, "ffmpeg", raw)
		} else {
			ref, err = editorialReferenceRGB(raw)
		}
		if err != nil {
			return err
		}
		add := func(start, end int64, absent bool) {
			if start >= end {
				return
			}
			key := pixelKey{box: s.Box(), absent: absent}
			if absent || s.Ledger {
				key.witness = i + 1
			}
			g := tableGroups[key]
			if g == nil {
				g = &editorialPixelCheck{box: key.box, verifyTableRows: s.Asset != 0 && !s.Ledger, verifyLedgerWords: s.Asset != 0 && s.Ledger, verifyLedgerLead: s.LedgerLead, phoneSize: s.Ledger, continuousLedger: s.Continuous, absent: absent, foreground: s.Context == "opening_title"}
				tableGroups[key] = g
			}
			g.refs = append(g.refs, ref)
			g.ranges = append(g.ranges, videoingest.PrivateImageRange{Start: start, End: end, Asset: s.Asset})
			g.pred = append(g.pred, fmt.Sprintf("between(n,%d,%d)", start, end-1))
		}
		// Preserve chronological decoding order for both the current state
		// and its separately checked uncontaminated neighboring frames.
		if i > 0 && states[i-1].End < s.Start {
			add(states[i-1].End, s.Start, true)
		} else if s.Ledger && i == 0 && s.Start > 0 {
			add(s.Start-1, s.Start, true)
		}
		add(s.Start, s.End, false)
		if s.Continuous && s.Asset != 0 {
			var opening int64
			for _, t := range plan.SourceTables {
				if t.Rows[0].Asset == s.Asset {
					opening = t.Open
					break
				}
			}
			// The immutable caption track may already quote the speaker.
			// Only the independent value cell within the verified factual
			// graphic must be absent before the actual spoken reveal.
			guard := &editorialPixelCheck{box: s.Box(), phoneSize: true, numericAbsence: true}
			include := func(start, end int64) {
				if start < end {
					guard.refs = append(guard.refs, ref)
					guard.ranges = append(guard.ranges, videoingest.PrivateImageRange{Start: start, End: end, Asset: s.Asset})
					guard.pred = append(guard.pred, fmt.Sprintf("between(n,%d,%d)", start, end-1))
				}
			}
			include(max(0, opening-1), s.Start)
			include(s.End, min(plan.Frames, s.End+1))
			if len(guard.ranges) > 0 {
				tableGroups[pixelKey{box: s.Box(), witness: -i - 1}] = guard
			}
		}
		if i+1 < len(states) && s.End < states[i+1].Start {
			add(s.End, states[i+1].Start, true)
		} else if s.Ledger && i+1 == len(states) && s.End < plan.Frames {
			add(s.End, s.End+1, true)
		}
	}
	for _, g := range tableGroups {
		if err := verifyEditorialPixelCrop(ctx, path, *g); err != nil {
			return fmt.Errorf("spoken table: %w", err)
		}
	}
	for _, g := range groups {
		if len(g.ranges) == 0 {
			continue
		}
		if err := verifyEditorialPixelCrop(ctx, path, g); err != nil {
			return err
		}
	}
	return nil
}

type editorialPixelCheck struct {
	absent, foreground bool
	verifyTableRows    bool
	verifyLedgerWords  bool
	verifyLedgerLead   bool
	phonePublisher     bool
	phoneSize          bool
	continuousLedger   bool
	numericAbsence     bool
	box                videoingest.SceneBox
	ranges             []videoingest.PrivateImageRange
	pred               []string
	refs               [][]byte
}

func editorialPixelChecks(plan videoingest.EditingPlan) ([]editorialPixelCheck, error) {
	if len(plan.PrivateImageRanges) > 96 {
		return nil, errors.New("editorial pixel verification exceeds budget")
	}
	var groups []editorialPixelCheck
	byBox := map[videoingest.SceneBox]int{}
	var priorEnd int64
	for _, r := range plan.PrivateImageRanges {
		if r.Start < priorEnd || r.End <= r.Start || r.End > plan.Frames || r.Asset < 1 || r.Asset > len(plan.Assets) || r.Hero || (r.Document != nil) != r.Comparison {
			return nil, errors.New("required visual has invalid or unsupported pixel bounds")
		}
		priorEnd = r.End
		if plan.IsTableAsset(r.Asset) || r.Matte != nil || r.NativeRoute != nil {
			continue
		}
		box, _ := r.LockedImageBoxes()
		slot, ok := byBox[box]
		if !ok {
			slot = len(groups)
			byBox[box] = slot
			groups = append(groups, editorialPixelCheck{box: box})
		}
		raw := plan.Assets[r.Asset-1].JPEG
		if r.EvidenceScene != nil {
			raw = r.EvidenceScene.Crop
		} else if r.Comparison {
			raw = r.Document.JPEG
		}
		ref, err := editorialReferenceRGB(raw)
		if err != nil {
			return nil, err
		}
		// Compare unchanged source pixels through the last opaque frame.
		// The independently measured dissolve deliberately changes the crop.
		if r.ExhibitTiming != nil {
			r.End -= r.ExhibitTiming.Exit
		}
		g := &groups[slot]
		g.ranges = append(g.ranges, r)
		g.refs = append(g.refs, ref)
		g.pred = append(g.pred, fmt.Sprintf("between(n,%d,%d)", r.Start, r.End-1))
		if r.RhetoricalInset {
			absence := editorialPixelCheck{box: box, absent: true}
			for _, n := range []int64{r.Start - 1, r.End} {
				if n < 0 || n >= plan.Frames {
					continue
				}
				absence.ranges = append(absence.ranges, videoingest.PrivateImageRange{Start: n, End: n + 1, Asset: r.Asset})
				absence.refs = append(absence.refs, ref)
				absence.pred = append(absence.pred, fmt.Sprintf("eq(n,%d)", n))
			}
			groups = append(groups, absence)
		}
	}
	return groups, nil
}

func verifyEditorialPixelCrop(ctx context.Context, path string, check editorialPixelCheck) error {
	box := check.box
	filter := fmt.Sprintf("select='%s',crop=%d:%d:%d:%d:exact=1,scale=%d:%d:flags=area,format=rgb24", strings.Join(check.pred, "+"), box.W, box.H, box.X, box.Y, editorialPixelW, editorialPixelH)
	if check.phoneSize {
		// A 350px ledger is exactly 175 pixels tall at phone scale.
		// Preserve both boundaries on chroma-subsampled delivered video.
		filter = fmt.Sprintf("select='%s',scale=360:640:flags=area,crop=%d:%d:%d:%d:exact=1,scale=%d:%d:flags=area,format=rgb24", strings.Join(check.pred, "+"), box.W/2, box.H/2, box.X/2, box.Y/2, editorialPixelW, editorialPixelH)
	} else if check.phonePublisher {
		filter = fmt.Sprintf("select='%s',scale=360:640:flags=area,crop=%d:%d:%d:%d,scale=%d:%d:flags=area,format=rgb24", strings.Join(check.pred, "+"), box.W/2, box.H/2, box.X/2, box.Y/2, editorialPixelW, editorialPixelH)
	}
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", filepath.Clean(path),
		"-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	err = check.decodedFrames(stdout)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if err != nil {
		return err
	}
	return wait
}

func checkEditorialDecodedFrames(in io.Reader, ranges []videoingest.PrivateImageRange, refs [][]byte, tableRows bool) error {
	return (editorialPixelCheck{ranges: ranges, refs: refs, verifyTableRows: tableRows}).decodedFrames(in)
}
func (c editorialPixelCheck) decodedFrames(in io.Reader) error {
	ranges, refs, tableRows := c.ranges, c.refs, c.verifyTableRows
	pixels := make([]byte, editorialPixelW*editorialPixelH*3)
	for i, r := range ranges {
		for frame := r.Start; frame < r.End; frame++ {
			if _, err := io.ReadFull(in, pixels); err != nil {
				return fmt.Errorf("missing rendered frame %d in required image %d: %w", frame, r.Asset, err)
			}
			var delta, channels int
			for j, b := range pixels {
				// Antialiased transparent padding is intentionally backed by live
				// presenter pixels. Compare the solid title face, including text.
				if c.foreground {
					x, y := (j/3)%editorialPixelW, (j/3)/editorialPixelW
					if x < 5 || x >= editorialPixelW-5 || y < 8 || y >= editorialPixelH-8 {
						continue
					}
				}
				channels++
				d := int(b) - int(refs[i][j])
				if d < 0 {
					d = -d
				}
				delta += d
			}
			if c.numericAbsence {
				if videoingest.ForegroundLedgerValueVisible(pixels, refs[i]) {
					return fmt.Errorf("verified number is early or stale at rendered frame %d", frame)
				}
				continue
			}
			visible := delta <= 12*channels
			if c.phonePublisher {
				visible = visible && publisherWordPixels(pixels, refs[i])
			}
			if c.continuousLedger {
				// Outside the local glyph bands this profile preserves live
				// camera pixels instead of matching an opaque synthetic JPEG.
				visible = videoingest.ForegroundLedgerWordsVisible(pixels, refs[i], !c.verifyLedgerWords, c.verifyLedgerLead)
			} else {
				if c.verifyLedgerWords {
					visible = visible && ledgerWordBands(pixels, refs[i], false)
				}
				if c.verifyLedgerLead {
					visible = visible && ledgerWordBands(pixels, refs[i], true)
				}
			}
			if c.absent {
				if visible {
					return fmt.Errorf("removed component remains visible at rendered frame %d", frame)
				}
				continue
			}
			if !visible || (tableRows && !tableCellsVisible(pixels, refs[i])) {
				return fmt.Errorf("required image %d not visible as approved at rendered frame %d", r.Asset, frame)
			}
		}
	}
	var extra [1]byte
	if n, err := io.ReadFull(in, extra[:]); n != 0 || err != io.EOF {
		return errors.New("decoded image intervals differ from verified frame count")
	}
	return nil
}

// Value and period/qualification have independent expected glyph evidence.
// A blank or covered value cannot pass on the strength of the large panel.
func ledgerWordBands(actual, expected []byte, lead bool) bool {
	ink := func(p []byte, i int) bool { return (int(p[i])+2*int(p[i+1])+int(p[i+2]))/4 > 130 }
	bands := [][4]int{{6, 67, 23, 39}, {76, 140, 24, 41}, {6, 139, 43, 59}, {6, 139, 58, 72}}
	if lead {
		bands = [][4]int{{6, 139, 14, 34}, {6, 139, 43, 61}}
	}
	for _, b := range bands {
		want, found, both := 0, 0, 0
		for y := b[2]; y < b[3]; y++ {
			for x := b[0]; x < b[1]; x++ {
				i := (y*editorialPixelW + x) * 3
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
		if want < 4 || both*100 < want*56 || both*100 < found*56 {
			return false
		}
	}
	return true
}

func verifyCompactPublisherHeadings(ctx context.Context, path string, plan videoingest.EditingPlan) error {
	check := editorialPixelCheck{box: videoingest.SourcePublisherHeadingBox(), phonePublisher: true}
	for _, r := range plan.PrivateImageRanges {
		if r.EvidenceScene == nil || !r.EvidenceScene.PublisherAsTitle {
			continue
		}
		if r.ExhibitTiming != nil {
			return errors.New("compact publisher requires a stable static evidence window")
		}
		raw, err := r.EvidenceScene.PublisherHeading().ReferenceJPEG(ctx, "ffmpeg")
		if err != nil {
			return err
		}
		ref, err := editorialReferenceRGB(raw)
		if err != nil {
			return err
		}
		check.ranges = append(check.ranges, r)
		check.refs = append(check.refs, ref)
		check.pred = append(check.pred, fmt.Sprintf("between(n,%d,%d)", r.Start, r.End-1))
	}
	if len(check.ranges) == 0 {
		return nil
	}
	if err := verifyEditorialPixelCrop(ctx, path, check); err != nil {
		return fmt.Errorf("compact publisher is not readable in decoded phone-size frames: %w", err)
	}
	return nil
}

func publisherWordPixels(actual, expected []byte) bool {
	bright := func(a []byte, i int) bool {
		return (int(a[i])+2*int(a[i+1])+int(a[i+2]))/4 > 134
	}
	want, found, overlap := 0, 0, 0
	for i := 0; i < len(expected); i += 3 {
		e, a := bright(expected, i), bright(actual, i)
		if e {
			want++
		}
		if a {
			found++
		}
		if e && a {
			overlap++
		}
	}
	return want >= 25 && overlap*100 >= 59*want && overlap*100 >= 59*found
}

// The whole-panel distance is deliberately tolerant of antialiasing. Also
// measure high-contrast ink in each native row's label and value separately:
// a missing amount (or a future amount leaking into an empty cell) occupies
// little of the whole frame, but must still fail the release gate.
func tableCellsVisible(actual, expected []byte) bool {
	for row := 0; row < 3; row++ {
		y := (86+46*row)/4 + 1
		for _, bounds := range [][2]int{{5, 66}, {69, 138}} {
			ink := func(rgb []byte) int {
				total := 0
				for yy := y; yy < y+9; yy++ {
					for x := bounds[0]; x < bounds[1]; x++ {
						k := 3 * (yy*editorialPixelW + x)
						luma := (int(rgb[k]) + 2*int(rgb[k+1]) + int(rgb[k+2])) / 4
						total += max(0, luma-82)
					}
				}
				return total
			}
			a, e := ink(actual), ink(expected)
			// RGB transfer, nearest timestamp sampling and font antialiasing differ
			// across actual encoders. A few subpixel dots are not readable content.
			if 2*a+400 < e || a > 2*e+400 {
				return false
			}
		}
	}
	return true
}

func editorialReferenceRGB(raw []byte) ([]byte, error) {
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	r := im.Bounds()
	out := make([]byte, editorialPixelW*editorialPixelH*3)
	for y := 0; y < editorialPixelH; y++ {
		for x := 0; x < editorialPixelW; x++ {
			x1, x2 := x*r.Dx()/editorialPixelW, (x+1)*r.Dx()/editorialPixelW
			y1, y2 := y*r.Dy()/editorialPixelH, (y+1)*r.Dy()/editorialPixelH
			var rr, gg, bb, n uint32
			for yy := y1; yy < max(y1+1, y2); yy++ {
				for xx := x1; xx < max(x1+1, x2); xx++ {
					a, b, c, _ := im.At(r.Min.X+xx, r.Min.Y+yy).RGBA()
					rr += a
					gg += b
					bb += c
					n++
				}
			}
			k := (y*editorialPixelW + x) * 3
			out[k], out[k+1], out[k+2] = byte(rr/n>>8), byte(gg/n>>8), byte(bb/n>>8)
		}
	}
	return out, nil
}

func afterRenderEditorialHook(ctx context.Context, store artifact.Store, record hfPlanRecord, path, source string, facts *videoingest.NativeRoutePixelFacts) error {
	p, err := editorialPlanForReplay(ctx, store, record)
	if err != nil {
		return err
	}
	var fixedRule templaterules.Rule
	if record.TemplateRule != nil {
		rule, err := readRuleResolution(ctx, store, *record.TemplateRule)
		if err != nil {
			return err
		}
		fixedRule = rule.Selection.Rule
	}
	var clock directorClock
	if fixedRule.RhetoricalPresentation.Executable() {
		clock, err = loadDirectorClock(ctx, store, record)
		if err != nil {
			return err
		}
	}
	if err := checkRhetoricalHandoff(fixedRule, clock, record.Plan, p != nil && p.PresenterQuestion != nil); err != nil {
		return err
	}
	if err := verifyRenderedRhetoric(ctx, path, source, record.Plan); err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	if err := verifyEditorialImagePixelsWithRoute(ctx, path, record.Plan, facts); err != nil {
		return fmt.Errorf("rendered required visuals: %w", err)
	}
	return nil
}
