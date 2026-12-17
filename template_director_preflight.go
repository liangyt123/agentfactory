package main

import (
	"errors"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
)

const audiencePreRenderInstruction = "Pre-render quality contract (meaningful-visual-anchor/v1): Don't put an isolated connective or negation (for example 不是) in a card. Keep the full presenter until an explanatory visual enters. If the presenter starts at or below half the canvas width and height, a meaningful anchor must enter within 12 frames when an explanatory visual is planned. An empty panel or decorative shape doesn't count."

// Reject purpose-free connective and polarity tokens rather than stripping
// meaningful negations or requiring a topic-specific vocabulary.
func standaloneDirectorOperator(text string) bool {
	text = strings.ToLower(strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }))
	switch text {
	case "不", "没", "没有", "不是", "不能", "并非", "并不是", "不等于", "但", "但是", "所以", "如果", "否则", "可能", "是否", "然而",
		"not", "no", "never", "is not", "isn't", "cannot", "can't", "may", "might", "but", "therefore", "if", "however":
		return true
	}
	return false
}

// Flag a small presenter window waiting for the delayed explanatory visual.
// A meaningful label can be an early anchor; decorative empty shapes cannot.
func checkAudiencePreRender(s videoingest.Scene) error {
	if s.PrivatePresenterDuringVisual || s.Presenter.W*2 > 720 || s.Presenter.H*2 > 1280 || len(s.Layers) == 0 {
		return nil
	}
	duration := int(s.EndFrame - s.StartFrame)
	firstVisual, firstAnchor := duration, duration
	for _, l := range s.Layers {
		anchor := false
		switch l.Kind {
		case "image", "infographic", "video":
			firstVisual = min(firstVisual, l.Delay)
			anchor = true
		case "text":
			anchor = !standaloneDirectorOperator(l.Text) && len([]rune(strings.TrimSpace(l.Text))) >= 3
		}
		if anchor {
			firstAnchor = min(firstAnchor, l.Delay)
		}
	}
	if firstVisual == duration || firstAnchor <= 12 {
		return nil
	}
	return errors.New("a small presenter window starts before any meaningful visual; preserve full framing until its evidence or add a grounded visible anchor at scene entry")
}
