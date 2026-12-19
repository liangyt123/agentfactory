package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestFrozenYAMLReleaseCatalogAndProductionResolution(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "synthetic-release.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("PRAGMA application_id = 0x41465231")
	exec("PRAGMA user_version = 1")
	exec("CREATE TABLE template_rules_yaml (name TEXT, version TEXT, encoding TEXT, body BLOB, sha256 TEXT, PRIMARY KEY(name,version)) WITHOUT ROWID")
	exec("CREATE TABLE template_release_yaml (name TEXT, version TEXT, encoding TEXT, body BLOB, sha256 TEXT, PRIMARY KEY(name,version)) WITHOUT ROWID")

	// Synthetic integration fixture, not evidence about the Rabbit template.
	proof := templaterules.Ref{SHA256: strings.Repeat("a", 64), Size: 160, MediaType: "application/json"}
	v := templaterules.Version{
		Name:           "synthetic-fixture",
		Version:        "1",
		TemplateSHA256: strings.Repeat("b", 64),
		Evidence:       proof,
		Rule: templaterules.Rule{
			Policy:           templaterules.Policy,
			MedianShotFrames: 60,
			Mechanisms:       []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}},
			ExhibitTiming:    &templaterules.ExhibitTiming{Evidence: proof, Dwell: 28, Enter: 4, Stable: 61, Dissolve: 17},
		},
	}
	ruleJSON, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	resolved := templaterules.Resolved{Version: v, Digest: digest(ruleJSON)}
	if err := resolved.Verify(); err != nil {
		t.Fatal(err)
	}
	ruleYAML, err := strictyaml.Encode(v)
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO template_rules_yaml VALUES (?,?,?,?,?)", v.Name, v.Version, "yaml/v1", ruleYAML, digest(ruleYAML))
	sel := "synthetic-fixture@1"
	entry := frozenEntry{Selector: sel, Body: digest(ruleYAML), Rule: resolved.Digest, Rhythm: frozenRhythm{Samples: 12, Median: 5, P90: 11}}
	entry.ProfileSHA = (releasedRule{entry: entry, rule: resolved}).profileRef().SHA256
	manifest, err := strictyaml.Encode(frozenRelease{Schema: frozenReleaseSchema, Entries: []frozenEntry{entry}})
	if err != nil {
		t.Fatal(err)
	}
	pin := digest(manifest)
	exec("INSERT INTO template_release_yaml VALUES (?,?,?,?,?)", "production", "1", "yaml/v1", manifest, pin)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if dst := os.Getenv("AF_ANDROID_SYNTHETIC_RELEASE_DIR"); dst != "" {
		if err := os.MkdirAll(dst, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "AF-test-template.sqlite"), before, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, "AF-test-template.pin"), []byte(pin), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cas := filepath.Join(root, "cas")
	args := []string{"-template-rule-db", path, "-template-release-sha256", pin, "-artifacts", cas}
	var stdout bytes.Buffer
	if err := runObservedRuleStore("template-rule-inspect", args, &stdout); err != nil {
		t.Fatal(err)
	}
	var catalog frozenRelease
	if err := json.Unmarshal(stdout.Bytes(), &catalog); err != nil || catalog.Schema != frozenReleaseSchema ||
		len(catalog.Entries) != 1 || catalog.Entries[0] != entry {
		t.Fatalf("invalid verified release listing: %+v: %v", catalog, err)
	}
	stdout.Reset()
	args = append(args, "-template-rule", sel)
	if err := runObservedRuleStore("template-rule-inspect", args, &stdout); err != nil {
		t.Fatal(err)
	}
	var got ruleEvidence
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || got.FrozenRelease != pin ||
		got.Selection.Digest != entry.Rule || got.Profile.SHA256 != entry.ProfileSHA {
		t.Fatalf("actual resolver did not bind portable rule and aggregate evidence: %+v: %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(cas, entry.ProfileSHA)); err != nil {
		t.Fatal("resolver did not use the real CAS:", err)
	}
	stdout.Reset()
	if err := runObservedRuleStore("template-workflow-skill", args, &stdout); err != nil ||
		!strings.Contains(stdout.String(), templaterules.WorkflowSkillSchema) {
		t.Fatalf("could not compile the existing workflow Skill: %s: %v", stdout.String(), err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("inspection wrote to the frozen SQLite release")
	}

	bound, err := bindFrozenTemplate(ctx, path, pin, sel)
	if err != nil {
		t.Fatal(err)
	}
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := saveJSON(bound, store, got)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cas, got.Profile.SHA256), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readRuleResolution(bound, store, ref); err == nil {
		t.Fatal("accepted a corrupt persisted aggregate profile")
	}
	if _, err := bindFrozenTemplate(ctx, path, strings.Repeat("1", 64), sel); err == nil || err.Error() != "frozen release differs from pinned digest" {
		t.Fatalf("wrong pin must fail at the external digest check: %v", err)
	}
	if _, err := bindFrozenTemplate(ctx, path, pin, "synthetic-fixture@2"); err == nil {
		t.Fatal("accepted a version outside the frozen catalog")
	}
	tampered := append(bytes.Clone(ruleYAML), []byte("\n# modified exact bytes\n")...)
	exec("UPDATE template_rules_yaml SET body=?, sha256=?", tampered, digest(tampered))
	if _, err := bindFrozenTemplate(ctx, path, pin, sel); err == nil {
		t.Fatal("accepted a row whose recalculated hash differed from the frozen manifest")
	}
	exec("UPDATE template_rules_yaml SET body=?, sha256=?", ruleYAML, digest(ruleYAML))
	withExtraField := append(bytes.Clone(manifest), []byte("unexpected: true\n")...)
	exec("UPDATE template_release_yaml SET body=?, sha256=?", withExtraField, digest(withExtraField))
	if _, err := bindFrozenTemplate(ctx, path, digest(withExtraField), sel); err == nil {
		t.Fatal("accepted an unknown field in freshly pinned YAML")
	}
}
