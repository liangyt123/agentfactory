package videoingest

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClockedEditingSourceBindsBytesAndClockWithoutHardPinnedSourceGeometry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private-source")
	if err := os.WriteFile(path, []byte("fixture bytes for clock validation, not a video"), 0600); err != nil {
		t.Fatal(err)
	}
	sha, _, err := hashSource(path, defaultMaxSource)
	if err != nil {
		t.Fatal(err)
	}
	c := DeviceEditingClock{Width: 1920, Height: 1080, Rotation: 90, VideoMIME: "video/avc", AudioMIME: "audio/mp4a-latm",
		VideoDurationUS: 1000000, AudioDurationUS: 1021000, VideoPTSUS: make([]int64, 30)}
	for i := range c.VideoPTSUS {
		c.VideoPTSUS[i] = int64(i) * 1000000 / 30
	}
	s, frames, err := InspectClockedEditingSource(path, sha, c)
	if err != nil || frames != 30 || s.SHA256 != sha || s.DurationMS != 1021 || s.Width != 1920 || s.Height != 1080 {
		t.Fatalf("source clock changed: %+v %d %v", s, frames, err)
	}
	c.VideoPTSUS[7] = c.VideoPTSUS[6]
	if _, _, err := InspectClockedEditingSource(path, sha, c); err == nil {
		t.Fatal("accepted a missing or duplicate video timestamp")
	}
	c.VideoPTSUS[7] = 7 * 1000000 / 30
	if err := os.WriteFile(path, []byte("different media bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := InspectClockedEditingSource(path, sha, c); err == nil {
		t.Fatal("accepted a clock bound to different media")
	}
}
