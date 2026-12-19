package videoingest

import (
	"bytes"
	"context"
	"encoding/base64"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestNativeRouteMotionProjectionRejectsAlteredDigestClockAndLicense(t *testing.T) {
	payload := []byte("pinned bytes; this unit case does not pretend they decode as video")
	mkref := func(data []byte) NativeRoutePhotoFile {
		return NativeRoutePhotoFile{SHA256: fineassets.Digest(data), Size: int64(len(data)), MediaType: "video/mp4"}
	}
	m := NativeRouteMotion{Original: mkref([]byte("source")), Clip: mkref(payload), Page: "https://www.pexels.com/video/example-123/",
		Title: "Example repair", Author: "Example Photographer", Credit: "E. Photographer", License: "Pexels-License",
		LicenseURL: "https://www.pexels.com/license/", Use: "generic_circuit_repair_not_claimed_supplier",
		Changes: "Cropped. Audio removed. Frame rate conformed without speed change.", Crop: [4]int{0, 0, 1080, 1920},
		StartMS: 9200, Frames: 60, Projection: "fixed_portrait_1x_30fps_muted_real_capture"}
	if err := m.validate(); err != nil {
		t.Fatal(err)
	}
	d := NativeRouteDiagram{Spec: NativeRouteSpec{Texture: MotionExhibitTexture(), Motion: m}, Start: 30, Switch: 60, End: 90, Entry: 4}
	p := EditingPlan{NativeRouteMotionMP4: base64.StdEncoding.EncodeToString(payload)}
	if got, err := d.motionProjection(p); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("verified projection = %q, %v", got, err)
	}
	p.NativeRouteMotionMP4 = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, len(payload)))
	if _, err := d.motionProjection(p); err == nil {
		t.Fatal("substituted clip passed")
	}
	p.NativeRouteMotionMP4 = base64.StdEncoding.EncodeToString(payload)
	d.End++
	if _, err := d.motionProjection(p); err == nil {
		t.Fatal("mismatched narration window passed")
	}
	m.License = "unverified commercial rights"
	if err := m.validate(); err == nil {
		t.Fatal("unverified stock license passed")
	}
}

func TestNativeRouteMotionProjectionChecksRealMP4Streams(t *testing.T) {
	ffmpeg, ff := exec.LookPath("ffmpeg")
	_, fp := exec.LookPath("ffprobe")
	if ff != nil || fp != nil {
		t.Skip("FFmpeg and ffprobe are required")
	}
	ctx := context.Background()
	for _, withAudio := range []bool{false, true} {
		sample := filepath.Join(t.TempDir(), "complex-motion-test.mp4")
		args := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=duration=2:size=720x1280:rate=30"}
		if withAudio {
			args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:a", "aac")
		}
		args = append(args, "-threads", "2", "-c:v", "libx264", "-preset", "ultrafast", sample)
		if b, err := exec.CommandContext(ctx, ffmpeg, args...).CombinedOutput(); err != nil {
			t.Fatalf("encode real fixture: %v %s", err, b)
		}
		if err := verifyRouteMotionStreams(ctx, ffmpeg, sample, 60); (err != nil) != withAudio {
			t.Fatalf("with audio=%v, got %v", withAudio, err)
		}
		if err := verifyRouteMotionStreams(ctx, ffmpeg, sample, 61); err == nil {
			t.Fatal("decoder accepted the wrong media clock")
		}
	}
}

func TestNativeRouteMotionDoesNotAskRendererToMakeDigitalCameraMovement(t *testing.T) {
	d := NativeRouteDiagram{Start: 1261, Switch: 1508, End: 1616, Entry: 4}
	var html strings.Builder
	compileNativeRouteMotion(&html, d)
	x := html.String()
	for _, match := range []string{"<video", NativeRouteMotionFilename, `data-has-audio="false"`, `data-start="42.033333"`, `data-start="50.266667"`, "native-route-after-4"} {
		if !strings.Contains(x, match) {
			t.Fatalf("missing exact scene property %q", match)
		}
	}
	if strings.Count(x, "<video") != 1 || strings.Contains(x, "transform") {
		t.Fatal("two clips or renderer-simulated motion are not one continuous real insert")
	}
}
