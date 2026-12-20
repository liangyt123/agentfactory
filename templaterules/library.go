// Package templaterules owns an application-level library, independent of the
// workflow database. Expensive findings and media stay in the private CAS.
package templaterules

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	_ "modernc.org/sqlite"
)

const (
	Policy                       = "audience-director/v1"
	DetailIndependentEmphasis    = "caption-independent-emphasis"
	QualityFactImageSpokenAnchor = "fact-image-spoken-anchor/v1"
	applicationID                = 0x41465231 // AFR1
	schemaVersion                = 1
)

var (
	identifier  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	shaFormat   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	ErrNotFound = errors.New("unknown template rule version")
	ErrConflict = errors.New("template rule version already registered with different content")
)

type Selection struct{ Name, Version string }

func Parse(s string) (Selection, error) {
	name, version, ok := strings.Cut(s, "@")
	if !ok || !identifier.MatchString(name) || !identifier.MatchString(version) || version == "latest" {
		return Selection{}, errors.New("template rule must be an explicit name@version (not latest)")
	}
	return Selection{name, version}, nil
}

func (s Selection) String() string { return s.Name + "@" + s.Version }

// Ref is a pointer to a private, hash-addressed reference profile, never the
// profile contents or any source- or output-media path.
type Ref struct {
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	MediaType string `json:"media_type"`
}

// Mechanism carries only closed-vocabulary transferable rules. Samples refer
// to reference observations, not target storyboard positions.
type Mechanism struct {
	Role        string `json:"role"`
	Structure   string `json:"structure"`
	Progression string `json:"progression"`
}
type Cadence struct {
	Samples   int   `json:"samples"`
	P25Frames int64 `json:"p25_frames"`
	P75Frames int64 `json:"p75_frames"`
	P90Frames int64 `json:"p90_frames"`
}
type Detail struct {
	Attribute string `json:"attribute"`
	Value     string `json:"value"`
	Stills    []int  `json:"still_ids"`
}

type Rule struct {
	RhetoricalPresentation *RhetoricalPresentation `json:"rhetorical_presentation,omitempty"`
	EvidenceStudy          *EvidenceStudy          `json:"evidence_study,omitempty"`
	ExhibitTiming          *ExhibitTiming          `json:"exhibit_timing,omitempty"`
	Narrative              *NarrativeGroup         `json:"narrative_group,omitempty"`
	Policy                 string                  `json:"policy"`
	MedianShotFrames       int64                   `json:"median_shot_frames"`
	Mechanisms             []Mechanism             `json:"mechanisms"`
	Cadence                *Cadence                `json:"sustained_cadence,omitempty"`
	Details                []Detail                `json:"reviewed_structural_details,omitempty"`
	Unknown                []string                `json:"unknown_details,omitempty"`
	Style                  *Style                  `json:"style_package,omitempty"`
	Observed               *ObservedPatterns       `json:"observed_patterns,omitempty"`
	QualityChecks          []string                `json:"quality_checks,omitempty"`
}
type Version struct {
	Name                    string `json:"name"`
	Version                 string `json:"version"`
	TemplateSHA256          string `json:"template_sha256"`
	Evidence                Ref    `json:"evidence"`
	Rule                    Rule   `json:"rule"`
	ContinuityTrialEvidence *Ref   `json:"continuity_trial_evidence,omitempty"`
}
type Resolved struct {
	Version
	Digest string `json:"sha256"`
}

func (v Version) validate(sel Selection) error {
	if _, err := Parse(sel.String()); err != nil {
		return err
	}
	if v.Name != sel.Name || v.Version != sel.Version || !shaFormat.MatchString(v.TemplateSHA256) ||
		!shaFormat.MatchString(v.Evidence.SHA256) || v.Evidence.MediaType != "application/json" || v.Evidence.Size < 1 || v.Evidence.Size > 32<<20 {
		return errors.New("invalid rule identity or profile reference")
	}
	if r := v.ContinuityTrialEvidence; r != nil && (!shaFormat.MatchString(r.SHA256) || r.Size < 1 || r.Size > 2<<20 || r.MediaType != "application/json") {
		return errors.New("invalid continuity trial evidence")
	}
	if err := v.Rule.EvidenceStudy.Validate(); err != nil {
		return err
	}
	if v.Rule.Policy != Policy || v.Rule.MedianShotFrames < 12 || v.Rule.MedianShotFrames > 240 || len(v.Rule.Mechanisms) < 1 || len(v.Rule.Mechanisms) > 8 {
		return errors.New("invalid rule policy or bounded cadence")
	}
	if c := v.Rule.Cadence; c != nil && (c.Samples < 1 || c.Samples > 100000 || c.P25Frames < 12 || c.P25Frames > c.P75Frames || c.P75Frames > c.P90Frames || c.P90Frames > 240) {
		return errors.New("invalid sustained cadence distribution")
	}
	if len(v.Rule.Details) > 24 || len(v.Rule.Unknown) > 8 {
		return errors.New("unbounded template rule details")
	}
	for _, d := range v.Rule.Details {
		if (d.Value == DetailIndependentEmphasis && v.ContinuityTrialEvidence == nil) || !supportedDetail(d.Attribute, d.Value) || len(d.Stills) == 0 || len(d.Stills) > 18 {
			return errors.New("unsupported template detail or missing still locations")
		}
		prev := -1
		for _, i := range d.Stills {
			if i <= prev || i >= 18 {
				return errors.New("unordered or out-of-range template detail evidence")
			}
			prev = i
		}
	}
	for _, u := range v.Rule.Unknown {
		if !oneOf(u, "presenter-placement", "graphic-placement", "text-hierarchy", "continuity", "entry-exit", "transition", "audio-style") {
			return errors.New("unknown template detail dimension")
		}
	}
	if err := v.Rule.Narrative.validate(); err != nil {
		return err
	}
	if err := v.Rule.ExhibitTiming.validate(); err != nil {
		return err
	}
	if err := v.Rule.RhetoricalPresentation.Validate(); err != nil {
		return err
	}
	if r := v.Rule.RhetoricalPresentation; r != nil && r.Color.State == "learned" && (v.Rule.Style == nil || v.Rule.Style.SceneColors == nil || v.Rule.Style.PaletteFor(RevealAccent) == nil) {
		return errors.New("rhetorical emphasis needs a verified scene-role color")
	}
	if err := v.Rule.Style.validate(); err != nil {
		return err
	}
	if err := v.Rule.Observed.validate(); err != nil {
		return err
	}
	if len(v.Rule.QualityChecks) > 1 || len(v.Rule.QualityChecks) == 1 &&
		(v.Rule.QualityChecks[0] != QualityFactImageSpokenAnchor || !v.Rule.SupportsFactImageQuality()) {
		return errors.New("unsupported quality check or incompatible visual mechanism")
	}
	seen := map[Mechanism]bool{}
	for _, m := range v.Rule.Mechanisms {
		if !oneOf(m.Role, "establish", "explain", "compare", "recap") || !oneOf(m.Structure, "presenter", "presenter-with-graphic", "full-graphic", "montage") ||
			!oneOf(m.Progression, "clean-cut", "reveal-when-supported") || seen[m] ||
			(m.Structure == "presenter" && m.Progression != "clean-cut") {
			return errors.New("invalid or duplicate transferable mechanism")
		}
		seen[m] = true
	}
	return nil
}

// Scope this general safety check to templates that learned an explanatory
// graphic mechanism. It is not a claim about when a reference spoke a word.
func (r Rule) RequiresFactImageProof() bool {
	return slices.Contains(r.QualityChecks, QualityFactImageSpokenAnchor)
}

func (r Rule) SupportsFactImageQuality() bool {
	for _, m := range r.Mechanisms {
		if m.Progression == "reveal-when-supported" && (m.Structure == "presenter-with-graphic" || m.Structure == "full-graphic") {
			return true
		}
	}
	return false
}

func supportedDetail(k, v string) bool {
	switch k {
	case "presenter-placement":
		return oneOf(v, "upper-left", "upper-right", "center", "full-frame")
	case "graphic-placement":
		return oneOf(v, "above-caption", "beside-presenter", "full-frame")
	case "text-hierarchy":
		return oneOf(v, "headline-and-labels", "emphasize-key-value")
	case "continuity":
		return v == "stable-graphic-anchor" || v == DetailIndependentEmphasis
	case "entry-exit":
		return v == "progressive-reveal"
	case "transition":
		return v == "direct-cut"
	}
	return false
}
func oneOf(s string, xs ...string) bool {
	for _, x := range xs {
		if s == x {
			return true
		}
	}
	return false
}

func (r Resolved) Verify() error {
	v := r.Version
	if err := v.validate(Selection{v.Name, v.Version}); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if hash(b) != r.Digest {
		return errors.New("template rule resolution digest mismatch")
	}
	return nil
}

func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func open(path string, write bool) (*sql.DB, error) {
	p, err := filepath.Abs(path)
	if path == "" || err != nil {
		return nil, errors.New("template rule database path is required")
	}
	if write {
		// Secure permissions from the first open, including for a newly created library.
		f, e := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			if e = f.Close(); e != nil {
				return nil, e
			}
		} else if !errors.Is(e, os.ErrExist) {
			return nil, e
		}
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("template rule database must be a regular file, not a symlink")
	}
	uriPath := filepath.ToSlash(p)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	q := u.Query()
	q.Set("mode", "ro")
	if write {
		q.Set("mode", "rw")
	}
	q.Set("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

type querier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func schema(ctx context.Context, q querier, init bool) error {
	var app, ver int
	if err := q.QueryRowContext(ctx, "PRAGMA application_id").Scan(&app); err != nil {
		return err
	}
	if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&ver); err != nil {
		return err
	}
	if app == applicationID && ver == schemaVersion {
		return nil
	}
	if !init || app != 0 || ver != 0 {
		return errors.New("not a compatible AgentFactory template rule database")
	}
	var objects int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'`).Scan(&objects); err != nil {
		return err
	}
	if objects != 0 {
		return errors.New("refusing to use another application's database for template rules")
	}
	for _, s := range []string{
		`CREATE TABLE template_rules (name TEXT NOT NULL, version TEXT NOT NULL, payload BLOB NOT NULL, sha256 TEXT NOT NULL CHECK (length(sha256)=64), PRIMARY KEY(name,version)) WITHOUT ROWID`,
		fmt.Sprintf("PRAGMA application_id=%d", applicationID), fmt.Sprintf("PRAGMA user_version=%d", schemaVersion),
	} {
		if _, err := q.ExecContext(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func Register(ctx context.Context, path string, v Version) (Resolved, error) {
	s := Selection{v.Name, v.Version}
	if err := v.validate(s); err != nil {
		return Resolved{}, err
	}
	raw, err := strictyaml.Encode(v)
	if err != nil {
		return Resolved{}, err
	}
	want, err := decodeYAMLRule(raw, s)
	if err != nil {
		return Resolved{}, err
	}
	original, err := json.Marshal(v)
	if err != nil || want.Digest != hash(original) {
		return Resolved{}, errors.New("template YAML does not reproduce the exact typed rule")
	}
	if _, err = writeYAMLRecord(ctx, path, yamlRuleTable, s, raw, maxYAMLRuleBytes); err != nil {
		return Resolved{}, err
	}
	return want, nil
}

func Resolve(ctx context.Context, path string, s Selection) (Resolved, error) {
	if _, err := Parse(s.String()); err != nil {
		return Resolved{}, err
	}
	db, err := open(path, false)
	if err != nil {
		return Resolved{}, err
	}
	defer db.Close()
	if err = schema(ctx, db, false); err != nil {
		return Resolved{}, err
	}
	raw, _, err := lookupYAMLRecord(ctx, db, yamlRuleTable, s, maxYAMLRuleBytes)
	if err == nil {
		return decodeYAMLRule(raw, s)
	}
	if !errors.Is(err, ErrNotFound) {
		return Resolved{}, err
	}
	// Exact legacy JSON versions remain readable, but no production YAML
	// project can resolve its required rule or evidence study this way.
	return lookup(ctx, db, s)
}

func lookup(ctx context.Context, q querier, s Selection) (Resolved, error) {
	var raw []byte
	var r Resolved
	err := q.QueryRowContext(ctx, `SELECT payload,sha256 FROM template_rules WHERE name=? AND version=?`, s.Name, s.Version).Scan(&raw, &r.Digest)
	if errors.Is(err, sql.ErrNoRows) {
		return Resolved{}, fmt.Errorf("%w: %s", ErrNotFound, s.String())
	}
	if err != nil {
		return Resolved{}, err
	}
	if len(raw) > 16<<10 || hash(raw) != r.Digest {
		return Resolved{}, errors.New("template rule stored digest mismatch")
	}
	if err = json.Unmarshal(raw, &r.Version); err != nil {
		return Resolved{}, err
	}
	if err = r.Version.validate(s); err != nil {
		return Resolved{}, err
	}
	normalized, _ := json.Marshal(r.Version)
	if !bytes.Equal(normalized, raw) {
		return Resolved{}, errors.New("template rule is not in canonical form")
	}
	return r, nil
}
