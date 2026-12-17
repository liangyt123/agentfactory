package studioengine

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
)

func TestTemplateSummarySeparatesTwoUnrelatedStyles(t *testing.T) {
	// Different roles, pacing, visual contrast and available motion evidence.
	teaching := templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 45, Mechanisms: []templaterules.Mechanism{
		{Role: "explain", Structure: "full-graphic", Progression: "reveal-when-supported"},
	}, Unknown: []string{"audio-style", "transition"}, Style: &templaterules.Style{
		Palette: &templaterules.Palette{Background: "#F3FAF8", Primary: "#14242D", Body: "#1E3942", Accent: "#005445", Still: 12},
	}}
	studio := templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 137, Mechanisms: []templaterules.Mechanism{
		{Role: "establish", Structure: "presenter", Progression: "clean-cut"},
		{Role: "compare", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"},
	}, Unknown: []string{"audio-style"}, Style: &templaterules.Style{
		Palette:    &templaterules.Palette{Background: "#101722", Primary: "#FFFFFF", Body: "#E5EEF4", Accent: "#8EE8D4", Still: 9},
		Continuity: &templaterules.Continuity{Role: "same-presenter-circle", Mode: "cut", Origin: "safe-default", Motion: -1, Stills: []int{4, 7}},
	}}
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "styles.sqlite")
	register := func(n string, rule templaterules.Rule, source, evidence string) templaterules.Resolved {
		t.Helper()
		v := templaterules.Version{Name: n, Version: "1", TemplateSHA256: strings.Repeat(source, 64),
			Evidence: templaterules.Ref{SHA256: strings.Repeat(evidence, 64), Size: 100, MediaType: "application/json"}, Rule: rule}
		got, err := templaterules.Register(ctx, db, v)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	x := register("teaching", teaching, "a", "c")
	y := register("editorial", studio, "b", "d")
	if x.Digest == y.Digest {
		t.Fatal("distinct versions got the same digest")
	}
	current := func(name string) templaterules.Resolved {
		t.Helper()
		got, err := templaterules.Resolve(ctx, db, templaterules.Selection{Name: name, Version: "1"})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	a, e := summarizeTemplate(current("teaching").Rule)
	if e != nil {
		t.Fatal(e)
	}
	b, e := summarizeTemplate(current("editorial").Rule)
	if e != nil {
		t.Fatal(e)
	}
	prefix := strings.Repeat("a", 64)
	payload, _ := templateSkill(templaterules.Resolved{Version: templaterules.Version{Name: "owned", Version: "1", TemplateSHA256: prefix, Rule: studio}, Digest: strings.Repeat("b", 64)})
	if strings.Contains(string(payload), prefix) || strings.Contains(string(payload), "still_id") {
		t.Fatal("private template evidence escaped into the director skill")
	}
	if a.Palette != "light-high-contrast" || b.Palette != "dark-high-contrast" || a.Handoff != "" || b.Handoff != "cut" || b.HandoffOrigin != "safe-default" ||
		a.MedianShotFrames == b.MedianShotFrames || len(a.VisualModes) == len(b.VisualModes) {
		t.Fatalf("styles collapsed: %v %v", a, b)
	}
	val, _ := json.Marshal(b)
	if strings.Contains(string(val), "still_id") || strings.Contains(string(val), "same-presenter-circle") {
		t.Fatal("unexpected internal style evidence in the UI projection")
	}
}
