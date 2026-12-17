package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type observedWindowSource struct {
	Kind string `json:"kind"`
	SHA  string `json:"sha256"`
	URL  string `json:"url"`
}
type observedWindowApproval struct {
	Schema    string                 `json:"schema"`
	SourceSHA string                 `json:"narration_source_sha256"`
	Documents []observedWindowSource `json:"documents"`
}
type observedWindowDoc struct {
	Evidence observedWindowSource `json:"evidence"`
	Blob     artifact.Ref         `json:"blob"`
}
type observedWindows struct {
	Documents []observedWindowDoc `json:"documents"`
}
type observedWindowSpec struct {
	kind, url, mime, trigger, headline, detail string
	witnesses                                  []string
}

var observedWindowSources = []observedWindowSpec{
	{"foreign_holders", "https://ticdata.treasury.gov/resource-center/data-chart-center/tic/Documents/slt_table5.html", "text/html", "国际资本统计", "国际资本统计", "境外持有人", []string{"Major Foreign Holders", "Treasury Securities"}},
	{"auction_bids", "https://www.treasurydirect.gov/auctions/how-auctions-work/", "text/html", "新发国债", "谁愿意买", "多高的收益率", []string{"discount margin", "yield", "competitive"}},
	{"maturity_refinance", "https://fiscaldata.treasury.gov/static-data/published-reports/mspd-entire/MonthlyStatementPublicDebt_Entire_", "application/pdf", "旧债陆续到期", "旧债陆续到期", "续借要付多少利息", []string{"Issue Date", "Maturity Date"}},
}

type observedOfficialExcerpt struct{ source, text string }

var observedWindowExcerpts = map[string][]observedOfficialExcerpt{
	"foreign_holders":    {{"Holdings at end of time period", "期末持有量"}, {"Billions of dollars", "单位：十亿美元"}},
	"auction_bids":       {{"competitive bids based on their rate, yield, or discount margin (from lowest to highest)", "按收益率等从低到高"}, {"highest accepted bid", "最高获接受报价定标"}},
	"maturity_refinance": {{"Issue Date", "发行日期 Issue Date"}, {"Maturity Date", "到期日期 Maturity Date"}},
}
var officialMarkup = regexp.MustCompile(`<[^>]{1,1000}>`)

func normalizeOfficialExcerpt(body string) string {
	return strings.ToLower(strings.Join(strings.Fields(html.UnescapeString(officialMarkup.ReplaceAllString(body, " "))), " "))
}
func observedWindowSpecFor(kind string) (observedWindowSpec, bool) {
	for _, s := range observedWindowSources {
		if s.kind == kind {
			return s, true
		}
	}
	return observedWindowSpec{}, false
}

func verifyObservedWindowSource(ctx context.Context, s observedWindowSpec, d observedWindowSource, raw []byte) error {
	urlOK := s.url == d.URL
	if s.kind == "maturity_refinance" {
		urlOK = regexp.MustCompile(`^https://fiscaldata[.]treasury[.]gov/static-data/published-reports/mspd-entire/MonthlyStatementPublicDebt_Entire_[0-9]{6}[.]pdf$`).MatchString(d.URL)
	}
	if !urlOK || !validDecisionSHA256(d.SHA) || len(raw) < 1024 || len(raw) > 8<<20 || digest(raw) != d.SHA {
		return errors.New("official window bytes and approved source URL/digest differ")
	}
	body := string(raw)
	if s.mime == "application/pdf" {
		text, err := extractStatementPage(ctx, raw, 2)
		if err != nil {
			return err
		}
		body = text
	}
	body = normalizeOfficialExcerpt(body)
	for _, e := range observedWindowExcerpts[s.kind] {
		if !strings.Contains(body, strings.ToLower(e.source)) {
			return fmt.Errorf("missing verifiable official excerpt for %s", s.kind)
		}
	}
	body = strings.ToLower(body)
	for _, mark := range s.witnesses {
		if !strings.Contains(body, strings.ToLower(mark)) {
			return fmt.Errorf("missing independent evidence for %s", s.kind)
		}
	}
	return nil
}
func loadObservedWindowSources(ctx context.Context, store artifact.Store, approval, dir, source string) (*observedWindows, error) {
	if approval == "" {
		return nil, nil
	}
	var a observedWindowApproval
	if err := readNarrativeFile(approval, 8<<10, &a); err != nil {
		return nil, err
	}
	if a.Schema != "agentfactory.observed-window-sources/v1" || a.SourceSHA != source || len(a.Documents) < 1 || len(a.Documents) > len(observedWindowSources) {
		return nil, errors.New("source-specific official documents approval missing")
	}
	out := &observedWindows{}
	seen := map[string]bool{}
	for _, d := range a.Documents {
		spec, known := observedWindowSpecFor(d.Kind)
		if !known || seen[d.Kind] || !validDecisionSHA256(d.SHA) {
			return nil, errors.New("unknown, repeated or unpinned window source")
		}
		seen[d.Kind] = true
		input := filepath.Join(dir, d.SHA)
		info, err := os.Stat(input)
		if err != nil || !info.Mode().IsRegular() || info.Size() < 1024 || info.Size() > 8<<20 {
			return nil, fmt.Errorf("missing approved official evidence %s", d.Kind)
		}
		raw, err := os.ReadFile(input)
		if err != nil {
			return nil, err
		}
		if err := verifyObservedWindowSource(ctx, spec, d, raw); err != nil {
			return nil, err
		}
		ref, err := store.Put(ctx, strings.NewReader(string(raw)), spec.mime)
		if err != nil {
			return nil, err
		}
		out.Documents = append(out.Documents, observedWindowDoc{d, ref})
	}
	return out, nil
}
func verifyObservedWindowSources(ctx context.Context, store artifact.Store, v *observedWindows) error {
	if v == nil {
		return nil
	}
	seen := map[string]bool{}
	for _, d := range v.Documents {
		spec, ok := observedWindowSpecFor(d.Evidence.Kind)
		if !ok || seen[d.Evidence.Kind] || d.Blob.SHA256 != d.Evidence.SHA || d.Blob.MediaType != spec.mime {
			return errors.New("inconsistent observed official sources")
		}
		seen[d.Evidence.Kind] = true
		raw, err := readProductionBlob(ctx, store, d.Blob, 8<<20)
		if err != nil {
			return err
		}
		if err := verifyObservedWindowSource(ctx, spec, d.Evidence, raw); err != nil {
			return err
		}
	}
	return nil
}

type observedWindowResult struct {
	Mechanism string        `json:"mechanism"`
	Intent    string        `json:"intent,omitempty"`
	State     string        `json:"state"`
	Cue       *int          `json:"cue,omitempty"`
	Evidence  *artifact.Ref `json:"evidence,omitempty"`
}

func observedLaterPlan(p videoingest.EditingPlan, after int64, v *observedWindows, enable bool) ([]videoingest.Scene, []observedWindowResult, error) {
	var seq []videoingest.Scene
	var results []observedWindowResult
	last := after
	specs := append([]observedWindowSpec(nil), observedWindowSources...)
	indexFor := func(spec observedWindowSpec) int {
		for i, c := range p.Captions {
			if c.StartFrame >= after && strings.Contains(c.Text, spec.trigger) {
				return i
			}
		}
		return len(p.Captions)
	}
	sort.SliceStable(specs, func(i, j int) bool { return indexFor(specs[i]) < indexFor(specs[j]) })
	for _, spec := range specs {
		result := observedWindowResult{Mechanism: templaterules.PatternSplit, Intent: spec.kind, State: "not_applicable"}
		for i, c := range p.Captions {
			if c.StartFrame < after || !strings.Contains(c.Text, spec.trigger) {
				continue
			}
			if result.Cue != nil {
				return nil, results, errors.New("ambiguous repeated official evidence cue")
			}
			index := i
			result.Cue = &index
		}
		if result.Cue == nil {
			results = append(results, result)
			continue
		}
		if !enable {
			result.State = "unsupported"
			results = append(results, result)
			continue
		}
		if v != nil {
			for _, d := range v.Documents {
				if d.Evidence.Kind == spec.kind {
					r := d.Blob
					result.Evidence = &r
					break
				}
			}
		}
		if result.Evidence == nil {
			result.State = "missing_evidence"
			return nil, append(results, result), fmt.Errorf("missing_evidence: seek exact official source for %s at cue %d", spec.kind, *result.Cue)
		}
		i := *result.Cue
		c := p.Captions[i]
		if c.StartFrame < last || i+1 >= len(p.Captions) || !strings.Contains(c.Text, spec.headline) || !strings.Contains(c.Text, spec.detail) {
			return nil, append(results, result), errors.New("official evidence window does not have a distinct supported source cue and release")
		}
		end := p.Captions[i+1].StartFrame
		if end-c.StartFrame < 30 || end-c.StartFrame > 240 {
			return nil, append(results, result), errors.New("official evidence window duration does not fit approved speech")
		}
		plain, err := replicaPresenterSlots(p.Captions, last, c.StartFrame)
		if err != nil {
			return nil, results, err
		}
		seq = append(seq, plain...)
		g := videoingest.SceneGraphic{Elements: []videoingest.SceneGraphicElement{
			{Kind: "rect", X: 0, Y: 0, Width: 1000, Height: 1000, Color: "#243950", Stroke: "#70A5CA", StrokeWidth: 10},
			{Kind: "rect", X: 56, Y: 152, Width: 888, Height: 216, Color: "#354F6C"},
			{Kind: "text", X: 92, Y: 174, Width: 820, Height: 145, Text: spec.headline, FontSize: 63, Color: "#FFF1D6"},
			{Kind: "rect", X: 125, Y: 380, Width: 750, Height: 223, Color: "#1C344A"},
			{Kind: "text", X: 141, Y: 423, Width: 710, Height: 132, Text: spec.detail, FontSize: 59, Color: "#BFE2F5"},
		}}
		// The third and fourth rows are real extracted source fields, not
		// more caption fragments. Their text is separately typed and bound.
		for j, x := range observedWindowExcerpts[spec.kind] {
			g.Elements = append(g.Elements, videoingest.SceneGraphicElement{Kind: "text", X: 76, Y: 690 + 108*j, Width: 850, Height: 100, Text: x.text, FontSize: 64, Color: "#F6D99F"})
		}

		seq = append(seq, videoingest.Scene{StartFrame: c.StartFrame, EndFrame: end, Background: "#142633", Presenter: videoingest.SceneBox{X: 140, Y: 552, W: 440, H: 442},
			Layers: []videoingest.SceneLayer{{Kind: "infographic", Box: videoingest.SceneBox{X: 42, Y: 37, W: 636, H: 500}, Color: "#243950", Graphic: &g}}})
		last = end
		result.State = "applied"
		results = append(results, result)
	}
	plain, err := replicaPresenterSlots(p.Captions, last, p.Frames)
	return append(seq, plain...), results, err
}

// officialWindowDisplay only projects exact mapped phrases from the verified
// source record whose digest also appears in the same compiled window.
func officialWindowDisplay(p videoingest.EditingPlan, scenes []videoingest.Scene, results []observedWindowResult) []videoingest.SourceDisplayText {
	var text []videoingest.SourceDisplayText
	for _, r := range results {
		if r.State != "applied" || r.Cue == nil || r.Evidence == nil {
			continue
		}
		start := p.Captions[*r.Cue].StartFrame
		for _, s := range scenes {
			if s.StartFrame != start {
				continue
			}
			for _, e := range observedWindowExcerpts[r.Intent] {
				text = append(text, videoingest.SourceDisplayText{Start: start, End: s.EndFrame, Text: e.text, EvidenceSHA: r.Evidence.SHA256})
			}
		}
	}
	return text
}
