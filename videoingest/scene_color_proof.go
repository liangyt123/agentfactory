package videoingest

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
)

// H.264 may preserve luma even when a numeric cell has been recolored. Look
// for the approved hue on the independently rasterized glyph, not the room.
func ledgerAccentVisible(actual, oracle []byte, hex string, band [4]int) bool {
	if len(hex) != 7 || len(actual) != foregroundLedgerPixelW*foregroundLedgerPixelH*3 || len(oracle) != len(actual) {
		return false
	}
	n, e := strconv.ParseUint(hex[1:], 16, 24)
	if e != nil {
		return false
	}
	r, g, b := int(n>>16), int(n>>8)&255, int(n)&255
	pr, pb := r-g, b-g
	den := pr*pr + pb*pb
	if den < 900 {
		return false
	}
	near := func(px []byte, floor int) bool {
		x, y, z := int(px[0]), int(px[1]), int(px[2])
		a, v := x-y, z-y
		dot, cross := a*pr+v*pb, a*pb-v*pr
		return dot*100 >= den*floor && max(cross, -cross)*2 <= dot && (x+2*y+z)/4 >= 65
	}
	want, found := 0, 0
	for y := band[2]; y < band[3]; y++ {
		for x := band[0]; x < band[1]; x++ {
			p := 3 * (y*foregroundLedgerPixelW + x)
			if near(oracle[p:p+3], 45) {
				want++
				if near(actual[p:p+3], 35) {
					found++
				}
			}
		}
	}
	return want >= 7 && found*100 >= want*60
}
func checkPhoneLedgerAccent(ctx context.Context, ffmpeg, video string, s TableState, jpg []byte) error {
	b := s.Box()
	filter := fmt.Sprintf("scale=360:640:flags=area,crop=%d:%d:%d:%d:exact=1,scale=144:75:flags=area", b.W/2, b.H/2, b.X/2, b.Y/2)
	got, e := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe", "-ss", fmt.Sprintf("%.9f", float64((s.Start+s.End)/2)/30), "-threads", "1", "-i", video, "-map", "0:v:0", "-vf", filter, "-frames:v", "1", "-threads", "1", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1").Output()
	if e != nil {
		return e
	}
	oracle, e := s.ledgerReferencePixels(ctx, ffmpeg, jpg)
	if e != nil || !ledgerAccentVisible(got, oracle, s.WitnessedAccent, [4]int{69, 139, 28, 43}) {
		return fmt.Errorf("decoded native ledger lost its witnessed numeric color: %v", e)
	}
	return nil
}
