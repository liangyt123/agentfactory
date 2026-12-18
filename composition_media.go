package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type compositionMedia struct {
	SchemaVersion  string       `json:"schema_version"`
	Export         artifact.Ref `json:"export"`
	Directory      string       `json:"relative_directory"`
	VideoSHA256    string       `json:"video_sha256"`
	SubtitleSHA256 string       `json:"subtitle_sha256"`
}

func containedMediaPath(root, relative string) (string, error) {
	if root == "" || filepath.IsAbs(relative) || filepath.Clean(relative) != relative {
		return "", errors.New("invalid local media locator")
	}
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	p, err := filepath.EvalSymlinks(filepath.Join(base, relative))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("media locator escapes operator output root")
	}
	return p, nil
}

func loadCompositionMedia(ctx context.Context, store artifact.Store, root string, ref artifact.Ref) (roughCutExport, string, string, error) {
	var out roughCutExport
	m, err := artifact.ReadJSON[compositionMedia](ctx, store, ref, maxArtifact)
	if err != nil {
		return out, "", "", err
	}
	parts := strings.Split(m.Directory, "/")
	if m.SchemaVersion != "agentfactory.rendered-media/v1" || len(parts) != 2 ||
		!strings.HasPrefix(parts[0], "roughcut-") || parts[1] != "export" ||
		strings.ContainsAny(parts[0], "\\:") {
		return out, "", "", errors.New("invalid rendered media descriptor")
	}
	out, err = artifact.ReadJSON[roughCutExport](ctx, store, m.Export, maxArtifact)
	if err != nil || out.Receipt.VideoSHA256 != m.VideoSHA256 || out.Receipt.SubtitleSHA256 != m.SubtitleSHA256 {
		return out, "", "", errors.New("media descriptor differs from export receipt")
	}
	video, err := containedMediaPath(root, filepath.Join(filepath.FromSlash(m.Directory), "roughcut.mp4"))
	if err != nil {
		return out, "", "", err
	}
	srt, err := containedMediaPath(root, filepath.Join(filepath.FromSlash(m.Directory), "roughcut.srt"))
	if err != nil {
		return out, "", "", err
	}
	source, err := videoingest.RoughCutSource(ctx, video, videoingest.FFmpegToolchain{})
	if err != nil || source.SHA256 != m.VideoSHA256 {
		return out, "", "", errors.New("rendered media hash mismatch")
	}
	return out, video, srt, nil
}

func loadCompositionMediaFromRoots(ctx context.Context, store artifact.Store, roots []string, ref artifact.Ref) (roughCutExport, string, string, string, error) {
	var lastErr error
	for _, root := range roots {
		if root == "" {
			continue
		}
		export, video, subtitles, err := loadCompositionMedia(ctx, store, root, ref)
		if err == nil {
			return export, video, subtitles, root, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no authorized media roots configured")
	}
	return roughCutExport{}, "", "", "", lastErr
}

func resolveCompositionMediaRoot(ctx context.Context, store artifact.Store, roots []string, ref artifact.Ref) (string, error) {
	_, _, _, root, err := loadCompositionMediaFromRoots(ctx, store, roots, ref)
	return root, err
}

func transcribeCompositionMedia(ctx context.Context, store artifact.Store, resources productionResources, ref artifact.Ref) (productionValues, error) {
	export, video, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), ref)
	if err != nil {
		return nil, err
	}
	plan, _, err := loadCutDecisionInputs(ctx, store, export.Plan, export.Approval)
	if err != nil {
		return nil, err
	}
	original, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(resources.OutputRoot, "roughcut-asr-")
	if err != nil {
		return nil, err
	}
	script, dest := filepath.Join(dir, "asr.py"), filepath.Join(dir, "result")
	if err := os.WriteFile(script, roughCutASRScript, 0600); err != nil {
		return nil, err
	}
	device, computeType, err := asrExecutionConfig()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, resources.ASRPython, script, "--source", video, "--model-dir", resources.ASRModel,
		"--language", original.Language, "--device", device, "--compute-type", computeType, "--output", dest)
	logPath := filepath.Join(dir, "asr.log")
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = log, log
	runErr := cmd.Run()
	closeErr := log.Close()
	if runErr != nil || closeErr != nil {
		return nil, fmt.Errorf("offline output ASR failed (device=%s compute_type=%s diagnostics=%s): %w", device, computeType, logPath, errors.Join(runErr, closeErr))
	}
	var speech videoingest.Speech
	if err := decodeCutFile(filepath.Join(dest, "transcript.json"), &speech); err != nil {
		return nil, err
	}
	identity, err := videoingest.RoughCutSource(ctx, video, videoingest.FFmpegToolchain{})
	if err != nil || identity.SHA256 != export.Receipt.VideoSHA256 {
		return nil, errors.New("rendered media changed during ASR")
	}
	if err := videoingest.ValidateSpeech(speech, identity); err != nil {
		return nil, err
	}
	result, err := saveJSON(ctx, store, speech)
	if err != nil {
		return nil, err
	}
	return capabilityOutput("transcript", result)
}

func verifyCompositionMedia(ctx context.Context, store artifact.Store, root, source string, media, transcript artifact.Ref, attemptRef *artifact.Ref) (productionValues, error) {
	export, video, srt, err := loadCompositionMedia(ctx, store, root, media)
	if err != nil {
		return nil, err
	}
	plan, approval, err := loadCutDecisionInputs(ctx, store, export.Plan, export.Approval)
	if err != nil {
		return nil, err
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, transcript, maxArtifact)
	if err != nil {
		return nil, err
	}
	tools := videoingest.FFmpegToolchain{}
	review, err := videoingest.ReviewRoughCutSpeech(ctx, video, srt, tools, plan, approval.IDs, export.Receipt, speech)
	if err != nil {
		return nil, err
	}
	seams, err := videoingest.CheckRoughCutSeams(ctx, video, tools, export.Receipt)
	if err != nil {
		return nil, err
	}
	retention, err := videoingest.VerifyRetainedAudio(ctx, source, video, tools, plan, approval.IDs, export.Receipt)
	if err != nil {
		return nil, err
	}
	scope := "exact_asr_agreement_and_retained_audio"
	textAgrees := review.Status == "retained_text_agrees_with_output_asr"
	passed := retention.Passed && textAgrees
	if speech.Provider == projectionProvider {
		target, err := videoingest.RoughCutSource(ctx, video, tools)
		if err != nil {
			return nil, err
		}
		projected, err := projectedOriginalSpeech(ctx, store, plan, approval, target, nil)
		if err != nil || !sameRecipeJSON(projected, speech) {
			return nil, errors.New("stored roughcut speech is not the EDL projection of the original transcript")
		}
		review.Scope = "projected_original_word_identity_not_independent_asr"
		if textAgrees {
			review.Status = "retained_text_matches_original_projection"
		}
		scope = "original_word_projection_and_verified_audio_retention"
	}
	if attemptRef != nil {
		// The autonomous cycle has independently audited the actual ASR for
		// retakes. Physical retention is not equivalent to spelling agreement.
		// Preserve the text mismatch for later caption/publication review.
		if err := validateActualRetakeAttempt(ctx, store, *attemptRef, export.Approval, media, transcript, video); err != nil {
			return nil, err
		}
		if plan.SourceReview == nil {
			return nil, errors.New("scoped audio acceptance requires original source review")
		}
		if speech.Provider != projectionProvider {
			scope = "reviewed_retakes_and_original_audio_retention_not_caption_accuracy"
		} else {
			scope = "projected_retakes_and_verified_original_audio_retention_not_independent_asr"
		}
		passed = retention.Passed
	}
	for _, seam := range seams {
		passed = passed && seam.Passed
	}
	ref, err := saveJSON(ctx, store, map[string]any{"schema_version": "agentfactory.roughcut-composition-verification/v1",
		"media": media, "transcript": transcript, "speech": review, "seams": seams, "audio_retention": retention, "scope": scope, "caption_review_required": !textAgrees, "actual_retake_attempt": attemptRef, "passed": passed})
	if err != nil {
		return nil, err
	}
	if !passed {
		return nil, errors.New("rendered media failed scoped verification; receipt " + ref.SHA256)
	}
	return capabilityOutput("receipt", ref)
}

func verifyCompositionMediaFromRoots(ctx context.Context, store artifact.Store, roots []string, source string, media, transcript artifact.Ref, attemptRef *artifact.Ref) (productionValues, error) {
	root, err := resolveCompositionMediaRoot(ctx, store, roots, media)
	if err != nil {
		return nil, err
	}
	return verifyCompositionMedia(ctx, store, root, source, media, transcript, attemptRef)
}
