package videoingest

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"go.yaml.in/yaml/v3"
)

func TestNativeRouteRejectsRealEarlyRevealWholeCardSwapAndStaleExit(t *testing.T) {
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ctx := context.Background()
	d := NativeRouteDiagram{
		Spec: NativeRouteSpec{
			Schema: nativeRouteSchema, Roughcut: strings.Repeat("a", 64), Family: "explanatory-route",
			Section: "供给观测", Inputs: [2]string{"光学元件", "传感元件"}, Disclaimer: "概念示意·非实测数据", Texture: SchematicExhibitTexture(),
			Before: NativeRouteLabel{ImageSHA: strings.Repeat("b", 64), Heading: "集中供给", Focus: "需求增多", Note: "需求端解释"},
			After:  NativeRouteLabel{ImageSHA: strings.Repeat("c", 64), Heading: "本地承接", Focus: "地区协同", Note: "仅示意方向"},
		},
		Start: 2, Switch: 10, End: 42, Entry: 4,
		Palette: templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4"},
	}
	p := EditingPlan{Frames: 45, SourceSHA256: d.Spec.Roughcut,
		Assets: []fineassets.Placement{{ID: "source-before", SHA: d.Spec.Before.ImageSHA, Synthetic: true},
			{ID: "source-after", SHA: d.Spec.After.ImageSHA, Synthetic: true}},
		PrivateImageRanges: []PrivateImageRange{
			{Asset: 1, Start: d.Start, End: d.Switch, ExhibitGroup: d.Spec.Family, ExhibitInset: true, CenteredExhibit: true,
				NativeRoute: &d, ExhibitTiming: &PrivateExhibitTiming{Dwell: 7, Enter: 4, Stable: 29}},
			{Asset: 2, Start: d.Switch, End: d.End, ExhibitGroup: d.Spec.Family, ExhibitInset: true, CenteredExhibit: true, NativeRoute: &d},
		},
	}
	if err := validateNativeRouteDiagrams(p); err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.Assets = append([]fineassets.Placement(nil), p.Assets...)
	bad.Assets[0].SHA = strings.Repeat("f", 64)
	if validateNativeRouteDiagrams(bad) == nil {
		t.Fatal("altered reviewed illustration endowed with native-geometry authority")
	}
	raster := func(s string) image.Image {
		t.Helper()
		raw, err := (TableState{SVG: s}).ReferenceJPEG(ctx, ff)
		if err != nil {
			t.Fatal(err)
		}
		im, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	ground := raster(d.stageSVG())
	paint := func(left, right image.Image, texture bool) []byte {
		frame := image.NewRGBA(image.Rect(0, 0, 720, 1280))
		draw.Draw(frame, frame.Bounds(), image.NewUniform(color.RGBA{16, 23, 34, 255}), image.Point{}, draw.Src)
		if texture {
			draw.Draw(frame, frame.Bounds(), ground, image.Point{}, draw.Src)
		}
		for _, x := range []struct {
			box SceneBox
			im  image.Image
		}{{nativeRouteLeft, left}, {nativeRouteRight, right}} {
			if x.im != nil {
				b := x.box
				draw.Draw(frame, image.Rect(b.X, b.Y, b.X+b.W, b.Y+b.H), x.im, image.Point{}, draw.Src)
			}
		}
		var b bytes.Buffer
		// A raw RGB frame is fed to a real H.264 4:2:0 encoder below.
		b.Grow(720 * 1280 * 3)
		for i := 0; i < len(frame.Pix); i += 4 {
			b.Write(frame.Pix[i : i+3])
		}
		return b.Bytes()
	}
	left := raster(d.leftSVG())
	clear := paint(nil, nil, false)
	before := paint(left, raster(d.rightSVG(false, 0)), true)
	var steps [][]byte
	for i := int64(0); i <= d.Entry; i++ {
		steps = append(steps, paint(left, raster(d.rightSVG(true, i)), true))
	}
	missingLeft := paint(nil, raster(d.rightSVG(true, d.Entry)), true)
	firstNoFlow := paint(left, raster(d.rightSVG(true, 0)), true)
	flatStage := paint(left, raster(d.rightSVG(false, 0)), false)
	enclosed := append([]byte(nil), before...)
	for y := 395; y < 419; y++ {
		for x := 45; x < 675; x++ {
			k := (y*720 + x) * 3
			enclosed[k], enclosed[k+1], enclosed[k+2] = 114, 140, 145
		}
	}
	for _, tc := range []struct {
		name, errorText string
	}{{"unchanged camera, earned route and clear", ""},
		{"before the spoken cue", "wrong spoken state"},
		{"replace the whole card", "stable original object hierarchy"},
		{"keep a fixed highlight instead of route growth", "physically advance"},
		{"leak at first clean frame", "remains visible"},
		{"flat card and correct line without physical stage", "missing open ledge"},
		{"add an enclosing frame to a working grounded route", "unframed space above the independent hero"}} {
		t.Run(tc.name, func(t *testing.T) {
			var parts []io.Reader
			for n := int64(0); n < p.Frames; n++ {
				b := clear
				if n >= d.Start && n < d.Switch {
					b = before
				} else if n >= d.Switch && n < d.End {
					b = steps[min(n-d.Switch, d.Entry)]
				}
				if tc.name == "before the spoken cue" && n == d.Switch-1 {
					b = steps[d.Entry]
				}
				if tc.name == "replace the whole card" && n == d.Switch+d.Entry {
					b = missingLeft
				}
				if tc.name == "keep a fixed highlight instead of route growth" && n == d.Switch+2 {
					b = firstNoFlow
				}
				if tc.name == "flat card and correct line without physical stage" && n == d.Start {
					b = flatStage
				}
				if tc.name == "add an enclosing frame to a working grounded route" && n == d.Start {
					b = enclosed
				}
				if tc.name == "leak at first clean frame" && n == d.End {
					b = steps[d.Entry]
				}
				parts = append(parts, bytes.NewReader(b))
			}
			file := filepath.Join(t.TempDir(), "test.mp4")
			cmd := exec.CommandContext(ctx, ff, "-nostdin", "-v", "error", "-f", "rawvideo", "-pix_fmt", "rgb24",
				"-s", "720x1280", "-r", "30", "-i", "pipe:0", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "1", "-pix_fmt", "yuv420p", file)
			cmd.Stdin = io.MultiReader(parts...)
			if log, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("video encoder: %v %s", err, log)
			}
			obs, err := VerifyNativeRoutePixels(ctx, ff, file, p)
			if tc.errorText == "" {
				if err != nil || len(obs) != 2 || !obs[0].Passed || !obs[1].Passed {
					t.Fatalf("a correct H.264 film did not pass: %v %v", obs, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.errorText) {
				t.Fatalf("expected substantive decoded failure %q, got %v", tc.errorText, err)
			}
		})
	}
}

func TestNativeRouteStoryboardTextureContractUsesDecodedMaterialWitnesses(t *testing.T) {
	raw, err := os.ReadFile("../.agents/skills/agentfactory-video-storyboard/references/native-route-texture-contract.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		Schema    string
		Scope     string
		Authoring struct {
			Texture    RouteTexture `yaml:"texture"`
			Invariants []string     `yaml:"invariant_layers"`
		}
		Witnesses []string `yaml:"decoded_phone_witnesses"`
		Review    struct {
			CheckAt   []string `yaml:"check_at"`
			Negatives []string `yaml:"negatives"`
		} `yaml:"reference_review"`
	}
	if err := yaml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	if c.Schema != "agentfactory.storyboard-route-texture/v1" || c.Scope != "approved_conceptual_native_route" ||
		c.Authoring.Texture != SchematicExhibitTexture() ||
		!slices.Equal(c.Authoring.Invariants, []string{"camera", "hero", "surface", "foreground", "far_wall", "key_light"}) ||
		!slices.Equal(c.Review.CheckAt, []string{"establishment", "keyword_change", "first_clear_frame"}) ||
		!slices.Equal(c.Review.Negatives, []string{"flat_card_and_correct_line_without_physical_stage", "correct_grounding_but_enclosed_dashboard_masks_hero"}) {
		t.Fatal("storyboard must require a source-grounded physical object, not a shape-only score")
	}
	probes := make([]string, 0, len(routeTextureProbes))
	for _, probe := range routeTextureProbes {
		probes = append(probes, probe.name)
	}
	if !slices.Equal(c.Witnesses, probes) {
		t.Fatal("authored texture contract does not match the actual decoder acceptance checks")
	}
}
