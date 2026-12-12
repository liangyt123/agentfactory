package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Preserve the actual preview media and measured ASR transcript, not merely
// the generator's planned text. A reused transcript requires exact PCM proof.
type roughcutAudioEvidence struct {
	Audio      artifact.Ref              `json:"audio"`
	Input      videoingest.ASRAudioInput `json:"input"`
	Transcript artifact.Ref              `json:"transcript"`
}

func previewRoughcutAudio(ctx context.Context, store artifact.Store, resources productionResources, plan videoingest.RoughCutPlan, approval videoingest.CutApproval) (roughcutAudioEvidence, []videoingest.CutToken, error) {
	var e roughcutAudioEvidence
	original, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return e, nil, err
	}
	dir, err := os.MkdirTemp(resources.OutputRoot, "roughcut-audio-preview-")
	if err != nil {
		return e, nil, err
	}
	path := filepath.Join(dir, "preview.m4a")
	e.Input, err = videoingest.RenderRoughCutAudioPreview(ctx, resources.Source, path, videoingest.FFmpegToolchain{}, plan, approval.IDs)
	if err != nil {
		return e, nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return e, nil, err
	}
	e.Audio, err = store.Put(ctx, f, "audio/mp4")
	if err := errors.Join(err, f.Close()); err != nil || e.Audio.SHA256 != e.Input.MediaSHA256 {
		return e, nil, errors.New("audio preview artifact identity mismatch")
	}
	ref, speech, err := localVideoASR(ctx, store, resources.ASRPython, resources.ASRModel, path, dir, "preview", original.Language, e.Input)
	if err != nil {
		return e, nil, err
	}
	e.Transcript = ref
	tokens, err := videoingest.CutTokens(speech, videoingest.Source{SHA256: e.Input.MediaSHA256, DurationMS: e.Input.DurationMS})
	return e, tokens, err
}

// Re-open and decode the immutable audio artifact; a stored hash alone is
// not proof of equal ASR inputs. Return matched=false on genuine mismatch,
// permitting the existing actual-video ASR path, never on corrupt evidence.
func bindPreviewTranscript(ctx context.Context, store artifact.Store, e roughcutAudioEvidence, video string) (videoingest.Speech, bool, error) {
	var speech videoingest.Speech
	if e.Audio.MediaType != "audio/mp4" || e.Audio.SHA256 != e.Input.MediaSHA256 || e.Audio.Validate() != nil || e.Audio.Size > maxArtifact {
		return speech, false, errors.New("invalid audio preview evidence")
	}
	r, err := store.Open(ctx, e.Audio)
	if err != nil {
		return speech, false, err
	}
	defer r.Close()
	f, err := os.CreateTemp("", "af-preview-*.m4a")
	if err != nil {
		return speech, false, err
	}
	defer os.Remove(f.Name())
	n, err := io.Copy(f, io.LimitReader(r, maxArtifact+1))
	if err := errors.Join(err, f.Close()); err != nil || n != e.Audio.Size {
		return speech, false, errors.New("invalid staged audio preview")
	}
	tools := videoingest.FFmpegToolchain{}
	measured, err := videoingest.MeasureASRAudioInput(ctx, f.Name(), tools)
	if err != nil || measured != e.Input {
		return speech, false, errors.New("audio preview differs from its measured evidence")
	}
	actual, err := videoingest.MeasureASRAudioInput(ctx, video, tools)
	if err != nil {
		return speech, false, err
	}
	if !actual.EqualAudio(measured) {
		return speech, false, nil
	}
	speech, err = artifact.ReadJSON[videoingest.Speech](ctx, store, e.Transcript, maxArtifact)
	if err != nil {
		return speech, false, err
	}
	if _, err := videoingest.CutTokens(speech, videoingest.Source{SHA256: measured.MediaSHA256, DurationMS: measured.DurationMS}); err != nil {
		return speech, false, err
	}
	identity, err := videoingest.RoughCutSource(ctx, video, tools)
	if err != nil || identity.SHA256 != actual.MediaSHA256 || identity.DurationMS != actual.DurationMS {
		return speech, false, errors.New("actual media identity differs from ASR input")
	}
	speech.SourceSHA256 = identity.SHA256
	if _, err := videoingest.CutTokens(speech, identity); err != nil {
		return speech, false, err
	}
	return speech, true, nil
}
