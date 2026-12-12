package videoingest

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
)

type RoughCutSpeechReview struct {
	SchemaVersion   string `json:"schema_version"`
	Status          string `json:"status"`
	Scope           string `json:"scope"`
	ExpectedRunes   int    `json:"expected_runes"`
	ObservedRunes   int    `json:"observed_runes"`
	FirstDifference int    `json:"first_difference_rune"`
	ExpectedExcerpt string `json:"expected_excerpt,omitempty"`
	ObservedExcerpt string `json:"observed_excerpt,omitempty"`
	ASRProvider     string `json:"asr_provider"`
	ASRModel        string `json:"asr_model"`
}

func compareRetainedSpeech(plan RoughCutPlan, edl RoughCutEDL, s Speech) RoughCutSpeechReview {
	out := RoughCutSpeechReview{SchemaVersion: "agentfactory.roughcut-speech-review/v1",
		Status: "transcript_mismatch", Scope: "normalized_asr_text_agreement_only",
		FirstDifference: -1, ASRProvider: s.Provider, ASRModel: s.Model}
	deleted := make(map[int]bool, len(edl.DeletedWords))
	for _, i := range edl.DeletedWords {
		deleted[i] = true
	}
	var expected, observed strings.Builder
	for i, token := range plan.Tokens {
		if !deleted[i] {
			expected.WriteString(token.Text)
		}
	}
	for _, segment := range s.Segments {
		observed.WriteString(segment.Text)
	}
	a, b := []rune(normalizedSpeech(expected.String())), []rune(normalizedSpeech(observed.String()))
	out.ExpectedRunes, out.ObservedRunes = len(a), len(b)
	if len(a) > 0 && string(a) == string(b) {
		out.Status = "retained_text_agrees_with_output_asr"
		return out
	}
	i := 0
	for i < min(len(a), len(b)) && a[i] == b[i] {
		i++
	}
	out.FirstDifference = i
	out.ExpectedExcerpt = string(a[max(0, i-12):min(len(a), i+24)])
	out.ObservedExcerpt = string(b[max(0, i-12):min(len(b), i+24)])
	return out
}

// Verify the rendered file, subtitle and EDL identity before comparing a
// separately generated ASR transcript. Agreement is not semantic proof.
func ReviewRoughCutSpeech(ctx context.Context, video, subtitle string, tools FFmpegToolchain, plan RoughCutPlan, ids []string, receipt RoughCutReceipt, s Speech) (RoughCutSpeechReview, error) {
	var out RoughCutSpeechReview
	edl, err := BuildRoughCutEDL(plan, ids)
	if err != nil || !reflect.DeepEqual(edl, receipt.EDL) ||
		receipt.SchemaVersion != "agentfactory.roughcut-receipt/v1" ||
		receipt.Status != "structural_checks_passed_not_semantically_verified" {
		return out, errors.New("invalid or mismatched render receipt")
	}
	source, err := RoughCutSource(ctx, video, tools)
	if err != nil || source.SHA256 != receipt.VideoSHA256 || source.SHA256 == plan.Source.SHA256 {
		return out, errors.New("output video differs from the receipt")
	}
	if err := ValidateSpeech(s, source); err != nil {
		return out, err
	}
	if _, err := CutTokens(s, source); err != nil {
		return out, err
	}
	subHash, _, err := hashSource(subtitle, 8<<20)
	if err != nil || subHash != receipt.SubtitleSHA256 {
		return out, errors.New("output subtitle differs from the receipt")
	}
	raw, err := os.ReadFile(subtitle)
	if err != nil {
		return out, err
	}
	expected, err := RoughCutSubtitles(plan, edl)
	if err != nil || string(raw) != expected {
		return out, errors.New("subtitle does not match retained source tokens and timeline")
	}
	out = compareRetainedSpeech(plan, edl, s)
	after, err := RoughCutSource(ctx, video, tools)
	if err != nil || after != source {
		return RoughCutSpeechReview{}, errors.New("output video changed during verification")
	}
	return out, nil
}
