package videoingest

import (
	"context"
	"errors"
	"math"
)

// Re-transcribe the actual final MP4 and compare it with the actual clean
// presenter transcript. Agreement does not establish visual quality or
// independent factual accuracy of the original narration.
func ReviewPresentationSpeech(ctx context.Context, clean, final string, tools FFmpegToolchain, receipt HyperFramesReceipt, expected, observed Speech) (RoughCutSpeechReview, error) {
	var out RoughCutSpeechReview
	a, err := RoughCutSource(ctx, clean, tools)
	if err != nil || a.SHA256 != receipt.SourceSHA256 {
		return out, errors.New("clean media differs from presentation receipt")
	}
	b, err := RoughCutSource(ctx, final, tools)
	if err != nil || b.SHA256 != receipt.VideoSHA256 || receipt.Status != "rendered_structural_checks_passed" {
		return out, errors.New("final media differs from presentation receipt")
	}
	tokens, err := CutTokens(expected, a)
	if err != nil {
		return out, err
	}
	if _, err := CutTokens(observed, b); err != nil {
		return out, err
	}
	if expected.Provider != observed.Provider || expected.Model != observed.Model {
		return out, errors.New("ASR provider or model changed across presentation verification")
	}
	return compareRetainedSpeech(RoughCutPlan{Tokens: tokens}, RoughCutEDL{}, observed), nil
}

const ExactNarrationStatus = "approved_transcript_bound_by_identical_audio"

type ExactNarrationReview struct {
	Status    string           `json:"status"`
	SourceSHA string           `json:"source_sha256"`
	VideoSHA  string           `json:"video_sha256"`
	Proof     NarrationReceipt `json:"exact_narration"`
}

func ReviewExactPresentationNarration(ctx context.Context, clean, final string, tools FFmpegToolchain, r HyperFramesReceipt, expected Speech, frames int64) (ExactNarrationReview, error) {
	var out ExactNarrationReview
	if r.Status != "rendered_structural_checks_passed" || r.Narration == nil || r.Narration.Mode != "exact_aac_copy" || frames <= 0 || r.VideoFrames != frames {
		return out, errors.New("final audio requires an exact original copy and bound frame count")
	}
	source, err := RoughCutSource(ctx, clean, tools)
	if err != nil || source.SHA256 != r.SourceSHA256 || ValidateSpeech(expected, source) != nil {
		return out, errors.New("speech is not verified for this clean source")
	}
	actual, n, err := InspectEditingSource(ctx, final, tools)
	if err != nil || actual.SHA256 != r.VideoSHA256 || n != frames {
		return out, errors.New("final render identity or duration differs")
	}
	v, a, err := mediaTimings(ctx, final, tools)
	if err != nil {
		return out, err
	}
	vs, ve := parseSeconds(v.Duration)
	as, ae := parseSeconds(a.Duration)
	if !ve || !ae || int64(math.Round(vs*1000)) != r.VideoMS || int64(math.Round(as*1000)) != r.AudioMS {
		return out, errors.New("final timed tracks differ from receipt")
	}
	selector := "a"
	if r.Music != nil {
		if !r.Music.Validate(actual.SHA256, frames) || !sameNarrationReceipt(r.Narration, r.Music.Narration) {
			return out, errors.New("missing or stale approved music measurement")
		}
		if err = inspectMixedAudio(ctx, tools, final, r.Music.Samples); err != nil {
			return out, err
		}
		selector = "a:1"
	}
	proof, err := verifyCopiedNarrationAt(ctx, tools, clean, final, selector)
	if err != nil {
		return out, err
	}
	if proof != *r.Narration {
		return out, errors.New("render receipt differs from independent exact narration replay")
	}
	return ExactNarrationReview{Status: ExactNarrationStatus, SourceSHA: source.SHA256, VideoSHA: actual.SHA256, Proof: proof}, nil
}
