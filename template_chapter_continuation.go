package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type nativeChapterContinuation struct {
	Schema           string                   `json:"schema"`
	SourceSHA        string                   `json:"source_sha256"`
	TargetSHA        string                   `json:"target_sha256"`
	RuleSHA          string                   `json:"rule_sha256"`
	ReferenceSHA     string                   `json:"reference_sha256"`
	Paper            []nativeChapterUpper     `json:"upper_evidence"`
	PaperRelease     narrativePresentationCue `json:"paper_release"`
	PaperWitnesses   []openingStyleWitness    `json:"paper_witnesses"`
	Closing          nativeClosingApproval    `json:"closing"`
	ClosingWitnesses []openingStyleWitness    `json:"closing_witnesses"`
	Display          []chapterDisplayApproval `json:"display_captions,omitempty"`
}
type nativeClosingApproval struct {
	Entry      narrativePresentationCue `json:"entry"`
	Release    narrativePresentationCue `json:"release"`
	Asset      string                   `json:"asset"`
	FadeFrames int64                    `json:"fade_frames"`
}

// The editor certifies the witness semantics. Re-extraction authenticates the
// stills and ordering, but is not an automatic visual recognizer.
func verifyChapterWitnesses(ctx context.Context, reference string, set []openingStyleWitness, maxSpan int) error {
	if len(set) != 3 || set[0].Frame < 0 || set[2].Frame > 54000 || set[2].Frame-set[0].Frame > maxSpan {
		return errors.New("chapter needs three exact, bounded reference witnesses")
	}
	seen := map[string]bool{}
	for i, w := range set {
		if (i > 0 && w.Frame <= set[i-1].Frame) || seen[w.SHA] {
			return errors.New("chapter reference witnesses must be distinct and ordered")
		}
		b, err := measureChapterReferenceStill(ctx, reference, w.Frame)
		if err != nil || len(b) == 0 || len(b) > 4<<20 || digest(b) != w.SHA {
			return errors.New("chapter reference still does not match approved witness")
		}
		seen[w.SHA] = true
	}
	return nil
}
func bindNativeChapterImage(ctx context.Context, store *artifact.Filesystem, t narrativeTarget, entry nativeChapterUpper, start, end int64) (videoingest.ChapterEvidenceImage, error) {
	for _, a := range t.Assets {
		if a.ID != entry.Asset || a.Cue != entry.Cue.Cue || a.Usage != "approved-target-asset" {
			continue
		}
		if a.Active == nil || a.Active.From > start || a.Active.Until < end || end <= start {
			return videoingest.ChapterEvidenceImage{}, errors.New("chapter evidence lifetime does not cover exact visual slot")
		}
		b, e := readProductionBlob(ctx, store, narrativeArtifact(a.Evidence), 24<<20)
		if e != nil {
			return videoingest.ChapterEvidenceImage{}, e
		}
		return videoingest.ChapterEvidenceImage{Start: start, End: end, SHA256: a.Evidence.SHA256, Image: b}, nil
	}
	return videoingest.ChapterEvidenceImage{}, errors.New("chapter evidence is not authorized for this exact cue")
}
func runNativeChapterContinuation(w io.Writer, source, out, target, approval, reference, db, rule, cas, exe, entry string) error {
	var a nativeChapterContinuation
	if err := readNarrativeFile(approval, 16<<10, &a); err != nil {
		return err
	}
	var t narrativeTarget
	if err := readNarrativeFile(target, 2<<20, &t); err != nil {
		return err
	}
	h, err := narrativeTargetDigest(t)
	if err != nil || verifyNarrativeTarget(t) != nil || h != a.TargetSHA || t.Frames > 1050 || a.Schema != "agentfactory.approved-native-chapter-continuation/v1" || len(a.Paper) < 2 || len(a.Paper) > 4 {
		return errors.New("invalid exact bounded chapter continuation approval")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		return err
	}
	_, e, err := resolveTemplateRuleProduction(ctx, store, db, rule)
	if err != nil || e.Selection.Digest != a.RuleSHA || e.Selection.TemplateSHA256 != a.ReferenceSHA {
		return errors.New("chapter continuation rule or reference differs")
	}
	tools := videoingest.FFmpegToolchain{}
	ref, err := videoingest.RoughCutSource(ctx, reference, tools)
	if err != nil || ref.SHA256 != a.ReferenceSHA {
		return errors.New("chapter continuation reference changed")
	}
	if err = verifyChapterWitnesses(ctx, reference, a.PaperWitnesses, 420); err != nil {
		return err
	}
	if err = verifyChapterWitnesses(ctx, reference, a.ClosingWitnesses, 24); err != nil {
		return err
	}
	id, frames, err := videoingest.InspectEditingSource(ctx, source, tools)
	if err != nil || id.SHA256 != a.SourceSHA || frames != t.Frames {
		return errors.New("chapter continuation source clock changed")
	}
	starts := make([]int64, len(a.Paper)+1)
	for i, p := range a.Paper {
		starts[i], err = nativeChapterCue(t, p.Cue)
		if err != nil {
			return err
		}
	}
	starts[len(a.Paper)], err = nativeChapterCue(t, a.PaperRelease)
	if err != nil {
		return err
	}
	split := &videoingest.ChapterUpperSplit{Paper: true}
	for i, p := range a.Paper {
		image, e := bindNativeChapterImage(ctx, store, t, p, starts[i], starts[i+1])
		if e != nil {
			return e
		}
		split.Evidence = append(split.Evidence, image)
	}
	from, err := nativeChapterCue(t, a.Closing.Entry)
	if err != nil {
		return err
	}
	to, err := nativeChapterCue(t, a.Closing.Release)
	if err != nil {
		return err
	}
	if a.Closing.FadeFrames < 6 || a.Closing.FadeFrames > 24 {
		return errors.New("chapter closing fade out of range")
	}
	to += a.Closing.FadeFrames // Spoken release marks onset, never pre-reveal the presenter.
	image, err := bindNativeChapterImage(ctx, store, t, nativeChapterUpper{Cue: a.Closing.Entry, Asset: a.Closing.Asset}, from, to)
	if err != nil {
		return err
	}
	for _, prior := range split.Evidence {
		if prior.SHA256 == image.SHA256 {
			return errors.New("closing cannot reuse unrelated paper witness image")
		}
	}
	caps, err := chapterDisplayCaptions(t, a.Display)
	if err != nil {
		return err
	}
	p := videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: id.SHA256, SourceDurationMS: id.DurationMS, Frames: frames, FPS: 30, Width: 720, Height: 1280, Layout: "full", Captions: caps,
		ChapterPreview: &videoingest.ChapterPreview{Sections: []videoingest.ChapterSection{{Split: split}, {Closing: &videoingest.ChapterClosingDissolve{Asset: image, FadeFrames: a.Closing.FadeFrames}}}}}
	r, err := videoingest.RenderHyperFrames(ctx, videoingest.HyperFrames{Executable: exe, Entry: entry}, tools, p, source, out)
	if err != nil {
		return err
	}
	result := map[string]any{"scope": "approved synthetic chapter preview; still provenance checked, not automatic reference replication", "approval": a, "native_render": r}
	if err = writeLocalVideoJSON(filepath.Join(out, "chapter-continuation-evidence.json"), result); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(result)
}

func measureChapterReferenceStill(ctx context.Context, reference string, frame int) ([]byte, error) {
	if frame < 0 || frame > 54000 {
		return nil, errors.New("reference frame outside local extraction bound")
	}
	start := float64(frame)/30 - 0.002
	if start < 0 {
		start = 0
	}
	return exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-nostdin", "-protocol_whitelist", "file,pipe", "-ss", fmt.Sprintf("%.9f", start), "-i", reference, "-map", "0:v:0", "-vf", "scale=360:640", "-frames:v", "1", "-threads", "1", "-c:v", "png", "-f", "image2pipe", "pipe:1").Output()
}
