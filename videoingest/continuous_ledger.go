package videoingest

import (
	"fmt"
	"html"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/templaterules"
)

// The evidence surface occupies only the foreground band below the sampled
// presenter and above the existing caption track. Both axes stay even for the
// real decoder's 4:2:0 phone crop. No claim is made about arbitrary faces.
func continuousLedgerBox(row bool) SceneBox {
	h := 88
	if row {
		h = 208
	}
	return SceneBox{X: 24, Y: 804, W: 672, H: h}
}

func continuousLedgerSVG(title string, d *SourceEvidenceScene, p templaterules.Palette, earlySource string) string {
	var b strings.Builder
	box := continuousLedgerBox(d != nil)
	estimate := func(text string, px int) int {
		width := 0
		for _, r := range text {
			width += px * 62 / 100
			if unicode.Is(unicode.Han, r) {
				width += px - px*62/100
			}
		}
		return width
	}
	width := 654
	if d == nil {
		width = min(654, max(252, 62+max(estimate(title, 40), estimate(earlySource, 29))))
	}
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d" font-family="Noto Sans CJK SC,sans-serif">
<defs><linearGradient id="surface" x1="0" y1="0" x2="1" y2=".65"><stop stop-color="#122129" stop-opacity=".94"/><stop offset=".69" stop-color="%s" stop-opacity=".90"/><stop offset="1" stop-color="#1B2024" stop-opacity=".80"/></linearGradient>
<linearGradient id="edge"><stop stop-color="#D6B288" stop-opacity=".60"/><stop offset=".45" stop-color="#A9C8BC" stop-opacity=".37"/><stop offset="1" stop-color="#A9C8BC" stop-opacity="0"/></linearGradient>
<linearGradient id="contact"><stop stop-color="#070D15" stop-opacity=".46"/><stop offset="1" stop-color="#070D15" stop-opacity="0"/></linearGradient></defs>
<rect x="11" y="13" width="%d" height="%d" rx="22" fill="url(#contact)"/><rect x="5" y="4" width="%d" height="%d" rx="18" fill="url(#surface)"/>
<path d="M22 5H%d" stroke="url(#edge)" stroke-width="2"/><path d="M14 25v22" stroke="#B59470" opacity=".86" stroke-width="3" stroke-linecap="round"/>`,
		box.W, box.H, box.W, box.H, p.Background, width+1, box.H-12, width, box.H-12, width-21)
	label := func(x, y, size, weight int, color, copy string, maxWidth int) {
		stretch := ""
		if estimate(copy, size) > maxWidth {
			stretch = fmt.Sprintf(` textLength="%d" lengthAdjust="spacingAndGlyphs"`, maxWidth)
		}
		fmt.Fprintf(&b, `<text x="%d" y="%d" font-size="%d" font-weight="%d" fill="%s"%s>%s</text>`, x, y, size, weight, color, stretch, html.EscapeString(copy))
	}
	label(31, 40, 40, 690, p.Primary, title, 460)
	if d != nil {
		label(518, 38, 28, 650, p.Body, "原文数据", 118)
		b.WriteString(`<path d="M30 53H629 M30 114H629 M30 157H629" stroke="url(#edge)" stroke-width="1"/>`)
		value, period := d.Value, d.Period
		if d.Job == EvidenceCompare {
			value = sourceEvidenceAmount(d.PriorTenths) + " → " + sourceEvidenceAmount(d.CurrentTenths) + " (" + d.ComparisonChange() + ")"
			period = d.PriorPeriod + " → " + period
		}
		label(31, 97, 36, 700, p.Primary, d.Metric, 330)
		label(388, 99, 50, 740, p.Accent, value, 240)
		label(31, 144, 32, 535, p.Primary, period+" · "+d.Context, 598)
		label(31, 184, 29, 510, p.Body, d.Source, 598)
	} else if earlySource != "" {
		label(31, 76, 29, 510, p.Body, earlySource, width-46)
	}
	b.WriteString("</svg>")
	return b.String()
}
