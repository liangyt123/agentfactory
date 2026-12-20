package studioengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/internal/frameproof"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
)

type FrozenProof struct{ Pin, ProfileSHA string }

func readPin(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 66))
	pin := strings.TrimSpace(string(raw))
	if e != nil || len(raw) > 65 || !hashPattern.MatchString(pin) {
		return "", errors.New("invalid operator pin")
	}
	return pin, nil
}
func frozenProof(ctx context.Context, dir string, v templaterules.Resolved) (FrozenProof, error) {
	pin, e := readPin(filepath.Join(dir, "release.sha256"))
	if e != nil {
		return FrozenProof{}, e
	}
	raw, e := templaterules.ReadReleaseYAML(ctx, filepath.Join(dir, "rules.sqlite"), pin)
	if e != nil {
		return FrozenProof{}, e
	}
	// The exact bytes were authenticated above. Read only the selected public identity.
	var rel map[string]any
	if e = strictyaml.Decode(raw, 24<<10, &rel); e != nil {
		return FrozenProof{}, e
	}
	entries, _ := rel["rules"].([]any)
	for _, x := range entries {
		m, _ := x.(map[string]any)
		p, _ := m["production_profile_sha256"].(string)
		if m["selector"] == v.Name+"@"+v.Version.Version && m["typed_rule_sha256"] == v.Digest && hashPattern.MatchString(p) {
			return FrozenProof{pin, p}, nil
		}
	}
	return FrozenProof{}, errors.New("no audited release binding")
}
func (e engine) publishFrozen(ctx context.Context, r Request, v templaterules.Resolved, learningDB, learningCAS string, stage func(string) error) error {
	dir := filepath.Join(r.Workspace, "frozen-rules")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	dst := filepath.Join(dir, v.Digest)
	if _, err := frozenProof(ctx, dst, v); err == nil {
		return nil
	}
	tmp, err := os.MkdirTemp(dir, ".freeze-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var stdout bytes.Buffer
	args := []string{"template-rule-freeze", "-db", learningDB, "-artifacts", learningCAS, "-out", filepath.Join(tmp, "rules.sqlite"), "-rules", r.Selection}
	if err = e.runOutput(ctx, r.Workspace, r.OutputDir, args, &stdout, "", stage); err != nil {
		return err
	}
	var receipt struct {
		Pin   string   `json:"release_sha256"`
		Rules []string `json:"rules"`
	}
	if stdout.Len() > 4096 || json.Unmarshal(stdout.Bytes(), &receipt) != nil || !hashPattern.MatchString(receipt.Pin) || len(receipt.Rules) != 1 || receipt.Rules[0] != r.Selection {
		return errors.New("invalid template freeze receipt")
	}
	if err = os.WriteFile(filepath.Join(tmp, "release.sha256"), []byte(receipt.Pin+"\n"), 0600); err != nil {
		return err
	}
	if _, err = frozenProof(ctx, tmp, v); err != nil {
		return err
	}
	if err = os.Rename(tmp, dst); err != nil {
		winner, e := frozenProof(ctx, dst, v)
		if e != nil || winner.Pin != receipt.Pin {
			return fmt.Errorf("conflicting template release: %w", err)
		}
	}
	return nil
}

// Operator-selected benchmark mode, not a prerequisite to editing a new user's film.
// Never infer answer pixels from a candidate. A configured case must validate.
func frameBenchmark(root, workspace, source, rule string) (*frameproof.Locked, string, error) {
	if root == "" {
		return nil, "", nil
	}
	real, e := filepath.EvalSymlinks(root)
	if e != nil || !filepath.IsAbs(root) || filepath.Clean(root) != real || real == workspace || privatePath(workspace, real) {
		return nil, "", errors.New("invalid trusted benchmark root")
	}
	p := filepath.Join(root, source, rule)
	if _, e = os.Lstat(p); errors.Is(e, os.ErrNotExist) {
		return nil, "", nil
	} else if e != nil {
		return nil, "", e
	}
	spec := filepath.Join(p, "contract.yaml")
	if !privatePath(root, spec) || !privatePath(root, filepath.Join(p, "contract.sha256")) {
		return nil, "", errors.New("invalid benchmark location")
	}
	pin, e := readPin(filepath.Join(p, "contract.sha256"))
	if e != nil {
		return nil, "", e
	}
	l, e := frameproof.Lock(spec, pin, source, rule)
	return l, spec, e
}
