package main

import (
	"context"
	"errors"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"strings"
	"unicode/utf8"
)

// This receipt explicitly authorizes a bounded synthetic demo, not a promoted rule.
type nativeChapterApproval struct {
	Schema  string                   `json:"schema"`
	Card    nativeDataCardApproval   `json:"card"`
	Split   []nativeChapterUpper     `json:"upper_evidence"`
	Release narrativePresentationCue `json:"release"`
	Display []chapterDisplayApproval `json:"display_captions,omitempty"`
}
type nativeChapterUpper struct {
	Cue   narrativePresentationCue `json:"cue"`
	Asset string                   `json:"asset"`
}

func nativeChapterCue(t narrativeTarget, c narrativePresentationCue) (int64, error) {
	if c.Cue < 0 || c.Cue >= len(t.Cues) || c.Quote != t.Cues[c.Cue].Text {
		return 0, errors.New("chapter cue is not verbatim in this target")
	}
	a, _, ok := autoWordIDs(t, c.Cue, c.Quote)
	if !ok {
		return 0, errors.New("chapter cue has no exact clock")
	}
	return t.Words[a].At, nil
}
func bindNativeChapter(ctx context.Context, store *artifact.Filesystem, native videoingest.EditingPlan, t narrativeTarget, opening openingNativeApproval, a nativeChapterApproval, reference, db, rule string) (*videoingest.ChapterPreview, error) {
	if a.Schema != "agentfactory.approved-native-chapter-preview/v1" || a.Card.Schema != "agentfactory.approved-native-data-card-preview/v1" ||
		a.Card.Family != "fullscreen_dark_then_lit_data_card" || a.Card.TargetSHA != opening.TargetSHA || a.Card.SourceSHA != opening.SourceSHA || a.Card.RuleSHA != opening.RuleSHA ||
		native.OpeningBackdrop == nil || reference == "" || len(a.Split) < 2 || len(a.Split) > 4 || len(a.Card.Witnesses) != 4 {
		return nil, errors.New("chapter approval must bind the same source, target, rule and bounded evidence")
	}
	_, resolved, err := resolveTemplateRuleProduction(ctx, store, db, rule)
	if err != nil || resolved.Selection.Digest != a.Card.RuleSHA || resolved.Selection.TemplateSHA256 != a.Card.TemplateSHA {
		return nil, errors.New("chapter card belongs to another reference or rule")
	}
	ref, err := videoingest.RoughCutSource(ctx, reference, videoingest.FFmpegToolchain{})
	if err != nil || ref.SHA256 != a.Card.TemplateSHA {
		return nil, errors.New("chapter reference changed")
	}
	if err := verifyNativeCardWitnesses(ctx, reference, a.Card.Witnesses); err != nil {
		return nil, err
	}
	cardStart, err := nativeChapterCue(t, a.Card.Cue)
	if err != nil {
		return nil, err
	}
	starts := make([]int64, len(a.Split)+1)
	for i, e := range a.Split {
		starts[i], err = nativeChapterCue(t, e.Cue)
		if err != nil {
			return nil, err
		}
	}
	starts[len(a.Split)], err = nativeChapterCue(t, a.Release)
	if err != nil {
		return nil, err
	}
	split := &videoingest.ChapterUpperSplit{}
	for i, e := range a.Split {
		count := 0
		for _, asset := range t.Assets {
			if asset.ID != e.Asset || asset.Usage != "approved-target-asset" || asset.Cue != e.Cue.Cue {
				continue
			}
			if asset.Active == nil || asset.Active.From > starts[i] || asset.Active.Until < starts[i+1] {
				return nil, errors.New("chapter upper image authorization expires within its slot")
			}
			if asset.Evidence.SHA256 == native.OpeningBackdrop.ImageSHA256 {
				return nil, errors.New("chapter upper proof may not recycle opening image")
			}
			px, err := readProductionBlob(ctx, store, narrativeArtifact(asset.Evidence), 24<<20)
			if err != nil {
				return nil, err
			}
			split.Evidence = append(split.Evidence, videoingest.ChapterEvidenceImage{Start: starts[i], End: starts[i+1], SHA256: asset.Evidence.SHA256, Image: px})
			count++
		}
		if count != 1 {
			return nil, errors.New("chapter upper asset not uniquely approved for this exact cue")
		}
	}
	return &videoingest.ChapterPreview{Sections: []videoingest.ChapterSection{{Opening: native.OpeningBackdrop}, {Card: &videoingest.DataCardPreview{Start: cardStart, End: starts[0]}}, {Split: split}}}, nil
}

type chapterDisplayApproval struct {
	Cue   narrativePresentationCue     `json:"cue"`
	Parts []videoingest.EditingCaption `json:"parts"`
}

func chapterDisplayCaptions(t narrativeTarget, displays []chapterDisplayApproval) ([]videoingest.EditingCaption, error) {
	approved := make(map[int][]videoingest.EditingCaption, len(displays))
	for _, d := range displays {
		if _, err := nativeChapterCue(t, d.Cue); err != nil {
			return nil, err
		}
		q := t.Cues[d.Cue.Cue]
		if len(d.Parts) < 2 || len(d.Parts) > 4 || approved[d.Cue.Cue] != nil || utf8.RuneCountInString(q.Text) <= videoingest.CaptionMaxRunes {
			return nil, errors.New("chapter display override must split one overlong cue exactly once")
		}
		last := q.StartFrame
		var text strings.Builder
		for i, p := range d.Parts {
			if (i == 0 && p.StartFrame != q.StartFrame) || p.StartFrame < last || p.EndFrame <= p.StartFrame || p.EndFrame > q.EndFrame ||
				strings.TrimSpace(p.Text) == "" || strings.ContainsAny(p.Text, "\r\n") || utf8.RuneCountInString(p.Text) > videoingest.CaptionMaxRunes {
				return nil, errors.New("chapter display split timing or text is unsafe")
			}
			last = p.EndFrame
			text.WriteString(p.Text)
		}
		if last != q.EndFrame || text.String() != q.Text {
			return nil, errors.New("chapter display split cannot alter approved words or outer cue clock")
		}
		approved[d.Cue.Cue] = d.Parts
	}
	result := make([]videoingest.EditingCaption, 0, len(t.Cues)+len(displays))
	for i, q := range t.Cues {
		if x := approved[i]; x != nil {
			result = append(result, x...)
		} else {
			result = append(result, q)
		}
	}
	return result, nil
}
