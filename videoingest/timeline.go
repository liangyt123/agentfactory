package videoingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const TimelineSchema = "agentfactory.video-timeline/v1"

type Cut struct {
	TimeMS int64   `json:"time_ms"`
	Score  float64 `json:"scene_score"`
}

type SpeechWord struct {
	Start       float64 `json:"start"`
	End         float64 `json:"end"`
	Text        string  `json:"text"`
	Probability float64 `json:"probability"`
}

type SpeechSegment struct {
	Start              float64      `json:"start"`
	End                float64      `json:"end"`
	Text               string       `json:"text"`
	Words              []SpeechWord `json:"words"`
	WordTimingFallback bool         `json:"word_timing_fallback,omitempty"`
}

type Speech struct {
	ClockOrigin   *artifact.Ref   `json:"parent_word_clock_origin,omitempty"`
	SchemaVersion string          `json:"schema_version"`
	SourceSHA256  string          `json:"source_sha256"`
	Provider      string          `json:"provider"`
	Model         string          `json:"model"`
	Language      string          `json:"language"`
	DurationMS    int64           `json:"duration_ms"`
	Segments      []SpeechSegment `json:"segments"`
}

type SpeechOverlap struct {
	Segment int   `json:"segment"`
	StartMS int64 `json:"start_ms"`
	EndMS   int64 `json:"end_ms"`
}

type Shot struct {
	StartMS int64           `json:"start_ms"`
	EndMS   int64           `json:"end_ms"`
	Speech  []SpeechOverlap `json:"speech,omitempty"`
}

type Timeline struct {
	SchemaVersion string        `json:"schema_version"`
	Source        Source        `json:"source"`
	ToolVersions  ToolVersions  `json:"tool_versions"`
	Threshold     float64       `json:"scene_threshold"`
	Cuts          []Cut         `json:"cuts"`
	Shots         []Shot        `json:"shots"`
	Transcript    *artifact.Ref `json:"transcript,omitempty"`
	SpeechStatus  string        `json:"speech_status"`
	Limitations   []string      `json:"limitations"`
}

var sceneTime = regexp.MustCompile(`(?:^|\s)pts_time:([-+0-9.eE]+)(?:\s|$)`)

func ParseCuts(raw string, durationMS int64) ([]Cut, error) {
	cuts := []Cut{}
	var pending *Cut
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := sceneTime.FindStringSubmatch(line); m != nil {
			if pending != nil {
				return nil, errors.New("scene timestamp missing score")
			}
			seconds, ok := parseSeconds(m[1])
			if !ok || seconds <= 0 || seconds >= float64(durationMS)/1000 {
				return nil, errors.New("scene timestamp outside source")
			}
			pending = &Cut{TimeMS: int64(math.Round(seconds * 1000))}
			continue
		}
		if strings.HasPrefix(line, "lavfi.scene_score=") && pending != nil {
			score, ok := parseSeconds(strings.TrimPrefix(line, "lavfi.scene_score="))
			if !ok || score < 0 || score > 1 || pending.TimeMS <= 0 || pending.TimeMS >= durationMS ||
				(len(cuts) > 0 && cuts[len(cuts)-1].TimeMS >= pending.TimeMS) {
				return nil, errors.New("invalid or unordered scene score")
			}
			pending.Score = score
			cuts = append(cuts, *pending)
			pending = nil
			if len(cuts) > 10000 {
				return nil, errors.New("scene count exceeds limit")
			}
			continue
		}
		return nil, errors.New("unexpected scene detector output")
	}
	if pending != nil {
		return nil, errors.New("truncated scene output")
	}
	return cuts, nil
}

func ValidateSpeech(s Speech, source Source) error {
	if s.SchemaVersion != "agentfactory.asr/v1" || s.SourceSHA256 != source.SHA256 ||
		s.DurationMS != source.DurationMS || s.Provider == "" || s.Model == "" ||
		s.Language == "" || len(s.Segments) > 20000 {
		return errors.New("invalid or unrelated ASR transcript")
	}
	last := 0.0
	for _, segment := range s.Segments {
		if !finite(segment.Start) || !finite(segment.End) || segment.Start < last ||
			segment.End <= segment.Start || segment.End > float64(source.DurationMS)/1000 ||
			strings.TrimSpace(segment.Text) == "" || len(segment.Text) > 8192 {
			return errors.New("invalid ASR segment time or text")
		}
		last = segment.End
		wordStart, wordEnd := segment.Start, segment.Start
		if segment.WordTimingFallback && len(segment.Words) != 0 {
			return errors.New("ASR segment has word timing fallback and word intervals")
		}
		for i, word := range segment.Words {
			if !finite(word.Start) || !finite(word.End) || !finite(word.Probability) ||
				(i > 0 && (word.Start < wordStart || word.End < wordEnd)) ||
				word.Start < segment.Start-0.05 || word.End > segment.End+0.05 ||
				word.End <= word.Start || word.Probability < 0 || word.Probability > 1 || strings.TrimSpace(word.Text) == "" {
				return errors.New("invalid ASR word timestamp or probability")
			}
			wordStart, wordEnd = word.Start, word.End
		}
	}
	return nil
}

func finite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// Join on the normalized media clock, retaining all positive overlaps.
// A segment may span several shots; no semantic correspondence is inferred.
func AlignShots(durationMS int64, cuts []Cut, segments []SpeechSegment) ([]Shot, error) {
	if durationMS <= 0 {
		return nil, errors.New("invalid timeline duration")
	}
	var shots []Shot
	var start int64
	for _, cut := range cuts {
		if cut.TimeMS <= start || cut.TimeMS >= durationMS {
			return nil, errors.New("unordered scene boundaries")
		}
		shots = append(shots, Shot{StartMS: start, EndMS: cut.TimeMS})
		start = cut.TimeMS
	}
	shots = append(shots, Shot{StartMS: start, EndMS: durationMS})
	j := 0
	for i := range shots {
		shot := &shots[i]
		for j < len(segments) && int64(math.Round(segments[j].End*1000)) <= shot.StartMS {
			j++
		}
		for k := j; k < len(segments); k++ {
			a := int64(math.Round(segments[k].Start * 1000))
			b := int64(math.Round(segments[k].End * 1000))
			if a >= shot.EndMS {
				break
			}
			a, b = max(a, shot.StartMS), min(b, shot.EndMS)
			if a < b {
				shot.Speech = append(shot.Speech, SpeechOverlap{Segment: k, StartMS: a, EndMS: b})
			}
		}
	}
	return shots, nil
}

// ScanTimeline decodes the complete video stream at low resolution, retaining
// actual selected-frame PTS rather than assuming a fixed frame rate.
func ScanTimeline(ctx context.Context, path string, store artifact.Store, tools FFmpegToolchain, threshold float64, speech *Speech) (Timeline, error) {
	var out Timeline
	if store == nil || !finite(threshold) || threshold < 0.05 || threshold > 0.95 {
		return out, errors.New("invalid timeline configuration")
	}
	hash, size, err := hashSource(path, defaultMaxSource)
	if err != nil {
		return out, err
	}
	info, err := tools.Probe(ctx, path)
	if err != nil {
		return out, err
	}
	ffmpeg, _ := tools.binaries()
	a, b, err := tools.Versions(ctx)
	if err != nil {
		return out, err
	}
	duration := int64(math.Ceil(float64(info.Duration) / float64(time.Millisecond)))
	out = Timeline{SchemaVersion: TimelineSchema, Source: Source{URI: "source://video/" + hash, SHA256: hash,
		SizeBytes: size, DurationMS: duration, Width: info.Width, Height: info.Height, FrameRate: info.FrameRate,
		RateText: info.RateText, Format: info.Format, HasAudio: info.HasAudio},
		ToolVersions: ToolVersions{FFmpeg: a, FFprobe: b}, Threshold: threshold, SpeechStatus: "not_run",
		Limitations: []string{"Scene scores are heuristic candidate cut points, not verified semantic shots.",
			"Video PTS and resampled audio use the normalized media origin; ASR timestamps are estimates, not independently verified alignment.",
			"Visual interpretation, OCR, subtitle styling and audio-event classification remain unknown."}}
	filter := "scale=160:-2,select='gt(scene," + strconv.FormatFloat(threshold, 'f', 6, 64) + ")',metadata=print:file=-"
	raw, _, err := runProcess(ctx, ffmpeg, []string{"-protocol_whitelist", "file,pipe", "-hide_banner", "-loglevel", "error",
		"-nostdin", "-copyts", "-start_at_zero", "-i", path, "-map", "0:v:0", "-an", "-vf", filter,
		"-f", "null", "-"}, 2<<20)
	if err != nil {
		return out, fmt.Errorf("scene scan: %w", err)
	}
	out.Cuts, err = ParseCuts(string(raw), duration)
	if err != nil {
		return out, err
	}
	var segments []SpeechSegment
	if speech != nil {
		if !info.HasAudio {
			return out, errors.New("ASR transcript supplied for video without audio")
		}
		if err := ValidateSpeech(*speech, out.Source); err != nil {
			return out, err
		}
		segments = speech.Segments
		data, err := json.Marshal(speech)
		if err != nil || len(data) > 8<<20 {
			return out, errors.New("ASR transcript exceeds limit")
		}
		ref, err := store.Put(ctx, bytes.NewReader(data), "application/json")
		if err != nil {
			return out, err
		}
		out.Transcript = &ref
		out.SpeechStatus = "timestamp_overlap_unverified"
	} else if !info.HasAudio {
		out.SpeechStatus = "no_audio"
	}
	out.Shots, err = AlignShots(duration, out.Cuts, segments)
	if err != nil {
		return out, err
	}
	hashAfter, sizeAfter, err := hashSource(path, defaultMaxSource)
	if err != nil || hash != hashAfter || size != sizeAfter {
		return out, errors.New("video source changed during timeline extraction")
	}
	return out, nil
}
