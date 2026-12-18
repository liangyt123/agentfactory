package main

import (
	"context"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"os"
	"path/filepath"
	"testing"
)

const liveRabbitReleaseSHA = "9ef0651cf6bcb66da1e3d30affa4284c60cacf52e14ab09b1f26ecfa80425151"
const liveRabbitActiveRule = "tmpl_48295600ce094182d91a1d1c9ce499cb@measured1-yaml"
const liveRabbitLayoutRule = "tmpl_48295600ce094182d91a1d1c9ce499cb@evidence-study1-yaml"

// An opt-in provenance-bearing real fixture (no video, source CAS or trial
// expectations passed to production). Fast tests also exercise a fresh freeze.
func TestRabbitFrozenReleaseIsEnoughForNativeDirector(t *testing.T) {
	path := os.Getenv("AF_TEST_RABBIT_RELEASE_SQLITE")
	if path == "" {
		t.Skip("provide the published Rabbit release database")
	}
	ctx, err := bindFrozenTemplate(context.Background(), path, liveRabbitReleaseSHA, liveRabbitActiveRule)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "empty-target-cas")
	st, err := artifact.NewFilesystem(dir, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	_, r, err := resolveTemplateRuleProduction(ctx, st, path, liveRabbitActiveRule)
	if err != nil {
		t.Fatal(err)
	}
	p, err := artifact.ReadJSON[templateReference](ctx, st, r.Profile, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if p.Rhythm.Samples != 3392 || p.ShotFrames != 98 || p.Visual != nil || p.Motion != nil {
		t.Fatal("unexpected aggregate projection")
	}
	if t0 := r.Selection.Rule.ExhibitTiming; t0 == nil || t0.Dwell != 91 || t0.Enter != 4 || t0.Stable != 182 || t0.Dissolve != 17 {
		t.Fatal("measured rule changed")
	}
	a, err := prepareDirectorProjectAuthor(ctx, st, path, templaterules.Selection{Name: "new-topic", Version: "trial"}, liveRabbitActiveRule, liveRabbitLayoutRule, "semantic-explain")
	if err != nil {
		t.Fatal(err)
	}
	if a.Header.Paragraph.RuleSHA != "cc8ba5397efd4445e45e03673ef64eed34ac5f05bc4db105f4d7995a049c6bfe" || a.Header.TemplateBodySHA != "f017d03cb3cee78d8da3bee67ba592e6f7c727d719b79090a4e69bccc0fea8e8" {
		t.Fatal("director received the wrong active version")
	}
	for _, private := range []string{r.Selection.Evidence.SHA256, r.Selection.Rule.ExhibitTiming.Evidence.SHA256} {
		if _, err := os.Stat(filepath.Join(dir, private)); !os.IsNotExist(err) {
			t.Fatal("reference material was copied into target CAS", private, err)
		}
	}
}
