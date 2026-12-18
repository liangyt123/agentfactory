package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func TestFixedDirectorWaitsForAllAssetsAcrossReopen(t *testing.T) {
	ctx := t.Context()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	save := func(value any) artifact.Ref {
		t.Helper()
		ref, err := saveJSON(ctx, store, value)
		if err != nil {
			t.Fatal(err)
		}
		return ref
	}
	source := strings.Repeat("a", 64)
	profile := save("source-independent-template-fixture")
	sel, err := templaterules.Register(ctx, filepath.Join(t.TempDir(), "styles.sqlite"), templaterules.Version{
		Name: "waiting-fixture", Version: "1", TemplateSHA256: strings.Repeat("b", 64),
		Evidence: templaterules.Ref{SHA256: profile.SHA256, Size: profile.Size, MediaType: profile.MediaType},
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: 90,
			Mechanisms: []templaterules.Mechanism{{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rule, caption := save(ruleEvidence{Profile: profile, Selection: sel}), save("independent-caption-fixture")
	text := []string{"Seed absorbs water", "Leaves track daylight"}
	cues := []videoingest.EditingCaption{}
	segs := []videoingest.SpeechSegment{}
	slots := []paragraphImageSlot{}
	for i, s := range text {
		cues = append(cues, videoingest.EditingCaption{StartFrame: int64(90 * i), EndFrame: int64(90 * (i + 1)), Text: s})
		segs = append(segs, videoingest.SpeechSegment{Start: float64(3 * i), End: float64(3 * (i + 1)), Text: s, Words: []videoingest.SpeechWord{{Start: float64(3 * i), End: float64(3*i) + 1, Text: s}}})
		slots = append(slots, paragraphImageSlot{Cue: i, Purpose: "Illustrate " + s, MinHold: 24, Use: "explanation"})
	}
	clock, err := captionClockSHA(cues)
	if err != nil {
		t.Fatal(err)
	}
	paragraph := save(paragraphVisualPlan{Schema: paragraphEditorialSchema, SourceSHA: source, RuleSHA: sel.Digest, CaptionSHA: clock,
		Beats: []paragraphVisualBeat{{FirstCue: 0, LastCue: 1, Goal: "Explain two independent observations", Reason: "Show each observation on cue", Visual: "required_images", ImageSlots: slots}}})
	speech := save(videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source, DurationMS: 6000, Provider: "fixture", Model: "fixture", Language: "en", Segments: segs})
	paragraphBase := save(hfPlanRecord{Media: &caption, CaptionEvidence: &caption, TemplateRule: &rule, Transcript: speech, ParagraphEvidence: &paragraph,
		DirectorPolicy: audienceSkillStoryboardPolicy,
		Plan:           videoingest.EditingPlan{SchemaVersion: videoingest.EditingPlanSchema, SourceSHA256: source, SourceDurationMS: 6000, Frames: 180, FPS: 30, Width: 720, Height: 1280, Layout: "explain-semantic", Captions: cues}})
	var upstream, prep, locks, scenes, renders atomic.Int32
	r := productionResources{OutputRoot: t.TempDir(), TemplateRule: &rule, TemplateProfile: &profile, TemplateModel: &decisionProvider{directorSkill: true},
		Source: "unused.mp4", ASRPython: "python", ASRModel: "mock", HFExecutable: "unused"}
	full := applicationProductionCatalog(store, r)
	byID := map[string]productionCapabilityDescriptor{}
	for _, h := range full {
		byID[h.Descriptor.ID] = h.Descriptor
	}
	// Actual production prepare/lock against immutable CAS evidence, with
	// instrumented expensive operations and a real on-disk StepHarbor ledger.
	d := byID["paragraph_visual_plan"]
	steps := []recipeStep{{ID: "paragraph", CapabilityID: d.ID, Owner: "plugin", Execution: "tool", Inputs: d.Inputs, Outputs: d.Outputs,
		Bindings: []recipeBinding{{Input: "caption_plan", Source: "request", Output: "caption_plan"}}}}
	for _, node := range [][2]string{{"prepare-assets", "video_editorial_assets_prepare"}, {"lock-assets", "video_editorial_assets_lock"}, {"editing", "video_storyboard_from_prepared_assets"}, {"render", "hyperframes_render"}} {
		d := byID[node[1]]
		parent := steps[len(steps)-1].ID
		steps = append(steps, recipeStep{ID: node[0], CapabilityID: d.ID, Owner: "plugin", Execution: "tool", Inputs: d.Inputs, Outputs: d.Outputs, DependsOn: []string{parent},
			Bindings: []recipeBinding{{Input: d.Inputs[0].Name, Source: "step_output", StepID: parent, Output: d.Inputs[0].Name}}})
	}
	plan := recipeProposal{Inputs: steps[0].Inputs, Steps: steps}
	in, err := capabilityOutput("caption_plan", paragraphBase)
	if err != nil {
		t.Fatal(err)
	}
	scope := map[string]any{"source_sha256": source}
	cfg := func(count int) *fineAssetConfig {
		t.Helper()
		if count == 0 {
			return nil
		}
		library := fineassets.Library{Schema: fineassets.Schema}
		approve := assetRevealApproval{Schema: assetRevealSchema, Source: source, Caption: caption, Speech: speech}
		for i := range count {
			jpg, err := fineassets.DrawEditorialDiagram([]fineassets.DiagramShape{
				{Kind: "box", Color: "support", X: 8 + i*6, Y: 10, U: 32, V: 42},
				{Kind: "line", Color: "light", X: 32, Y: 26, U: 58, V: 26},
				{Kind: "ellipse", Color: "accent", X: 58, Y: 9, U: 92, V: 42},
			})
			if err != nil {
				t.Fatal(err)
			}
			id, sha := fmt.Sprintf("seed-fixture-%d", i), digest(jpg)
			library.Assets = append(library.Assets, fineassets.Asset{ID: id, OriginalSHA: sha, SHA: sha, JPEG: jpg, Description: text[i]})
			approve.Images = append(approve.Images, assetRevealImage{ID: id, SHA: sha, Cue: i, Mode: "no_timed_claim"})
		}
		approve.Library = save(library)
		approval := save(approve)
		return &fineAssetConfig{Library: approve.Library, RevealApproval: &approval, SceneOnly: true, SceneCueCoverage: true}
	}
	root, first := t.TempDir(), t.TempDir()
	db, err := videoWorkflowDatabase(root, "")
	if err != nil {
		t.Fatal(err)
	}
	var waiting *editorialAssetWait
	run := func(output string, c *fineAssetConfig, w *editorialAssetWait, scope map[string]any) (map[string]productionValues, *editorialAssetWait, error) {
		r.OutputRoot, r.FineAssets = output, c
		h := applicationProductionCatalog(store, r)
		for i := range h {
			switch h[i].Descriptor.ID {
			case "paragraph_visual_plan":
				h[i].Execute = func(_ context.Context, _ productionValues) (productionValues, error) {
					upstream.Add(1)
					return capabilityOutput("paragraph_plan", paragraphBase)
				}
			case "video_editorial_assets_prepare":
				stage := h[i].Execute
				h[i].Execute = func(c context.Context, in productionValues) (productionValues, error) {
					prep.Add(1)
					return stage(c, in)
				}
			case "video_editorial_assets_lock":
				stage := h[i].Execute
				h[i].Execute = func(c context.Context, in productionValues) (productionValues, error) {
					locks.Add(1)
					return stage(c, in)
				}
			case "video_storyboard_from_prepared_assets":
				h[i].Execute = func(c context.Context, in productionValues) (productionValues, error) {
					rec, err := readPlanningStage(c, store, in, "locked_assets")
					if err != nil || verifyEditorialAssetLock(c, store, rec) != nil || rec.AssetLock == nil {
						return nil, errors.New("storyboard received no verified asset lock")
					}
					scenes.Add(1)
					return productionValues{"editing_plan": in["locked_assets"]}, nil
				}
			case "hyperframes_render":
				h[i].Execute = func(_ context.Context, in productionValues) (productionValues, error) {
					renders.Add(1)
					return productionValues{"render": in["editing_plan"]}, nil
				}
			}
		}
		out, _, w, err := executeVideoPlanning(ctx, store, plan, in, scope, r, h, db, w)
		return out, w, err
	}
	for i, want := range [][]int{{0, 1}, {1}} {
		output := first
		if i != 0 {
			output = t.TempDir()
		}
		out, w, err := run(output, cfg(i), waiting, scope)
		if err != nil || w == nil || !slices.Equal(w.Cues, want) || out["editing"] != nil ||
			upstream.Load() != 1 || locks.Load() != 0 || scenes.Load() != 0 || renders.Load() != 0 {
			t.Fatalf("input %d should remain suspended: wait=%+v counts=%d/%d/%d/%d err=%v", i, w, upstream.Load(), locks.Load(), scenes.Load(), renders.Load(), err)
		}
		if _, err := os.Stat(filepath.Join(output, "editorial-asset-lock.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("waiting run has an asset lock")
		}
		waiting, err = readEditorialAssetWait(output)
		if err != nil || !sameRecipeJSON(waiting, w) {
			t.Fatalf("checkpoint did not survive reopening: %v", err)
		}
	}
	if _, _, err := run(t.TempDir(), cfg(2), waiting, map[string]any{"source_sha256": strings.Repeat("f", 64)}); err == nil {
		t.Fatal("new source joined an existing wait")
	}
	// A stopped writer may have left an incomplete pre-publication file.
	// It is not a ready handoff, nor may it block a fresh valid publication.
	stale := filepath.Join(root, waiting.PlanRun+"-prepared-assets.json.tmp")
	if err := os.WriteFile(stale, []byte("{incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		out, w, err := run(t.TempDir(), cfg(2-i), waiting, scope)
		if err != nil || w != nil || !json.Valid(out["render"]["render"]) {
			t.Fatalf("ready input should release full graph on run %d: %v %v", i, w, err)
		}
	}
	if upstream.Load() != 1 || prep.Load() != 3 || locks.Load() != 1 || scenes.Load() != 1 || renders.Load() != 1 {
		t.Fatalf("duplicate work: upstream=%d prep=%d lock=%d scenes=%d renders=%d", upstream.Load(), prep.Load(), locks.Load(), scenes.Load(), renders.Load())
	}
}
