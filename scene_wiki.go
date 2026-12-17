package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Embed the trusted bridge shipped with this exact binary, not a script
// supplied by a model. Original Resource2Skill checkout is operator-bound.
//
//go:embed tools/research/video_wiki.py tools/research/video_wiki_adapter.py tools/research/video_capabilities.json tools/research/resource2skill.py tools/research/video_experience.json
var sceneWikiBridge embed.FS

type sceneWikiEntry struct {
	SkillID          string   `json:"skill_id"`
	Name             string   `json:"name"`
	Overview         string   `json:"overview"`
	Tags             []string `json:"tags"`
	Status           string   `json:"status"`
	Recipe           string   `json:"recipe"`
	Source           string   `json:"source"`
	PromotionAllowed bool     `json:"promotion_allowed"`
}

type sceneWikiContext struct {
	Schema           string           `json:"schema"`
	UpstreamRevision string           `json:"upstream_revision"`
	Entries          []sceneWikiEntry `json:"entries"`
	PromotionAllowed bool             `json:"promotion_allowed"`
}

func (c sceneWikiContext) valid() bool {
	if c.Schema != "agentfactory.video-production-context/v1" ||
		c.UpstreamRevision != "1d562f932f65a7fe7ecfc40f946ad97b4b4dc866" || c.PromotionAllowed || len(c.Entries) == 0 || len(c.Entries) > 6 {
		return false
	}
	known := map[string]string{}
	for _, e := range sceneExperience() {
		known["experience_"+e["id"]] = e["status"] + ": " + e["mechanism"]
	}
	for _, e := range c.Entries {
		want, ok := known[e.SkillID]
		if !ok || e.Status != "reference_only" || e.Source != "registry_metadata" || e.PromotionAllowed ||
			e.Overview != want || e.Recipe != want {
			return false
		}
		delete(known, e.SkillID)
	}
	return true
}

func loadSceneWiki(ctx context.Context, store artifact.Store, python, checkout, wiki, root string) (*artifact.Ref, error) {
	if checkout == "" && wiki == "" {
		return nil, nil
	}
	if !filepath.IsAbs(checkout) || !filepath.IsAbs(wiki) || !filepath.IsAbs(python) {
		return nil, errors.New("Resource2Skill requires absolute trusted checkout, private wiki, and Python")
	}
	dir := filepath.Join(root, "resource2skill-bridge")
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	entries, err := sceneWikiBridge.ReadDir("tools/research")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := sceneWikiBridge.ReadFile("tools/research/" + entry.Name())
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name()), raw, 0600); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, python, "-I", filepath.Join(dir, "video_wiki.py"), "--checkout", checkout, "--wiki", wiki, "production-context")
	raw, err := cmd.Output()
	if err != nil || len(raw) > 64<<10 {
		return nil, errors.New("original Resource2Skill production discovery failed")
	}
	var result sceneWikiContext
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&result); err != nil || !result.valid() {
		return nil, errors.New("invalid or modified Resource2Skill discovery evidence")
	}
	ref, err := saveJSON(ctx, store, result)
	return &ref, err
}

// Record objectively derived mechanism use from the executable plan;
// do not trust self-reported skill IDs or equate use with promotion.
func usedSceneMechanisms(p videoingest.SceneProgram) []string {
	flags := map[string]bool{}
	for _, s := range p.Scenes {
		if s.Presenter.W == s.Presenter.H && s.Presenter.Radius == s.Presenter.W/2 {
			flags["circular_presenter"] = true
		}
		if s.BackdropBlur > 0 {
			flags["blurred_backdrop"] = true
		}
		if s.FlashFrames > 0 {
			flags["flash_transition"] = true
		}
		if len(s.PresenterMotion) > 0 {
			flags["presenter_keyframes"] = true
		}
		if len(s.Layers) > 1 {
			flags["independent_layers"] = true
		}
		for _, l := range s.Layers {
			flags["layer_"+l.Kind] = true
			if len(l.Keyframes) > 0 {
				flags["object_keyframes"] = true
			}
			for _, k := range l.Keyframes {
				if k.RotateX != 0 || k.RotateY != 0 || k.Z != 0 {
					flags["perspective_motion"] = true
				}
			}
		}
	}
	ordered := []string{"circular_presenter", "blurred_backdrop", "flash_transition", "presenter_keyframes", "independent_layers", "layer_shape", "layer_text", "layer_plate", "layer_beam", "layer_document", "layer_image", "layer_infographic", "object_keyframes", "perspective_motion"}
	out := []string{}
	for _, key := range ordered {
		if flags[key] {
			out = append(out, key)
			delete(flags, key)
		}
	}
	if len(flags) != 0 {
		panic("unregistered mechanism: " + strings.Join(out, ","))
	}
	return out
}

// A learning hint can orient observation, but never authorize facts, replace
// independent visual review or participate in a target render as evidence.
type learningWikiKey struct{}

func readLearningWiki(ctx context.Context, store artifact.Store, ref *artifact.Ref) (*sceneWikiContext, error) {
	if ref == nil {
		return nil, nil
	}
	if ref.MediaType != "application/json" || ref.Size > 64<<10 || ref.Validate() != nil {
		return nil, errors.New("invalid Resource2Skill learning snapshot reference")
	}
	raw, err := readProductionBlob(ctx, store, *ref, 64<<10)
	if err != nil || digest(raw) != ref.SHA256 {
		return nil, errors.New("Resource2Skill learning snapshot missing or changed")
	}
	var hints sceneWikiContext
	if err := decodeDecision(raw, &hints); err != nil || !hints.valid() {
		return nil, errors.New("untrusted Resource2Skill learning snapshot")
	}
	return &hints, nil
}
