package videoingest

import (
	"errors"
	"strings"
	"unicode"
)

// CaptionMaxRunes is the current editing renderer caption limit.
const CaptionMaxRunes = 28

// ApplyCaptionText preserves the ASR timeline and every spoken number token.
// This does not edit speech; callers must retain source-bound review evidence.
func ApplyCaptionText(p EditingPlan, corrected []string) (EditingPlan, error) {
	if len(corrected) != len(p.Captions) || p.SceneProgram != nil || len(p.Assets) != 0 {
		return p, errors.New("caption revisions must precede assets and scene planning")
	}
	p.Captions = append([]EditingCaption{}, p.Captions...)
	for i, text := range corrected {
		old := p.Captions[i].Text
		if numericSpeech(old) != numericSpeech(text) {
			return p, errors.New("caption revision changes numeric tokens")
		}
		p.Captions[i].Text = text
	}
	if err := deriveEditingCards(&p); err != nil {
		return p, err
	}
	return p, p.Validate()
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
