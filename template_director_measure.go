package main

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/videoingest"
)

const measuredStoryboardPolicy = "one-sourced-measurement/v1"

var directorScalar = regexp.MustCompile(`(?:预计|目标|计划|未来|实际|已|同比|环比|单日)?[\p{Han}]{0,9}(?:达到|稳在|暴涨|上涨|下跌|增长|下降|涨幅|回落|反弹|增至|降至)[，, ]?(?:超过|高于|低于|不足|约|超|近)?[0-9]+(?:\.[0-9]+)?[%％]`)
var directorPercentage = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?[%％]`)

// Reserve only a single explicitly measured point. Do not extrapolate,
// merge clauses, author new labels or imply a time series.
func (c directorClock) measuredShot(slot sceneSlot) (videoingest.Scene, bool) {
	for i, q := range c.Cues {
		if q.StartFrame >= slot.EndFrame {
			break
		}
		if q.EndFrame <= slot.StartFrame || directorUncertainty.MatchString(q.Text) || len(directorPercentage.FindAllString(q.Text, 2)) != 1 {
			continue
		}
		segment := strings.TrimSpace(directorScalar.FindString(q.Text))
		if forwardTarget.MatchString(q.Text) {
			first := forwardTarget.FindStringIndex(q.Text)
			if first != nil {
				suffix := strings.TrimSpace(directorScalar.FindString(q.Text[first[0]:]))
				if suffix != "" {
					segment = suffix
				}
			}
		}
		if rs := []rune(segment); len(rs) > 14 {
			// Prefer a short clause suffix if the only available match is too
			// long. The timing validator still requires preserved direction,
			// all digits, qualifications and any forward-looking disclaimer.
			segment = string(rs[len(rs)-14:])
		}
		if segment == "" || !directorScalar.MatchString(segment) || utf8.RuneCountInString(segment) > 14 {
			continue
		}
		if forwardTarget.MatchString(q.Text) != forwardTarget.MatchString(segment) {
			continue
		}
		win, ok := c.window(i, segment, slot.StartFrame, slot.EndFrame)
		if !ok || win.Until-win.First < 24 {
			continue
		}
		// Darkness/lightness is legibility, never the only evidence of intent.
		// The exact source phrase retains the indication that it is a target.
		fg, bg := "#155E59", "#F1F7F5"
		if forwardTarget.MatchString(segment) {
			fg, bg = "#984914", "#FFF4E6"
		}
		s := videoingest.Scene{StartFrame: slot.StartFrame, EndFrame: slot.EndFrame, Presenter: videoingest.SceneBox{W: 720, H: 1280}, Background: "#101722", Layers: []videoingest.SceneLayer{
			{Kind: "shape", Color: bg, Delay: int(win.First - slot.StartFrame), End: int(win.Until - slot.StartFrame), Box: videoingest.SceneBox{X: 32, Y: 798, W: 656, H: 132, Radius: 18}},
			{Kind: "text", Text: segment, Color: fg, Delay: int(win.First - slot.StartFrame), End: int(win.Until - slot.StartFrame), Box: videoingest.SceneBox{X: 58, Y: 830, W: 604, H: 64}},
		}}
		if c.check(s) == nil {
			return s, true
		}
	}
	return videoingest.Scene{}, false
}
