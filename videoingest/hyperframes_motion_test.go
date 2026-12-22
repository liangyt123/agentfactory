package videoingest

import (
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
)

func TestCompileIllustrationMotion(t *testing.T) {
	p := EditingPlan{Assets: []fineassets.Placement{{Query: fineassets.Query{Start: 30, End: 90, Text: "兔子"}, Motion: true, Synthetic: true}}}
	var b strings.Builder
	compileEditingAssets(&b, p)
	html := b.String()
	if strings.Count(html, "<img ") != 7 || strings.Contains(html, "示意图") || strings.Count(html, `data-synthetic="true"`) != 1 || !strings.Contains(html, "opacity:0.25") || !strings.Contains(html, "opacity:1.00") {
		t.Fatal(html)
	}
	p.Assets[0].Motion = false
	b.Reset()
	compileEditingAssets(&b, p)
	if strings.Count(b.String(), "<img ") != 1 || strings.Contains(b.String(), "opacity:") {
		t.Fatal(b.String())
	}
}
