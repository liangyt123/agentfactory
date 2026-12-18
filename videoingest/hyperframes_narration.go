package videoingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
)

const maxAudioPacketProbe = 32 << 20

type NarrationReceipt struct {
	Mode     string `json:"mode"`
	Reason   string `json:"reason,omitempty"`
	Packets  int    `json:"packets,omitempty"`
	TimeBase string `json:"time_base,omitempty"`
	PCMHash  string `json:"pcm_s16le_sha256,omitempty"`
}
type narrationTrack struct {
	Codec      string `json:"codec_name"`
	SampleRate string `json:"sample_rate"`
	Channels   int    `json:"channels"`
	Layout     string `json:"channel_layout"`
	TimeBase   string `json:"time_base"`
	StartPTS   *int64 `json:"start_pts"`
	Duration   *int64 `json:"duration_ts"`
}
type narrationPacket struct {
	PTS      *int64 `json:"pts"`
	DTS      *int64 `json:"dts"`
	Duration *int64 `json:"duration"`
	Size     string `json:"size"`
	Hash     string `json:"data_hash"`
	Flags    string `json:"flags"`
	Delay    []struct {
		Kind    string `json:"side_data_type"`
		Skip    int64  `json:"skip_samples"`
		Discard int64  `json:"discard_padding"`
	} `json:"side_data_list"`
}
type narrationLedger struct {
	Streams []narrationTrack  `json:"streams"`
	Packets []narrationPacket `json:"packets"`
}

const narrationFields = "stream=codec_name,sample_rate,channels,channel_layout,time_base,start_pts,duration_ts"

func narrationProbe(ctx context.Context, tools FFmpegToolchain, path string, includePackets bool) (narrationLedger, error) {
	return narrationProbeAt(ctx, tools, path, "a", includePackets)
}
func narrationProbeAt(ctx context.Context, tools FFmpegToolchain, path, selector string, includePackets bool) (narrationLedger, error) {
	_, ffprobe := tools.binaries()
	args := []string{"-v", "error", "-protocol_whitelist", "file,pipe", "-select_streams", selector}
	fields := narrationFields
	if includePackets {
		args = append(args, "-show_packets", "-show_data_hash", "sha256")
		fields += ":packet=pts,dts,duration,size,data_hash,flags:packet_side_data=side_data_type,skip_samples,discard_padding"
	}
	args = append(args, "-show_entries", fields, "-of", "json", path)
	raw, _, err := runProcess(ctx, ffprobe, args, maxAudioPacketProbe)
	var ledger narrationLedger
	if err != nil {
		return ledger, err
	}
	if json.Unmarshal(raw, &ledger) != nil {
		return ledger, errors.New("invalid narration probe receipt")
	}
	if includePackets {
		if len(ledger.Packets) == 0 || len(ledger.Packets) > 100000 {
			return ledger, errors.New("invalid narration packet count")
		}
		for i, p := range ledger.Packets {
			if p.PTS == nil || p.DTS == nil || p.Duration == nil || *p.Duration <= 0 || p.Size == "" || !validSemanticDigest(strings.TrimPrefix(p.Hash, "SHA256:")) || i > 0 && *p.DTS < *ledger.Packets[i-1].DTS {
				return ledger, errors.New("incomplete narration packet timing or payload hash")
			}
		}
	}
	return ledger, nil
}
func exactNarrationScope(l narrationLedger) bool {
	if len(l.Streams) != 1 {
		return false
	}
	s := l.Streams[0]
	return s.Codec == "aac" && s.StartPTS != nil && *s.StartPTS == 0 && s.Duration != nil && *s.Duration > 0 && s.TimeBase != "" && s.Channels >= 1 && s.Channels <= 2
}
func narrationPCMHash(ctx context.Context, tools FFmpegToolchain, path string) (string, error) {
	return narrationPCMHashAt(ctx, tools, path, "a:0")
}
func narrationPCMHashAt(ctx context.Context, tools FFmpegToolchain, path, selector string) (string, error) {
	ffmpeg, _ := tools.binaries()
	raw, _, err := runProcess(ctx, ffmpeg, []string{"-v", "error", "-xerror", "-nostdin", "-protocol_whitelist", "file,pipe", "-i", path, "-map", "0:" + selector, "-c:a", "pcm_s16le", "-f", "hash", "-hash", "sha256", "pipe:1"}, 4096)
	if err != nil {
		return "", err
	}
	value := strings.TrimPrefix(strings.TrimSpace(string(raw)), "SHA256=")
	if !validSemanticDigest(value) {
		return "", errors.New("invalid decoded narration SHA-256")
	}
	return value, nil
}

// Eligible single AAC narration is transferred without recoding. Nothing
// meaningful changes merely because a composition engine encoded its own
// audio. Unverifiable packet or clock changes block this candidate.
func preserveNarration(ctx context.Context, tools FFmpegToolchain, source, rendered, output string) (string, NarrationReceipt, error) {
	meta, err := narrationProbe(ctx, tools, source, false)
	if err != nil {
		return "", NarrationReceipt{}, err
	}
	if !exactNarrationScope(meta) {
		return rendered, NarrationReceipt{Mode: "renderer_audio", Reason: "source is not a single zero-start AAC narration track"}, nil
	}
	ffmpeg, _ := tools.binaries()
	candidate := filepath.Join(output, "verified-narration.mp4")
	_, _, err = runProcess(ctx, ffmpeg, []string{"-v", "error", "-xerror", "-nostdin", "-n", "-protocol_whitelist", "file,pipe", "-i", rendered, "-protocol_whitelist", "file,pipe", "-i", source, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "copy", "-copyts", "-avoid_negative_ts", "disabled", "-movflags", "+faststart", candidate}, maxProcessOutput)
	if err != nil {
		return "", NarrationReceipt{}, fmt.Errorf("exact narration mux: %w", err)
	}
	proof, err := verifyCopiedNarration(ctx, tools, source, candidate)
	if err != nil {
		return "", NarrationReceipt{}, err
	}
	return candidate, proof, nil
}

// Recompute the evidence on the actual files, including negative priming timestamps,
// packet payloads, edit timing, track duration, decoder side data and decoded samples.
func verifyCopiedNarration(ctx context.Context, tools FFmpegToolchain, source, candidate string) (NarrationReceipt, error) {
	return verifyCopiedNarrationAt(ctx, tools, source, candidate, "a")
}

func verifyCopiedNarrationAt(ctx context.Context, tools FFmpegToolchain, source, candidate, selector string) (NarrationReceipt, error) {
	before, err := narrationProbe(ctx, tools, source, true)
	if err != nil {
		return NarrationReceipt{}, err
	}
	if !exactNarrationScope(before) {
		return NarrationReceipt{}, errors.New("source lacks a single exact AAC timeline")
	}
	after, err := narrationProbeAt(ctx, tools, candidate, selector, true)
	if err != nil {
		return NarrationReceipt{}, err
	}
	if !reflect.DeepEqual(before, after) {
		return NarrationReceipt{}, errors.New("source narration AAC packets, packet timing or track duration changed")
	}
	a, err := narrationPCMHash(ctx, tools, source)
	if err != nil {
		return NarrationReceipt{}, err
	}
	if selector == "a" {
		selector = "a:0"
	}
	b, err := narrationPCMHashAt(ctx, tools, candidate, selector)
	if err != nil {
		return NarrationReceipt{}, err
	}
	if a != b {
		return NarrationReceipt{}, errors.New("source narration decoded samples changed")
	}
	return NarrationReceipt{Mode: "exact_aac_copy", Packets: len(before.Packets), TimeBase: before.Streams[0].TimeBase, PCMHash: b}, nil
}

// InspectScopedEditingSource adds a strict sample clock to the normal source
// probe. An integer picture count alone admits an AAC stream that ends early.
func InspectScopedEditingSource(ctx context.Context, path string, tools FFmpegToolchain, wantFrames int64) (Source, error) {
	id, frames, err := InspectEditingSource(ctx, path, tools)
	if err != nil {
		return id, err
	}
	tracks, err := narrationProbe(ctx, tools, path, false)
	if err != nil {
		return id, err
	}
	if frames != wantFrames || len(tracks.Streams) != 1 {
		return id, errors.New("scoped frame count or audio track count differs")
	}
	a := tracks.Streams[0]
	if a.Codec != "aac" || a.SampleRate != "48000" || a.TimeBase != "1/48000" || a.StartPTS == nil || *a.StartPTS != 0 || a.Duration == nil || *a.Duration != wantFrames*1600 {
		return id, errors.New("scoped audio must cover exactly 1600 samples per 30 fps frame")
	}
	return id, nil
}
