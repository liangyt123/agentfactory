package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type hfPlanRecord struct {
	SchemaVersion string                  `json:"schema_version"`
	Media         *artifact.Ref           `json:"media,omitempty"`
	Transcript    artifact.Ref            `json:"transcript"`
	Plan          videoingest.EditingPlan `json:"plan"`

	CaptionTextEvidence *artifact.Ref `json:"caption_text_evidence,omitempty"`
	CaptionEvidence     *artifact.Ref `json:"caption_evidence,omitempty"`
	CoverageInventory   *artifact.Ref `json:"film_coverage_inventory,omitempty"`
	ParagraphEvidence   *artifact.Ref `json:"paragraph_visual_plan,omitempty"`
	AssetLock           *artifact.Ref `json:"asset_preparation_lock,omitempty"`
	AssetEvidence       *artifact.Ref `json:"asset_evidence,omitempty"`
	SceneEvidence       *artifact.Ref `json:"scene_evidence,omitempty"`
	TemplateRule        *artifact.Ref `json:"template_rule,omitempty"`
	DirectorPolicy      string        `json:"director_policy,omitempty"`
	NativeRoute         *artifact.Ref `json:"private_native_route,omitempty"`
	LedgerContinuity    bool          `json:"private_ledger_continuity,omitempty"`
	OpeningExhibit      *artifact.Ref `json:"private_opening_exhibit,omitempty"`
	PhotoMattes         *artifact.Ref `json:"private_photo_mattes,omitempty"`
	ReplicaApproval     *artifact.Ref `json:"replica_comparison_approval,omitempty"`
}

type hfRenderRecord struct {
	SchemaVersion string                         `json:"schema_version"`
	Plan          artifact.Ref                   `json:"plan"`
	Directory     string                         `json:"relative_directory,omitempty"`
	Receipt       videoingest.HyperFramesReceipt `json:"receipt"`
	Binding       *hfInputBinding                `json:"input_binding,omitempty"`
	BindingSHA    string                         `json:"input_binding_sha256,omitempty"`
}

func compileHFPlan(ctx context.Context, store artifact.Store, source string, transcript artifact.Ref, media *artifact.Ref, title, layout string) (hfPlanRecord, error) {
	out := hfPlanRecord{SchemaVersion: "agentfactory.hyperframes-plan/v1", Media: media, Transcript: transcript}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, transcript, maxArtifact)
	if err != nil {
		return out, err
	}
	identity, frames, err := videoingest.InspectEditingSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil {
		return out, err
	}
	out.Plan, err = videoingest.BuildEditingPlan(identity, speech, frames, title, layout)
	return out, err
}

// Rebuild the exact editing inputs and replay all evidence before calling the
// renderer. The pinned rule is part of the scene base hash, not a late style
// annotation; installing it after replay would invalidate an otherwise valid
// source-bound storyboard.
func verifyHFPlanForRender(ctx context.Context, store artifact.Store, record hfPlanRecord, source string) error {
	_, err := verifyAndBindHFPlanForRender(ctx, store, record, source)
	return err
}

func verifyAndBindHFPlanForRender(ctx context.Context, store artifact.Store, record hfPlanRecord, source string) (hfInputBinding, error) {
	var empty hfInputBinding
	rebuilt, err := compileHFPlan(ctx, store, source, record.Transcript, record.Media, record.Plan.Title, record.Plan.Layout)
	if record.CaptionEvidence != nil && record.CaptionTextEvidence != nil {
		return empty, errors.New("conflicting caption evidence")
	}
	if err == nil && record.CaptionTextEvidence != nil {
		rebuilt, err = replayCaptionTextDecision(ctx, store, rebuilt, *record.CaptionTextEvidence)
	}
	if err == nil && record.CaptionEvidence != nil {
		rebuilt, err = replayCaptionDecision(ctx, store, rebuilt, *record.CaptionEvidence)
	}
	if err == nil && record.AssetEvidence != nil {
		rebuilt, err = replayRenderAssets(ctx, store, rebuilt, record)
	}
	if err != nil {
		return empty, fmt.Errorf("rebuild source and caption evidence: %w", err)
	}
	if record.TemplateRule != nil {
		if record.SceneEvidence == nil {
			return empty, errors.New("fixed rule requires source-bound scene evidence")
		}
		rule, readErr := readRuleResolution(ctx, store, *record.TemplateRule)
		if readErr != nil {
			return empty, fmt.Errorf("replay fixed template rule: %w", readErr)
		}
		if editorialRecoveryRule(rule.Selection.Rule) {
			rebuilt.PhotoMattes, rebuilt.NativeRoute = record.PhotoMattes, record.NativeRoute
			rebuilt.LedgerContinuity, rebuilt.OpeningExhibit = record.LedgerContinuity, record.OpeningExhibit
		}
		rebuilt.TemplateRule = record.TemplateRule
	}
	if record.DirectorPolicy != "" && (record.DirectorPolicy != audienceSkillStoryboardPolicy || record.TemplateRule == nil || record.SceneEvidence == nil || record.ReplicaApproval != nil) {
		return empty, errors.New("invalid source-bound director policy")
	}
	rebuilt.DirectorPolicy = record.DirectorPolicy
	rebuilt.CoverageInventory = record.CoverageInventory
	rebuilt.ParagraphEvidence = record.ParagraphEvidence
	rebuilt.AssetLock = record.AssetLock
	if err := verifyEditorialAssetLock(ctx, store, rebuilt); err != nil {
		return empty, err
	}
	rebuilt.ReplicaApproval = record.ReplicaApproval
	rebuilt.PhotoMattes = record.PhotoMattes
	rebuilt.NativeRoute = record.NativeRoute
	rebuilt.LedgerContinuity = record.LedgerContinuity
	rebuilt.OpeningExhibit = record.OpeningExhibit
	if record.SceneEvidence != nil {
		rebuilt, err = replayTemplateScenes(ctx, store, rebuilt, *record.SceneEvidence)
		if err != nil {
			return empty, fmt.Errorf("replay source-bound scene evidence: %w", err)
		}
	}
	if !sameRecipeJSON(rebuilt, record) {
		return empty, errors.New("editing plan does not match the original source and transcript")
	}
	return verifyHFInputBinding(ctx, store, record)
}

// New paragraph receipts bind asset staging after the rule and the plan were
// attached. Legacy asset receipts were staged before those attachments.
func replayRenderAssets(ctx context.Context, store artifact.Store, base, record hfPlanRecord) (hfPlanRecord, error) {
	if record.ParagraphEvidence != nil {
		if _, err := editorialPlanForReplay(ctx, store, record); err != nil {
			return base, err
		}
		base.TemplateRule = record.TemplateRule
		base.DirectorPolicy = record.DirectorPolicy
		base.CoverageInventory = record.CoverageInventory
		base.ParagraphEvidence = record.ParagraphEvidence
	}
	return replayFineAssets(ctx, store, base, *record.AssetEvidence)
}

func renderHFPlan(ctx context.Context, store artifact.Store, ref artifact.Ref, record hfPlanRecord, source, output string, provider videoingest.HyperFrames) (hfRenderRecord, error) {
	return renderHFPlanWithRenderer(ctx, store, ref, record, source, output, provider, videoingest.RenderHyperFrames)
}

// boundNativeRouteFailure carries only the trusted producer's typed, decoded
// observation. The framework may serialize its error string; the live
// finecut caller preserves the bound cause separately when needed.
type boundNativeRouteFailure struct {
	cause      error
	rule, plan artifact.Ref
	evidence   videoingest.NativeRoutePixelReport
}

func (e *boundNativeRouteFailure) Error() string { return e.cause.Error() }
func (e *boundNativeRouteFailure) Unwrap() error { return e.cause }

func renderHFPlanWithRenderer(ctx context.Context, store artifact.Store, ref artifact.Ref, record hfPlanRecord, source, output string, provider videoingest.HyperFrames, render hfRenderer) (hfRenderRecord, error) {
	out := hfRenderRecord{SchemaVersion: "agentfactory.hyperframes-export/v2", Plan: ref}
	actual, err := artifact.ReadJSON[hfPlanRecord](ctx, store, ref, maxArtifact)
	if err != nil || !sameRecipeJSON(actual, record) {
		return out, errors.New("render does not have the exact stored editing plan")
	}
	binding, err := verifyAndBindHFPlanForRender(ctx, store, record, source)
	if err != nil {
		return out, err
	}
	if render == nil {
		return out, errors.New("missing renderer")
	}
	out.Binding = &binding
	out.BindingSHA, err = renderIdentityJSON(binding)
	if err != nil {
		return out, err
	}
	out.Receipt, err = render(ctx, provider, videoingest.FFmpegToolchain{}, record.Plan, source, output)
	if err != nil {
		if facts := out.Receipt.NativeRouteFacts; facts != nil && record.TemplateRule != nil {
			evidence := facts.Report()
			if evidence.IsVisualRejection() {
				return out, &boundNativeRouteFailure{cause: err, rule: *record.TemplateRule, plan: ref, evidence: evidence}
			}
		}
		return out, err
	}
	return out, afterRenderEditorialHook(ctx, store, record, filepath.Join(output, "final.mp4"), source, out.Receipt.NativeRouteFacts)
}

func runHyperFrames(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	source := fs.String("source", "", "private normalized local MP4 (or measurement source)")
	asr := fs.String("asr", "", "source-bound ASR JSON")
	from := fs.String("from", "", "immutable editing plan reference")
	title := fs.String("title", "", "short title, at most 20 characters")
	layout := fs.String("layout", "panel", "full or panel")
	kind := fs.String("kind", "probe", "probe, cuts or look")
	output := fs.String("output", "", "new local project directory")
	executable := fs.String("hf-executable", "", "absolute trusted CLI or Node executable")
	entry := fs.String("hf-entry", "", "absolute installed HyperFrames CLI .mjs entry")
	ruleDB := fs.String("template-rule-db", "", "SQLite template library (frozen replay uses a separate project database)")
	projectDB := fs.String("project-db", "", "target SQLite library for an authored frozen YAML project")
	releasePin := fs.String("frozen-template-sha256", "", "pinned release for isolated fixed-rule replay")
	activeRule := fs.String("template-rule", "", "exact frozen active selector for isolated replay")
	dir := fs.String("artifacts", "data/artifacts", "private artifact store")
	execute := fs.Bool("execute", false, "explicitly authorize local HyperFrames execution")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected HyperFrames arguments")
	}
	store, err := artifact.NewFilesystem(*dir, maxArtifact)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	emit := func(value any) error {
		ref, err := saveJSON(ctx, store, value)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(ref)
	}
	targetDB := *ruleDB
	if *releasePin != "" || *activeRule != "" {
		if (command != "hyperframes-render" && command != "hyperframes-inspect") || *ruleDB == "" || *activeRule == "" {
			return errors.New("frozen replay requires render/inspect, release database, exact rule and pin")
		}
		ctx, err = bindFrozenTemplate(ctx, *ruleDB, *releasePin, *activeRule)
		if err != nil {
			return err
		}
		targetDB = ""
		if *projectDB != "" {
			targetDB, err = separateProjectDB(*ruleDB, *projectDB)
			if err != nil {
				return err
			}
		}
	} else if *projectDB != "" {
		return errors.New("explicit -project-db requires a pinned frozen template release")
	}
	ctx = videoProjectContext(ctx, targetDB)
	provider := videoingest.HyperFrames{Executable: *executable, Entry: *entry}
	switch command {
	case "hyperframes-compile":
		if *source == "" || *asr == "" || *execute {
			return errors.New("compile requires source and ASR; does not execute HyperFrames")
		}
		var speech videoingest.Speech
		if err := decodeCutFile(*asr, &speech); err != nil {
			return err
		}
		ref, err := saveJSON(ctx, store, speech)
		if err != nil {
			return err
		}
		record, err := compileHFPlan(ctx, store, *source, ref, nil, *title, *layout)
		if err != nil {
			return err
		}
		return emit(record)
	case "hyperframes-measure":
		if !*execute || *source == "" || !filepath.IsAbs(*executable) {
			return errors.New("measurement requires an authorized local CLI and source")
		}
		m, err := videoingest.MeasureHyperFrames(ctx, provider, *source, *kind)
		if err != nil {
			return err
		}
		return emit(m)
	case "hyperframes-inspect", "hyperframes-render":
		ref, err := parseRecipeArtifactRef(*from)
		if err != nil || ref == nil {
			return errors.New("editing plan reference required")
		}
		record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, *ref, maxArtifact)
		if err != nil || record.SchemaVersion != "agentfactory.hyperframes-plan/v1" {
			return errors.New("invalid editing plan artifact")
		}
		if command == "hyperframes-inspect" {
			if err := verifyPreviewProjectEvidence(ctx, store, record); err != nil {
				return err
			}
			if *execute {
				return errors.New("inspection does not execute renderer")
			}
			page, err := videoingest.CompileHyperFrames(record.Plan)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(os.Stdout, page)
			return err
		}
		if !*execute || *source == "" || *output == "" || !filepath.IsAbs(*executable) || record.Media != nil {
			return errors.New("render requires direct source-bound plan, new output, authorized local CLI; composition-bound plans run via composition-run")
		}
		if err := os.MkdirAll(filepath.Dir(*output), 0700); err != nil {
			return err
		}
		result, err := renderHFPlan(ctx, store, *ref, record, *source, *output, provider)
		if err != nil {
			return err
		}
		return emit(result)
	default:
		return errors.New("unknown HyperFrames command")
	}
}

func verifyPreviewProjectEvidence(ctx context.Context, store artifact.Store, record hfPlanRecord) error {
	if record.DirectorPolicy == audienceSkillStoryboardPolicy || record.ParagraphEvidence != nil || record.AssetLock != nil {
		if err := verifyEditorialAssetLock(ctx, store, record); err != nil {
			return err
		}
		if record.SceneEvidence == nil {
			return errors.New("preview requires the recorded source-bound storyboard")
		}
		replayed, err := replayTemplateScenes(ctx, store, record, *record.SceneEvidence)
		if err != nil {
			return fmt.Errorf("preview storyboard replay: %w", err)
		}
		if !sameRecipeJSON(replayed, record) {
			return errors.New("preview storyboard differs from its recorded scene evidence")
		}
		return nil
	}
	for _, w := range record.Plan.PrivateImageRanges {
		if w.EvidenceScene != nil {
			return errors.New("preview cannot consume an evidence scene without its validated project and lock")
		}
	}
	return nil
}
