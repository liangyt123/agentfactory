package videoingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os/exec"
	"reflect"
	"sort"
	"strings"

	evidencepkg "github.com/liangyt123/agentfactory/evidence"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const analysisSchema = "agentfactory.video-analysis/v1"

type VisionResult struct {
	Layout string   `json:"layout"`
	Tags   []string `json:"tags"`
	Detail string   `json:"detail"`
}

type VisionProvider interface {
	Identity() string
	Analyze(context.Context, []byte) (VisionResult, error)
}

type OCRProvider interface {
	Identity() string
	Read(context.Context, []byte) (string, error)
}

type CommandVision struct {
	Executable string
	Args       []string
	Version    string
}

func (p CommandVision) Identity() string { return p.Version }

func mediaCommand(ctx context.Context, binary string, args []string, input []byte) ([]byte, error) {
	if binary == "" {
		return nil, errors.New("trusted media executable required")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr cappedBuffer
	stdout.limit, stderr.limit = 64<<10, 64<<10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil || stdout.overflow || stderr.overflow {
		return nil, errors.New("media provider failed or exceeded output limit")
	}
	return stdout.buffer.Bytes(), nil
}

func (p CommandVision) Analyze(ctx context.Context, frame []byte) (VisionResult, error) {
	var out VisionResult
	raw, err := mediaCommand(ctx, p.Executable, p.Args, frame)
	if err != nil {
		return out, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&out); err != nil {
		return out, err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return out, errors.New("trailing vision result data")
	}
	return out, validateVision(out)
}

type TesseractOCR struct {
	Executable string
	Language   string
	Version    string
}

func (p TesseractOCR) Identity() string { return p.Version }

func (p TesseractOCR) Read(ctx context.Context, frame []byte) (string, error) {
	raw, err := mediaCommand(ctx, p.Executable, []string{"stdin", "stdout", "-l", p.Language, "--psm", "11"}, frame)
	return strings.TrimSpace(string(raw)), err
}

func validateVision(v VisionResult) error {
	switch v.Layout {
	case "presenter", "picture_in_picture", "chart", "document", "montage", "animation", "other", "unknown":
	default:
		return errors.New("unsupported visual layout")
	}
	if len(v.Tags) > 16 || len(v.Detail) > 2048 {
		return errors.New("oversized visual interpretation")
	}
	seen := map[string]bool{}
	for _, tag := range v.Tags {
		if strings.TrimSpace(tag) == "" || len(tag) > 80 || seen[tag] {
			return errors.New("invalid or duplicate visual tag")
		}
		seen[tag] = true
	}
	return nil
}

type FrameAnalysis struct {
	VisionProvider string        `json:"vision_provider,omitempty"`
	OCRProvider    string        `json:"ocr_provider,omitempty"`
	Frame          artifact.Ref  `json:"frame"`
	TimeMS         int64         `json:"time_ms"`
	Vision         *VisionResult `json:"vision,omitempty"`
	OCR            *string       `json:"ocr,omitempty"`
	Evidence       artifact.Ref  `json:"evidence"`
}

type Analysis struct {
	SchemaVersion string          `json:"schema_version"`
	SourceSHA256  string          `json:"source_sha256"`
	Timeline      artifact.Ref    `json:"timeline"`
	TimelineProof artifact.Ref    `json:"timeline_evidence"`
	Vision        string          `json:"vision_provider,omitempty"`
	OCR           string          `json:"ocr_provider,omitempty"`
	Frames        []FrameAnalysis `json:"frames"`
}

func frameHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func saveMediaJSON(ctx context.Context, store artifact.Store, v any) (artifact.Ref, error) {
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > 8<<20 {
		return artifact.Ref{}, errors.New("invalid or oversized media artifact")
	}
	return store.Put(ctx, bytes.NewReader(raw), "application/json")
}

func loadTimeline(ctx context.Context, store artifact.Store, ref artifact.Ref, source Source) (Timeline, error) {
	t, err := artifact.ReadJSON[Timeline](ctx, store, ref, 8<<20)
	if err != nil {
		return t, err
	}
	if t.SchemaVersion != TimelineSchema || t.Source != source ||
		!finite(t.Threshold) || t.Threshold < 0.05 || t.Threshold > 0.95 || len(t.Cuts) > 10000 {
		return t, errors.New("invalid or unrelated timeline")
	}
	var segments []SpeechSegment
	if t.Transcript != nil {
		s, err := artifact.ReadJSON[Speech](ctx, store, *t.Transcript, 8<<20)
		if err != nil {
			return t, err
		}
		if err := ValidateSpeech(s, source); err != nil {
			return t, err
		}
		if t.SpeechStatus != "timestamp_overlap_unverified" {
			return t, errors.New("unsupported alignment certification")
		}
		segments = s.Segments
	} else if t.SpeechStatus != "not_run" && t.SpeechStatus != "no_audio" {
		return t, errors.New("invalid speech status")
	}
	for _, cut := range t.Cuts {
		if !finite(cut.Score) || cut.Score < 0 || cut.Score > 1 {
			return t, errors.New("invalid scene score")
		}
	}
	shots, err := AlignShots(source.DurationMS, t.Cuts, segments)
	if err != nil || !reflect.DeepEqual(shots, t.Shots) {
		return t, errors.New("timeline does not match recomputed overlaps")
	}
	return t, nil
}

func AnalyzeFrames(ctx context.Context, store artifact.Store, report Report, timeline artifact.Ref, maxFrames int, vision VisionProvider, ocr OCRProvider) (Analysis, error) {
	out := Analysis{SchemaVersion: analysisSchema, SourceSHA256: report.Source.SHA256, Timeline: timeline, Frames: []FrameAnalysis{}}
	if err := report.Validate(); err != nil {
		return out, err
	}
	if maxFrames < 1 || maxFrames > len(report.Frames) || (vision == nil && ocr == nil) {
		return out, errors.New("explicit frame budget and at least one trusted provider required")
	}
	if _, err := loadTimeline(ctx, store, timeline, report.Source); err != nil {
		return out, err
	}
	if vision != nil {
		out.Vision = vision.Identity()
		if strings.TrimSpace(out.Vision) == "" || len(out.Vision) > 128 {
			return out, errors.New("invalid vision provider identity")
		}
	}
	if ocr != nil {
		out.OCR = ocr.Identity()
		if strings.TrimSpace(out.OCR) == "" || len(out.OCR) > 128 {
			return out, errors.New("invalid OCR provider identity")
		}
	}
	meta, err := evidencepkg.Load(ctx, store, report.MetadataEvidence)
	if err != nil || meta.Source.SHA256 != report.Source.SHA256 {
		return out, errors.New("invalid video metadata evidence")
	}
	proof, err := evidencepkg.NewRecord(evidencepkg.Record{
		Kind: evidencepkg.KindDerivation, Subject: "video_timeline",
		Claim: "Candidate scene boundaries and speech overlap were checked against the source-bound timeline contract.",
		Source: evidencepkg.Source{Kind: evidencepkg.SourceVideo, URI: report.Source.URI, SHA256: report.Source.SHA256,
			Location: evidencepkg.Location{Locator: "normalized media clock", EndMS: report.Source.DurationMS}},
		NormalizedArtifact: &timeline, ParentEvidenceIDs: []string{meta.ID},
		Limitations: []string{"Not independent forced alignment or semantic shot verification."},
	})
	if err != nil {
		return out, err
	}
	out.TimelineProof, err = evidencepkg.Save(ctx, store, proof)
	if err != nil {
		return out, err
	}
	for i := 0; i < maxFrames; i++ {
		index := i * len(report.Frames) / maxFrames
		frame := report.Frames[index]
		parent, err := evidencepkg.Load(ctx, store, frame.Evidence)
		if err != nil || parent.Source.SHA256 != report.Source.SHA256 ||
			parent.NormalizedArtifact == nil || *parent.NormalizedArtifact != frame.Artifact {
			return out, errors.New("invalid parent frame evidence")
		}
		reader, err := store.Open(ctx, frame.Artifact)
		if err != nil {
			return out, err
		}
		raw, err := io.ReadAll(io.LimitReader(reader, maxFrameBytes+1))
		closeErr := reader.Close()
		if err != nil || closeErr != nil || int64(len(raw)) != frame.Artifact.Size || frameHash(raw) != frame.SHA256 {
			return out, errors.New("invalid frame bytes")
		}
		item := FrameAnalysis{Frame: frame.Artifact, TimeMS: frame.TimestampMS, VisionProvider: out.Vision, OCRProvider: out.OCR}
		if vision != nil {
			result, err := vision.Analyze(ctx, raw)
			if err != nil {
				return out, err
			}
			if err := validateVision(result); err != nil {
				return out, err
			}
			item.Vision = &result
		}
		if ocr != nil {
			result, err := ocr.Read(ctx, raw)
			if err != nil || len(result) > 8192 {
				return out, errors.New("OCR failed or exceeded text budget")
			}
			item.OCR = &result
		}
		payload, err := saveMediaJSON(ctx, store, item)
		if err != nil {
			return out, err
		}
		record, err := evidencepkg.NewRecord(evidencepkg.Record{
			Kind: evidencepkg.KindInference, Subject: "video_frame_analysis",
			Claim: "Vision/OCR provider returned a candidate interpretation of the linked visual sample.",
			Source: evidencepkg.Source{Kind: evidencepkg.SourceVideoFrame, URI: report.Source.URI,
				SHA256: report.Source.SHA256, Location: parent.Source.Location},
			NormalizedArtifact: &payload, ParentEvidenceIDs: []string{parent.ID},
			Limitations: []string{"Provider interpretation may be wrong; a sample does not establish the entire shot."},
		})
		if err != nil {
			return out, err
		}
		item.Evidence, err = evidencepkg.Save(ctx, store, record)
		if err != nil {
			return out, err
		}
		out.Frames = append(out.Frames, item)
	}
	return out, nil
}

// AnalysisEvidence validates the attachment against the original frame ledger.
// Domain snapshots can then include these records without promoting inference.
func AnalysisEvidence(ctx context.Context, store artifact.Store, report Report) ([]artifact.Ref, error) {
	if report.Analysis == nil {
		return nil, errors.New("video analysis attachment required")
	}
	a, err := artifact.ReadJSON[Analysis](ctx, store, *report.Analysis, 8<<20)
	if err != nil {
		return nil, err
	}
	if a.SchemaVersion != analysisSchema || a.SourceSHA256 != report.Source.SHA256 ||
		len(a.Frames) == 0 || len(a.Frames) > len(report.Frames) || (a.Vision == "" && a.OCR == "") {
		return nil, errors.New("invalid analysis attachment")
	}
	if _, err := loadTimeline(ctx, store, a.Timeline, report.Source); err != nil {
		return nil, err
	}
	proof, err := evidencepkg.Load(ctx, store, a.TimelineProof)
	if err != nil || proof.Subject != "video_timeline" || proof.Kind != evidencepkg.KindDerivation ||
		proof.Source.SHA256 != a.SourceSHA256 || proof.NormalizedArtifact == nil || *proof.NormalizedArtifact != a.Timeline {
		return nil, errors.New("invalid timeline evidence")
	}
	meta, err := evidencepkg.Load(ctx, store, report.MetadataEvidence)
	if err != nil || !reflect.DeepEqual(proof.ParentEvidenceIDs, []string{meta.ID}) {
		return nil, errors.New("timeline evidence has no matching metadata parent")
	}
	refs := []artifact.Ref{a.TimelineProof}
	last := int64(-1)
	for _, item := range a.Frames {
		if item.TimeMS <= last || item.VisionProvider != a.Vision || item.OCRProvider != a.OCR || (item.Vision != nil) != (a.Vision != "") || (item.OCR != nil) != (a.OCR != "") {
			return nil, errors.New("invalid analysis sample sequence or provider coverage")
		}
		last = item.TimeMS
		if item.Vision != nil {
			if err := validateVision(*item.Vision); err != nil {
				return nil, err
			}
		}
		index := sort.Search(len(report.Frames), func(i int) bool { return report.Frames[i].TimestampMS >= item.TimeMS })
		if index >= len(report.Frames) || report.Frames[index].TimestampMS != item.TimeMS || report.Frames[index].Artifact != item.Frame {
			return nil, errors.New("analysis is detached from its source frame")
		}
		parent, err := evidencepkg.Load(ctx, store, report.Frames[index].Evidence)
		if err != nil {
			return nil, err
		}
		record, err := evidencepkg.Load(ctx, store, item.Evidence)
		if err != nil || record.Kind != evidencepkg.KindInference || record.Subject != "video_frame_analysis" ||
			record.Source.SHA256 != a.SourceSHA256 || record.Source.Location != parent.Source.Location ||
			!reflect.DeepEqual(record.ParentEvidenceIDs, []string{parent.ID}) || record.NormalizedArtifact == nil {
			return nil, errors.New("invalid frame inference provenance")
		}
		payload, err := artifact.ReadJSON[FrameAnalysis](ctx, store, *record.NormalizedArtifact, 64<<10)
		if err != nil {
			return nil, err
		}
		copy := item
		copy.Evidence = artifact.Ref{}
		if !reflect.DeepEqual(copy, payload) {
			return nil, errors.New("analysis differs from its immutable inference payload")
		}
		refs = append(refs, item.Evidence)
	}
	return refs, nil
}

type LayoutFrequency struct {
	Layout string `json:"layout"`
	Count  int    `json:"count"`
}

type Template struct {
	SchemaVersion string            `json:"schema_version"`
	Topic         string            `json:"topic"`
	SourceSHA256  string            `json:"source_sha256"`
	Report        artifact.Ref      `json:"report"`
	Analysis      artifact.Ref      `json:"analysis"`
	Provider      string            `json:"vision_provider"`
	DurationMS    int64             `json:"duration_ms"`
	Samples       int               `json:"samples"`
	Layouts       []LayoutFrequency `json:"layouts"`
	MedianShotMS  int64             `json:"median_candidate_shot_ms"`
	Limitations   []string          `json:"limitations"`
}

func CompileTemplate(ctx context.Context, store artifact.Store, reportRef artifact.Ref, topic string) (Template, error) {
	var out Template
	if strings.TrimSpace(topic) == "" || len(topic) > 256 {
		return out, errors.New("template topic required")
	}
	r, err := artifact.ReadJSON[Report](ctx, store, reportRef, 8<<20)
	if err != nil {
		return out, err
	}
	if err := r.Validate(); err != nil {
		return out, err
	}
	if _, err := AnalysisEvidence(ctx, store, r); err != nil {
		return out, err
	}
	a, err := artifact.ReadJSON[Analysis](ctx, store, *r.Analysis, 8<<20)
	if err != nil {
		return out, err
	}
	t, err := loadTimeline(ctx, store, a.Timeline, r.Source)
	if err != nil {
		return out, err
	}
	if a.Vision == "" || len(a.Frames) < 2 {
		return out, errors.New("template requires at least two visual interpretations")
	}
	counts := map[string]int{}
	for _, frame := range a.Frames {
		counts[frame.Vision.Layout]++
	}
	out = Template{SchemaVersion: "agentfactory.video-template/v1", Topic: topic, SourceSHA256: r.Source.SHA256,
		Report: reportRef, Analysis: *r.Analysis, Provider: a.Vision, DurationMS: r.Source.DurationMS, Samples: len(a.Frames),
		Limitations: []string{"Candidate layout frequencies from sampled frames, not continuous shot semantics.", "Template does not establish narrative or audio fidelity."}}
	for layout, count := range counts {
		out.Layouts = append(out.Layouts, LayoutFrequency{Layout: layout, Count: count})
	}
	sort.Slice(out.Layouts, func(i, j int) bool { return out.Layouts[i].Layout < out.Layouts[j].Layout })
	durations := make([]int64, 0, len(t.Shots))
	for _, shot := range t.Shots {
		durations = append(durations, shot.EndMS-shot.StartMS)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	out.MedianShotMS = durations[len(durations)/2]
	return out, nil
}

type TemplateEvaluation struct {
	Status         string  `json:"status"`
	LayoutDistance float64 `json:"layout_total_variation"`
	ShotRatio      float64 `json:"median_shot_duration_ratio"`
}

func CompareTemplates(baseline, held Template) (TemplateEvaluation, error) {
	out := TemplateEvaluation{Status: "failed"}
	if baseline.SourceSHA256 == held.SourceSHA256 || baseline.Provider != held.Provider ||
		baseline.Samples < 2 || held.Samples < 2 || baseline.MedianShotMS <= 0 || held.MedianShotMS <= 0 {
		return out, errors.New("evaluation requires a distinct source and matching vision provider")
	}
	diff := map[string]float64{}
	for _, f := range baseline.Layouts {
		diff[f.Layout] += float64(f.Count) / float64(baseline.Samples)
	}
	for _, f := range held.Layouts {
		diff[f.Layout] -= float64(f.Count) / float64(held.Samples)
	}
	for _, delta := range diff {
		out.LayoutDistance += math.Abs(delta) / 2
	}
	out.ShotRatio = float64(held.MedianShotMS) / float64(baseline.MedianShotMS)
	if out.LayoutDistance <= 0.25 && out.ShotRatio >= 0.5 && out.ShotRatio <= 2 {
		out.Status = "candidate_structure_match"
	}
	return out, nil
}
