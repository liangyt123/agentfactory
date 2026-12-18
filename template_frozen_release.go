package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const frozenReleaseSchema = "agentfactory.frozen-template/v1"

// Explicit scalar allowlist; never serialize capture positions, source profile, frame/audio attachments or reviewer material.
type frozenRhythm struct {
	Samples int `json:"sample_count"`
	Median  int `json:"median_delta_x100"`
	P90     int `json:"p90_delta_x100"`
	Low     int `json:"low_change_permille"`
	Longest int `json:"longest_low_ms"`
}
type frozenEntry struct {
	ProfileSHA  string       `json:"production_profile_sha256"`
	Selector    string       `json:"selector"`
	Body        string       `json:"rule_yaml_sha256"`
	Rule        string       `json:"typed_rule_sha256"`
	Rhythm      frozenRhythm `json:"rhythm"`
	TimingBasis string       `json:"study_timing_basis,omitempty"`
}
type frozenRelease struct {
	Schema  string        `json:"schema"`
	Entries []frozenEntry `json:"rules"`
}
type releasedRule struct {
	entry frozenEntry
	rule  templaterules.Resolved
}
type releaseRuntime struct {
	pin    string
	path   string
	active releasedRule
	rules  map[string]releasedRule
}
type releaseContextKey struct{}

func runtimeRelease(ctx context.Context) *releaseRuntime {
	r, _ := ctx.Value(releaseContextKey{}).(*releaseRuntime)
	return r
}
func (r releasedRule) profile() templateReference {
	x := r.entry.Rhythm
	return templateReference{Rhythm: finevisual.Rhythm{SourceSHA: r.rule.TemplateSHA256, Samples: x.Samples, MedianDelta: x.Median, P90Delta: x.P90, LowPermille: x.Low, LongestLowMS: x.Longest}, Cuts: videoingest.HyperFramesMeasurement{SourceSHA256: r.rule.TemplateSHA256}, ShotFrames: r.rule.Rule.MedianShotFrames}
}
func (r releasedRule) profileRef() artifact.Ref {
	b, _ := json.Marshal(r.profile())
	return artifact.Ref{SHA256: digest(b), Size: int64(len(b)), MediaType: "application/json"}
}
func closedReleaseRule(r templaterules.Resolved) error {
	if r.ContinuityTrialEvidence != nil || r.Rule.Observed != nil {
		return errors.New("candidate and observed-window private rules are not transferable")
	}
	return r.Verify()
}

func runTemplateFreeze(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-rule-freeze", flag.ContinueOnError)
	src := f.String("db", "", "learning SQLite")
	cas := f.String("artifacts", "", "learning CAS")
	dst := f.String("out", "", "new release SQLite")
	keysFlag := f.String("rules", "", "comma-separated exact YAML selectors")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || *src == "" || *cas == "" || *dst == "" || *keysFlag == "" {
		return errors.New("supply learning -db, -artifacts, exact -rules and new -out")
	}
	ctx := context.Background()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	keys := strings.Split(*keysFlag, ",")
	if len(keys) > 8 {
		return errors.New("a release supports up to eight named rules")
	}
	sort.Strings(keys)
	release := frozenRelease{Schema: frozenReleaseSchema}
	tmp, err := os.CreateTemp(filepath.Dir(*dst), ".template-release-*.sqlite")
	if err != nil {
		return err
	}
	path := tmp.Name()
	defer os.Remove(path)
	if err = tmp.Close(); err != nil {
		return err
	}
	for i, key := range keys {
		if i > 0 && key == keys[i-1] {
			return errors.New("duplicate selector")
		}
		s, err := templaterules.Parse(key)
		if err != nil {
			return err
		}
		rule, row, err := templaterules.ResolveYAMLRule(ctx, *src, s)
		if err != nil {
			return err
		}
		if err = closedReleaseRule(rule); err != nil {
			return err
		}
		proof, err := verifyRegisteredTemplate(ctx, store, rule)
		if err != nil {
			return fmt.Errorf("freeze %s: %w", key, err)
		}
		p, err := artifact.ReadJSON[templateReference](ctx, store, proof.Profile, maxArtifact)
		if err != nil {
			return err
		}
		a := p.Rhythm
		e := frozenEntry{Selector: key, Body: row.SHA256, Rule: rule.Digest, Rhythm: frozenRhythm{a.Samples, a.MedianDelta, a.P90Delta, a.LowPermille, a.LongestLowMS}}
		e.ProfileSHA = (releasedRule{entry: e, rule: rule}).profileRef().SHA256
		if study := rule.Rule.EvidenceStudy; study != nil {
			receipt, err := readPrivateCarryJSON[sourceEvidenceStudy](ctx, store, narrativeArtifact(study.Witness), 4096)
			if err != nil {
				return err
			}
			e.TimingBasis = receipt.Timing.SHA256
		}
		// Register serializes only validated typed fields. Never copy raw source
		// YAML comments or other private syntax into the production database.
		if _, err = templaterules.Register(ctx, path, rule.Version); err != nil {
			return err
		}
		_, copied, err := templaterules.ResolveYAMLRule(ctx, path, s)
		if err != nil || copied != row {
			return fmt.Errorf("rule %s is not canonical exportable YAML; publish its typed fields as a new reviewed revision", key)
		}
		release.Entries = append(release.Entries, e)
	}
	raw, err := strictyaml.Encode(release)
	if err != nil {
		return err
	}
	row, err := templaterules.WriteReleaseYAML(ctx, path, raw)
	if err != nil {
		return err
	}
	if _, err = bindFrozenTemplate(ctx, path, row.SHA256, keys[0]); err != nil {
		return err
	}
	if err = os.Link(path, *dst); err != nil {
		return fmt.Errorf("publish new release without overwriting: %w", err)
	}
	return json.NewEncoder(w).Encode(map[string]any{"release_sha256": row.SHA256, "rules": keys})
}
func bindFrozenTemplate(ctx context.Context, path, pin, active string) (context.Context, error) {
	raw, err := templaterules.ReadReleaseYAML(ctx, path, pin)
	if err != nil {
		return ctx, err
	}
	var rel frozenRelease
	if err = strictyaml.Decode(raw, 24<<10, &rel); err != nil || rel.Schema != frozenReleaseSchema || len(rel.Entries) < 1 || len(rel.Entries) > 8 {
		return ctx, errors.New("invalid frozen release")
	}
	state := &releaseRuntime{pin: pin, path: path, rules: map[string]releasedRule{}}
	for i, e := range rel.Entries {
		s, err := templaterules.Parse(e.Selector)
		if err != nil || i > 0 && rel.Entries[i-1].Selector >= e.Selector {
			return ctx, errors.New("invalid frozen rule ordering")
		}
		r, row, err := templaterules.ResolveYAMLRule(ctx, path, s)
		if err != nil || e.Body != row.SHA256 || e.Rule != r.Digest || closedReleaseRule(r) != nil {
			return ctx, errors.New("frozen rule differs from pinned version and bytes")
		}
		a := e.Rhythm
		if a.Samples < 4 || a.Median < 0 || a.P90 < a.Median || a.Low < 0 || a.Low > 1000 || a.Longest < 0 {
			return ctx, errors.New("invalid aggregate rhythm")
		}
		study := r.Rule.EvidenceStudy
		if study == nil && e.TimingBasis != "" || study != nil && !canonicalEditorialHash(e.TimingBasis) {
			return ctx, errors.New("invalid frozen study timing basis")
		}
		rr := releasedRule{e, r}
		if rr.profileRef().SHA256 != e.ProfileSHA {
			return ctx, errors.New("frozen production profile digest mismatch")
		}
		state.rules[e.Selector] = rr
	}
	var ok bool
	state.active, ok = state.rules[active]
	if !ok {
		return ctx, errors.New("active selector not in release")
	}
	return context.WithValue(ctx, releaseContextKey{}, state), nil
}
func prepareProductionTemplate(ctx context.Context, store artifact.Store, r templaterules.Resolved) (ruleEvidence, error) {
	rel := runtimeRelease(ctx)
	if rel == nil {
		return verifyRegisteredTemplate(ctx, store, r)
	}
	rr, ok := rel.rules[r.Name+"@"+r.Version.Version]
	if !ok || !sameRecipeJSON(rr.rule, r) {
		return ruleEvidence{}, errors.New("unreleased production rule")
	}
	ref, err := saveJSON(ctx, store, rr.profile())
	return ruleEvidence{Profile: ref, Selection: rr.rule, FrozenRelease: rel.pin}, err
}
