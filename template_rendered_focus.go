package main

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
	"strconv"

	"github.com/liangyt123/agentfactory/videoingest"
)

const focusW, focusH = 84, 72 // 360x640 phone raster for a 168x144 composition.

// Compare the two reading bands separately; a bright but wrong glyph in the
// other line or unknown bytes cannot earn a pass. Width of the moving underline
// is observed at each decoded frame independently from the two text bands.
func focusFrameMatches(rgb, oracle []byte, f videoingest.SemanticFocus, frame int64) bool {
	if len(rgb) != focusW*focusH*3 || len(oracle) != len(rgb) {
		return false
	}
	color := func(hex string) [3]int {
		n, _ := strconv.ParseUint(hex[1:], 16, 24)
		return [3]int{int(n >> 16), int(n >> 8 & 255), int(n & 255)}
	}
	if !f.Palette.Safe() {
		return false
	}
	bg, accent := color(f.Palette.Background), color(f.Palette.Accent)
	dist := func(pixel []byte, ref [3]int) int {
		n := 0
		for c := range 3 {
			d := int(pixel[c]) - ref[c]
			n += d * d
		}
		return n
	}
	if !f.MaterialOnly {
		for band, rows := range [][2]int{{5, 25}, {35, 58}} {
			textColor := color([]string{f.Palette.Body, f.Palette.Primary}[band])
			want, found, overlap := 0, 0, 0
			for y := rows[0]; y < rows[1]; y++ {
				for x := 2; x < focusW-2; x++ {
					i := (y*focusW + x) * 3
					ink := func(p []byte) bool { return dist(p[i:i+3], textColor) < 2*dist(p[i:i+3], bg) }
					a, b := ink(rgb), ink(oracle)
					if a {
						found++
					}
					if b {
						want++
					}
					if a && b {
						overlap++
					}
				}
			}
			if want < 8 || overlap*100 < 69*want || overlap*100 < 66*found {
				return false
			}
		}
	}
	if f.MaterialOnly {
		// A presenter frame after the exact cut can be bright. Never mistake
		// all light pixels for the accent: verify the rounded meter's actual
		// housing and its distinct palette colors at the rendered coordinates.
		rows := [2]int{59, 68}
		if f.Integrated {
			// The wider physical line uses the same palette, but the row
			// directly next to it can carry codec tint. Check the actual
			// upper housing interior (SVG y=116), not the colored fringe.
			rows[0] = 58
		}
		for _, y := range rows {
			housing := 0
			for x := 10; x < 74; x++ {
				i := (y*focusW + x) * 3
				if dist(rgb[i:i+3], bg) <= 30*30 {
					housing++
				}
			}
			if housing < 56 {
				return false
			}
		}
	}
	marker := 0
	for x := 5; x < 79; x++ {
		i := (63*focusW + x) * 3
		markerColor := dist(rgb[i:i+3], accent) < dist(rgb[i:i+3], bg)
		if f.MaterialOnly || f.WitnessedAccent {
			markerColor = dist(rgb[i:i+3], accent) <= 35*35
		}
		if markerColor {
			marker++
		}
	}
	wantWidth := int64(74)
	if step := frame - f.Start; step < f.Enter {
		wantWidth = max(1, 74*(step+1)/(f.Enter+1))
	}
	return int64(marker) >= wantWidth-2 && int64(marker) <= wantWidth+2
}

func phoneFocusOracle(ctx context.Context, f videoingest.SemanticFocus) ([]byte, error) {
	raw, err := (videoingest.TableState{SVG: f.SVG(f.Enter)}).ReferenceJPEG(ctx, "ffmpeg")
	if err != nil {
		return nil, err
	}
	im, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	if im.Bounds().Dx() != 2*focusW || im.Bounds().Dy() != 2*focusH {
		return nil, fmt.Errorf("unexpected focus witness dimensions")
	}
	oracle := make([]byte, focusW*focusH*3)
	for y := range focusH {
		for x := range focusW {
			var r, g, b uint32
			for dy := range 2 {
				for dx := range 2 {
					a, c, d, _ := im.At(2*x+dx, 2*y+dy).RGBA()
					r, g, b = r+a, g+c, b+d
				}
			}
			k := 3 * (y*focusW + x)
			oracle[k], oracle[k+1], oracle[k+2] = byte(r>>10), byte(g>>10), byte(b>>10)
		}
	}
	return oracle, nil
}

func verifyRenderedFocus(ctx context.Context, path string, p videoingest.EditingPlan) error {
	for _, r := range p.PrivateImageRanges {
		if r.Focus == nil {
			continue
		}
		f, box := *r.Focus, r.FocusBox()
		oracle, err := phoneFocusOracle(ctx, f)
		if err != nil {
			return err
		}
		// Exact local geometry after scaling the delivered movie to phone size.
		left, right := max(int64(0), f.Start-1), min(p.Frames, r.End+1)
		filter := fmt.Sprintf("select='between(n,%d,%d)',scale=360:640:flags=area,crop=%d:%d:%d:%d,format=rgb24", left, right-1, focusW, focusH, box.X/2, box.Y/2)
		if f.Integrated {
			filter = fmt.Sprintf("select='between(n,%d,%d)',scale=360:640:flags=area,crop=%d:%d:%d:%d,scale=%d:%d:flags=area,format=rgb24", left, right-1, box.W/2, box.H/2, box.X/2, box.Y/2, focusW, focusH)
		}
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", path, "-an", "-sn", "-dn", "-map", "0:v:0", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		frame := make([]byte, focusW*focusH*3)
		for n := left; n < right; n++ {
			if _, err = io.ReadFull(out, frame); err != nil {
				break
			}
			present := n >= f.Start && n < r.End
			at := n
			if !present {
				at = f.Start + f.Enter
			}
			if focusFrameMatches(frame, oracle, f, at) != present {
				err = fmt.Errorf("spoken focus missing, early, stale, static or unreadable at phone frame %d (asset %d)", n, r.Asset)
				break
			}
		}
		if err == nil {
			var extra [1]byte
			if n, e := out.Read(extra[:]); n != 0 || e != io.EOF {
				err = fmt.Errorf("focus replay has unexpected frames")
			}
		}
		if err != nil {
			_ = cmd.Process.Kill()
		}
		_ = out.Close()
		wait := cmd.Wait()
		if err != nil {
			return err
		}
		if wait != nil {
			return wait
		}
	}
	return nil
}
