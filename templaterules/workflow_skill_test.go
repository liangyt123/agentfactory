package templaterules

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWorkflowSkillComesFromExactSQLiteSelection(t *testing.T) {
	ctx := context.Background()
	db := filepath.Join(t.TempDir(), "template.sqlite")
	graphic := version()
	graphic.Rule.QualityChecks = []string{QualityFactImageSpokenAnchor}
	graphic.Rule.Unknown = []string{"continuity"}
	presenter := version()
	presenter.Version = "speaker"
	presenter.Rule.Mechanisms = []Mechanism{{"explain", "presenter", "clean-cut"}}
	for _, v := range []Version{graphic, presenter} {
		if _, err := Register(ctx, db, v); err != nil {
			t.Fatal(err)
		}
	}
	r1, _ := Resolve(ctx, db, Selection{graphic.Name, graphic.Version})
	r2, _ := Resolve(ctx, db, Selection{presenter.Name, presenter.Version})
	a, err := CompileWorkflowSkill(r1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := CompileWorkflowSkill(r2)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(a.Steps, "agentfactory-video-story") || !slices.Contains(b.Steps, "agentfactory-video-story") ||
		!slices.Contains(a.Steps, "agentfactory-video-assets") || slices.Contains(b.Steps, "agentfactory-video-assets") ||
		a.RuleSHA256 == b.RuleSHA256 || a.Routes[0].OnMissing == "" || b.Routes[0].OnMissing != "" ||
		!slices.Equal(a.Unknown, []string{"continuity"}) || !slices.Equal(a.Quality, graphic.Rule.QualityChecks) {
		t.Fatalf("wrong template-dependent workflow: %#v %#v", a, b)
	}
	blob, err := json.Marshal(a)
	again, _ := CompileWorkflowSkill(r1)
	next, _ := json.Marshal(again)
	if err != nil || string(blob) != string(next) || strings.Contains(string(blob), graphic.TemplateSHA256) ||
		strings.Contains(string(blob), graphic.Evidence.SHA256) {
		t.Fatal("unstable projection or private reference leak")
	}
	r1.Rule.Mechanisms[0].Progression = "clean-cut"
	if _, err := CompileWorkflowSkill(r1); err == nil {
		t.Fatal("tampered rule projected")
	}
}
