package videoingest

import (
	"errors"
	"strings"
	"unicode"
)

// CaptionMaxRunes is the current editing renderer caption limit.
const CaptionMaxRunes = 28

// ApplyCaptionText preserves the ASR timeline. Caption wording, including
// numeric corrections, is determined by the source-bound editorial decision.
// This does not edit speech; callers must retain that decision as evidence.
func ApplyCaptionText(p EditingPlan, corrected []string) (EditingPlan, error) {
	if len(corrected) != len(p.Captions) || p.SceneProgram != nil || len(p.Assets) != 0 {
		return p, errors.New("caption revisions must precede assets and scene planning")
	}
	p.Captions = append([]EditingCaption{}, p.Captions...)
	for i, text := range corrected {
		p.Captions[i].Text = text
	}
	if err := deriveEditingCards(&p); err != nil {
		return p, err
	}
	return p, p.Validate()
}

func CaptionNumbersPreserved(before, after string) bool {
	return numericSpeech(before) == numericSpeech(after)
}

func numericSpeech(text string) string {
	var b strings.Builder
	for _, r := range text {
		if unicode.IsDigit(r) || strings.ContainsRune("零〇一二三四五六七八九十百千万亿两点.%％", r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
