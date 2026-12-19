package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sort"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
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
	active string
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

func readFrozenTemplate(ctx context.Context, path, pin string) (*releaseRuntime, error) {
	db, err := os.Lstat(path)
	if err != nil || !db.Mode().IsRegular() || db.Size() <= 0 || db.Size() > 32<<20 {
		return nil, errors.New("frozen release must be a bounded local SQLite file")
	}
	raw, err := templaterules.ReadReleaseYAML(ctx, path, pin)
	if err != nil {
		return nil, err
	}
	var rel frozenRelease
	if err = strictyaml.Decode(raw, 24<<10, &rel); err != nil || rel.Schema != frozenReleaseSchema || len(rel.Entries) < 1 || len(rel.Entries) > 8 {
		return nil, errors.New("invalid frozen release")
	}
	state := &releaseRuntime{pin: pin, path: path, rules: map[string]releasedRule{}}
	for i, e := range rel.Entries {
		s, err := templaterules.Parse(e.Selector)
		if err != nil || i > 0 && rel.Entries[i-1].Selector >= e.Selector {
			return nil, errors.New("invalid frozen rule ordering")
		}
		r, row, err := templaterules.ResolveYAMLRule(ctx, path, s)
		if err != nil || e.Body != row.SHA256 || e.Rule != r.Digest || closedReleaseRule(r) != nil {
			return nil, errors.New("frozen rule differs from pinned version and bytes")
		}
		a := e.Rhythm
		if a.Samples < 4 || a.Median < 0 || a.P90 < a.Median || a.Low < 0 || a.Low > 1000 || a.Longest < 0 {
			return nil, errors.New("invalid aggregate rhythm")
		}
		study := r.Rule.EvidenceStudy
		if study == nil && e.TimingBasis != "" || study != nil && !canonicalEditorialHash(e.TimingBasis) {
			return nil, errors.New("invalid frozen study timing basis")
		}
		rr := releasedRule{e, r}
		if rr.profileRef().SHA256 != e.ProfileSHA {
			return nil, errors.New("frozen production profile digest mismatch")
		}
		state.rules[e.Selector] = rr
	}
	return state, nil
}

func bindFrozenTemplate(ctx context.Context, path, pin, active string) (context.Context, error) {
	state, err := readFrozenTemplate(ctx, path, pin)
	if err != nil {
		return ctx, err
	}
	if _, ok := state.rules[active]; !ok {
		return ctx, errors.New("active selector not in release")
	}
	state.active = active
	return context.WithValue(ctx, releaseContextKey{}, state), nil
}

func resolveProductionTemplateRow(ctx context.Context, path string, sel templaterules.Selection) (templaterules.Resolved, error) {
	rel := runtimeRelease(ctx)
	if rel == nil {
		return templaterules.Resolve(ctx, path, sel)
	}
	rule, ok := rel.rules[sel.String()]
	if path != rel.path || sel.String() != rel.active || !ok {
		return templaterules.Resolved{}, errors.New("rule is not in the bound frozen release")
	}
	return rule.rule, nil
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

func catalogFrozenTemplates(ctx context.Context, path, pin string) ([]frozenEntry, error) {
	state, err := readFrozenTemplate(ctx, path, pin)
	if err != nil {
		return nil, err
	}
	out := make([]frozenEntry, 0, len(state.rules))
	for _, r := range state.rules {
		out = append(out, r.entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Selector < out[j].Selector })
	return out, nil
}
