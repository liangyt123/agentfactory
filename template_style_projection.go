package main

import (
	"errors"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
)

// Exact closed editorial observations only. The reference's words, colors
// sampled from its pixels, frame numbers and assets are not used on target.
func projectTemplateStyle(p templateReference) (*templaterules.Style, error) {
	s := new(templaterules.Style)
	circle, full := -1, -1
	if p.Visual != nil {
		for _, f := range p.Visual.Findings {
			text := styleSupportedClauses(f.Observation)
			if f.Status != "reviewed" || len(f.Samples) == 0 || text == "" {
				continue
			}
			i := f.Samples[0]
			if i < 0 || i >= len(p.Visual.Stills) {
				continue
			}
			if circle < 0 && styleHas(text, "circular inset", "圆形口播", "圆窗人物") {
				circle = i
			}
			if full < 0 && styleHas(text, "full-frame presenter", "全屏真人", "全屏口播") {
				full = i
			}
			if s.Palette == nil {
				switch {
				case styleHas(text, "light text on dark", "深底浅字", "深色背景上的白字") || (styleHas(text, "stable dark field", "深色背景") && styleHas(text, "headline and smaller labels", "标题和标签")):
					s.Palette = &templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4", Still: i}
				case styleHas(text, "dark text on light", "浅底深字", "浅色背景上的黑字"):
					s.Palette = &templaterules.Palette{Background: "#F3FAF8", Primary: "#14242D", Body: "#1E3942", Accent: "#005445", Still: i}
				}
			}
			if s.Asset == nil && styleHas(text, "subject footage replaces presenter", "topic footage takes over", "主题素材接管", "话题素材替换真人", "全屏话题素材", "full-frame central mechanism image remains the dominant evidence") {
				s.Asset = &templaterules.AssetRule{Role: "subject-evidence", Trigger: "exact-approved-phrase", Missing: "presenter", Still: i}
			}
		}
	}
	if p.Motion != nil {
		for _, f := range p.Motion.Findings {
			text := strings.ToLower(f.Motion)
			if f.Status != "reviewed" || styleUncertain(text) || f.Sample < 0 || f.Sample >= len(p.Motion.Clips) {
				continue
			}
			if len(p.Motion.Clips[f.Sample].SampleFrames) < 2 {
				continue
			}
			if styleHas(text, "circle", "circular", "圆窗", "圆形") && styleHas(text, "full-screen", "full screen", "full-frame", "全屏") {
				if styleHas(text, "direct cut", "hard cut", "cuts to", "cut to", "硬切", "直接切") {
					s.Continuity = &templaterules.Continuity{Role: "same-presenter-circle", Mode: "cut", Origin: "reference-observation", Motion: f.Sample}
				} else if styleHas(text, "expand", "shrinks", "shrinking", "放大", "缩小", "展开") {
					// Bounded target recipe, not a measurement between reference samples.
					s.Continuity = &templaterules.Continuity{Role: "same-presenter-circle", Mode: "eased", Origin: "reference-observation", Frames: 6, Motion: f.Sample}
				}
				if s.Continuity != nil {
					break
				}
			}
		}
	}
	if s.Continuity == nil && circle >= 0 && full >= 0 && circle != full {
		s.Continuity = &templaterules.Continuity{Role: "same-presenter-circle", Mode: "cut", Origin: "safe-default", Motion: -1, Stills: []int{min(circle, full), max(circle, full)}}
	}
	if s.Asset == nil && s.Palette == nil && s.Continuity == nil {
		return nil, errors.New("style opt-in needs reviewed evidence for at least one executable mechanism")
	}
	return s, nil
}
func styleHas(s string, xs ...string) bool {
	for _, x := range xs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// Negation unrelated to a neighboring background or composition clause
// must not invalidate that separately observed role. Proposals/uncertainty
// never become evidence simply because they include a recognized phrase.
func styleSupportedClauses(raw string) string {
	parts := strings.FieldsFunc(strings.ToLower(raw), func(c rune) bool { return c == '.' || c == ';' || c == '。' || c == '；' || c == '!' || c == '？' })
	var supported []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" && !styleUncertain(p) {
			supported = append(supported, p)
		}
	}
	return strings.Join(supported, " | ")
}
func styleUncertain(s string) bool {
	return strings.HasPrefix(s, "no ") || styleHas(s, "not ", " no ", "without ", "unclear", "uncertain", "might ", "could ", "没有", "不是", "不确定", "可能")
}

func styleHandoffOverride(s *templaterules.Style) error {
	if s == nil || s.Continuity == nil {
		return errors.New("motion override requires reference evidence of full and circular presenter states")
	}
	c := s.Continuity
	c.Mode, c.Origin, c.Frames = "eased", "editorial-override", 6
	return nil
}
