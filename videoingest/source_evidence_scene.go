package videoingest

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/fineassets"
)

const (
	EvidenceForward   = "forward_target"
	EvidenceActual    = "reported_result"
	EvidenceOperation = "operating_metric"
	EvidenceIndex     = "index_definition"
	EvidenceCompare   = "period_comparison"
)

// SourceEvidenceScene contains only host-verified, typed data and original
// source pixels. It never accepts markup, scripts, styles or network URLs.
type SourceEvidenceScene struct {
	PublisherAsTitle bool `json:"publisher_as_title,omitempty"`

	Job           string `json:"job"`
	Title         string `json:"title"`
	Source        string `json:"source"`
	Period        string `json:"period"`
	Metric        string `json:"metric"`
	Value         string `json:"value,omitempty"`
	Context       string `json:"context"`
	PriorPeriod   string `json:"prior_period,omitempty"`
	PriorTenths   int64  `json:"prior_tenths,omitempty"`
	CurrentTenths int64  `json:"current_tenths,omitempty"`
	Crop          []byte `json:"source_pixels"`
	CropSHA       string `json:"source_pixels_sha256"`
}

func IsSourceEvidenceJob(s string) bool {
	switch s {
	case EvidenceForward, EvidenceActual, EvidenceOperation, EvidenceIndex, EvidenceCompare:
		return true
	default:
		return false
	}
}

func evidenceText(s string, max int) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) == s && utf8.RuneCountInString(s) <= max && s != "" &&
		!strings.ContainsAny(s, "\u0000\r\n")
}

func (e SourceEvidenceScene) Validate() error {
	if err := e.ValidateFields(); err != nil {
		return err
	}
	if !fineassets.ValidImage(e.CropSHA, e.Crop) {
		return errors.New("missing or corrupt original evidence row")
	}
	return nil
}

func (e SourceEvidenceScene) ValidateFields() error {
	if !IsSourceEvidenceJob(e.Job) || !evidenceText(e.Title, 20) || !evidenceText(e.Source, 30) ||
		!evidenceText(e.Period, 24) || !evidenceText(e.Metric, 20) || !evidenceText(e.Context, 38) {
		return errors.New("evidence job needs publisher, period/scope, metric and qualification")
	}
	if e.PublisherAsTitle && !e.CanUsePublisherTitle() {
		return errors.New("compact publisher heading would lose or clip the original title")
	}
	if e.Job == EvidenceCompare {
		if !evidenceText(e.PriorPeriod, 18) || e.PriorPeriod == e.Period || e.PriorTenths <= 0 ||
			e.CurrentTenths <= 0 || e.PriorTenths > 1e12 || e.CurrentTenths > 1e12 || e.Value != "" {
			return errors.New("period comparison needs two different approved periods and exact source amounts")
		}
	} else if !evidenceText(e.Value, 18) || e.PriorPeriod != "" || e.PriorTenths != 0 || e.CurrentTenths != 0 {
		return errors.New("single evidence job has missing or incompatible value")
	}
	return nil
}

// Only an exact leading publisher name may be deduplicated. The complete
// publisher/record label is rendered, not a shorter edited value or qualifier.
func (e SourceEvidenceScene) CanUsePublisherTitle() bool {
	if e.Title == "" || strings.IndexFunc(e.Title, func(r rune) bool { return !unicode.IsLetter(r) }) >= 0 {
		return false
	}
	issuer := e.Source
	if venue, name, ok := strings.Cut(e.Source, " · "); ok && IsHKEXEvidenceVenue(venue) {
		issuer = name
	}
	trailing, ok := strings.CutPrefix(issuer, e.Title)
	if !ok || trailing == "" {
		return false
	}
	isSourceDescriptor := func(s string) bool {
		s = strings.TrimSpace(strings.ToLower(s))
		for _, d := range []string{"投资者日", "官方公告", "港交所公告", "财报", "年度报告", "季度报告", "报告第", "investor day", "annual report", "quarterly report", "· ", "— "} {
			if strings.HasPrefix(s, d) {
				return true
			}
		}
		return false
	}
	match := isSourceDescriptor(trailing)
	// The exact leading name remains in the rendered source label. Permit a
	// literal organizational suffix before the source descriptor, never an
	// arbitrary intervening word, edited name or guessed abbreviation.
	for _, suffix := range []string{"国际", "集团", "控股", "股份有限公司", "有限公司", "公司", " Inc.", " Ltd."} {
		if rest, ok := strings.CutPrefix(trailing, suffix); ok {
			match = match || isSourceDescriptor(rest)
		}
	}
	width := 0
	for _, r := range e.Source {
		width += 19
		if r > 127 {
			width += 13
		}
	}
	return match && width <= 600
}

func IsHKEXEvidenceVenue(s string) bool {
	switch strings.ToLower(s) {
	case "港交所", "香港交易所", "hkex":
		return true
	}
	return false
}

func (e SourceEvidenceScene) PublisherHeading() TableState {
	return TableState{SVG: fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="624" height="56" viewBox="0 0 624 56"><rect x="0" y="0" width="624" height="56" fill="#1a3040"/><text x="12" y="38" fill="#f4fbfe" font-family="Noto Sans CJK SC,sans-serif" font-size="32">%s</text></svg>`, html.EscapeString(e.Source))}
}

func SourcePublisherHeadingBox() SceneBox { return SceneBox{X: 48, Y: 324, W: 624, H: 56} }

func (e SourceEvidenceScene) ComparisonChange() string {
	if e.PriorTenths <= 0 {
		return ""
	}
	n := (e.CurrentTenths - e.PriorTenths) * 1000
	sgn := "+"
	if n < 0 {
		sgn, n = "−", -n
	}
	n = (n + e.PriorTenths/2) / e.PriorTenths
	return fmt.Sprintf("%s%d.%d%%", sgn, n/10, n%10)
}

func sourceEvidenceAmount(v int64) string {
	t := fmt.Sprintf("%d", v/10)
	for i := len(t) - 3; i > 0; i -= 3 {
		t = t[:i] + "," + t[i:]
	}
	return fmt.Sprintf("%s.%d", t, v%10)
}

func SourceEvidenceBoxes(inset bool) (SceneBox, SceneBox) {
	original := SceneBox{X: 48, Y: 641, W: 624, H: 325}
	if inset {
		return original, SceneBox{X: 36, Y: 48, W: 154, H: 154, Radius: 77}
	}
	return original, FullScenePresenter()
}

// One full-bleed study surface and a reusable original-row rail. Variations
// follow typed editorial jobs instead of reusing an interchangeable KPI card.
func compileSourceEvidenceScene(b *strings.Builder, r PrivateImageRange, i int) {
	e := r.EvidenceScene
	id := fmt.Sprintf("scene-%03d-evidence-study", i)
	x := html.EscapeString
	ink, accent, strap := "#112731", "#8fefe3", "已报告结果"
	switch e.Job {
	case EvidenceForward:
		ink, accent, strap = "#111d36", "#ffd290", "前瞻目标 · 不是当季实绩"
	case EvidenceOperation:
		ink, accent, strap = "#11292b", "#9df0cd", "经营指标 · 产能口径"
	case EvidenceIndex:
		ink, accent, strap = "#15233c", "#bed9ff", "市场指标 · 股价表现"
	case EvidenceCompare:
		ink, accent, strap = "#112b32", "#8de8e5", "同一口径 · 两期对照"
	}
	title := fmt.Sprintf(`<h2 style="font-size:42px;line-height:1.2;margin:13px 0 4px">%s</h2>`, x(e.Title))
	if e.PublisherAsTitle {
		title = `<div style="height:56px;margin:13px 0 4px" aria-hidden="true"></div>`
	}
	fmt.Fprintf(b, `<section id="%s" class="clip" data-start="%s" data-duration="%s" data-track-index="31" data-layout-allow-overlap="true" data-evidence-job="%s" style="left:0;top:0;width:720px;height:1280px;z-index:2;background:radial-gradient(ellipse at 26%% 15%%,%s 0%%,#0b202b 58%%,#081723 100%%);color:#f4fbfe;overflow:hidden">
<aside aria-hidden="true" style="position:absolute;right:0;top:108px;width:228px;height:158px;opacity:.55;border-top:1px solid %s;background:repeating-linear-gradient(-38deg,transparent 0 23px,#ffffff24 24px,transparent 25px 48px)"></aside>
<header style="position:absolute;left:230px;right:48px;top:82px;text-align:right;font-size:23px;letter-spacing:3px;color:%s">原始资料 / 证据</header>
<div style="position:absolute;left:48px;right:48px;top:265px;border-top:2px solid %s;padding-top:24px">
<div style="font-size:25px;letter-spacing:2.5px;color:%s">%s</div>
%s
<div style="font-size:24px;color:#a8c1c7">%s</div></div>`, id, hfSeconds(r.Start), hfSeconds(r.End-r.Start), e.Job, ink, accent, accent, accent, accent, strap, title, x(e.Period))
	if e.Job == EvidenceCompare {
		fmt.Fprintf(b, `<div style="position:absolute;left:48px;right:48px;top:438px;display:grid;grid-template-columns:1fr 1fr 1fr;column-gap:12px;align-items:end;border-bottom:1px solid #ffffff55;padding-bottom:24px">
<div style="border-left:1px solid #ffffff55;padding-left:12px;color:#acc0c5;font-size:24px">%s<br><strong style="color:#eff5f5;font-size:46px">%s</strong></div>
<div style="border-left:1px solid #ffffff55;padding-left:12px;color:%s;font-size:24px">%s<br><strong style="font-size:46px">%s</strong></div>
<div style="border-left:1px solid #ffffff55;padding-left:12px;color:%s;font-size:24px">环比（计算）<br><strong style="font-size:46px">%s</strong></div></div>
<div style="position:absolute;left:48px;right:48px;top:572px;color:#c7dde0;font-size:25px">%s　·　%s</div>`, x(e.PriorPeriod), sourceEvidenceAmount(e.PriorTenths), accent, x(e.Period), sourceEvidenceAmount(e.CurrentTenths), accent, e.ComparisonChange(), x(e.Metric), x(e.Context))
	} else {
		fmt.Fprintf(b, `<div style="position:absolute;left:48px;right:48px;top:426px;border:solid #ffffff40;border-width:0 0 1px;padding-bottom:15px">
<div style="font-weight:700;font-size:74px;line-height:1.1;color:%s">%s</div>
<div style="font-size:28px;line-height:1.3;padding-top:9px">%s　·　%s</div></div>`, accent, x(e.Value), x(e.Metric), x(e.Context))
	}
	if e.PublisherAsTitle {
		box := SourcePublisherHeadingBox()
		raw := base64.StdEncoding.EncodeToString([]byte(e.PublisherHeading().SVG))
		fmt.Fprintf(b, `</section><img id="%s-publisher" class="clip" alt="%s" src="data:image/svg+xml;base64,%s" data-start="%s" data-duration="%s" data-track-index="44" data-layout-allow-overlap="true" style="left:%dpx;top:%dpx;width:%dpx;height:%dpx;z-index:39">`, id, x(e.Source), raw, hfSeconds(r.Start), hfSeconds(r.End-r.Start), box.X, box.Y, box.W, box.H)
	} else {
		fmt.Fprintf(b, `<footer style="position:absolute;left:230px;right:48px;top:132px;text-align:right;line-height:1.25;overflow-wrap:anywhere;color:#d6e7ec;font-size:22px">原文摘录　%s</footer></section>`, x(e.Source))
	}
}

func compileSourceEvidencePixels(b *strings.Builder, e *SourceEvidenceScene) {
	fmt.Fprintf(b, `overflow:hidden"><img src="data:image/jpeg;base64,%s" style="display:block;width:100%%;height:100%%;object-fit:fill" alt="经审核的原文摘录"></div></div>`, base64.StdEncoding.EncodeToString(e.Crop))
}
