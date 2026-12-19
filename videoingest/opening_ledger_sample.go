package videoingest

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
)

const openingLedgerSampleFrames int64 = 160

func prefixOpeningLedger(p EditingPlan) (EditingPlan, error) {
	n := openingLedgerSampleFrames
	if p.Frames <= n || p.OpeningLedgerExhibit == nil || p.SceneProgram == nil ||
		len(p.SourceTables) == 0 || len(p.SourceTables[0].Rows) != 1 || p.SourceTables[0].Rows[0].Asset != 1 ||
		len(p.Assets) == 0 || len(p.SourceDisplay) != 0 || len(p.CaptionTailJoins) != 0 || len(p.StoryboardCarries) != 0 {
		return p, errors.New("opening sample requires a complete first table and a bounded prefix without cross-cut editorial dependencies")
	}
	for _, t := range p.SourceTables[1:] {
		if t.Open < n {
			return p, errors.New("opening sample cannot truncate a second evidence table")
		}
	}
	assets := p.Assets[:1:1]
	if assets[0].End > n {
		return p, errors.New("opening sample cannot shorten approved source evidence")
	}
	var windows []PrivateImageRange
	for _, r := range p.PrivateImageRanges {
		if r.Start >= n {
			continue
		}
		if r.Asset != 1 || r.End > n || r.EvidenceScene == nil {
			return p, errors.New("opening sample cannot cut another editorial asset")
		}
		windows = append(windows, r)
	}
	var scenes []Scene
	for _, s := range p.SceneProgram.Scenes {
		if s.StartFrame >= n {
			break
		}
		if s.EndFrame > n {
			if len(s.Layers) != 0 || !PrivateScenePresenterClear(s) {
				return p, errors.New("opening sample must end on the already approved ordinary presenter")
			}
			s.EndFrame = n
		}
		scenes = append(scenes, s)
	}
	var captions []EditingCaption
	for _, c := range p.Captions {
		if c.StartFrame >= n {
			break
		}
		c.EndFrame = min(c.EndFrame, n)
		captions = append(captions, c)
	}
	var cards []EditingCard
	for _, c := range p.Cards {
		if c.StartFrame >= n {
			break
		}
		if c.EndFrame > n {
			return p, errors.New("opening sample would truncate a locked quotation")
		}
		cards = append(cards, c)
	}
	p.SceneProgram = &SceneProgram{Scenes: scenes}
	p.OpeningLedgerExhibit = &OpeningLedgerExhibit{Spec: p.OpeningLedgerExhibit.Spec, PNG: p.OpeningLedgerExhibit.PNG, previewParent: p.SourceSHA256}
	p.Cards, p.Captions, p.Assets, p.PrivateImageRanges = cards, captions, assets, windows
	p.Frames, p.SourceTables, p.NativeRouteMotionMP4 = n, p.SourceTables[:1:1], ""
	return p, nil
}

// RenderOpeningLedgerSample derives a private diagnostic from the already-verified
// full storyboard. The original presenter is trimmed on the same frame clock;
// no independent storyboard, speech recognition or external render is used.
func RenderOpeningLedgerSample(ctx context.Context, h HyperFrames, tools FFmpegToolchain, plan EditingPlan, original, root string) (HyperFramesReceipt, error) {
	var out HyperFramesReceipt
	if err := plan.Validate(); err != nil {
		return out, err
	}
	p, err := prefixOpeningLedger(plan)
	if err != nil {
		return out, err
	}
	src, frames, err := InspectEditingSource(ctx, original, tools)
	if err != nil || src.SHA256 != plan.SourceSHA256 || frames != plan.Frames {
		return out, errors.New("opening sample original does not match the immutable storyboard")
	}
	ffmpeg, _ := tools.binaries()
	video := filepath.Join(root, "original-first-160-video.mp4")
	audio := filepath.Join(root, "original-first-160-audio.m4a")
	short := filepath.Join(root, "original-first-160.mp4")
	run := func(args ...string) error {
		_, _, err := runProcess(ctx, ffmpeg, append([]string{"-nostdin", "-v", "error", "-xerror", "-n",
			"-protocol_whitelist", "file,pipe"}, args...), maxProcessOutput)
		return err
	}
	// Limiting the combined encode with -t retained 160 pictures but rounded
	// the final video packet away from its expected 30 Hz duration. Close the
	// CFR video and exact audio independently before stream-copying them together.
	if err := run("-threads", "2", "-i", original, "-map", "0:v:0", "-an",
		"-vf", "trim=end_frame=160,setpts=N/(30*TB)", "-fps_mode", "cfr", "-r", "30", "-frames:v", "160",
		"-c:v", "libx264", "-preset", "veryfast", "-qp", "0", "-threads", "2",
		"-video_track_timescale", "30000", "-movie_timescale", "48000", video); err != nil {
		return out, err
	}
	if err := run("-i", original, "-map", "0:a:0", "-vn", "-c:a", "copy",
		"-t", "5.333333333", "-movie_timescale", "48000", audio); err != nil {
		return out, err
	}
	if err := run("-i", video, "-i", audio, "-map", "0:v:0", "-map", "1:a:0", "-c", "copy",
		"-video_track_timescale", "30000", "-movie_timescale", "48000", short); err != nil {
		return out, err
	}
	clipped, err := InspectScopedEditingSource(ctx, short, tools, openingLedgerSampleFrames)
	if err != nil {
		return out, err
	}
	a, err := narrationProbe(ctx, tools, original, true)
	if err != nil {
		return out, err
	}
	b, err := narrationProbe(ctx, tools, short, true)
	if err != nil {
		return out, err
	}
	if !exactNarrationScope(a) || !exactNarrationScope(b) || len(b.Packets) > len(a.Packets) ||
		!reflect.DeepEqual(a.Packets[:len(b.Packets)], b.Packets) {
		return out, errors.New("opening sample changed original AAC packet payload or exact timing")
	}
	p.SourceSHA256, p.SourceDurationMS = clipped.SHA256, clipped.DurationMS
	return RenderHyperFrames(ctx, h, tools, p, short, filepath.Join(root, "project"))
}
