package templaterules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

// Read-only access to the same frozen release used by the production branch.
const (
	yamlRuleTable    = "template_rules_yaml"
	releaseTable     = "template_release_yaml"
	maxYAMLRuleBytes = 24 << 10
)

var releaseKey = Selection{"production", "1"}

// YAMLRecord pins the exact authored body separately from the existing
// canonical typed rule digest. Historical JSON rows are never rewritten.
type YAMLRecord struct {
	Selection string `json:"selection"`
	Encoding  string `json:"encoding"`
	SHA256    string `json:"sha256"`
	Size      int    `json:"size"`
}

func yamlTableExists(ctx context.Context, q querier, table string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name=?", table).Scan(&n)
	return n == 1, err
}

func lookupYAMLRecord(ctx context.Context, q querier, table string, s Selection, limit int) ([]byte, YAMLRecord, error) {
	var raw []byte
	out := YAMLRecord{Selection: s.String()}
	ok, err := yamlTableExists(ctx, q, table)
	if err != nil {
		return nil, out, err
	}
	if !ok {
		return nil, out, fmt.Errorf("%w: %s", ErrNotFound, s.String())
	}
	// Bound allocation even when a damaged or externally edited database stores
	// a body far larger than a legitimate project.
	err = q.QueryRowContext(ctx, "SELECT encoding, CASE WHEN length(body) BETWEEN 1 AND ? THEN body ELSE NULL END, sha256, length(body) FROM "+table+" WHERE name=? AND version=?", limit, s.Name, s.Version).Scan(&out.Encoding, &raw, &out.SHA256, &out.Size)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, out, fmt.Errorf("%w: %s", ErrNotFound, s.String())
	}
	if err != nil {
		return nil, out, err
	}
	if out.Encoding != "yaml/v1" || out.Size == 0 || out.Size > limit || len(raw) != out.Size || hash(raw) != out.SHA256 {
		return nil, out, errors.New("stored YAML encoding, size or digest mismatch")
	}
	return raw, out, nil
}

func decodeYAMLRule(raw []byte, s Selection) (Resolved, error) {
	var r Resolved
	if err := strictyaml.Decode(raw, maxYAMLRuleBytes, &r.Version); err != nil {
		return r, err
	}
	if err := r.Version.validate(s); err != nil {
		return r, err
	}
	normalized, err := json.Marshal(r.Version)
	if err != nil {
		return r, err
	}
	r.Digest = hash(normalized)
	return r, nil
}

func ResolveYAMLRule(ctx context.Context, path string, s Selection) (Resolved, YAMLRecord, error) {
	var out YAMLRecord
	if _, err := Parse(s.String()); err != nil {
		return Resolved{}, out, err
	}
	db, err := open(path, false)
	if err != nil {
		return Resolved{}, out, err
	}
	defer db.Close()
	if err = schema(ctx, db, false); err != nil {
		return Resolved{}, out, err
	}
	b, ref, err := lookupYAMLRecord(ctx, db, yamlRuleTable, s, maxYAMLRuleBytes)
	if err != nil {
		return Resolved{}, ref, err
	}
	r, err := decodeYAMLRule(b, s)
	return r, ref, err
}

func ReadReleaseYAML(ctx context.Context, path, pin string) ([]byte, error) {
	if !shaFormat.MatchString(pin) {
		return nil, errors.New("frozen release requires an external SHA-256 pin")
	}
	db, err := open(path, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err = schema(ctx, db, false); err != nil {
		return nil, err
	}
	b, row, err := lookupYAMLRecord(ctx, db, releaseTable, releaseKey, maxYAMLRuleBytes)
	if err == nil && row.SHA256 != pin {
		return nil, errors.New("frozen release differs from pinned digest")
	}
	return b, err
}
