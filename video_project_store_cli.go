package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type videoProjectDBKey struct{}

const videoProjectDatabaseFile = "video-projects.sqlite"

func videoProjectContext(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, videoProjectDBKey{}, path)
}

func videoProjectDB(ctx context.Context) string {
	path, _ := ctx.Value(videoProjectDBKey{}).(string)
	return path
}

func separateProjectDB(release, project string) (string, error) {
	if project == "" {
		return "", errors.New("frozen YAML project requires a separate -project-db")
	}
	frozen, err := os.Stat(release)
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(project)
	if err != nil {
		return "", err
	}
	target, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if !target.Mode().IsRegular() || os.SameFile(target, frozen) {
		return "", errors.New("project database must be a separate regular file, not the frozen template release or an alias")
	}
	return path, nil
}

func resolveProjectRuleBody(ctx context.Context, db string, s templaterules.Selection) (templaterules.Resolved, string, error) {
	if release := runtimeRelease(ctx); release != nil {
		r, ok := release.rules[s.String()]
		if !ok {
			return templaterules.Resolved{}, "", errors.New("project rule is not in the pinned frozen release")
		}
		return r.rule, r.entry.Body, nil
	}
	r, row, err := templaterules.ResolveYAMLRule(ctx, db, s)
	return r, row.SHA256, err
}

func verifyProjectRules(ctx context.Context, store artifact.Store, db string, p videoProject) error {
	active, err := templaterules.Parse(p.Template)
	if err != nil {
		return err
	}
	r, body, err := resolveProjectRuleBody(ctx, db, active)
	if release := runtimeRelease(ctx); release != nil && release.active.entry.Selector != p.Template {
		return errors.New("project active rule differs from the selected frozen rule")
	}
	if err != nil || body != p.TemplateBodySHA || r.Digest != p.Paragraph.RuleSHA {
		return errors.New("project active template rule must match its pinned SQLite YAML row and typed digest")
	}
	evidence, err := templaterules.Parse(p.EvidenceTemplate)
	if err != nil {
		return err
	}
	er, body, err := resolveProjectRuleBody(ctx, db, evidence)
	if err != nil || body != p.EvidenceBodySHA || er.Rule.EvidenceStudy == nil ||
		er.TemplateSHA256 != r.TemplateSHA256 {
		return errors.New("project evidence layout must match its pinned SQLite YAML witness rule")
	}
	resolved, err := readRuleResolution(ctx, store, *p.Paragraph.EvidenceStudy)
	if err != nil || !sameRecipeJSON(resolved.Selection, er) {
		return errors.New("compiled evidence layout does not match its SQLite YAML source rule")
	}
	return nil
}

func verifySQLiteVideoProject(ctx context.Context, store artifact.Store, compiled paragraphVisualPlan) (videoProject, error) {
	var p videoProject
	db := videoProjectDB(ctx)
	row := compiled.ProjectEntry
	if db == "" || row == nil || row.Encoding != "yaml/v1" || compiled.Project == nil ||
		row.SHA256 != compiled.Project.SHA256 || int64(row.Size) != compiled.Project.Size {
		return p, errors.New("YAML project requires its immutable SQLite source row before preview or render")
	}
	if release := runtimeRelease(ctx); release != nil {
		if _, err := separateProjectDB(release.path, db); err != nil {
			return p, err
		}
	}
	sel, err := templaterules.Parse(row.Selection)
	if err != nil {
		return p, err
	}
	raw, got, err := templaterules.ReadProjectYAML(ctx, db, sel, row.SHA256)
	if err != nil || got != *row {
		return p, errors.New("SQLite YAML project row differs from the locked revision")
	}
	p, err = decodeVideoProject(raw)
	if err != nil {
		return p, err
	}
	// For a frozen run, rule checks use the separately pinned release in ctx.
	return p, verifyProjectRules(ctx, store, db, p)
}

func runVideoProjectStore(command string, args []string, out io.Writer) error {
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	db := f.String("db", "", "AgentFactory SQLite rule/project library")
	cas := f.String("artifacts", "data/artifacts", "private original-evidence CAS")
	project := f.String("project", "", "new YAML project name@version")
	coverage := f.String("coverage-inventory", "", "independently selected immutable coverage inventory ref JSON")
	file := f.String("project-yaml", "", "one validated project YAML authoring file")
	from := f.String("from", "", "existing verified template version")
	to := f.String("to", "", "new YAML-backed template version (same name)")
	if err := f.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *db == "" || f.NArg() != 0 {
		return errors.New("explicit SQLite library is required")
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if command == "video-project-register" {
		s, err := templaterules.Parse(*project)
		if err != nil || *file == "" || *from != "" || *to != "" {
			return errors.New("registration requires project name@version and one YAML authoring file")
		}
		raw, err := readScopedAssetLocal(*file, videoProjectLimit)
		if err != nil {
			return err
		}
		p, err := decodeVideoProject(raw)
		if err != nil {
			return err
		}
		if err = verifyProjectRules(ctx, store, *db, p); err != nil {
			return err
		}
		ref, err := parseRecipeArtifactRef(*coverage)
		if err != nil || ref == nil || p.Paragraph.CoverageInventory == nil || *ref != *p.Paragraph.CoverageInventory {
			return errors.New("registration requires the exact independent -coverage-inventory ref separately from the project YAML")
		}
		inventory, err := readFilmCoverageArtifact(ctx, store, *ref)
		if err != nil {
			return err
		}
		if inventory.SourceSHA != p.Paragraph.SourceSHA || inventory.CaptionSHA != p.Paragraph.CaptionSHA {
			return errors.New("whole-film YAML does not belong to the registered project's source and caption clock")
		}
		row, err := templaterules.RegisterProjectYAML(ctx, *db, s, raw)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(row)
	}
	a, err := templaterules.Parse(*from)
	if err != nil {
		return err
	}
	b, err := templaterules.Parse(*to)
	if err != nil || a.Name != b.Name || a.Version == b.Version || *project != "" || *file != "" || *coverage != "" {
		return errors.New("migration requires a different explicit version of the same existing rule")
	}
	r, err := templaterules.Resolve(ctx, *db, a)
	if err != nil {
		return err
	}
	old, err := verifyRegisteredTemplate(ctx, store, r)
	if err != nil {
		return fmt.Errorf("archived template evidence: %w", err)
	}
	v := r.Version
	v.Version = b.Version
	r, err = templaterules.Register(ctx, *db, v)
	if err != nil {
		return err
	}
	r, row, err := templaterules.ResolveYAMLRule(ctx, *db, b)
	if err != nil {
		return err
	}
	now, err := verifyRegisteredTemplate(ctx, store, r)
	if err != nil {
		return err
	}
	if now.Profile != old.Profile {
		return errors.New("migrating a template cannot change the original verified profile")
	}
	ref, err := saveJSON(ctx, store, now)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(map[string]any{"row": row, "resolved_rule": ref, "typed_rule_sha256": r.Digest, "archived_version_retained": a.String()})
}
