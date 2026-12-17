package main

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type observedFactsApproval struct {
	Schema    string `json:"schema"`
	SourceSHA string `json:"narration_source_sha256"`
	PDFSHA    string `json:"pdf_sha256"`
	Page      int    `json:"pdf_page"`
	Date      string `json:"as_of"`
	URL       string `json:"source_url"`
}
type observedFacts struct {
	Approval                   observedFactsApproval `json:"approval"`
	PDF                        artifact.Ref          `json:"pdf"`
	Date, Total, First, Second string
}

var treasuryPDFURL = regexp.MustCompile(`^https://fiscaldata\.treasury\.gov/static-data/published-reports/combined-statements/cs[0-9]{4}/[0-9]{4}_cs-final\.pdf$`)
var observedDateLine = regexp.MustCompile(`BALANCE\s+BALANCE[\s\S]{0,200}?September 30, ([0-9]{4})\s+September 30, [0-9]{4}`)
var treasuryDollarValue = regexp.MustCompile(`[0-9]{1,3}(?:,[0-9]{3})+\.[0-9]{2}`)

func loadObservedFacts(ctx context.Context, store artifact.Store, proof, pdf, sourceSHA string) (*observedFacts, error) {
	var a observedFactsApproval
	raw, err := os.ReadFile(proof)
	if err != nil || len(raw) > 4096 || decodeNarrative(raw, &a) != nil || a.Schema != "agentfactory.observed-fiscal-facts/v1" || a.SourceSHA != sourceSHA || !validDecisionSHA256(a.PDFSHA) || a.Page < 1 || a.Page > 800 || !treasuryPDFURL.MatchString(a.URL) {
		return nil, errors.New("facts approval must pin an official statement page, date and exact narration source")
	}
	f, err := os.Open(pdf)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() < 1024 || stat.Size() > 48<<20 {
		return nil, errors.New("fiscal facts PDF is not a bounded local file")
	}
	data, err := os.ReadFile(pdf)
	if err != nil || int64(len(data)) != stat.Size() || digest(data) != a.PDFSHA {
		return nil, errors.New("official PDF differs from approved bytes")
	}
	out, err := extractObservedFacts(ctx, a, data)
	if err != nil {
		return nil, err
	}
	out.PDF, err = store.Put(ctx, strings.NewReader(string(data)), "application/pdf")
	return &out, err
}

func extractObservedFacts(ctx context.Context, a observedFactsApproval, data []byte) (observedFacts, error) {
	if a.Page < 1 || a.Page > 800 || !treasuryPDFURL.MatchString(a.URL) {
		return observedFacts{}, errors.New("unsupported official statement reference")
	}
	text, err := extractStatementPage(ctx, data, a.Page)
	if err != nil {
		return observedFacts{}, err
	}
	return parseObservedFacts(a, text)
}
func extractStatementPage(ctx context.Context, data []byte, n int) (string, error) {
	page := strconv.Itoa(n)
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-f", page, "-l", page, "-", "-")
	cmd.Stdin = strings.NewReader(string(data))
	text, err := cmd.Output()
	if err != nil || len(text) > 128<<10 {
		return "", errors.New("could not extract approved PDF statement page")
	}
	return string(text), nil
}

func parseObservedFacts(a observedFactsApproval, text string) (observedFacts, error) {
	out := observedFacts{Approval: a}
	date := observedDateLine.FindStringSubmatch(text)
	if len(date) != 2 || a.Date != date[1]+"-09-30" {
		return out, errors.New("approved statement date is not the first dated balance column")
	}
	out.Date = date[1]
	rows := []struct {
		needle string
		dst    *string
	}{{"Debt Held by the Public", &out.First}, {"Intragovernmental Holdings", &out.Second}, {"Total Treasury securities outstanding", &out.Total}}
	for _, r := range rows {
		for _, l := range strings.Split(text, "\n") {
			if i := strings.Index(l, r.needle); i >= 0 {
				value := treasuryDollarValue.FindString(l[i+len(r.needle):])
				if value == "" || *r.dst != "" {
					return out, fmt.Errorf("ambiguous first-column row %s", r.needle)
				}
				*r.dst = value
			}
		}
		if *r.dst == "" {
			return out, fmt.Errorf("missing first-column row %s", r.needle)
		}
	}
	return out, nil
}

var spokenTrillion = regexp.MustCompile(`(?:约)?([零一二三四五六七八九十]{1,4})(?:点([零一二三四五六七八九]{1,3}))?万亿(?:美元)?`)

const chineseDigitSet = "零一二三四五六七八九"

func observedTrillionQuote(cue, dollars string) (string, error) {
	m := spokenTrillion.FindAllStringSubmatch(cue, 2)
	if len(m) != 1 {
		return "", errors.New("cue does not carry one unambiguous approved trillion amount")
	}
	x := m[0]
	digits := []rune(chineseDigitSet)
	digit := func(r rune) int {
		for i, d := range digits {
			if r == d {
				return i
			}
		}
		return -1
	}
	integer := 0
	parts := []rune(x[1])
	switch len(parts) {
	case 1:
		if parts[0] == '十' {
			integer = 10
		} else {
			integer = digit(parts[0])
		}
	case 2:
		if parts[0] == '十' {
			integer = 10 + digit(parts[1])
		} else if parts[1] == '十' {
			integer = digit(parts[0]) * 10
		} else {
			return "", errors.New("unsupported spoken number")
		}
	case 3:
		if parts[1] != '十' {
			return "", errors.New("unsupported spoken number")
		}
		integer = 10*digit(parts[0]) + digit(parts[2])
	default:
		return "", errors.New("unsupported spoken number")
	}
	place := int64(1)
	spoken := int64(integer)
	for _, r := range x[2] {
		place *= 10
		spoken = spoken*10 + int64(digit(r))
	}
	v, ok := new(big.Rat).SetString(strings.ReplaceAll(dollars, ",", ""))
	if !ok || v.Sign() <= 0 || spoken < 1 {
		return "", errors.New("invalid dated dollar amount")
	}
	v.Mul(v, big.NewRat(place, 1_000_000_000_000))
	// Numerical precision follows the spoken approximation, not the source's cents.
	v.Add(v, big.NewRat(1, 2))
	got := new(big.Int).Quo(v.Num(), v.Denom())
	if !got.IsInt64() || got.Int64() != spoken {
		return "", errors.New("spoken amount disagrees with the statement at spoken rounding")
	}
	return x[0], nil
}

func observedDateQuote(f *observedFacts, p videoingest.EditingPlan, common int) (narrativePresentationCue, error) {
	var b strings.Builder
	digits := []rune(chineseDigitSet)
	for _, r := range f.Date {
		if r < '0' || r > '9' {
			return narrativePresentationCue{}, errors.New("invalid statement year")
		}
		b.WriteRune(digits[r-'0'])
	}
	q := b.String() + "年九月末"
	for i := max(0, common-3); i < common; i++ {
		if strings.Contains(p.Captions[i].Text, q) {
			return narrativePresentationCue{Cue: i, Quote: p.Captions[i].Text}, nil
		}
	}
	return narrativePresentationCue{}, errors.New("dated official fact has not been introduced by an approved earlier cue")
}

type observedFactBook struct {
	dateCue                        int
	dateText, total, first, second string
}

func bindObservedFactBook(p videoingest.EditingPlan, a replicaComparisonApproval) (observedFactBook, error) {
	var b observedFactBook
	f := a.Facts
	if f == nil {
		return b, nil
	}
	if _, err := comparisonCue(p, a.Common); err != nil {
		return b, err
	}
	if _, err := comparisonCue(p, a.First.Cue); err != nil {
		return b, err
	}
	if _, err := comparisonCue(p, a.Second.Cue); err != nil {
		return b, err
	}
	if len(f.Date) != 4 || !strings.Contains(a.First.Cue.Quote, "公众持有") || !strings.Contains(a.Second.Cue.Quote, "内部账户持有") || !strings.Contains(a.Common.Quote, "国债") {
		return b, errors.New("statement rows do not match the approved spoken categories/scope")
	}
	date, err := observedDateQuote(f, p, a.Common.Cue)
	if err != nil {
		return b, err
	}
	b.dateCue = date.Cue
	b.dateText = regexp.MustCompile(`[零一二三四五六七八九]{4}年九月末`).FindString(date.Quote)
	if b.dateText == "" || len([]rune(b.dateText)) > 13 {
		return b, errors.New("dated source needs a bounded exact display excerpt")
	}
	if b.total, err = observedTrillionQuote(a.Common.Quote, f.Total); err != nil {
		return b, err
	}
	if !strings.HasSuffix(b.total, "美元") {
		return b, errors.New("source did not establish the statement unit")
	}
	if b.first, err = observedTrillionQuote(a.First.Cue.Quote, f.First); err != nil {
		return b, err
	}
	if b.second, err = observedTrillionQuote(a.Second.Cue.Quote, f.Second); err != nil {
		return b, err
	}
	return b, nil
}

type observedFactLayer struct {
	kind  string
	cue   int
	layer videoingest.SceneLayer
}

func (b observedFactBook) stage(a replicaComparisonApproval, s string) []observedFactLayer {
	if a.Facts == nil {
		return nil
	}
	x := func(cue, y int, text string) observedFactLayer {
		return observedFactLayer{cue: cue, layer: videoingest.SceneLayer{Kind: "text", Text: text, Color: "#F6D99F", Box: videoingest.SceneBox{X: 275, Y: y, W: 405, H: 44}}}
	}
	date := x(b.dateCue, 515, b.dateText)
	date.kind = videoingest.StoryboardDateCarry
	layers := []observedFactLayer{x(a.Common.Cue, 465, "国债余额"), date, x(a.Common.Cue, 558, b.total)}
	if s != "establish" {
		layers = append(layers, x(a.First.Cue.Cue, 672, b.first))
	}
	if s == "second" {
		layers = append(layers, x(a.Second.Cue.Cue, 790, b.second))
	}
	return layers
}
