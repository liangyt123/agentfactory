package templaterules

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
)

const (
	yamlRuleTable       = "template_rules_yaml"
	yamlProjectTable    = "video_projects_yaml"
	maxYAMLRuleBytes    = 24 << 10
	MaxYAMLProjectBytes = 64 << 10
)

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

func writeYAMLRecord(ctx context.Context, path, table string, s Selection, raw []byte, limit int) (YAMLRecord, error) {
	var out YAMLRecord
	if _, err := Parse(s.String()); err != nil || len(raw) == 0 || len(raw) > limit {
		return out, errors.New("invalid YAML record identity or byte budget")
	}
	db, err := open(path, true)
	if err != nil {
		return out, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return out, err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	if err = schema(ctx, conn, true); err != nil {
		return out, err
	}
	sealed, err := yamlTableExists(ctx, conn, releaseTable)
	if err != nil {
		return out, err
	}
	if sealed {
		return out, errors.New("frozen template release is read-only; write projects to a separate database")
	}
	if table == yamlRuleTable {
		var n int
		if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM template_rules WHERE name=? AND version=?", s.Name, s.Version).Scan(&n); err != nil {
			return out, err
		}
		if n != 0 {
			return out, fmt.Errorf("%w: version exists in the JSON archive; choose a new revision", ErrConflict)
		}
	}
	// Table names are closed package constants, not input data.
	if _, err = conn.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS "+table+" (name TEXT NOT NULL, version TEXT NOT NULL, encoding TEXT NOT NULL CHECK(encoding='yaml/v1'), body BLOB NOT NULL, sha256 TEXT NOT NULL CHECK(length(sha256)=64), PRIMARY KEY(name,version)) WITHOUT ROWID"); err != nil {
		return out, err
	}
	sum := hash(raw)
	if _, err = conn.ExecContext(ctx, "INSERT INTO "+table+"(name,version,encoding,body,sha256) VALUES(?,?,'yaml/v1',?,?) ON CONFLICT(name,version) DO NOTHING", s.Name, s.Version, raw, sum); err != nil {
		return out, err
	}
	_, out, err = lookupYAMLRecord(ctx, conn, table, s, limit)
	if err != nil {
		return out, err
	}
	if out.SHA256 != sum {
		return out, ErrConflict
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	return out, err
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

func RegisterProjectYAML(ctx context.Context, path string, s Selection, raw []byte) (YAMLRecord, error) {
	return writeYAMLRecord(ctx, path, yamlProjectTable, s, raw, MaxYAMLProjectBytes)
}

func ReadProjectYAML(ctx context.Context, path string, s Selection, expected string) ([]byte, YAMLRecord, error) {
	var out YAMLRecord
	if _, err := Parse(s.String()); err != nil || !shaFormat.MatchString(expected) {
		return nil, out, errors.New("YAML project requires a pinned version and digest")
	}
	db, err := open(path, false)
	if err != nil {
		return nil, out, err
	}
	defer db.Close()
	if err = schema(ctx, db, false); err != nil {
		return nil, out, err
	}
	raw, ref, err := lookupYAMLRecord(ctx, db, yamlProjectTable, s, MaxYAMLProjectBytes)
	if err != nil {
		return nil, ref, err
	}
	if ref.SHA256 != expected {
		return nil, ref, errors.New("selected SQLite YAML project differs from its pinned digest")
	}
	return raw, ref, nil
}
