package videoingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

func fullRoughCutKeep(plan RoughCutPlan, edl RoughCutEDL, ids []string) bool {
	full := FrameRange{End: edl.SourceFrames}
	return len(ids) == 0 && plan.Tail == nil && edl.FPS == 30 && edl.SourceFrames == edl.OutputFrames &&
		len(edl.Delete) == 0 && len(edl.DeleteAudio) == 0 && len(edl.DeletedWords) == 0 &&
		len(edl.Keep) == 1 && edl.Keep[0].Source == full && edl.Keep[0].Output == full && edl.Keep[0].AudioSource == nil
}

func canRemuxNormalizedRoughCut(ctx context.Context, source string, tools FFmpegToolchain, id Source, edl RoughCutEDL) bool {
	if id.FrameRate != 30 || id.Width%2 != 0 || id.Height%2 != 0 || !strings.HasPrefix(id.Format, "mov,mp4") {
		return false
	}
	_, probe := tools.binaries()
	raw, _, err := runProcess(ctx, probe, []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-select_streams", "v",
		"-show_packets", "-show_entries", "stream=codec_name,pix_fmt,time_base:packet=pts,duration", "-of", "json", source}, maxAudioPacketProbe)
	if err != nil {
		return false
	}
	var info struct {
		Streams []struct {
			Codec string `json:"codec_name"`
			Pix   string `json:"pix_fmt"`
			Base  string `json:"time_base"`
		} `json:"streams"`
		Packets []struct {
			PTS      *int64 `json:"pts"`
			Duration int64  `json:"duration"`
		} `json:"packets"`
	}
	if json.Unmarshal(raw, &info) != nil || len(info.Streams) != 1 || info.Streams[0].Codec != "h264" || info.Streams[0].Pix != "yuv420p" ||
		int64(len(info.Packets)) != edl.OutputFrames {
		return false
	}
	num, den, ok := strings.Cut(info.Streams[0].Base, "/")
	n, en := strconv.ParseInt(num, 10, 32)
	d, ed := strconv.ParseInt(den, 10, 32)
	if !ok || en != nil || ed != nil || n <= 0 || d <= 0 || d%(30*n) != 0 {
		return false
	}
	step := d / (30 * n)
	values := make([]int64, 0, len(info.Packets))
	for _, p := range info.Packets {
		if p.PTS == nil || p.Duration != step {
			return false
		}
		values = append(values, *p.PTS)
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	for i, v := range values {
		if v != int64(i)*step {
			return false
		}
	}
	ledger, err := narrationProbe(ctx, tools, source, false)
	return err == nil && exactNarrationScope(ledger) && ledger.Streams[0].SampleRate == "48000"
}

func remuxNormalizedRoughCut(ctx context.Context, source, target string, tools FFmpegToolchain) error {
	before, err := narrationProbe(ctx, tools, source, true)
	if err != nil || !exactNarrationScope(before) {
		return errors.New("cannot prove original AAC packet continuity")
	}
	ffmpeg, _ := tools.binaries()
	_, _, err = runProcess(ctx, ffmpeg, []string{"-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file,pipe",
		"-i", source, "-map", "0:v:0", "-map", "0:a:0", "-c", "copy", "-copyts", "-avoid_negative_ts", "disabled", "-movflags", "+faststart",
		"-metadata", "comment=agentfactory:roughcut-normalized-no-edit/v1", target}, maxProcessOutput)
	if err != nil {
		return fmt.Errorf("retain normalized roughcut streams: %w", err)
	}
	return verifyRoughCutNarrationCopy(ctx, tools, source, target, before)
}

func verifyRoughCutNarrationCopy(ctx context.Context, tools FFmpegToolchain, source, target string, before narrationLedger) error {
	after, err := narrationProbe(ctx, tools, target, true)
	if err != nil || !reflect.DeepEqual(before, after) {
		return errors.New("retained roughcut AAC packet payload or timing changed")
	}
	a, err := narrationPCMHash(ctx, tools, source)
	if err != nil {
		return err
	}
	b, err := narrationPCMHash(ctx, tools, target)
	if err != nil || a != b {
		return errors.New("retained roughcut decoded audio changed")
	}
	return nil
}
