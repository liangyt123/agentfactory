package main

import (
	"bytes"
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
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// Uses a real sealed release (or real historical template witnesses), but synthetic speech and asset
// fixtures, a deterministic local decision responder and a counted render
// substitute. This verifies graph behavior, not artistic or audible quality.
func TestNativeDirectorWaitsThenAuthorsOneYAML(t *testing.T) {
	root := os.Getenv("AF_M1_FIXTURES")
	releasePath := os.Getenv("AF_TEST_RABBIT_RELEASE_SQLITE")
	if root == "" && releasePath == "" {
		t.Skip("set AF_TEST_RABBIT_RELEASE_SQLITE to a real frozen release")
	}
	ctx := t.Context()
	tmp := t.TempDir()
	cas := filepath.Join(tmp, "cas")
	store, err := artifact.NewFilesystem(cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(tmp, "rules.sqlite")
	dbArchive := releasePath
	p := videoProject{Template: liveRabbitActiveRule, EvidenceTemplate: liveRabbitLayoutRule, Layout: "explain-semantic"}
	if releasePath == "" {
		for _, d := range m1Must(os.ReadDir(filepath.Join(root, "render-cas")))(t) {
			data := m1Must(os.ReadFile(filepath.Join(root, "render-cas", d.Name())))(t)
			if digest(data) != d.Name() {
				t.Fatal("fixture CAS digest differs")
			}
			if err := os.WriteFile(filepath.Join(cas, d.Name()), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		dbArchive = filepath.Join(root, "db/inputs/rules-yaml.sqlite")
		old := m1Must(os.ReadFile(filepath.Join(root, "yaml-proof/native-chip/verified/coverage-bound-chip.project.yaml")))(t)
		p = m1Must(decodeVideoProject(old))(t)
	}
	raw := m1Must(os.ReadFile(dbArchive))(t)
	if err := os.WriteFile(db, raw, 0600); err != nil {
		t.Fatal(err)
	}
	projectDB := db
	if releasePath != "" {
		projectDB = filepath.Join(tmp, videoProjectDatabaseFile)
		ctx = m1Must(bindFrozenTemplate(ctx, db, liveRabbitReleaseSHA, p.Template))(t)
	}
	ctx = videoProjectContext(ctx, projectDB)
	rev := templaterules.Selection{Name: "m1-deterministic-fixture", Version: "1"}
	author := m1Must(prepareDirectorProjectAuthor(ctx, store, db, rev, p.Template, p.EvidenceTemplate, p.Layout))(t)
	rule, info, err := resolveTemplateRuleProduction(ctx, store, db, p.Template)
	if err != nil {
		t.Fatal(err)
	}
	save := func(v any) artifact.Ref { return m1Must(saveJSON(ctx, store, v))(t) }
	source := digest([]byte("synthetic-only two reporting events M1"))
	text := []string{"本季出货8吨", "下季进货9吨"}
	anchor := []string{"出货8吨", "进货9吨"}
	cues := []videoingest.EditingCaption{}
	segs := []videoingest.SpeechSegment{}
	for i, line := range text {
		start := float64(i * 3)
		cues = append(cues, videoingest.EditingCaption{StartFrame: int64(i * 90), EndFrame: int64((i + 1) * 90), Text: line})
		segs = append(segs, videoingest.SpeechSegment{Start: start, End: start + 3, Text: line, Words: []videoingest.SpeechWord{
			{Start: start, End: start + 0.25, Text: strings.TrimSuffix(line, anchor[i])},
			{Start: start + 1.0/3, End: start + 3, Text: anchor[i]},
		}})
	}
	speech := videoingest.Speech{SchemaVersion: "agentfactory.asr/v1", SourceSHA256: source, DurationMS: 6000, Provider: "test fixture", Model: "deterministic", Language: "zh", Segments: segs}
	sp := save(speech)
	caption := save("test-only caption pin, not reviewed audio")
	plan := m1Must(videoingest.BuildEditingPlan(videoingest.Source{SHA256: source, DurationMS: 6000}, speech, 180, "M1 test", "explain-semantic"))(t)
	if !sameRecipeJSON(cues, plan.Captions) {
		t.Fatalf("unexpected synthetic fixture caption clock: %+v", plan.Captions)
	}
	b := hfPlanRecord{CaptionEvidence: &caption, Transcript: sp, Plan: plan}
	approved := save(b)
	var planning, final, locks, edits, renders atomic.Int32
	cfg := func(count int, corrupt string) *fineAssetConfig {
		if count == 0 {
			return nil
		}
		lib := fineassets.Library{Schema: fineassets.Schema}
		approval := assetRevealApproval{Schema: assetRevealSchema, Source: source, Speech: sp, Caption: caption}
		for i := range count {
			jpg := m1Must(fineassets.DrawEditorialDiagram([]fineassets.DiagramShape{
				{Kind: "box", Color: "support", X: 8 + i*6, Y: 10, U: 32, V: 42},
				{Kind: "line", Color: "light", X: 32, Y: 26, U: 58, V: 26},
				{Kind: "ellipse", Color: "accent", X: 58, Y: 9, U: 92, V: 42},
			}))(t)
			sha := digest(jpg)
			row := m1Must(store.Put(ctx, bytes.NewReader(jpg), "image/jpeg"))(t)
			id := fmt.Sprintf("fixture-report-%d", i)
			lib.Assets = append(lib.Assets, fineassets.Asset{ID: id, OriginalSHA: sha, SHA: sha, JPEG: jpg, Description: text[i]})
			approval.Images = append(approval.Images, assetRevealImage{
				ID: id, SHA: sha, Cue: i, Mode: "facts",
				Anchors: []assetRevealAnchor{{Claim: anchor[i], Words: anchor[i], First: 2*i + 1, Last: 2*i + 1, Frame: int64(i*90 + 10)}},
				SourceEvidence: &sourceEvidenceApproval{
					Display: videoingest.SourceEvidenceScene{Job: videoingest.EvidenceActual, Title: anchor[i][:6], Source: "测试表", Period: "Q2", Metric: "吨", Context: "仅测试", Value: fmt.Sprint(i + 8)},
					Origin:  "https://fixture.invalid/explicitly-synthetic",
					Rows:    []documentaryPanel{{Source: row, Location: "test-only original crop", Crop: [4]int{0, 0, fineassets.Width, fineassets.Height}}},
				},
			})
		}
		switch corrupt {
		case "wrong source":
			approval.Source = strings.Repeat("b", 64)
		case "early fact":
			approval.Images[0].Anchors[0].Frame--
		}
		approval.Library = save(lib)
		pin := save(approval)
		return &fineAssetConfig{Library: approval.Library, RevealApproval: &pin, SceneOnly: true, SceneCueCoverage: true}
	}
	respond := func(_ context.Context, path, hash string) (json.RawMessage, error) {
		var req decisionRequest
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		_, payload, ok := strings.Cut(req.Prompt, "\nINPUT:\n")
		if !ok {
			return nil, errors.New("decision missing typed inputs")
		}
		var input struct {
			Header  string             `json:"exact_yaml_header"`
			Intents []cueVisualIntent  `json:"locked_cue_intents"`
			Offers  []assetRevealImage `json:"approved_asset_offers"`
		}
		if err = json.Unmarshal([]byte(payload), &input); err != nil {
			return nil, err
		}
		var result any
		switch req.Purpose {
		case "film-coverage-planning":
			planning.Add(1)
			var inventory filmCoverageInventory
			if err = strictyaml.Decode([]byte(input.Header), filmCoverageLimit, &inventory); err != nil {
				return nil, err
			}
			for i := range anchor {
				q := i
				inventory.CueIntents = append(inventory.CueIntents, cueVisualIntent{Cue: &q, Kind: cueScene, Anchor: anchor[i], Subject: []string{"First actual report", "Second actual report"}[i], Material: "evidence"})
			}
			inventory.Items = []filmCoverageItem{{Cue: 0, Anchor: anchor[0], Channel: "evidence", Need: "Show the initial compact report"}, {Cue: 1, Anchor: anchor[1], Channel: "evidence", Need: "Show the second independent report"}}
			yaml, err := strictyaml.Encode(inventory)
			if err != nil {
				return nil, err
			}
			result = filmCoverageAnswer{YAML: string(yaml)}
		case "director-project-yaml":
			final.Add(1)
			if len(input.Offers) != 2 || len(req.Attachments) != 2 {
				return nil, errors.New("director called without all verified material")
			}
			var authored videoProject
			if err = strictyaml.Decode([]byte(input.Header), videoProjectLimit, &authored); err != nil {
				return nil, err
			}
			beat := paragraphVisualBeat{FirstCue: 0, LastCue: 1, Visual: "required_images", Goal: "Explain two independent reports", Reason: "Need two short source-backed displays",
				Audience: &paragraphAudience{Before: "Only knows speech category", Insight: "Understand both actual data points", Keep: "Each until its original cue ends"}}
			for i, a := range input.Offers {
				authored.Paragraph.CueActions = append(authored.Paragraph.CueActions, cueVisualAction{cueVisualIntent: input.Intents[i], Clock: "word", Keep: "none", In: &cueLayerRef{ID: a.ID, SHA: a.SHA}, MinStable: 30, Exit: "cue_end"})
				d := a.SourceEvidence.Display
				begin, end := int64(i*90+10), int64((i+1)*90)
				exit := "hard_cut"
				if i == 1 {
					exit = "end_of_clip"
				}
				beat.ImageSlots = append(beat.ImageSlots, paragraphImageSlot{Cue: i, Use: "source_evidence", EvidenceJob: d.Job, Purpose: "One compact independently sourced display", MinHold: 30})
				beat.Audience.Moments = append(beat.Audience.Moments, audienceMoment{Cue: i, Treatment: "evidence", Anchor: anchor[i], Readable: d.Value, CoverageIDs: []string{coverageID(i)},
					ProjectProof: &projectMomentProof{Asset: "primary_source", Scope: &projectSourceScope{Publisher: d.Source, URL: a.SourceEvidence.Origin, Period: d.Period, Unit: d.Metric},
						Window: &projectReadingWindow{Open: &begin, Ready: &begin, Until: &end, Close: &end, Exit: exit, Clock: "word"}}})
			}
			authored.Paragraph.Beats = []paragraphVisualBeat{beat}
			yaml, err := strictyaml.Encode(authored)
			if err != nil {
				return nil, err
			}
			result = directorProjectAnswer{YAML: string(yaml)}
		default:
			return nil, fmt.Errorf("unexpected fixture decision %s", req.Purpose)
		}
		data, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		return json.Marshal(decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: "deterministic local fixture", Result: data})
	}
	state := m1Must(videoWorkflowDatabase(tmp, ""))(t)
	run := func(c *fineAssetConfig, previous *editorialAssetWait) (map[string]productionValues, *editorialAssetWait, error) {
		provider := m1Must(newDecisionProvider("external", 3*time.Second))(t)
		out := t.TempDir()
		if err := provider.bind(out); err != nil {
			t.Fatal(err)
		}
		provider.directorSkill, provider.singleAttempt = true, true
		provider.bridge = &decisionBridge{text: respond, review: respond, supportsImage: true, slots: make(chan struct{}, 1), configDigest: "m1-local-fixture"}
		r := productionResources{OutputRoot: out, TemplateRule: &rule, TemplateProfile: &info.Profile, TemplateModel: provider, TemplateRuleDB: db,
			ProjectAuthor: author, FineAssets: c, Source: "fixture.mp4", ASRPython: "unused", ASRModel: "unused", HFExecutable: "unused"}
		if releasePath != "" {
			r.ProjectDB = projectDB
		}
		handlers := applicationProductionCatalog(store, r)
		full := m1Must(localVideoGraph(handlers))(t)
		i := slices.IndexFunc(full.Steps, func(s recipeStep) bool { return s.ID == "paragraph" })
		full.Steps = full.Steps[i:]
		full.Inputs = full.Steps[0].Inputs
		full.Steps[0].DependsOn = nil
		full.Steps[0].Bindings = []recipeBinding{{Input: "caption_plan", Source: "request", Output: "caption_plan"}}
		for i := range handlers {
			switch handlers[i].Descriptor.ID {
			case "video_editorial_assets_lock":
				h := handlers[i].Execute
				handlers[i].Execute = func(c context.Context, v productionValues) (productionValues, error) { locks.Add(1); return h(c, v) }
			case "video_storyboard_from_prepared_assets":
				handlers[i].Execute = func(c context.Context, v productionValues) (productionValues, error) {
					l, err := readPlanningStage(c, store, v, "locked_assets")
					if err != nil || l.AssetLock == nil || l.ParagraphEvidence == nil {
						return nil, errors.New("storyboard started without final YAML asset lock")
					}
					if err = verifyEditorialAssetLock(c, store, l); err != nil {
						return nil, err
					}
					replayed, err := replayRenderAssets(c, store, b, l)
					if err != nil || !sameRecipeJSON(replayed.Plan.Assets, l.Plan.Assets) {
						return nil, fmt.Errorf("final assets cannot replay at real render boundary: %w", err)
					}
					if releasePath != "" {
						paragraph := m1Must(artifact.ReadJSON[paragraphVisualPlan](c, store, *l.ParagraphEvidence, maxArtifact))(t)
						if _, err := verifySQLiteVideoProject(c, store, paragraph); err != nil {
							return nil, fmt.Errorf("render boundary could not read target project against pinned release: %w", err)
						}
						if _, _, err := templaterules.ReadProjectYAML(c, db, rev, paragraph.ProjectEntry.SHA256); !errors.Is(err, templaterules.ErrNotFound) {
							return nil, fmt.Errorf("target project leaked into release or release unreadable: %v", err)
						}
					}
					edits.Add(1)
					return productionValues{"editing_plan": v["locked_assets"]}, nil
				}
			case "hyperframes_render":
				handlers[i].Execute = func(_ context.Context, v productionValues) (productionValues, error) {
					renders.Add(1)
					return productionValues{"render": v["editing_plan"]}, nil
				}
			}
		}
		in := m1Must(capabilityOutput("caption_plan", approved))(t)
		outcome, _, wait, err := executeVideoPlanning(ctx, store, full, in, map[string]any{"source_sha256": source}, r, handlers, state, previous)
		if wait != nil {
			wait = m1Must(readEditorialAssetWait(out))(t)
		}
		return outcome, wait, err
	}
	var checkpoint *editorialAssetWait
	for i, want := range [][]int{{0, 1}, {1}} {
		out, w, err := run(cfg(i, ""), checkpoint)
		if err != nil || w == nil || w.Coverage == nil || w.Paragraph != nil || !slices.Equal(w.Cues, want) || out["render"] != nil ||
			planning.Load() != 1 || final.Load() != 0 || locks.Load() != 0 || edits.Load() != 0 || renders.Load() != 0 {
			t.Fatalf("partial %d escaped preparation: wait=%+v counts=%d/%d/%d/%d/%d err=%v", i, w, planning.Load(), final.Load(), locks.Load(), edits.Load(), renders.Load(), err)
		}
		checkpoint = w
	}
	for corrupt, want := range map[string]string{"wrong source": "differs from exact source", "early fact": "lacks an exact verified word span"} {
		if _, _, err := run(cfg(2, corrupt), checkpoint); err == nil || !strings.Contains(err.Error(), want) || final.Load() != 0 {
			t.Fatalf("%s reached final author: %v", corrupt, err)
		}
	}
	for _, count := range []int{2, 0, 1} {
		out, w, err := run(cfg(count, ""), checkpoint)
		if err != nil || w != nil || out["render"] == nil {
			t.Fatalf("ready work failed after reopen/duplicate arrival: %v (%+v)", err, w)
		}
	}
	if planning.Load() != 1 || final.Load() != 1 || locks.Load() != 1 || edits.Load() != 1 || renders.Load() != 1 {
		t.Fatalf("expected one publish, got planning/final/lock/edit/render: %d/%d/%d/%d/%d", planning.Load(), final.Load(), locks.Load(), edits.Load(), renders.Load())
	}
	if releasePath != "" {
		if after := m1Must(os.ReadFile(db))(t); !bytes.Equal(after, raw) {
			t.Fatal("native author edited the frozen rules database")
		}
	}
	t.Log("material wait -> partial wait -> wrong source/early fact rejected -> fully verified -> exactly one final YAML, lock, storyboard handoff and simulated renderer despite reopen")
}

func m1Must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
