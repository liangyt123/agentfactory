package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

// A Chinese numeral inside a noun (半导体, 三星) is not a disclosed value.
func safeTableTitle(s string) bool {
	return strings.TrimSpace(s) == s && utf8.RuneCountInString(s) >= 2 && utf8.RuneCountInString(s) <= 14 && !captionAmount.MatchString(s) && strings.Trim(s, "零〇一二三四五六七八九十百千万亿两半兆点％%") != "" && !strings.Contains(s, "百分之")
}

const spokenTablePolicy = "spoken_tables"

type projectSpokenTable struct {
	Intro   *int                  `json:"intro_cue"`
	Title   string                `json:"title_anchor"`
	Rows    []projectSpokenRow    `json:"rows"`
	Context *projectSpokenContext `json:"context,omitempty"`
	Entry   string                `json:"entry_anchor,omitempty"`
	Opening *projectOpeningTitle  `json:"opening_title,omitempty"`
}
type projectOpeningTitle struct {
	Cue   *int   `json:"cue"`
	Text  string `json:"text_anchor"`
	Clear string `json:"clear_at"`
}
type projectSpokenContext struct {
	Cue       *int   `json:"cue"`
	Publisher string `json:"publisher_anchor"`
	Period    string `json:"period_anchor,omitempty"`
}
type projectSpokenRow struct {
	Cue    *int   `json:"cue"`
	Anchor string `json:"spoken_anchor"`
}

// The authored recipe chooses subjects and grouping, never a number or pixel.
// Its immutable offers, caption clock and independently verified shot windows
// are inputs to the same compiler both at author time and before rendering.
func bindSpokenTables(p paragraphVisualPlan, edit videoingest.EditingPlan, offers assetRevealApproval, windows []privateCarryWindow, clock directorClock, rules ...templaterules.Rule) ([]videoingest.SourceTable, error) {
	if p.SourcePresentation == "" && len(p.SpokenTables) == 0 {
		return nil, nil
	}
	if p.SourcePresentation != spokenTablePolicy || len(p.SpokenTables) == 0 || len(p.SpokenTables) > 16 {
		return nil, errors.New("spoken table selection requires bounded authored tables")
	}
	var palette *templaterules.Palette
	localLedger := p.LocalDirector == localDirectorPolicy
	if localLedger {
		if len(rules) != 1 {
			return nil, errors.New("native phone ledger needs one selected template")
		}
		palette = rules[0].Style.PaletteFor(templaterules.EvidenceMain)
		if palette == nil || !palette.Safe() {
			return nil, errors.New("native phone ledgers need the selected template's measured palette")
		}
	}
	required := map[int]audienceMoment{}
	for _, b := range p.Beats {
		if b.Audience == nil {
			continue
		}
		for _, m := range b.Audience.Moments {
			if m.Treatment == "evidence" {
				required[m.Cue] = m
			}
		}
	}
	displays, err := edit.DisplayCaptions()
	if err != nil {
		return nil, err
	}
	out := make([]videoingest.SourceTable, 0, len(p.SpokenTables))
	prev := -1
	for _, g := range p.SpokenTables {
		if g.Intro == nil || *g.Intro <= prev || *g.Intro >= len(edit.Captions) || len(g.Rows) < 1 || len(g.Rows) > 3 || !safeTableTitle(g.Title) || !strings.Contains(edit.Captions[*g.Intro].Text, g.Title) {
			return nil, errors.New("table needs a neutral title from the first applicable spoken cue and 1..3 rows")
		}
		for i := prev + 1; i < *g.Intro; i++ {
			if strings.Contains(edit.Captions[i].Text, g.Title) && (!localLedger || p.CueActions[i].Subject == p.CueActions[*g.Intro].Subject) {
				return nil, fmt.Errorf("table %q opened after its introductory cue %d", g.Title, i)
			}
		}
		first := *g.Intro
		var firstDoc *sourceEvidenceApproval
		t := videoingest.SourceTable{Title: g.Title, Open: edit.Captions[*g.Intro].StartFrame, LedgerPalette: palette}
		if palette != nil && rules[0].Style.SceneColors != nil {
			t.WitnessedAccent = true
		}
		if g.Entry != "" {
			if *g.Intro >= len(clock.Cues) || !strings.Contains(g.Entry, g.Title) {
				return nil, errors.New("table entry must name the ledger in a locked spoken phrase")
			}
			q := edit.Captions[*g.Intro]
			w, ok := clock.window(*g.Intro, g.Entry, q.StartFrame, q.EndFrame)
			if !ok {
				return nil, errors.New("table entry has no unique word-clock onset")
			}
			t.Open = w.First
		}
		if o := g.Opening; o != nil {
			if o.Cue == nil || *o.Cue <= prev || *o.Cue >= *g.Intro || o.Clear != "cue_end" || !safeTableTitle(o.Text) || !strings.Contains(g.Title, o.Text) || g.Entry == "" {
				return nil, errors.New("topic title requires an earlier source cue, own cue-end clearance and explicit ledger re-entry")
			}
			q := edit.Captions[*o.Cue]
			if q.EndFrame <= q.StartFrame || q.EndFrame >= t.Open || !strings.Contains(q.Text, o.Text) {
				return nil, errors.New("unbound topic title or no clear gap before table entry")
			}
			for i := prev + 1; i < *o.Cue; i++ {
				if strings.Contains(edit.Captions[i].Text, o.Text) {
					return nil, errors.New("topic title missed the first relevant question")
				}
			}
			for _, w := range windows {
				if w.Start < t.Open && w.End > q.StartFrame {
					return nil, errors.New("opening requires a clean topic-to-presenter passage")
				}
			}
			t.Opening = &videoingest.SourceOpeningTitle{Text: o.Text, Start: q.StartFrame, Clear: q.EndFrame}
		}
		origin := ""
		for _, r := range g.Rows {
			if r.Cue == nil || *r.Cue < *g.Intro || *r.Cue <= prev || *r.Cue >= len(edit.Captions) {
				return nil, errors.New("table row missing ordered cue")
			}
			k := *r.Cue
			if len(t.Rows) > 0 && k > prev+1 && t.Rows[len(t.Rows)-1].Until < edit.Captions[k-1].EndFrame {
				return nil, errors.New("table rows cannot bridge other speech without source-bound hold authorization")
			}
			m, ok := required[k]
			if !ok || m.ProjectProof == nil || m.ProjectProof.Scope == nil {
				return nil, fmt.Errorf("cue %d not an independently sourced moment", k)
			}
			ix := slices.IndexFunc(offers.Images, func(o assetRevealImage) bool { return o.Cue == k })
			wi := slices.IndexFunc(windows, func(w privateCarryWindow) bool { return w.Cue == k })
			if ix < 0 || wi < 0 {
				return nil, fmt.Errorf("cue %d has missing source or material window", k)
			}
			a, w := offers.Images[ix], windows[wi]
			if w.End > edit.Captions[k].EndFrame {
				switch {
				case a.HoldThrough != nil:
					q := *a.HoldThrough
					if q < 0 || q >= len(edit.Captions) || !staticSpokenTableHold(p, paragraphImageSlot{Cue: k, Use: "source_evidence", HoldThrough: a.HoldThrough}) {
						return nil, fmt.Errorf("cue %d table cannot hold across another subject or unapproved cue", k)
					}
					end := edit.Captions[q].EndFrame
					if q == len(edit.Captions)-1 && edit.Frames-end == 1 {
						end = edit.Frames
					}
					if w.End != end {
						return nil, fmt.Errorf("cue %d table exceeds its exact approved hold through cue %d", k, q)
					}
				case a.PauseTail && k+1 < len(edit.Captions) && w.End == edit.Captions[k+1].StartFrame:
					// Only the already verified silent pause. No following speech.
				default:
					return nil, fmt.Errorf("cue %d table has no independently approved extension", k)
				}
			}
			if a.SourceEvidence == nil || len(a.SourceEvidence.Rows) == 0 || a.SourceEvidence.Origin == "" || a.SourceEvidence.Origin != m.ProjectProof.Scope.URL || w.AssetSHA != a.SHA || len(a.Anchors) == 0 || w.Timing != nil {
				return nil, errors.New("table row lacks verified source, hard stable layout or exact asset identity")
			}
			if origin != "" && origin != a.SourceEvidence.Origin {
				return nil, errors.New("unrelated documents cannot share a table")
			}
			origin = a.SourceEvidence.Origin
			if firstDoc == nil {
				firstDoc = a.SourceEvidence
				first = k
			}
			latest := int64(-1)
			matched := false
			for _, an := range a.Anchors {
				latest = max(latest, an.Frame)
				if an.Words == r.Anchor && an.Frame == w.Start {
					matched = true
				}
			}
			proof := m.ProjectProof.Window
			sameAnchor := m.Anchor == r.Anchor
			if localLedger && proof != nil && proof.Trigger != "" {
				sameAnchor = proof.Trigger == r.Anchor
			}
			if !matched || latest != w.Start || !sameAnchor || proof == nil || proof.Open == nil || proof.Until == nil || proof.Ready == nil || proof.Close == nil || *proof.Open != w.Start || *proof.Close != w.End || *proof.Until > w.End || *proof.Ready != w.Start || *proof.Until-*proof.Ready < briefReadFrames(m) {
				return nil, fmt.Errorf("cue %d table disclosure or hold does not match approved words and stable window", k)
			}
			d := a.SourceEvidence.Display
			if err := d.ValidateFields(); err != nil {
				return nil, err
			}
			if localLedger {
				// The spoken issuer introduces attribution, not an early report
				// value. Only independently bound non-claim bibliographic copy can
				// earn its own measured lead; otherwise charge its late reading.
				q := edit.Captions[*g.Intro]
				if lead, ok := clock.window(*g.Intro, t.Title, q.StartFrame, q.EndFrame); ok && lead.First < w.Start {
					t.Open = lead.First
					need := 20 + 2*(readingUnits(t.Title)+readingUnits(d.Source))
					if safeLedgerAttribution(d) && w.Start-t.Open >= need {
						t.LedgerSource = d.Source
						t.LeadUntil = min(w.Start, t.Open+need+8)
					}
				}
				if err := validatePhoneLedgerReading(m, d, t.Title, displays, t.Open, t.LeadUntil, t.LedgerSource != ""); err != nil {
					return nil, fmt.Errorf("cue %d: %w", k, err)
				}
			} else if err := validateSourceReading(m, d, displays); err != nil {
				return nil, err
			}
			row := videoingest.SourceTableRow{Asset: w.Asset, Reveal: w.Start, Until: w.End}
			if len(rules) > 0 && rules[0].RhetoricalPresentation != nil && rules[0].RhetoricalPresentation.Recovery == templaterules.EditorialRecoveryV1 {
				row.Treatment, err = sourceMetricTreatment(a, r.Anchor, edit.Captions[k].Text)
				if err != nil {
					return nil, fmt.Errorf("cue %d: %w", k, err)
				}
			}
			t.Rows = append(t.Rows, row)
			delete(required, k)
			prev = k
		}
		for _, w := range windows {
			if w.Start >= t.Rows[len(t.Rows)-1].Until || w.End <= t.Open {
				continue
			}
			if !slices.ContainsFunc(t.Rows, func(r videoingest.SourceTableRow) bool { return r.Asset == w.Asset }) {
				return nil, errors.New("table would cover another approved visual")
			}
		}
		t.Context, err = bindTableContext(g.Context, *g.Intro, first, t.Rows[0].Reveal, firstDoc.Display, clock)
		if err != nil {
			return nil, err
		}
		// An empty shell may introduce the immediately following disclosure, never
		// bridge unrelated narration. Its deadline comes from this speech clock.
		nextFact := first
		if g.Context != nil {
			nextFact = *g.Context.Cue
		}
		if nextFact > *g.Intro+1 || g.Context != nil && first > nextFact+1 {
			return nil, errors.New("unchanged table would cross intervening speech: clear the opening title and re-enter at the ledger phrase")
		}
		// The neutral header has its own lifetime. A later number is not a
		// reason to park an empty ledger over several seconds of narration.
		if t.Rows[0].Reveal > t.Open && t.LeadUntil == 0 {
			t.LeadUntil = min(t.Rows[0].Reveal, edit.Captions[*g.Intro].EndFrame, t.Open+24+4*readingUnits(t.Title))
		}
		out = append(out, t)
	}
	if len(required) > 0 {
		return nil, errors.New("missing table for a mandatory primary-source shot; screenshots cannot fill in")
	}
	return out, nil
}

// The authored ledger uses separate, fixed bands: it does not repeat the old
// documentary title/metadata. A readable neutral title can be preintroduced;
// this never buys time for the late value or changes its required cue.
func safeLedgerAttribution(d videoingest.SourceEvidenceScene) bool {
	return d.Source != "" && !strings.ContainsAny(d.Source, "%％$¥€") &&
		(d.Value == "" || !strings.Contains(d.Source, d.Value)) &&
		(d.Period == "" || !strings.Contains(d.Source, d.Period)) &&
		(d.Context == "" || !strings.Contains(d.Source, d.Context))
}

func validatePhoneLedgerReading(m audienceMoment, d videoingest.SourceEvidenceScene, title string, captions []videoingest.DisplayCaption, opening, leadUntil int64, attributionRead bool) error {
	w := m.ProjectProof.Window
	start, end := *w.Ready, *w.Until
	fields := []string{d.Metric, d.Value, d.Period, d.Context}
	lead := min(start, leadUntil) - opening
	if !attributionRead || lead < 20+2*(readingUnits(title)+readingUnits(d.Source)) {
		fields = append(fields, d.Source)
		if lead < 24+4*readingUnits(title) {
			fields = append(fields, title)
		}
	}
	if d.Job == videoingest.EvidenceCompare {
		fields = append(fields, d.PriorPeriod, fmt.Sprint(d.PriorTenths), fmt.Sprint(d.CurrentTenths), d.ComparisonChange())
	}
	base, comp := sourceFieldReadingFrames(fields, captions, start, end)
	if d.Job == videoingest.EvidenceCompare {
		base += 6
	}
	if end-start < max(base+comp, briefReadFrames(m)) {
		return fmt.Errorf("native ledger requires %d stable frames for its visible value, fields and captions; has %d", max(base+comp, briefReadFrames(m)), end-start)
	}
	return nil
}

// The strongest pre-row evidence is not a new material: when the narration
// names the locked document/publisher, advance the existing table. Match an
// exact utterance (not arbitrary related text), and never read the period off
// a future data row before it is spoken.
func bindTableContext(authored *projectSpokenContext, intro, first int, reveal int64, doc videoingest.SourceEvidenceScene, c directorClock) (*videoingest.SourceTableContext, error) {
	publisher, _, _ := strings.Cut(doc.Source, "·")
	var actual *projectSpokenContext
	// A speaker may mention the institution earlier while discussing another
	// subject. Only its contiguous fact lead, before first disclosure, is
	// allowed to update this table.
	for i := intro; i < first && i < len(c.Cues); i++ {
		q := c.Cues[i]
		if !exactBriefAnchor(q.Text, publisher) {
			continue
		}
		// Do not transform a name-drop into a document claim unless it explicitly
		// reports a date, source, or data in that cue.
		if directorUncertainty.MatchString(q.Text) {
			continue
		}
		period := spokenTablePeriod(q.Text, doc.Period)
		if period == "" && !strings.Contains(q.Text, "数据") && !strings.Contains(q.Text, "报表") && !strings.Contains(q.Text, "公布") && !strings.Contains(q.Text, "source") {
			continue
		}
		n := i
		actual = &projectSpokenContext{Cue: &n, Publisher: publisher, Period: period}
		break
	}
	if actual == nil && authored == nil {
		return nil, nil
	}
	if actual == nil || authored == nil || !sameRecipeJSON(actual, authored) {
		return nil, errors.New("source-table lead needs verified publisher and period cues; an unchanged shell cannot cover that evidence beat")
	}
	q := c.Cues[*actual.Cue]
	w, ok := c.window(*actual.Cue, actual.Publisher, q.StartFrame, q.EndFrame)
	if !ok || w.First+18 > reveal {
		return nil, errors.New("table publisher has no verified readable spoken lead")
	}
	out := &videoingest.SourceTableContext{PublisherFrame: w.First}
	if actual.Period != "" {
		d, ok := c.window(*actual.Cue, actual.Period, q.StartFrame, q.EndFrame)
		if !ok || d.First < w.First+18 || d.First+24 > reveal {
			return nil, errors.New("table source and reporting period need distinct readable approved spoken onsets")
		}
		out.PeriodFrame = &d.First
		matches := tableSpokenDate.FindStringSubmatch(actual.Period)
		out.Period = fmt.Sprintf("%d年%d月", tableDateNumber(matches[1]), tableDateNumber(matches[2]))
		if matches[3] == "末" {
			out.Period += "末"
		} else if matches[3] != "" {
			out.Period += fmt.Sprintf("%d日", tableDateNumber(matches[3]))
		}
	}
	return out, nil
}

var tableSpokenDate = regexp.MustCompile(`([0-9零〇一二三四五六七八九]{4})年([0-9一二三四五六七八九十]{1,2})月(末|[0-9一二三四五六七八九十廿]{1,3}日)?`)
var tableSourceDate = regexp.MustCompile(`([0-9]{4})[.年/-]([0-9]{1,2})[.月/-]?(末|[0-9]{1,2}日?)?`)

func spokenTablePeriod(text, verified string) string {
	doc := tableSourceDate.FindStringSubmatch(verified)
	if len(doc) == 0 {
		return ""
	}
	for _, s := range tableSpokenDate.FindAllStringSubmatch(text, -1) {
		if tableDateNumber(s[1]) != tableDateNumber(doc[1]) || tableDateNumber(s[2]) != tableDateNumber(doc[2]) {
			continue
		}
		if s[3] == "末" && doc[3] != "末" {
			end := time.Date(tableDateNumber(s[1]), time.Month(tableDateNumber(s[2])+1), 0, 0, 0, 0, 0, time.UTC).Day()
			if tableDateNumber(doc[3]) != end {
				continue
			}
		} else if s[3] != "" && s[3] != "末" && tableDateNumber(s[3]) != tableDateNumber(doc[3]) {
			continue
		}
		return s[0]
	}
	return ""
}

func tableDateNumber(s string) int {
	s = strings.TrimSuffix(s, "日")
	if n, e := strconv.Atoi(s); e == nil {
		return n
	}
	digits := "零一二三四五六七八九"
	decode := func(x rune) int {
		if x == '〇' {
			x = '零'
		}
		return slices.Index([]rune(digits), x)
	}
	n := 0
	for _, x := range s {
		if x == '十' || x == '廿' {
			if n == 0 {
				n = 1
			}
			if x == '廿' {
				n = 2
			}
			n *= 10
			continue
		}
		d := decode(x)
		if d < 0 {
			return -1
		}
		if strings.ContainsAny(s, "十廿") {
			n += d
		} else {
			n = n*10 + d
		}
	}
	if s == "" {
		return -1
	}
	return n
}

// Only native table rows with a frozen per-cue plan can retain an effect-free
// table across narration. compileEditorialWindows independently checks the
// withheld, pinned material offer has this exact hold-through boundary.
func staticSpokenTableHold(p paragraphVisualPlan, x paragraphImageSlot) bool {
	if x.HoldThrough == nil || x.Presentation != "" || x.Use != "source_evidence" ||
		p.SourcePresentation != spokenTablePolicy || p.CoverageInventory == nil || x.Cue < 0 ||
		*x.HoldThrough <= x.Cue || *x.HoldThrough > x.Cue+2 || *x.HoldThrough >= len(p.CueActions) {
		return false
	}
	a := p.CueActions[x.Cue]
	if a.Material != "evidence" || a.Kind != cueScene || a.Subject == "" || a.Exit != "approved_hold" {
		return false
	}
	row := false
	for _, t := range p.SpokenTables {
		if slices.ContainsFunc(t.Rows, func(r projectSpokenRow) bool { return r.Cue != nil && *r.Cue == x.Cue }) {
			row = true
			break
		}
	}
	for i := x.Cue + 1; i <= *x.HoldThrough; i++ {
		c := p.CueActions[i]
		if c.Kind != cueContinue || c.Material != "" || c.Subject != a.Subject || c.In != nil || c.Out != nil {
			return false
		}
	}
	return row
}

type spokenRowOnset struct {
	Anchor string
	Frame  int64
}

// Rows have already passed the independent disclosure and source-asset gate.
// Carry only their exact authored-and-approved word into the existing clock;
// never modify general numeric windows or let a different phrase inherit it.
func withSpokenTableClock(c directorClock, p paragraphVisualPlan, edit videoingest.EditingPlan, tables []videoingest.SourceTable) directorClock {
	if len(tables) == 0 || len(tables) != len(p.SpokenTables) || p.SourcePresentation != spokenTablePolicy || p.CoverageInventory == nil {
		return c
	}
	c.tableOnsets = map[int]spokenRowOnset{}
	for i, t := range tables {
		authored := p.SpokenTables[i]
		if len(t.Rows) != len(authored.Rows) {
			continue
		}
		for j, r := range t.Rows {
			a := authored.Rows[j]
			if a.Cue == nil || *a.Cue < 0 || *a.Cue >= len(c.Cues) || r.Asset < 1 || r.Asset > len(edit.Assets) {
				continue
			}
			q := c.Cues[*a.Cue]
			asset := edit.Assets[r.Asset-1]
			if asset.Start == q.StartFrame && asset.End == q.EndFrame && asset.Text == q.Text &&
				exactBriefAnchor(q.Text, a.Anchor) && r.Reveal >= q.StartFrame && r.Reveal < q.EndFrame {
				if _, duplicate := c.tableOnsets[*a.Cue]; duplicate {
					// The finalized table binder disallows more than one row per cue.
					// Refuse the whole override on any inconsistent replay.
					c.tableOnsets = nil
					return c
				}
				c.tableOnsets[*a.Cue] = spokenRowOnset{Anchor: a.Anchor, Frame: r.Reveal}
			}
		}
	}
	return c
}
