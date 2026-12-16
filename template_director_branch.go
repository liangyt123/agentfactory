package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
)

const sourceBranchPolicy = "source-ordered-pair/v1"

var pairOverview = regexp.MustCompile(`两[类种组][\p{Han}]{0,6}`)
var firstBranch = regexp.MustCompile(`^(?:第一类是|第一种是|第一组是|一类是|一种是|一组是|第一是|一是)(.+)$`)
var secondBranch = regexp.MustCompile(`^(?:第二类是|第二种是|第二组是|另一类是|另一种是|第二是|二是)(.+)$`)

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
		first := cleanBranchQuote(firstBranch.FindStringSubmatch(one.Text))
		if title == "" || first == "" || directorUncertainty.MatchString(before.Text) {
			continue
		}
		for j := i + 2; j <= i+3 && j < len(c.Cues); j++ {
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
			a, okA := c.window(i, title, before.StartFrame, before.EndFrame)
			b, okB := c.window(i+1, first, one.StartFrame, one.EndFrame)
			d, okD := c.window(j, second, two.StartFrame, two.EndFrame)
			if !okA || !okB || !okD || !(a.First < b.First && b.First < d.First) || two.EndFrame-before.EndFrame > 300 {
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
	fill(videoingest.SceneBox{X: 40, Y: 548, W: 640, H: 392, Radius: 24}, "#F6F8F8", start, end)
	v.Scene.Layers = append(v.Scene.Layers, videoingest.SceneLayer{Kind: "text", Box: videoingest.SceneBox{X: 68, Y: 570, W: 584, H: 64}, Color: "#153137", Text: e.Overview.Text, Delay: int(start - s.StartFrame), End: int(end - s.StartFrame)})
	v.Carry = append(v.Carry, videoingest.StoryboardCarry{Cue: e.Overview.Cue, Start: start, End: end, Text: e.Overview.Text})
	for i, w := range []directorWindow{e.B, e.B2} {
		y := 650 + i*132
		row := videoingest.SceneBox{X: 64, Y: y, W: 592, H: 112, Radius: 14}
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
		v.Scene.Layers = append(v.Scene.Layers, videoingest.SceneLayer{Kind: "text", Box: videoingest.SceneBox{X: 90, Y: y + 24, W: 540, H: 62}, Color: "#153137", Text: w.Text, Delay: int(at - s.StartFrame), End: int(end - s.StartFrame)})
		v.Carry = append(v.Carry, videoingest.StoryboardCarry{Cue: w.Cue, Start: at, End: end, Text: w.Text})
	}
	return v, true
}

func (c directorClock) storyboard(policy string, slots []sceneSlot) map[int]reservedStoryboardShot {
	shots := map[int]reservedStoryboardShot{}
	for i, s := range slots {
		if m, ok := c.measuredShot(s); ok {
			shots[i] = reservedStoryboardShot{Scene: m}
		}
	}
	if policy != sourceBranchPolicy {
		return shots
	}
	for _, e := range c.orderedPairs() {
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
