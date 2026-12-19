package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type observedPatternManifest struct {
	Schema      string                `json:"schema"`
	TemplateSHA string                `json:"template_sha256"`
	Items       []observedPatternItem `json:"patterns"`
}
type observedPatternItem struct {
	ID       string                   `json:"id"`
	Supports []observedPatternSupport `json:"supports"`
}
type observedPatternSupport struct {
	Level    string       `json:"level"`
	Evidence artifact.Ref `json:"evidence"`
}

// An operator-reviewed receipt records what was seen and what was not tested.
// The referenced local evidence is pinned and reloaded, not promoted by this.
type observedPatternReceipt struct {
	Schema      string       `json:"schema"`
	TemplateSHA string       `json:"template_sha256"`
	Kind        string       `json:"kind"`
	PatternIDs  []string     `json:"pattern_ids"`
	Observation artifact.Ref `json:"observation"`
}

const observedPatternManifestSchema = "agentfactory.template-observed-patterns/v1"
const observedPatternReceiptSchema = "agentfactory.template-pattern-evidence-receipt/v1"

func validateObservationDataRef(x artifact.Ref) bool {
	return x.Validate() == nil && x.MediaType == "application/json" && x.Size <= 1<<20
}
func projectObservedPatterns(ctx context.Context, store artifact.Store, ref artifact.Ref, sourceSHA string) (*templaterules.ObservedPatterns, error) {
	if !validateObservationDataRef(ref) || ref.Size > 48<<10 {
		return nil, errors.New("missing bounded private observation manifest")
	}
	raw, err := readProductionBlob(ctx, store, ref, 48<<10)
	if err != nil || digest(raw) != ref.SHA256 {
		return nil, errors.New("observation manifest missing or changed")
	}
	var m observedPatternManifest
	if err = decodeNarrative(raw, &m); err != nil {
		return nil, err
	}
	if m.Schema != observedPatternManifestSchema || m.TemplateSHA != sourceSHA || !canonicalEditorialHash(sourceSHA) || len(m.Items) == 0 || len(m.Items) > 5 {
		return nil, errors.New("observation manifest belongs to another reference or scope")
	}
	out := &templaterules.ObservedPatterns{Policy: templaterules.ObservedPolicy, Evidence: templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType}}
	seen := map[string]bool{}
	for _, x := range m.Items {
		principle := templaterules.ObservedPrinciple(x.ID)
		if principle == "" || seen[x.ID] || len(x.Supports) == 0 || len(x.Supports) > 3 {
			return nil, errors.New("unknown, repeated or unsupported observed principle")
		}
		seen[x.ID] = true
		record := templaterules.ObservedPattern{ID: x.ID, Principle: principle, Stage: "candidate_only", RealProduction: "not_verified", BlindTransfer: "not_verified"}
		levels, witnesses := map[string]bool{}, map[string]bool{}
		for _, s := range x.Supports {
			if (s.Level != templaterules.SupportOriginal && s.Level != templaterules.SupportManual && s.Level != templaterules.SupportCompiler) ||
				levels[s.Level] || !validateObservationDataRef(s.Evidence) || s.Evidence.Size > 12<<10 {
				return nil, errors.New("unsupported, duplicate or missing evidence support")
			}
			b, err := readProductionBlob(ctx, store, s.Evidence, 12<<10)
			if err != nil || digest(b) != s.Evidence.SHA256 {
				return nil, errors.New("support receipt absent or altered")
			}
			var r observedPatternReceipt
			if err = decodeNarrative(b, &r); err != nil {
				return nil, err
			}
			if r.Schema != observedPatternReceiptSchema || r.TemplateSHA != sourceSHA || r.Kind != s.Level || len(r.PatternIDs) < 1 || len(r.PatternIDs) > 5 ||
				!validateObservationDataRef(r.Observation) || witnesses[r.Observation.SHA256] {
				return nil, errors.New("support receipt provenance or evidence kind differs")
			}
			n := 0
			for _, id := range r.PatternIDs {
				if id == x.ID {
					n++
				}
				if templaterules.ObservedPrinciple(id) == "" {
					return nil, errors.New("unsupported receipt pattern")
				}
			}
			if n != 1 {
				return nil, errors.New("evidence receipt does not cover this candidate")
			}
			proof, err := readProductionBlob(ctx, store, r.Observation, 1<<20)
			if err != nil || digest(proof) != r.Observation.SHA256 || !json.Valid(proof) {
				return nil, errors.New("private observation summary missing, altered, or not valid JSON")
			}
			witnesses[r.Observation.SHA256] = true
			levels[s.Level] = true
			record.Support = append(record.Support, s.Level)
		}
		if !levels[templaterules.SupportOriginal] {
			return nil, errors.New("cannot learn a template principle solely from a reconstruction or fixture")
		}
		sort.Strings(record.Support)
		out.Items = append(out.Items, record)
	}
	sort.Slice(out.Items, func(i, j int) bool { return out.Items[i].ID < out.Items[j].ID })
	return out, nil
}

func uploadReviewedObservedManifest(ctx context.Context, store artifact.Store, path, sourceSHA string) (*templaterules.ObservedPatterns, error) {
	var m observedPatternManifest
	if err := readNarrativeFile(path, 48<<10, &m); err != nil {
		return nil, err
	}
	ref, err := saveJSON(ctx, store, m)
	if err != nil {
		return nil, err
	}
	return projectObservedPatterns(ctx, store, ref, sourceSHA)
}

func runObservedRuleStore(command string, args []string, w io.Writer) error {
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	cas := f.String("artifacts", "data/artifacts", "verified private immutable artifact store")
	db := f.String("template-rule-db", "", "existing AgentFactory template rule SQLite")
	target := f.String("template-rule", "", "exact name@version")
	pin := f.String("template-release-sha256", "", "externally pinned frozen YAML release digest")
	base := f.String("base-rule", "", "existing exact name@version to inherit without modifying it")
	manifest := f.String("observed-manifest", "", "private approved research manifest, never per-order input")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if f.NArg() != 0 || *db == "" {
		return errors.New("need an explicit local template database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if command == "template-rule-inspect" && *target == "" && *pin != "" && *manifest == "" && *base == "" {
		entries, err := catalogFrozenTemplates(ctx, *db, *pin)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(frozenRelease{Schema: frozenReleaseSchema, Entries: entries})
	}
	if _, err := templaterules.Parse(*target); err != nil {
		return err
	}
	if *pin != "" {
		if command != "template-rule-inspect" && command != "template-workflow-skill" {
			return errors.New("frozen releases are read-only")
		}
		var err error
		ctx, err = bindFrozenTemplate(ctx, *db, *pin, *target)
		if err != nil {
			return err
		}
	}
	store, err := newTemplateRuleArtifactStore(*cas, *pin != "")
	if err != nil {
		return err
	}
	if command == "template-rule-inspect" || command == "template-workflow-skill" {
		if *base != "" || *manifest != "" {
			return errors.New("inspection is read-only")
		}
		_, r, err := resolveTemplateRuleProduction(ctx, store, *db, *target)
		if err != nil {
			return err
		}
		if command == "template-workflow-skill" {
			skill, err := templaterules.CompileWorkflowSkill(r.Selection)
			if err != nil {
				return err
			}
			return json.NewEncoder(w).Encode(skill)
		}
		return json.NewEncoder(w).Encode(r)
	}
	if *base == "" || *manifest == "" || strings.EqualFold(*base, *target) {
		return errors.New("observation registration needs an existing base and distinct immutable name@version")
	}
	_, b, err := resolveTemplateRuleProduction(ctx, store, *db, *base)
	if err != nil {
		return fmt.Errorf("verify base template version: %w", err)
	}
	s, _ := templaterules.Parse(*target)
	v := b.Selection.Version
	v.Name, v.Version = s.Name, s.Version
	v.Rule.Observed, err = uploadReviewedObservedManifest(ctx, store, *manifest, v.TemplateSHA256)
	if err != nil {
		return err
	}
	resolved, err := templaterules.Register(ctx, *db, v)
	if err != nil {
		return err
	}
	if _, err = verifyRegisteredTemplate(ctx, store, resolved); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(resolved)
}
