package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const standaloneDiagramUse = "standalone_diagram"

// A private, independently supplied asset reviewer binds the observed picture
// (including the complete visible text) to an original publisher document,
// the actual cue and its claim. A director cannot mint or change this receipt.
type standaloneDiagramReview struct {
	Schema   string       `json:"schema"`
	Cue      *int         `json:"cue"`
	SHA      string       `json:"asset_sha256"`
	Claim    string       `json:"spoken_claim"`
	Anchor   string       `json:"spoken_anchor"`
	Origin   string       `json:"primary_source_url"`
	Document artifact.Ref `json:"source_document"`
	Excerpt  string       `json:"source_excerpt"`
	Target   string       `json:"reading_target"`
	Labels   []string     `json:"visible_text"`
	Useful   bool         `json:"legible_and_explanatory"`
	Faithful bool         `json:"faithful_to_source"`
}

var diagramHTMLHidden = regexp.MustCompile(`(?is)<!--.*?-->|<script\b[^>]*>.*?</script\s*>|<style\b[^>]*>.*?</style\s*>|<head\b[^>]*>.*?</head\s*>`)
var diagramWrittenNumber = regexp.MustCompile(`分之[零〇一二三四五六七八九十百千万亿两点半]+|[零〇一二三四五六七八九十百千万亿两]+点[零〇一二三四五六七八九]+|^[零〇一二三四五六七八九十百千万亿两半]+$|(?:一半|半数)`)
var diagramHTMLTag = regexp.MustCompile(`(?s)<[!/?a-zA-Z][^>]*>`)

func diagramSourceText(b string, mime string) string {
	if mime == "text/html" {
		b = diagramHTMLHidden.ReplaceAllString(b, " ")
		b = html.UnescapeString(diagramHTMLTag.ReplaceAllString(b, " "))
	}
	return strings.Join(strings.Fields(b), " ")
}

// Numeric copy has to appear as a complete label (including its unit) in
// both independent texts. Boundaries prevent 4% matching 14%, or a positive
// substring being cut from a negative value. Unsupported conversions belong
// in the verified documentary channel, not an illustrative figure.
func diagramLabelSupported(label, text string) bool {
	if !captionAmount.MatchString(label) && !diagramWrittenNumber.MatchString(label) && strings.IndexFunc(label, unicode.IsNumber) < 0 {
		return true
	}
	for start := 0; start < len(text); {
		off := strings.Index(text[start:], label)
		if off < 0 {
			return false
		}
		at := start + off
		end := at + len(label)
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[end:])
		left, _ := utf8.DecodeRuneInString(label)
		right, _ := utf8.DecodeLastRuneInString(label)
		adjacent := func(r rune) bool {
			return unicode.IsNumber(r) || strings.ContainsRune("零〇一二三四五六七八九十百千万亿两点.,+-−．％%$€¥£", r)
		}
		if !(adjacent(left) && adjacent(before)) && !(adjacent(right) && (adjacent(after) || (unicode.IsNumber(right) && unicode.IsLetter(after)))) {
			return true
		}
		start = end
	}
	return false
}

func verifiedStandaloneDiagrams(ctx context.Context, store artifact.Store, plan videoingest.EditingPlan, reveal assetRevealApproval, inv filmCoverageInventory) (map[int]string, error) {
	out := map[int]string{}
	for _, im := range reveal.Images {
		if im.StandaloneDiagram == nil {
			continue
		}
		bad := func(why string) (map[int]string, error) {
			return nil, fmt.Errorf("standalone diagram cue %d: %s", im.Cue, why)
		}
		if im.Cue < 0 || im.Cue >= len(plan.Captions) || im.Cue >= len(inv.CueIntents) || im.Mode != "facts" || im.SourceEvidence != nil || im.HoldThrough != nil || len(im.Documentary) != 0 || len(im.Anchors) != 1 || out[im.Cue] != "" {
			return bad("requires one independent word-anchored single-cue illustration")
		}
		intent := inv.CueIntents[im.Cue]
		if intent.Kind != cueScene || intent.Material != "diagram" {
			return bad("cannot replace a required continuous state or a different channel")
		}
		for j := im.Cue + 1; j < len(inv.CueIntents); j++ {
			if inv.CueIntents[j].Kind == cueContinue {
				continue
			}
			if inv.CueIntents[j].Kind == cueReplace {
				return bad("first state belongs to a continued family")
			}
			break
		}
		caption := plan.Captions[im.Cue]
		assetCount := 0
		for _, a := range plan.Assets {
			if a.ID != im.ID && a.SHA != im.SHA {
				continue
			}
			if !a.Synthetic || a.Motion || a.ID != im.ID || a.SHA != im.SHA || a.Start != caption.StartFrame || a.End != caption.EndFrame || a.Text != caption.Text || digest(a.JPEG) != im.SHA || !fineassets.ImageQuality(a.JPEG) {
				return bad("image pixels, quality, unique cue or synthetic origin differ")
			}
			assetCount++
		}
		if assetCount != 1 || im.StandaloneDiagram.MediaType != "application/json" {
			return bad("missing exact picture or review")
		}
		rb, err := readProductionBlob(ctx, store, *im.StandaloneDiagram, 12<<10)
		if err != nil {
			return bad("missing or changed review bytes")
		}
		var rev standaloneDiagramReview
		if decodeDecision(rb, &rev) != nil || rev.Schema != "agentfactory.standalone-diagram-review/v1" || rev.Cue == nil || *rev.Cue != im.Cue || rev.SHA != im.SHA || rev.Claim != caption.Text || !rev.Useful || !rev.Faithful {
			return bad("review does not certify these cue words and exact pixels")
		}
		if !slices.ContainsFunc(inv.Items, func(n filmCoverageItem) bool {
			return n.Cue == im.Cue && n.Channel == "diagram" && n.Anchor == rev.Anchor
		}) || !exactBriefAnchor(caption.Text, rev.Anchor) || !strings.Contains(im.Anchors[0].Words, rev.Anchor) || !strings.Contains(im.Anchors[0].Claim, rev.Anchor) {
			return bad("review or reveal differs from locked spoken anchor")
		}
		u, err := url.Parse(rev.Origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (rev.Document.MediaType != "text/plain" && rev.Document.MediaType != "text/html") || !editorialReason(rev.Excerpt, 720) {
			return bad("missing reviewed original publisher document and excerpt")
		}
		body, err := readProductionBlob(ctx, store, rev.Document, 4<<20)
		excerpt := strings.Join(strings.Fields(rev.Excerpt), " ")
		if err != nil || !utf8.Valid(body) || !strings.Contains(diagramSourceText(string(body), rev.Document.MediaType), excerpt) {
			return bad("excerpt absent from hashed source contents")
		}
		if rev.Target == "" || utf8.RuneCountInString(rev.Target) > 28 || len(rev.Labels) == 0 || len(rev.Labels) > 16 || !slices.Contains(rev.Labels, rev.Target) {
			return bad("reading target is absent from independently inspected pixels")
		}
		for _, label := range rev.Labels {
			if strings.TrimSpace(label) != label || label == "" || utf8.RuneCountInString(label) > 96 || !diagramLabelSupported(label, excerpt) || !diagramLabelSupported(label, rev.Claim) {
				return bad("unverified display label, amount or unit")
			}
		}
		out[im.Cue] = rev.Target
	}
	return out, nil
}

// The native check is repeated for SQLite project replay, not only the live
// author. A receipt may not be ignored or attached to another kind of shot.
func bindStandaloneDiagramSlots(p paragraphVisualPlan, targets map[int]string) error {
	used := map[int]bool{}
	for _, b := range p.Beats {
		for _, s := range b.ImageSlots {
			if s.Use != standaloneDiagramUse {
				continue
			}
			if b.Audience == nil || targets[s.Cue] == "" || used[s.Cue] || !slices.ContainsFunc(b.Audience.Moments, func(m audienceMoment) bool {
				return m.Cue == s.Cue && m.Treatment == "diagram" && m.Readable == targets[s.Cue]
			}) {
				return fmt.Errorf("cue %d standalone shot lacks its exact independently reviewed reading target", s.Cue)
			}
			used[s.Cue] = true
		}
	}
	if len(used) != len(targets) {
		return errors.New("director did not realize all approved standalone illustrations")
	}
	return nil
}

func replayStandaloneDiagramSlots(ctx context.Context, store artifact.Store, p paragraphVisualPlan, plan videoingest.EditingPlan, reveal assetRevealApproval) error {
	if !slices.ContainsFunc(reveal.Images, func(i assetRevealImage) bool { return i.StandaloneDiagram != nil }) {
		return bindStandaloneDiagramSlots(p, nil)
	}
	if p.CoverageInventory == nil {
		return errors.New("standalone diagram replay needs original locked inventory")
	}
	inv, err := readFilmCoverageArtifact(ctx, store, *p.CoverageInventory)
	if err != nil {
		return err
	}
	targets, err := verifiedStandaloneDiagrams(ctx, store, plan, reveal, inv)
	if err != nil {
		return err
	}
	return bindStandaloneDiagramSlots(p, targets)
}
