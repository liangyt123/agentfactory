package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"math"
	"os/exec"
	"strconv"

	"github.com/liangyt123/agentfactory/videoingest"
)

const rhetoricalW, rhetoricalH = 180, 320

// Match Chromium's YUV interpretation before comparing a source frame to
// the H.264 result. FFmpeg otherwise chooses BT.601 for untagged source
// instead of Chromium's HD BT.709, making stationary saturated pixels look
// like motion. Preserve explicit tags and separate valid full/studio range.
func rhetoricalDecodeProfile(ctx context.Context, path string) (matrix, levels string, err error) {
	raw, e := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-select_streams", "v:0", "-show_entries", "stream=width,height,color_space,color_range,pix_fmt", "-of", "json", path).Output()
	var p struct {
		Streams []struct {
			Width, Height int
			Space         string `json:"color_space"`
			Range         string `json:"color_range"`
			Pixels        string `json:"pix_fmt"`
		}
	}
	if e != nil || json.Unmarshal(raw, &p) != nil || len(p.Streams) != 1 {
		return "", "", fmt.Errorf("cannot probe exact rhetorical video color metadata: %v", e)
	}
	v := p.Streams[0]
	switch v.Space {
	case "bt709":
		matrix = "bt709"
	case "bt470bg", "smpte170m":
		matrix = "bt601"
	case "", "unknown", "unspecified":
		matrix = "bt601"
		if v.Width >= 1280 || v.Height >= 720 {
			matrix = "bt709"
		}
	default:
		return "", "", fmt.Errorf("unsupported rhetorical camera color matrix %q", v.Space)
	}
	switch v.Range {
	case "pc", "jpeg":
		levels = "pc"
	case "tv", "mpeg":
		levels = "tv"
	case "", "unknown", "unspecified":
		levels = "tv"
		if v.Pixels == "yuvj420p" || v.Pixels == "yuvj422p" || v.Pixels == "yuvj444p" {
			levels = "pc"
		}
	default:
		return "", "", fmt.Errorf("unsupported rhetorical camera signal range %q", v.Range)
	}
	return matrix, levels, nil
}

func rhetoricalRaster(ctx context.Context, path string, lo, hi int64) ([]byte, error) {
	matrix, rng, e := rhetoricalDecodeProfile(ctx, path)
	if e != nil {
		return nil, e
	}
	f := fmt.Sprintf("select='between(n,%d,%d)',scale=720:1280:force_original_aspect_ratio=increase:force_divisible_by=2:flags=bicubic:in_color_matrix=%s:in_range=%s:out_range=pc,format=rgb24,crop=720:1280,scale=%d:%d:flags=area,format=rgb24", lo, hi-1, matrix, rng, rhetoricalW, rhetoricalH)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", path, "-map", "0:v:0", "-an", "-filter_threads", "1", "-vf", f, "-frames:v", strconv.FormatInt(hi-lo, 10), "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
	raw, err := cmd.Output()
	if err != nil || len(raw) != int(hi-lo)*rhetoricalW*rhetoricalH*3 {
		return nil, fmt.Errorf("rhetorical frames [%d,%d) incomplete (%d bytes): %v", lo, hi, len(raw), err)
	}
	return raw, nil
}

// Compare actual source to both counterfactual scales. Camera verification
// is restricted to top/mid texture, away from the independent label/captions.
func rhetoricalPose(source, output []byte, scale float64, withInset bool) float64 {
	luma := func(p []byte, i int) float64 { return float64(54*int(p[i])+183*int(p[i+1])+19*int(p[i+2])) / 256 }
	sum, n := 0., 0
	for y := 24; y < 150; y += 2 {
		fy := float64(rhetoricalH-1)/2 + (float64(y)-float64(rhetoricalH-1)/2)/scale
		sy := int(fy)
		dy := fy - float64(sy)
		for x := 25; x < 155; x += 2 {
			box := videoingest.RhetoricalEvidenceInsetBox()
			if withInset && x*4 >= box.X-4 && x*4 < box.X+box.W+4 && y*4 >= box.Y-4 && y*4 < videoingest.RhetoricalEvidenceInsetClearance()+4 {
				continue
			}
			fx := float64(rhetoricalW-1)/2 + (float64(x)-float64(rhetoricalW-1)/2)/scale
			sx := int(fx)
			dx := fx - float64(sx)
			i := (sy*rhetoricalW + sx) * 3
			a := (1-dx)*luma(source, i) + dx*luma(source, i+3)
			j := i + 3*rhetoricalW
			b := (1-dx)*luma(source, j) + dx*luma(source, j+3)
			sum += math.Abs((1-dy)*a + dy*b - luma(output, (y*rhetoricalW+x)*3))
			n++
		}
	}
	return sum / float64(n)
}

type rhetoricalInk struct {
	mask   []bool
	count  int
	accent [3]int
}

func (m rhetoricalInk) isInk(r, g, b int) bool {
	x, y, z := r-m.accent[0], g-m.accent[1], b-m.accent[2]
	return x*x+y*y+z*z < 38*38
}

func rhetoricalGlyphOracle(ctx context.Context, r videoingest.RhetoricalPresentation) (rhetoricalInk, error) {
	raw, e := (videoingest.TableState{SVG: r.SVG()}).ReferenceJPEG(ctx, "ffmpeg")
	if e != nil {
		return rhetoricalInk{}, e
	}
	im, e := jpeg.Decode(bytes.NewReader(raw))
	if e != nil {
		return rhetoricalInk{}, e
	}
	box := r.Box()
	if im.Bounds().Dx() != box.W || im.Bounds().Dy() != box.H {
		return rhetoricalInk{}, fmt.Errorf("wrong rhetorical glyph witness size")
	}
	col, _ := strconv.ParseUint(r.Palette.Accent[1:], 16, 24)
	m := rhetoricalInk{accent: [3]int{int(col >> 16), int(col >> 8 & 255), int(col & 255)}}
	for y := 4; y < 22; y++ {
		for x := 8; x < box.W/4-9; x++ {
			var rr, gg, bb int
			for j := 0; j < 4; j++ {
				for i := 0; i < 4; i++ {
					a, b, c, _ := im.At(4*x+i, 4*y+j).RGBA()
					rr += int(a >> 8)
					gg += int(b >> 8)
					bb += int(c >> 8)
				}
			}
			ok := m.isInk(rr/16, gg/16, bb/16)
			m.mask = append(m.mask, ok)
			if ok {
				m.count++
			}
		}
	}
	if m.count < 12 {
		return rhetoricalInk{}, fmt.Errorf("rhetorical glyph witness lacks readable role ink")
	}
	return m, nil
}

func (m rhetoricalInk) match(r videoingest.RhetoricalPresentation, frame []byte) bool {
	box := r.Box()
	k, got, overlap := 0, 0, 0
	for y := 4; y < 22; y++ {
		for x := 8; x < box.W/4-9; x++ {
			i := ((box.Y/4+y)*rhetoricalW + box.X/4 + x) * 3
			gotInk := m.isInk(int(frame[i]), int(frame[i+1]), int(frame[i+2]))
			if gotInk {
				got++
			}
			if gotInk && m.mask[k] {
				overlap++
			}
			k++
		}
	}
	return overlap*100 >= 65*m.count && overlap*100 >= 65*got
}

// Compare the output's protected camera area to the very same decoded source
// frame. A large global average would let small hanging photos disappear into
// the error budget, so inspect overlapping local tiles instead. The native
// subtitles and the one allowed answer layer have their own, separate proof.
func rhetoricalCleanTile(source, output []byte, scale float64, answer *videoingest.SceneBox) (float64, int, int) {
	worst, atX, atY := 0., 0, 0
	for top := 2; top+20 < 264; top += 13 {
		for left := 2; left+20 < rhetoricalW; left += 13 {
			err, count := 0., 0
			for y := top; y < top+20; y += 2 {
				fy := float64(rhetoricalH-1)/2 + (float64(y)-float64(rhetoricalH-1)/2)/scale
				sy := int(fy)
				dy := fy - float64(sy)
				for x := left; x < left+20; x += 2 {
					if answer != nil && x*4 >= answer.X-4 && x*4 < answer.X+answer.W+4 && y*4 >= answer.Y-4 && y*4 < answer.Y+answer.H+4 {
						continue
					}
					fx := float64(rhetoricalW-1)/2 + (float64(x)-float64(rhetoricalW-1)/2)/scale
					sx := int(fx)
					dx := fx - float64(sx)
					i := (sy*rhetoricalW + sx) * 3
					j := i + 3*rhetoricalW
					o := (y*rhetoricalW + x) * 3
					for k := 0; k < 3; k++ {
						a := (1-dx)*float64(source[i+k]) + dx*float64(source[i+k+3])
						b := (1-dx)*float64(source[j+k]) + dx*float64(source[j+k+3])
						err += math.Abs((1-dy)*a + dy*b - float64(output[o+k]))
					}
					count += 3
				}
			}
			if count >= 180 && err/float64(count) > worst {
				worst, atX, atY = err/float64(count), left, top
			}
		}
	}
	return worst, atX, atY
}

func verifyRenderedRhetoric(ctx context.Context, path, source string, p videoingest.EditingPlan) error {
	if len(p.RhetoricalPresentation) > 0 {
		if p.SceneProgram == nil {
			return fmt.Errorf("excluded rhetorical camera program absent")
		}
		if e := checkMediaDigest(source, p.SourceSHA256); e != nil {
			return e
		}
	}
	const stride = rhetoricalW * rhetoricalH * 3
	for _, r := range p.RhetoricalPresentation {
		if r.Exit-r.Turn > 600 || r.PresenterOnly && r.Exit-r.Exclusion > 600 {
			return fmt.Errorf("rhetorical proof window exceeds bounds at cue %d", r.Cue)
		}
		lo, hi := r.Turn-1, r.Exit+1
		cameraEnd := r.Return + 2
		if r.PresenterOnly {
			lo, cameraEnd = r.Exclusion, r.Exit
		}
		for _, q := range p.PrivateImageRanges {
			if q.RhetoricalInset && q.Start >= r.Exclusion && q.Start < r.Exit && q.End <= r.Exit {
				lo = min(lo, q.Start)
				cameraEnd = r.Exit
			}
		}
		actual, e := rhetoricalRaster(ctx, path, lo, hi)
		if e != nil {
			return e
		}
		raw, e := rhetoricalRaster(ctx, source, lo, cameraEnd)
		if e != nil {
			return e
		}
		at := func(p []byte, n int64) []byte { i := int(n-lo) * stride; return p[i : i+stride] }
		for n := lo; n < cameraEnd; n++ {
			if r.PresenterOnly {
				scale := 1.
				if r.Turn <= n && n < r.Return {
					scale += (float64(r.Scale)/100 - 1) * float64(min(r.Push, n-r.Turn)) / float64(r.Push)
				}
				var label *videoingest.SceneBox
				if n >= r.Return {
					b := r.Box()
					label = &b
				}
				if d, x, y := rhetoricalCleanTile(at(raw, n), at(actual, n), scale, label); d > 16 {
					return fmt.Errorf("presenter-only exclude_then_reveal cue %d: unattributed pixels at frame %d tile (%d,%d), RGB MAE %.2f", r.Cue, n, x*4, y*4, d)
				}
			}
			sc := float64(r.Scale) / 100
			wanted, alternative := 1., sc
			if n >= r.Turn && n < r.Turn+r.Push {
				// Onset and center of the move must exist in the MP4, not
				// just between two perfect static endpoint pictures.
				if n != r.Turn && n != r.Turn+r.Push/2 {
					continue
				}
				wanted = 1 + (sc-1)*float64(n-r.Turn)/float64(r.Push)
			} else if n >= r.Turn+r.Push && n < r.Return {
				wanted, alternative = sc, 1
			}
			inset := false
			for _, q := range p.PrivateImageRanges {
				if q.RhetoricalInset && q.Start <= n && n < q.End {
					inset = true
					break
				}
			}
			a := rhetoricalPose(at(raw, n), at(actual, n), wanted, inset)
			b := rhetoricalPose(at(raw, n), at(actual, n), alternative, inset)
			if wanted > 1 && wanted < sc {
				b = min(b, rhetoricalPose(at(raw, n), at(actual, n), 1, inset))
			}
			if a > 8 || a+1.35 >= b {
				return fmt.Errorf("exclude_then_reveal cue %d camera mismatch at frame %d (turn=%d return=%d expected scale %.2f; MAE expected %.2f alternative %.2f)", r.Cue, n, r.Turn, r.Return, wanted, a, b)
			}
		}
		m, e := rhetoricalGlyphOracle(ctx, r)
		if e != nil {
			return e
		}
		for n := lo; n < hi; n++ {
			if n >= r.Return && n < r.Return+r.Enter {
				continue
			}
			if m.match(r, at(actual, n)) != (n >= r.Return+r.Enter && n < r.Exit) {
				return fmt.Errorf("exclude_then_reveal cue %d label missing, early, stale, wrong color or unreadable at frame %d (stable [%d,%d))", r.Cue, n, r.Return+r.Enter, r.Exit)
			}
		}
	}
	return nil
}
