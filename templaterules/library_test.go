package templaterules

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func version() Version {
	return Version{
		Name: "reference", Version: "2026.1", TemplateSHA256: strings.Repeat("1", 64),
		Evidence: Ref{SHA256: strings.Repeat("2", 64), Size: 128, MediaType: "application/json"},
		Rule:     Rule{Policy: Policy, MedianShotFrames: 90, Mechanisms: []Mechanism{{"explain", "presenter-with-graphic", "reveal-when-supported"}}},
	}
}

func TestLibraryVersions(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "private rules @ 100%#.sqlite")
	v := version()
	first, err := Register(ctx, p, v)
	if err != nil {
		t.Fatal(err)
	}
	if err = first.Verify(); err != nil {
		t.Fatal(err)
	}
	if again, err := Register(ctx, p, v); err != nil || again.Digest != first.Digest {
		t.Fatalf("idempotence: %v", err)
	}
	selector, _ := Parse("reference@2026.1")
	if found, err := Resolve(ctx, p, selector); err != nil || found.Digest != first.Digest {
		t.Fatalf("lookup: %v", err)
	}
	v.Rule.MedianShotFrames++
	if _, err := Register(ctx, p, v); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict: %v", err)
	}
	if found, err := Resolve(ctx, p, selector); err != nil || found.Digest != first.Digest {
		t.Fatalf("conflict changed old row: %v", err)
	}
	if _, err := Resolve(ctx, p, Selection{"reference", "2026.2"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := Resolve(ctx, filepath.Join(t.TempDir(), "missing.sqlite"), selector); err == nil {
		t.Fatal("read created database")
	}
	v.Version = "2026.2"
	if _, err = Register(ctx, p, v); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"reference", "reference@latest", "reference@v1@v2", "a/../b@v1", "reference@", "@v1", "reference@V1"} {
		if _, err := Parse(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
func TestLibraryTamperAndForeignDB(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "rules.sqlite")
	v := version()
	if _, err := Register(ctx, p, v); err != nil {
		t.Fatal(err)
	}
	db, err := open(p, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE template_rules_yaml SET body=?", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = Resolve(ctx, p, Selection{v.Name, v.Version}); err == nil || !strings.Contains(err.Error(), "digest mismatch") {
		t.Fatalf("tampered: %v", err)
	}
	p = filepath.Join(t.TempDir(), "workflow.sqlite")
	db, err = sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE workflow_jobs (id INT)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = Register(ctx, p, v); err == nil || !strings.Contains(err.Error(), "another application's") {
		t.Fatalf("foreign: %v", err)
	}
	db, err = sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='template_rules'").Scan(&n); err != nil || n != 0 {
		t.Fatalf("foreign file altered: %v %d", err, n)
	}
	if err = os.Symlink(p, p+".symlink"); err == nil {
		if _, err = Register(ctx, p+".symlink", v); err == nil {
			t.Fatal("accepted symlink")
		}
	}
}
func TestConcurrentSameVersion(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rules.sqlite")
	var wg sync.WaitGroup
	out := make(chan error, 8)
	for i := 0; i < cap(out); i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := Register(context.Background(), p, version()); out <- err }()
	}
	wg.Wait()
	close(out)
	for err := range out {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestQualityChecksRejectExecutableAndUnreviewedRules(t *testing.T) {
	ctx := context.Background()
	p := filepath.Join(t.TempDir(), "quality.sqlite")
	v := version()
	v.Rule.QualityChecks = []string{"sh -c echo passed"}
	if _, err := Register(ctx, p, v); err == nil {
		t.Fatal("executable text accepted as a quality policy")
	}
	v.Rule.QualityChecks = []string{QualityFactImageSpokenAnchor}
	v.Rule.Mechanisms[0].Progression = "clean-cut"
	if _, err := Register(ctx, p, v); err == nil {
		t.Fatal("quality selector accepted without a compatible visual mechanism")
	}
	v.Rule.Mechanisms[0].Progression = "reveal-when-supported"
	first, err := Register(ctx, p, v)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Resolve(ctx, p, Selection{v.Name, v.Version})
	if err != nil || got.Digest != first.Digest || len(got.Rule.QualityChecks) != 1 || got.Rule.QualityChecks[0] != QualityFactImageSpokenAnchor {
		t.Fatalf("could not round-trip quality check: %+v %v", got, err)
	}
}
