package videoingest

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/templaterules"
)

// Each row references an existing independently bound SourceEvidenceScene.
// Original source pixels remain evidence; they are not the product artwork.
type SourceTable struct {
	WitnessedAccent bool                   `json:"witnessed_accent,omitempty"`
	LedgerPalette   *templaterules.Palette `json:"ledger_palette,omitempty"`
	LedgerSource    string                 `json:"ledger_source_lead,omitempty"`

	LeadUntil int64 `json:"lead_until_exclusive,omitempty"`

	Title   string              `json:"title"`
	Opening *SourceOpeningTitle `json:"opening_title,omitempty"`
	Open    int64               `json:"open_frame"`
	Rows    []SourceTableRow    `json:"rows"`
	Context *SourceTableContext `json:"context,omitempty"`
}
type SourceOpeningTitle struct {
	Text  string `json:"text"`
	Start int64  `json:"start_frame"`
	Clear int64  `json:"clear_frame"`
}
type SourceTableContext struct {
	PublisherFrame int64  `json:"publisher_frame"`
	PeriodFrame    *int64 `json:"period_frame,omitempty"`
	Period         string `json:"spoken_period,omitempty"`
}
type SourceTableRow struct {
	Asset  int   `json:"asset"`
	Reveal int64 `json:"reveal_frame"`
	Until  int64 `json:"authorized_until"`
}
type TableState struct {
	Start, End      int64
	Asset           int
	Context         string
	SVG             string
	WitnessedAccent string
	Ledger          bool
	LedgerLead      bool
	Continuous      bool
}

func SourceTableBox() SceneBox { return SceneBox{X: 48, Y: 42, W: 624, H: 325} }

const ledgerPresenterHeight = 590
const ledgerForegroundClear = ledgerPresenterHeight*92/100 + 2

func validateLedgerPlacement(box SceneBox, speakerClearTo int) error {
	if box.Y < speakerClearTo || box.Y+box.H > 930 {
		return errors.New("native ledger obstructs the reserved edge of the presenter or existing captions")
	}
	return nil
}

func (s TableState) Box() SceneBox {
	b := SourceTableBox()
	if s.Continuous {
		return continuousLedgerBox(s.Asset != 0)
	}
	if s.Ledger {
		// A single exact 7:6 scale keeps the complete native reference
		// in the verification crop at both render and phone resolution.
		return SceneBox{X: 24, Y: 564, W: 672, H: ledgerSVGHeight(s.Asset != 0, s.LedgerLead) * 7 / 6}
	}
	if s.Context == "opening_title" {
		b.W, b.H = 288, 72
		return b
	}
	if s.Asset == 0 {
		b.H = 104
		if s.Context != "" {
			b.H = 208
		}
	}
	return b
}
func (p EditingPlan) IsTableAsset(k int) bool {
	for _, t := range p.SourceTables {
		for _, r := range t.Rows {
			if r.Asset == k {
				return true
			}
		}
	}
	return false
}
func (p EditingPlan) TableStates() ([]TableState, error) {
	if len(p.SourceTables) == 0 {
		if p.LedgerContinuity {
			return nil, errors.New("continuity needs a verified native evidence table")
		}
		return nil, nil
	}
	if len(p.SourceTables) > 16 {
		return nil, errors.New("too many source tables")
	}
	var states []TableState
	seen := map[int]bool{}
	prior := int64(0)
	for _, t := range p.SourceTables {
		if t.Open < prior || !evidenceText(t.Title, 14) || len(t.Rows) < 1 || len(t.Rows) > 3 {
			return nil, errors.New("invalid table interval, title or size")
		}
		ledger := t.LedgerPalette != nil
		if t.WitnessedAccent && !ledger {
			return nil, errors.New("witnessed numeric color requires a native ledger")
		}
		if p.LedgerContinuity && (!ledger || p.Width != 720 || p.Height != 1280) {
			return nil, errors.New("continuity is limited to verified native ledger foreground in 720x1280 portrait")
		}
		if ledger {
			box := (TableState{Asset: 1, Ledger: true}).Box()
			if err := validateLedgerPlacement(box, ledgerForegroundClear); err != nil {
				return nil, err
			}
		}
		if t.LedgerSource != "" && (!ledger || t.LeadUntil <= t.Open || t.LeadUntil > t.Rows[0].Reveal) {
			return nil, errors.New("native source lead must precede the admitted exact row")
		}
		if ledger && (!t.LedgerPalette.Safe() || len(t.Rows) != 1 || t.Opening != nil || t.Context != nil) {
			return nil, errors.New("phone ledger needs one exact document row and a verified template palette")
		}
		state := func(from, to int64, active int, context string, docs []*SourceEvidenceScene, publisher, period string) TableState {
			s := TableState{Start: from, End: to, Asset: active, Context: context, Ledger: ledger, Continuous: p.LedgerContinuity}
			if ledger {
				var d *SourceEvidenceScene
				if len(docs) != 0 {
					d = docs[len(docs)-1]
				}
				if d != nil && t.WitnessedAccent {
					s.WitnessedAccent = t.LedgerPalette.Accent
				}
				s.LedgerLead = d == nil && t.LedgerSource != ""
				if s.Continuous {
					s.SVG = continuousLedgerSVG(t.Title, d, *t.LedgerPalette, t.LedgerSource)
				} else {
					s.SVG = phoneLedgerSVG(t.Title, d, *t.LedgerPalette, t.LedgerSource)
				}
			} else {
				s.SVG = tableSVG(t.Title, len(t.Rows), docs, publisher, period)
			}
			return s
		}
		if o := t.Opening; o != nil {
			if !evidenceText(o.Text, 14) || o.Start < prior || o.Clear <= o.Start || o.Clear >= t.Open {
				return nil, errors.New("opening title must clear before the data layer and not overlap a previous exhibit")
			}
			states = append(states, TableState{Start: o.Start, End: o.Clear, Context: "opening_title", SVG: openingTitleSVG(o.Text)})
		}
		if t.LeadUntil != 0 && (t.LeadUntil <= t.Open || t.LeadUntil > t.Rows[0].Reveal) {
			return nil, errors.New("invalid spoken shell clearance")
		}
		leadEnd := func(next int64) int64 {
			if t.LeadUntil != 0 {
				return min(t.LeadUntil, next)
			}
			return next
		}
		var docs []*SourceEvidenceScene
		start := t.Open
		asset := 0
		for _, r := range t.Rows {
			w := privateImageRangeAt(p, r.Asset, r.Reveal, r.Until)
			if seen[r.Asset] || w.EvidenceScene == nil || w.EvidenceScene.Validate() != nil || w.ExhibitInset || r.Asset < 1 || r.Asset > len(p.Assets) || r.Reveal < start || r.Until <= r.Reveal || r.Until > p.Frames {
				return nil, errors.New("table row needs exact verified source scene and cue range")
			}
			if len(docs) == 0 && t.LedgerSource != "" && t.LedgerSource != w.EvidenceScene.Source {
				return nil, errors.New("native ledger lead differs from the exact original verified source")
			}
			if len(docs) == 0 && t.Context != nil {
				lead := t.Context
				at := lead.PublisherFrame
				if at < start || at+18 > r.Reveal || lead.PeriodFrame == nil && lead.Period != "" {
					return nil, errors.New("invalid spoken table context window")
				}
				if at > start {
					states = append(states, state(start, leadEnd(at), 0, "", nil, "", ""))
				}
				if lead.PeriodFrame != nil {
					date := *lead.PeriodFrame
					if date < at+18 || date+24 > r.Reveal || !evidenceText(lead.Period, 24) {
						return nil, errors.New("invalid spoken table period window")
					}
					states = append(states, state(at, date, 0, "publisher", nil, w.EvidenceScene.Source, ""))
					at = date
				}
				stage := "publisher"
				if lead.Period != "" {
					stage = "period"
				}
				states = append(states, state(at, r.Reveal, 0, stage, nil, w.EvidenceScene.Source, lead.Period))
			} else if r.Reveal > start {
				end := r.Reveal
				if asset == 0 {
					end = leadEnd(end)
				}
				states = append(states, state(start, end, asset, "", docs, "", ""))
			}
			start, asset = r.Reveal, r.Asset
			seen[asset] = true
			docs = append(docs, w.EvidenceScene)
		}
		prior = t.Rows[len(t.Rows)-1].Until
		states = append(states, state(start, prior, asset, "", docs, "", ""))
	}
	for _, w := range p.PrivateImageRanges {
		if w.EvidenceScene != nil && !seen[w.Asset] {
			return nil, errors.New("uncovered source evidence would render a screenshot")
		}
	}
	return states, nil
}

// 576×300 is the existing reference-pixel inspection geometry. A panel is
// vector at playback resolution; the JPEG below is only an offline QA oracle.
func openingTitleSVG(text string) string {
	// A self-contained topic tag, not an empty ledger: no rows, data headings,
	// hidden figures or inherited background panel survive its exit.
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="288" height="72" viewBox="0 0 288 72"><rect x="0" y="4" width="288" height="64" rx="12" fill="#113536"/><path d="M8 19v34" stroke="#82edbd" stroke-width="5"/><text x="24" y="48" font-family="Noto Sans CJK SC,sans-serif" font-size="%d" font-weight="700" fill="#eaf9ef">%s</text></svg>`, min(35, 245/len([]rune(text))), html.EscapeString(text))
}

func tableSVG(title string, n int, docs []*SourceEvidenceScene, publisher, period string) string {
	var b strings.Builder
	height := 300
	if len(docs) == 0 {
		height = 96
		if publisher != "" {
			height = 192
		}
	}
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="576" height="%[1]d" viewBox="0 0 576 %[1]d" font-family="Noto Sans CJK SC,sans-serif"><rect width="576" height="%[1]d" fill="#112d30"/><path d="M0 0h576v4H0z" fill="#77e8c0"/><path d="M470 0l106 96V0z" fill="#17393a"/>`, height)
	label := func(x, y, sz, weight int, color, s string, w int) {
		var px float64
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				px += float64(sz)
			} else {
				px += 0.61 * float64(sz)
			}
		}
		length := ""
		if px > float64(w) {
			length = fmt.Sprintf(` textLength="%d" lengthAdjust="spacingAndGlyphs"`, w)
		}
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="%d" font-weight="%d" fill="%s"%s>%s</text>`, x, y, sz, weight, color, length, html.EscapeString(s))
	}
	label(22, 41, 32, 700, "#f3f9ed", title, 400)
	label(465, 39, 18, 500, "#a3c9bd", "口播账本", 91)
	label(22, 75, 18, 500, "#b9d2c6", "项目", 140)
	label(278, 75, 18, 500, "#b9d2c6", "数据 / 口径", 240)
	if len(docs) == 0 {
		b.WriteString(`<path d="M22 86h532" stroke="#42615c"/>`)
		if publisher != "" {
			label(22, 123, 30, 700, "#9df5cb", publisher, 532)
			if period != "" {
				label(22, 169, 28, 700, "#e3f5e7", period, 530)
			}
		}
		b.WriteString("</svg>")
		return b.String()
	}
	for i := 0; i < n; i++ {
		y := 86 + i*46
		fmt.Fprintf(&b, `<path d="M22 %dh532" stroke="#42615c"/>`, y)
		if i >= len(docs) {
			fmt.Fprintf(&b, `<path d="M24 %dh63m191 0h88" stroke="#38524d" stroke-width="3" stroke-linecap="round"/>`, y+22)
			continue
		}
		d := docs[i]
		fg := "#c1d2c6"
		if i == len(docs)-1 {
			fg = "#9df5cb"
			fmt.Fprintf(&b, `<path d="M8 %dv28" stroke="#82edbd" stroke-width="4"/>`, y+7)
		}
		label(22, y+35, 29, 600, "#e1ece1", d.Title, 239)
		val := d.Value
		if d.Job != EvidenceCompare && (d.Metric == "美元" || d.Metric == "元" || d.Metric == "人民币") && !strings.Contains(val, d.Metric) {
			val += d.Metric
		}
		if d.Job == EvidenceCompare {
			val = sourceEvidenceAmount(d.PriorTenths) + " → " + sourceEvidenceAmount(d.CurrentTenths) + " (" + d.ComparisonChange() + ")"
		}
		label(278, y+35, 36, 700, fg, val, 275)
	}
	d := docs[len(docs)-1]
	meta := d.Period + " · " + d.Metric + " · " + d.Context
	if d.Job == EvidenceCompare {
		meta = d.PriorPeriod + " → " + meta
	}
	label(22, 249, 19, 500, "#c9dacf", meta, 535)
	label(22, 281, 19, 400, "#bccfc7", "来源："+d.Source, 530)
	b.WriteString("</svg>")
	return b.String()
}

// A deliberately spare native ledger: the speaker remains full-bleed above a
// fixed lower reading area, and issuer/qualification are not tiny footnotes
// to a pasted report. The exact isolated source value fills the right cell.
func phoneLedgerSVG(title string, d *SourceEvidenceScene, palette templaterules.Palette, earlySource string) string {
	var b strings.Builder
	h := ledgerSVGHeight(d != nil, earlySource != "")
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="576" height="%[1]d" viewBox="0 0 576 %[1]d" font-family="Noto Sans CJK SC,sans-serif"><rect width="576" height="%[1]d" rx="14" fill="%[2]s"/><path d="M22 15v35" stroke="%[3]s" stroke-width="4"/>`, h, palette.Background, palette.Accent)
	label := func(x, y, px, weight int, color, value string, width int) {
		var estimate float64
		for _, r := range value {
			if unicode.Is(unicode.Han, r) {
				estimate += float64(px)
			} else {
				estimate += .62 * float64(px)
			}
		}
		stretch := ""
		if estimate > float64(width) {
			stretch = fmt.Sprintf(` textLength="%d" lengthAdjust="spacingAndGlyphs"`, width)
		}
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="%d" font-weight="%d" fill="%s"%s>%s</text>`, x, y, px, weight, color, stretch, html.EscapeString(value))
	}
	label(38, 52, 34, 690, palette.Primary, title, 350)
	if d != nil {
		label(414, 52, 24, 600, palette.Body, "原文数据", 135)
		fmt.Fprintf(&b, `<path d="M24 82h528M24 172h528" stroke="%s" opacity=".34"/><path d="M278 98v63" stroke="%s" opacity=".24"/>`, palette.Body, palette.Body)
		label(27, 139, 31, 600, palette.Primary, d.Metric, 232)
		value := d.Value
		if d.Job == EvidenceCompare {
			value = sourceEvidenceAmount(d.PriorTenths) + " → " + sourceEvidenceAmount(d.CurrentTenths) + " (" + d.ComparisonChange() + ")"
		}
		label(306, 145, 43, 720, palette.Accent, value, 238)
		period := d.Period
		if d.Job == EvidenceCompare {
			period = d.PriorPeriod + " → " + period
		}
		label(27, 218, 27, 510, palette.Primary, period+" · "+d.Context, 522)
		label(27, 273, 25, 500, palette.Body, d.Source, 522)
	} else if earlySource != "" {
		label(27, 94, 25, 500, palette.Body, earlySource, 522)
	}
	b.WriteString("</svg>")
	return b.String()
}

func ledgerSVGHeight(row, lead bool) int {
	if row {
		return 300
	}
	if lead {
		return 120
	}
	return 84
}

func compilePhoneLedgerFraming(b, js *strings.Builder, p EditingPlan) {
	if p.SceneProgram == nil {
		return
	}
	for i, t := range p.SourceTables {
		if t.LedgerPalette == nil {
			continue
		}
		end := t.Rows[len(t.Rows)-1].Until
		if p.LedgerContinuity {
			// Keep the live, unmasked source camera on the exact same axis.
			// Only override reserved table cut geometry, never the following shot.
			framePresenter := func(at int64) {
				fmt.Fprintf(js, "tl.set('#presenter-wrap',{left:0,top:0,width:720,height:1280,borderRadius:0,x:0,y:0,z:0,scale:1,rotation:0,opacity:1,maskImage:'none'},%s);tl.set('#presenter',{left:'0%%',top:'0%%',width:'100%%',height:'100%%',objectFit:'cover',objectPosition:'50%% 50%%'},%s);", gsapFrameTime(at), gsapFrameTime(at))
			}
			framePresenter(t.Open)
			for _, s := range p.SceneProgram.Scenes {
				if t.Open < s.StartFrame && s.StartFrame < end {
					framePresenter(s.StartFrame)
				}
			}
			continue
		}
		fmt.Fprintf(b, `<div id="ledger-stage-%d" class="clip" aria-hidden="true" data-start="%s" data-duration="%s" data-track-index="37" data-layout-allow-overlap="true" style="inset:0;width:720px;height:1280px;z-index:2;background:%s"></div>`, i, hfSeconds(t.Open), hfSeconds(end-t.Open), t.LedgerPalette.Background)
		framePresenter := func(at int64) {
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{left:0,top:0,width:720,height:%d,borderRadius:0,x:0,y:0,z:0,scale:1,rotation:0,opacity:1,maskImage:'linear-gradient(#000 92%%,transparent)'},%s);tl.set('#presenter',{left:'0%%',top:'0%%',width:'100%%',height:'100%%',objectFit:'cover',objectPosition:'50%% 45%%'},%s);", ledgerPresenterHeight, gsapFrameTime(at), gsapFrameTime(at))
		}
		framePresenter(t.Open)
		resetAtCut := false
		for _, s := range p.SceneProgram.Scenes {
			if s.StartFrame > t.Open && s.StartFrame < end {
				framePresenter(s.StartFrame)
			}
			resetAtCut = resetAtCut || s.StartFrame == end
		}
		// At a cut the next scene already owns its geometry and fit; only the
		// ledger-specific matte needs to be removed. Within a table scene
		// the clean presenter gets the same framing as the unstyled compiler.
		fmt.Fprintf(js, "tl.set('#presenter-wrap',{maskImage:'none'},%s);", gsapFrameTime(end))
		if !resetAtCut {
			fmt.Fprintf(js, "tl.set('#presenter-wrap',{height:1280},%s);", gsapFrameTime(end))
		}
		// Regular scenes may not manage video fit. A subsequent photo/inset
		// sets its own position at the cut and must retain it.
		if !resetAtCut || !ledgerNextHasPresenterFit(p, end) {
			fmt.Fprintf(js, "tl.set('#presenter',{objectPosition:'50%% 50%%'},%s);", gsapFrameTime(end))
		}
	}
}

func ledgerNextHasPresenterFit(p EditingPlan, end int64) bool {
	for _, s := range p.SceneProgram.Scenes {
		if s.StartFrame == end {
			r := privateImageRangeScene(p, s)
			return r.Stage != nil || r.ExhibitInset || s.PresenterContinuity != nil || s.StylePresenterFit
		}
	}
	return false
}

func compileSourceTables(b, js *strings.Builder, p EditingPlan) {
	states, _ := p.TableStates() // verified by EditingPlan.Validate before compilation
	for i, s := range states {
		box := s.Box()
		fmt.Fprintf(b, `<img id="source-table-%d" class="clip" src="data:image/svg+xml;base64,%s" alt="口播数据表" data-start="%s" data-duration="%s" data-track-index="34" data-layout-allow-overlap="true" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:25;border-radius:14px">`, i, base64.StdEncoding.EncodeToString([]byte(s.SVG)), hfSeconds(s.Start), hfSeconds(s.End-s.Start), box.X, box.Y, box.W, box.H)
		if s.Continuous {
			// Clock-bound figures and attribution never fade; only a small
			// cue on the local surface travels over the first six frames.
			dur := min(6, s.End-s.Start)
			fmt.Fprintf(b, `<i id="table-accent-%d" class="clip" aria-hidden="true" data-start="%s" data-duration="%s" data-track-index="35" data-layout-allow-overlap="true" style="left:%dpx;top:%dpx;width:122px;height:2px;z-index:26;background:#E0C19F;transform-origin:left center"></i>`, i, hfSeconds(s.Start), hfSeconds(dur), box.X+19, box.Y+5)
			fmt.Fprintf(js, "tl.fromTo('#table-accent-%d',{scaleX:.10,opacity:1},{scaleX:1,opacity:.22,duration:%s,ease:'power2.out',immediateRender:false},%s);", i, hfSeconds(dur), gsapFrameTime(s.Start))
		} else if s.Asset != 0 {
			// Animate the trim, not the factual text. Values are solid on the
			// spoken frame; scanning time is never consumed by a fade or wipe.
			fmt.Fprintf(b, `<span id="table-accent-%d" class="clip" aria-hidden="true" data-start="%s" data-duration="%s" data-track-index="35" data-layout-allow-overlap="true" style="left:%dpx;top:%dpx;width:80px;height:4px;z-index:26;background:#c9ffe0;border-radius:2px;transform-origin:left center"></span>`, i, hfSeconds(s.Start), hfSeconds(min(8, s.End-s.Start)), box.X+16, box.Y-6)
			fmt.Fprintf(js, "tl.fromTo('#table-accent-%d',{scaleX:.12},{scaleX:1,duration:%s,ease:'power2.out',immediateRender:false},%s);", i, hfSeconds(min(8, s.End-s.Start)), gsapFrameTime(s.Start))
		}
	}
}

func (s TableState) ReferenceJPEG(ctx context.Context, ffmpeg string) ([]byte, error) {
	// librsvg decodes only the host's generated SVG. No files, URLs or model
	// markup are accepted. Keep the reference text and CJK font identical.
	cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-protocol_whitelist", "pipe", "-f", "image2pipe", "-c:v", "librsvg", "-frame_size", fmt.Sprint(len(s.SVG)), "-i", "pipe:0", "-frames:v", "1", "-threads", "1", "-q:v", "2", "-f", "mjpeg", "pipe:1")
	cmd.Stdin = strings.NewReader(s.SVG)
	var log bytes.Buffer
	cmd.Stderr = &log
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("native table reference: %w: %.300s", err, log.String())
	}
	return out, nil
}
