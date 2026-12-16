package videoingest

import (
	"html"
	"strings"
	"unicode/utf8"
)

// House typography for common names and abbreviations. This dictionary only
// marks literal text already in an approved caption; it never corrects,
// inserts, deletes, or assigns speech timing to a term. Keep phrases short
// so an indivisible term fits even the large-caption layout.
var captionAtomicNames = []string{
	"台湾积体电路", "英特尔公司", "超微半导体", "SK海力士", "SK 海力士",
	"中芯国际", "长江存储", "三星电子", "西部数据", "英伟达", "台积电",
	"海力士", "高通", "联发科", "英特尔", "英飞凌", "闪迪", "美光",
}

type captionTermRange struct{ from, to int }

func captionTermRanges(text string) []captionTermRange {
	var ranges []captionTermRange
	for i := 0; i < len(text); {
		longest := 0
		for _, term := range captionAtomicNames {
			if len(term) > longest && strings.HasPrefix(text[i:], term) {
				longest = len(term)
			}
		}
		if longest != 0 {
			ranges = append(ranges, captionTermRange{i, i + longest})
			i += longest
		} else {
			_, width := utf8.DecodeRuneInString(text[i:])
			i += width
		}
	}
	return ranges
}

// Render authored captions as escaped text with optional atomic term spans.
// A preceding short-tail layout may have selected a character split inside
// a name; fall back to balanced browser wrapping in that case.
func renderCaptionText(text string, afterRunes int) (string, bool) {
	ranges := captionTermRanges(text)
	cut := -1
	if afterRunes > 0 {
		r := []rune(text)
		if afterRunes < len(r) {
			cut = len(string(r[:afterRunes]))
		}
		for _, term := range ranges {
			if cut > term.from && cut < term.to {
				cut = -1
				break
			}
		}
	}
	var out strings.Builder
	pos := 0
	plainTo := func(end int) {
		if cut >= pos && cut <= end {
			out.WriteString(html.EscapeString(text[pos:cut]))
			out.WriteString("<br>")
			pos = cut
			cut = -1
		}
		out.WriteString(html.EscapeString(text[pos:end]))
	}
	explicit := cut >= 0
	for _, term := range ranges {
		plainTo(term.from)
		out.WriteString(`<span class="caption-atomic">`)
		out.WriteString(html.EscapeString(text[term.from:term.to]))
		out.WriteString("</span>")
		pos = term.to
	}
	plainTo(len(text))
	return out.String(), explicit
}
