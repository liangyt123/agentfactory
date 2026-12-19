package videoingest

import "errors"

// DeviceEditingClock is measured by the app's local media extractor. It is
// side evidence, not a remotely supplied or guessed source clock.
type DeviceEditingClock struct {
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	Rotation        int     `json:"rotation"`
	VideoMIME       string  `json:"video_mime"`
	AudioMIME       string  `json:"audio_mime"`
	VideoDurationUS int64   `json:"video_duration_us"`
	AudioDurationUS int64   `json:"audio_duration_us"`
	VideoPTSUS      []int64 `json:"video_pts_us"`
}

// InspectClockedEditingSource rehashes the private video's original bytes and
// independently checks the frame grid measured by the app. Desktop probing
// still uses InspectEditingSource and its FFprobe-backed toolchain.
func InspectClockedEditingSource(path, expectedSHA string, clock DeviceEditingClock) (Source, int64, error) {
	var out Source
	frames := int64(len(clock.VideoPTSUS))
	if !validSemanticDigest(expectedSHA) || frames < 30 || frames > editingMaxFrames ||
		clock.Width < 1 || clock.Height < 1 || clock.Width > 8192 || clock.Height > 8192 ||
		(clock.Rotation != 0 && clock.Rotation != 90 && clock.Rotation != 180 && clock.Rotation != 270) ||
		clock.VideoMIME != "video/avc" || clock.AudioMIME != "audio/mp4a-latm" ||
		clock.VideoDurationUS < 1 || clock.AudioDurationUS < 1 ||
		clock.VideoDurationUS > RoughCutMaxDurationMS*1000 || clock.AudioDurationUS > RoughCutMaxDurationMS*1000 ||
		outsideDeviceClock(clock.VideoDurationUS, frames*1000000/30, 40000) ||
		outsideDeviceClock(clock.AudioDurationUS, clock.VideoDurationUS, 100000) {
		return out, 0, errors.New("source does not meet the normalized Android planning clock")
	}
	for i, pts := range clock.VideoPTSUS {
		if outsideDeviceClock(pts, int64(i)*1000000/30, 2) {
			return out, 0, errors.New("source video timestamps are not on the normalized 30fps frame grid")
		}
	}
	hash, size, err := hashSource(path, defaultMaxSource)
	if err != nil || hash != expectedSHA {
		return out, 0, errors.New("source bytes do not match the Android job")
	}
	durationMS := (max(clock.VideoDurationUS, clock.AudioDurationUS) + 999) / 1000
	return Source{URI: "source://video/" + hash, SHA256: hash, SizeBytes: size, DurationMS: durationMS,
		Width: clock.Width, Height: clock.Height, FrameRate: 30, RateText: "30/1", Format: "mp4", HasAudio: true}, frames, nil
}

func outsideDeviceClock(value, expected, tolerance int64) bool {
	return value < expected-tolerance || value > expected+tolerance
}
