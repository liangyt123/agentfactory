package videoingest

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os/exec"
	"strings"

	"github.com/liangyt123/agentfactory/fineassets"
)

const matteStageRail = "#496D72"

// PhotoMatte owns only exterior background concealment of a verified, normalized
// 576x300 photograph. The staged JPEG, source attribution and transcript stay
// independent. Coordinates never contain a renderer instruction.
type PhotoMatte struct {
	ImageSHA    string   `json:"image_sha256" yaml:"image_sha256"`
	OriginalSHA string   `json:"original_sha256" yaml:"original_sha256"`
	Contour     [][2]int `json:"contour" yaml:"contour"`
}

func (m PhotoMatte) Validate(a fineassets.Placement, photo LicensedPhoto) error {
	if m.ImageSHA != a.SHA || m.OriginalSHA != photo.OriginalSHA ||
		!fineassets.ValidImage(a.SHA, a.JPEG) || len(m.Contour) < 6 || len(m.Contour) > 48 {
		return errors.New("background matte lacks the exact verified photo and contour")
	}
	var area int
	seen := map[[2]int]bool{}
	orient := func(p, q, r [2]int) int {
		c := (q[0]-p[0])*(r[1]-p[1]) - (q[1]-p[1])*(r[0]-p[0])
		if c == 0 {
			return 0
		}
		return c / max(c, -c)
	}
	for i, p := range m.Contour {
		q := m.Contour[(i+1)%len(m.Contour)]
		if p[0] < 2 || p[0] > 574 || p[1] < 5 || p[1] > 294 || seen[p] {
			return errors.New("backdrop contour is not a bounded interior simple outline")
		}
		seen[p] = true
		area += p[0]*q[1] - q[0]*p[1]
		for j := i + 2; j < len(m.Contour) && !(i == 0 && j == len(m.Contour)-1); j++ {
			a, b := m.Contour[j], m.Contour[(j+1)%len(m.Contour)]
			if orient(p, q, a)*orient(p, q, b) < 0 && orient(a, b, p)*orient(a, b, q) < 0 {
				return errors.New("background contour crosses itself")
			}
		}
	}
	if area < 0 {
		area = -area
	}
	if area < 576*300/3 || area > 576*300*17/10 {
		return errors.New("background concealment removes too much or proves no exterior")
	}
	return nil
}

func (m PhotoMatte) polygon() string {
	var b strings.Builder
	b.WriteString("polygon(")
	for i, p := range m.Contour {
		if i != 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%.5f%% %.5f%%", 100*float64(p[0])/576, 100*float64(p[1])/300)
	}
	b.WriteByte(')')
	return b.String()
}

func (m PhotoMatte) contains(x, y int) bool {
	inside := false
	for i, a := range m.Contour {
		b := m.Contour[(i+1)%len(m.Contour)]
		if (a[1] > y) != (b[1] > y) && float64(x) < float64(a[0])+float64((b[0]-a[0])*(y-a[1]))/float64(b[1]-a[1]) {
			inside = !inside
		}
	}
	return inside
}

func (m PhotoMatte) distant(x, y, radius int, inside bool) bool {
	for _, d := range [][2]int{{0, 0}, {-radius, -radius}, {-radius, radius}, {radius, -radius}, {radius, radius}} {
		if m.contains(x+d[0], y+d[1]) != inside {
			return false
		}
	}
	return true
}

const matteW, matteH = 144, 75

type mattePixelWitness struct {
	interior, exterior []int
	want               []byte
}

func buildMatteWitness(m PhotoMatte, a fineassets.Placement) (mattePixelWitness, error) {
	img, err := jpeg.Decode(bytes.NewReader(a.JPEG))
	if err != nil {
		return mattePixelWitness{}, err
	}
	w := mattePixelWitness{want: make([]byte, matteW*matteH*3)}
	for y := range matteH {
		for x := range matteW {
			k := (y*matteW + x) * 3
			var rgb [3]uint32
			for dy := range 4 {
				for dx := range 4 {
					r, g, b, _ := img.At(4*x+dx, 4*y+dy).RGBA()
					rgb[0], rgb[1], rgb[2] = rgb[0]+r, rgb[1]+g, rgb[2]+b
				}
			}
			for c, n := range rgb {
				w.want[k+c] = byte(n >> 12)
			}
			if m.distant(4*x+2, 4*y+2, 8, true) {
				w.interior = append(w.interior, k)
			}
			// The physical set has an independently measured narrow blue
			// rail here. Sample only previous photo-background cells which
			// are far from the mask edge and distinctly unlike that rail.
			if y == 4 && x >= 6 && x < matteW-6 && m.distant(4*x+2, 4*y+2, 9, false) &&
				matteColorDistance(w.want[k:k+3], [3]int{73, 109, 114}) > 40*40 {
				w.exterior = append(w.exterior, k)
			}
		}
	}
	if len(w.interior) < 1250 || len(w.exterior) < 38 {
		return mattePixelWitness{}, errors.New("matte lacks independent interior/detail and exterior/stage witnesses")
	}
	return w, nil
}

func matteColorDistance(p []byte, q [3]int) int {
	n := 0
	for c, x := range q {
		d := int(p[c]) - x
		n += d * d
	}
	return n
}

func (w mattePixelWitness) verify(p []byte) (int, bool) {
	total, exterior := 0, 0
	for _, k := range w.interior {
		for c := range 3 {
			d := int(p[k+c]) - int(w.want[k+c])
			total += max(d, -d)
		}
	}
	for _, k := range w.exterior {
		if matteColorDistance(p[k:k+3], [3]int{73, 109, 114}) <= 32*32 {
			exterior++
		}
	}
	mean := total / (len(w.interior) * 3)
	return mean, mean <= 12 && 5*exterior >= 4*len(w.exterior)
}

// VerifySpatialPhotoPixels checks every decoded phone frame both inside the
// independent subject outline and in genuinely replaced exterior. A raw
// rectangular upload or a decorative empty stage cannot pass either way.
func VerifySpatialPhotoPixels(ctx context.Context, ffmpeg, path string, p EditingPlan) ([]fineassets.Observation, error) {
	var results []fineassets.Observation
	for _, r := range p.PrivateImageRanges {
		if r.Matte == nil {
			continue
		}
		if r.Stage == nil || !r.Stage.Physical || r.Photo == nil || r.Asset < 1 || r.Asset > len(p.Assets) {
			return nil, errors.New("unbound rendered spatial photo")
		}
		a := p.Assets[r.Asset-1]
		if err := r.Matte.Validate(a, *r.Photo); err != nil {
			return nil, err
		}
		w, err := buildMatteWitness(*r.Matte, a)
		if err != nil {
			return nil, err
		}
		box, _ := r.LockedImageBoxes()
		filter := fmt.Sprintf("select='between(n,%d,%d)',scale=360:640:flags=area,crop=%d:%d:%d:%d:exact=1,scale=%d:%d:flags=area,format=rgb24",
			r.Start, r.End-1, box.W/2, box.H/2, box.X/2, box.Y/2, matteW, matteH)
		cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-threads", "2", "-i", path,
			"-map", "0:v:0", "-an", "-sn", "-dn", "-filter_threads", "1", "-vf", filter, "-fps_mode", "passthrough", "-threads", "1", "-f", "rawvideo", "pipe:1")
		out, err := cmd.StdoutPipe()
		if err != nil {
			return nil, err
		}
		if err := cmd.Start(); err != nil {
			_ = out.Close()
			return nil, err
		}
		in := bufio.NewReader(out)
		pixels := make([]byte, matteW*matteH*3)
		worst := 0
		for frame := r.Start; frame < r.End; frame++ {
			if _, err = io.ReadFull(in, pixels); err != nil {
				break
			}
			mean, pass := w.verify(pixels)
			worst = max(mean, worst)
			if !pass {
				err = fmt.Errorf("spatial photo %d lost original subject pixels or retained its rectangle at phone frame %d (mean %d)", r.Asset, frame, mean)
				break
			}
		}
		if err == nil {
			if _, extra := in.ReadByte(); extra != io.EOF {
				err = errors.New("spatial photo returned an unexpected phone frame count")
			}
		}
		if err != nil {
			_ = cmd.Process.Kill()
		}
		_ = out.Close()
		wait := cmd.Wait()
		if err != nil || wait != nil {
			return nil, errors.Join(err, wait)
		}
		results = append(results, fineassets.Observation{ID: a.ID, SHA: a.SHA, Frame: (r.Start + r.End) / 2, MeanError: worst, Passed: true})
	}
	return results, nil
}
