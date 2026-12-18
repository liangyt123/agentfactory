package templaterules

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestYAMLRuleMigrationKeepsArchiveAndDoesNotFallbackAfterTamper(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "library.sqlite")
	db, err := open(dbPath, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = schema(ctx, db, true); err != nil {
		t.Fatal(err)
	}
	legacy := version()
	legacyData, _ := json.Marshal(legacy)
	_, err = db.ExecContext(ctx, "INSERT INTO template_rules(name,version,payload,sha256) VALUES(?,?,?,?)", legacy.Name, legacy.Version, legacyData, hash(legacyData))
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	old := Selection{legacy.Name, legacy.Version}
	if _, _, err := ResolveYAMLRule(ctx, dbPath, old); !errors.Is(err, ErrNotFound) {
		t.Fatal("archive accepted as YAML", err)
	}
	if _, err := Register(ctx, dbPath, legacy); !errors.Is(err, ErrConflict) {
		t.Fatal("archive overwritten", err)
	}
	fresh := legacy
	fresh.Version = "v1-yaml"
	freshSel := Selection{fresh.Name, fresh.Version}
	newRule, err := Register(ctx, dbPath, fresh)
	if err != nil {
		t.Fatal(err)
	}
	found, yamlRow, err := ResolveYAMLRule(ctx, dbPath, freshSel)
	if err != nil || found.Digest != newRule.Digest || yamlRow.Encoding != "yaml/v1" || yamlRow.SHA256 == found.Digest {
		t.Fatal("rule YAML and model digest are not distinct", err)
	}
	prev, err := Resolve(ctx, dbPath, old)
	if err != nil || prev.Digest != hash(legacyData) {
		t.Fatal("old exact JSON no longer readable", err)
	}
	db, err = open(dbPath, true)
	if err != nil {
		t.Fatal(err)
	}
	// A duplicate archival row cannot rescue a corrupted YAML-backed version.
	freshJSON, _ := json.Marshal(fresh)
	if _, err = db.ExecContext(ctx, "INSERT INTO template_rules(name,version,payload,sha256) VALUES(?,?,?,?)", fresh.Name, fresh.Version, freshJSON, hash(freshJSON)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE template_rules_yaml SET body=? WHERE name=? AND version=?", []byte("corrupt"), fresh.Name, fresh.Version); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = Resolve(ctx, dbPath, freshSel); err == nil || !strings.Contains(err.Error(), "stored YAML") {
		t.Fatal("corrupt YAML fell back to JSON", err)
	}
}

func TestSQLiteYAMLProjectPinsBytesEncodingAndVersion(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "library.sqlite")
	s := Selection{"chip-minute", "1"}
	raw := []byte("schema: agentfactory.video-project/v1\n")
	row, err := RegisterProjectYAML(ctx, p, s, raw)
	if err != nil {
		t.Fatal(err)
	}
	replay, roundtrip, err := ReadProjectYAML(ctx, p, s, row.SHA256)
	if err != nil || string(replay) != string(raw) || roundtrip != row {
		t.Fatal("body bytes changed", err)
	}
	if _, _, err = ReadProjectYAML(ctx, p, Selection{s.Name, "2"}, row.SHA256); !errors.Is(err, ErrNotFound) {
		t.Fatal("wrong version accepted", err)
	}
	if _, _, err = ReadProjectYAML(ctx, p, s, strings.Repeat("f", 64)); err == nil {
		t.Fatal("wrong pin accepted")
	}
	if _, err = RegisterProjectYAML(ctx, p, s, append(raw, []byte("# changed\n")...)); !errors.Is(err, ErrConflict) {
		t.Fatal("version can be rewritten", err)
	}
	db, err := open(p, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE video_projects_yaml SET body=?", []byte("changed")); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, _, err = ReadProjectYAML(ctx, p, s, row.SHA256); err == nil {
		t.Fatal("tampered body passed")
	}
}
