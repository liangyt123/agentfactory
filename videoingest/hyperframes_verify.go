package videoingest

import (
	"context"
	"errors"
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
