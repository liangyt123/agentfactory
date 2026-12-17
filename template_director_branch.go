package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
)

const sourceBranchPolicy = "source-ordered-pair/v2"

var pairOverview = regexp.MustCompile(`两[类种组][\p{Han}]{0,6}`)
var firstBranch = regexp.MustCompile(`^(?:第一类是|第一种是|第一组是|一类是|一种是|一组是|第一是|一是)(.+)$`)
var secondBranch = regexp.MustCompile(`^(?:第二类是|第二种是|第二组是|另一类是|另一种是|第二是|二是)(.+)$`)

// A continuation is eligible only after an explicitly open exemplifying
// construction. The noun must directly precede a supported predicate in
// the next cue. Do not infer a group from the examples themselves.
var openBranchExample = regexp.MustCompile(`^像.+这样的$`)
var branchContinuation = regexp.MustCompile(`^([\p{Han}]{2,8}?)(?:享受|享有|受益于|获得|负责|属于|面临|主要|通常|则|，|、)`)

type branchEpisode struct {
	Overview, B, B2 directorWindow
}
type reservedStoryboardShot struct {
	Scene videoingest.Scene
	Carry []videoingest.StoryboardCarry
}

func cleanBranchQuote(match []string) string {
	if len(match) != 2 {
		return ""
	}
	text := strings.TrimRight(strings.TrimSpace(match[1]), "。！")
	if i := strings.LastIndex(text, "这样的"); i >= 0 && strings.HasPrefix(text, "像") {
		text = text[i+len("这样的"):]
	}
	if n := utf8.RuneCountInString(text); n < 2 || n > 13 || strings.ContainsAny(text, "，,。！？?;；:：") || directorUncertainty.MatchString(text) {
		return ""
	}
	return text
}

func (c directorClock) orderedPairs() []branchEpisode {
	out := []branchEpisode{}
	for i := 0; i+2 < len(c.Cues); i++ {
		before, one := c.Cues[i], c.Cues[i+1]
		title := pairOverview.FindString(before.Text)
		if title == "" || directorUncertainty.MatchString(before.Text) {
			continue
		}
		firstMatch := firstBranch.FindStringSubmatch(one.Text)
		first, firstCue := cleanBranchQuote(firstMatch), i+1
		if first == "" && len(firstMatch) == 2 && openBranchExample.MatchString(firstMatch[1]) {
			continuation := c.Cues[i+2]
			if continuation.StartFrame >= one.EndFrame && continuation.StartFrame-one.EndFrame <= 15 &&
				!strings.ContainsAny(continuation.Text, "。！？!?；;") {
				first = cleanBranchQuote(branchContinuation.FindStringSubmatch(continuation.Text))
				firstCue = i + 2
			}
		}
		if first == "" {
			continue
		}
		a, okA := c.window(i, title, before.StartFrame, before.EndFrame)
		if !okA {
			// Display only the approved prefix whose original onset is
			// independently found. Never borrow timing for a corrected suffix.
			rs := []rune(title)
			a, okA = c.window(i, string(rs[:2]), before.StartFrame, before.EndFrame)
		}
		firstSource := c.Cues[firstCue]
		b, okB := c.window(firstCue, first, firstSource.StartFrame, firstSource.EndFrame)
		if !okA || !okB {
			continue
		}
		for j := firstCue + 1; j <= i+3 && j < len(c.Cues); j++ {
			two := c.Cues[j]
			second := cleanBranchQuote(secondBranch.FindStringSubmatch(two.Text))
			if second == "" || second == first || two.EndFrame-before.StartFrame > 420 {
				continue
			}
			if j > i+2 && c.Cues[i+2].EndFrame-c.Cues[i+2].StartFrame > 120 {
				continue
			}
			if one.StartFrame-before.EndFrame > 30 || two.StartFrame-c.Cues[j-1].EndFrame > 30 {
				continue
			}
			d, okD := c.window(j, second, two.StartFrame, two.EndFrame)
			if !okD || !(a.First < b.First && b.First < d.First) || two.EndFrame-before.EndFrame > 300 {
				continue
			}
			out = append(out, branchEpisode{a, b, d})
			i = j
			break
		}
	}
	return out
}

func (c directorClock) branchProjection(s sceneSlot, e branchEpisode) (reservedStoryboardShot, bool) {
	end := min(s.EndFrame, e.B2.Until)
	start := max(s.StartFrame, e.Overview.First)
	if end-start < 18 {
		return reservedStoryboardShot{}, false
	}
	v := reservedStoryboardShot{Scene: videoingest.Scene{StartFrame: s.StartFrame, EndFrame: s.EndFrame, Presenter: videoingest.SceneBox{W: 720, H: 1280}, Background: "#101722"}}
	fill := func(box videoingest.SceneBox, color string, at, z int64) {
		if z > at {
			v.Scene.Layers = append(v.Scene.Layers, videoingest.SceneLayer{Kind: "shape", Delay: int(at - s.StartFrame), End: int(z - s.StartFrame), Box: box, Color: color})
		}
	}
	// Keep the presenter centered and captions unobstructed.
	panel := videoingest.SceneBox{X: 56, Y: 160, W: 608, H: 300, Radius: 24}
	titleBox := videoingest.SceneBox{X: 76, Y: 172, W: 568, H: 56}
	rowTop, rowStep, rowHeight, textInset, textHeight := 237, 94, 80, 11, 58
	fill(panel, "#F6F8F8", start, end)
	v.Scene.Layers = append(v.Scene.Layers, videoingest.SceneLayer{Kind: "text", Box: titleBox, Color: "#153137", Text: e.Overview.Text, Delay: int(start - s.StartFrame), End: int(end - s.StartFrame)})
	v.Carry = append(v.Carry, videoingest.StoryboardCarry{Cue: e.Overview.Cue, Start: start, End: end, Text: e.Overview.Text})
	for i, w := range []directorWindow{e.B, e.B2} {
		y := rowTop + i*rowStep
		row := videoingest.SceneBox{X: panel.X + 24, Y: y, W: panel.W - 48, H: rowHeight, Radius: 14}

		at := max(start, w.First)
		fill(row, "#DDE6E6", start, min(at, end))
		if end-at < directorLabelHold {
			fill(row, "#DDE6E6", at, end)
			continue
		}
		// Preserve both approved labels in the same anchor/layout. On branch 2,
		// only the current highlight changes; already spoken branch 1 stays.
		stillActiveTo := end
		if i == 0 {
			stillActiveTo = min(end, e.B2.First)
		}
		fill(row, "#C6EEE5", at, stillActiveTo)
		fill(row, "#DDE6E6", max(at, stillActiveTo), end)
		v.Scene.Layers = append(v.Scene.Layers, videoingest.SceneLayer{Kind: "text", Box: videoingest.SceneBox{X: row.X + 26, Y: y + textInset, W: row.W - 52, H: textHeight}, Color: "#153137", Text: w.Text, Delay: int(at - s.StartFrame), End: int(end - s.StartFrame)})
		v.Carry = append(v.Carry, videoingest.StoryboardCarry{Cue: w.Cue, Start: at, End: end, Text: w.Text})
	}
	return v, true
}

func (c directorClock) storyboard(policy string, slots []sceneSlot) map[int]reservedStoryboardShot {
	return c.storyboardWithRequired(policy, slots, nil)
}

func (c directorClock) storyboardWithRequired(policy string, slots []sceneSlot, required map[int]reservedStoryboardShot) map[int]reservedStoryboardShot {
	shots := map[int]reservedStoryboardShot{}
	for i, shot := range required {
		shots[i] = shot
	}
	for i, s := range slots {
		if _, taken := shots[i]; taken {
			continue
		}
		if m, ok := c.measuredShot(s); ok {
			shots[i] = reservedStoryboardShot{Scene: m}
		}
	}
	if policy != sourceBranchPolicy {
		return shots
	}
	for _, e := range c.orderedPairs() {
		// An inferred sequence is optional as a whole. Do not splice half
		// of it around a required exhibit, or leave behind its carried labels.
		overlap := false
		for i := range required {
			if slots[i].StartFrame < e.B2.Until && slots[i].EndFrame > e.Overview.First {
				overlap = true
				break
			}
		}
		if overlap {
			continue
		}
		for i, s := range slots {
			if _, taken := shots[i]; taken || s.StartFrame >= e.B2.Until || s.EndFrame <= e.Overview.First {
				continue
			}
			if m, ok := c.branchProjection(s, e); ok {
				shots[i] = m
			}
		}
	}
	return shots
}
