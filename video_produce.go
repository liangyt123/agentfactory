package main

import (
	"github.com/liangyt123/agentfactory/internal/frameproof"

	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/liangyt123/agentfactory/internal/studioengine"
	"github.com/liangyt123/agentfactory/productioncycle"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type localVideoRun struct {
	FrameProof            *artifact.Ref           `json:"frame_proof,omitempty"`
	AssetWait             *editorialAssetWait     `json:"asset_wait,omitempty"`
	SkillFeedbackStatus   string                  `json:"skill_feedback_status,omitempty"`
	SourceSHA256          string                  `json:"source_sha256,omitempty"`
	CandidateSkillSHA256  string                  `json:"candidate_skill_sha256,omitempty"`
	StageRuntime          []videoStageRuntime     `json:"stage_runtime,omitempty"`
	RenderNodeInvocations int                     `json:"render_node_invocations"`
	TemplateRule          *artifact.Ref           `json:"resolved_template_rule,omitempty"`
	SchemaVersion         string                  `json:"schema_version"`
	Status                string                  `json:"status"`
	Stage                 string                  `json:"stage"`
	Plan                  *artifact.Ref           `json:"plan,omitempty"`
	Approval              *artifact.Ref           `json:"approval,omitempty"`
	SkippedCuts           []string                `json:"skipped_pause_candidates,omitempty"`
	Steps                 map[string]artifact.Ref `json:"step_outputs,omitempty"`
	Versions              map[string]string       `json:"capability_versions,omitempty"`
	Candidate             string                  `json:"candidate,omitempty"`
	Final                 string                  `json:"final,omitempty"`
	FinalReview           *artifact.Ref           `json:"final_review,omitempty"`
	RoughReview           *artifact.Ref           `json:"roughcut_review,omitempty"`
	FineCatalog           *artifact.Ref           `json:"finecut_catalog,omitempty"`
	FineVersion           *int                    `json:"finecut_version,omitempty"`
	FineLayout            string                  `json:"finecut_layout,omitempty"`
	FineVisual            *artifact.Ref           `json:"finecut_visual,omitempty"`
	Failure               string                  `json:"failure,omitempty"`
	Template              *artifact.Ref           `json:"template,omitempty"`
	TemplateCheck         *artifact.Ref           `json:"template_check,omitempty"`
	ASRReview             *artifact.Ref           `json:"asr_window_review,omitempty"`
	ASRReviewStatus       string                  `json:"asr_window_review_status,omitempty"`
	ASRReviewFailure      string                  `json:"asr_window_review_failure,omitempty"`
	CaptionResolution     *artifact.Ref           `json:"caption_resolution,omitempty"`
	CaptionPreflight      *artifact.Ref           `json:"caption_preflight,omitempty"`
	CaptionHypotheses     *artifact.Ref           `json:"caption_hypotheses,omitempty"`
	ReusedRoughcut        *artifact.Ref           `json:"reused_roughcut_attempt,omitempty"`
	ResumedFrom           string                  `json:"resumed_from,omitempty"`
	ObservedExperiment    map[string]any          `json:"observed_experiment,omitempty"`
	stageStartedAt        time.Time
}

func writeLocalVideoJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0600)
}

type videoStageRuntime struct {
	Stage        string `json:"stage"`
	Milliseconds int64  `json:"elapsed_ms"`
	Completed    bool   `json:"completed"`
}

func (r *localVideoRun) endStage(now time.Time, completed bool) {
	if r.Stage != "" && !r.stageStartedAt.IsZero() {
		r.StageRuntime = append(r.StageRuntime, videoStageRuntime{r.Stage, now.Sub(r.stageStartedAt).Milliseconds(), completed})
	}
}

func setLocalVideoStage(report *localVideoRun, stage string) {
	if report == nil || stage == "" || report.Stage == stage {
		return
	}
	now := time.Now()
	report.endStage(now, true)
	if report.Stage != "" && !report.stageStartedAt.IsZero() {
		fmt.Fprintf(os.Stderr, "Video stage completed: stage=%s elapsed=%s\n", report.Stage, now.Sub(report.stageStartedAt).Round(time.Second))
	}
	report.Stage = stage
	report.stageStartedAt = now
	fmt.Fprintln(os.Stderr, "Video stage started:", stage)
}

func localVideoASR(ctx context.Context, store artifact.Store, python, model, source, root, name, language string, preview ...videoingest.ASRAudioInput) (artifact.Ref, videoingest.Speech, error) {
	var ref artifact.Ref
	var speech videoingest.Speech
	device, computeType, err := asrExecutionConfig()
	if err != nil {
		return ref, speech, err
	}
	script := filepath.Join(root, name+"-asr.py")
	if err := os.WriteFile(script, roughCutASRScript, 0600); err != nil {
		return ref, speech, err
	}
	dest := filepath.Join(root, name+"-asr")
	log, err := os.OpenFile(filepath.Join(root, name+"-asr.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ref, speech, err
	}
	cmd := exec.CommandContext(ctx, python, script, "--source", source, "--model-dir", model,
		"--language", language, "--device", device, "--compute-type", computeType, "--output", dest)
	cmd.Env = append(os.Environ(), "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1")
	cmd.Stdout, cmd.Stderr = log, log
	runErr := cmd.Run()
	if err := errors.Join(runErr, log.Close()); err != nil {
		return ref, speech, fmt.Errorf("offline ASR failed; see %s: %w", log.Name(), err)
	}
	if err := decodeCutFile(filepath.Join(dest, "transcript.json"), &speech); err != nil {
		return ref, speech, err
	}
	var identity videoingest.Source
	if len(preview) == 1 {
		measured, err := videoingest.MeasureASRAudioInput(ctx, source, videoingest.FFmpegToolchain{})
		if err != nil || measured != preview[0] {
			return ref, speech, errors.New("audio preview changed during ASR")
		}
		identity = videoingest.Source{SHA256: measured.MediaSHA256, DurationMS: measured.DurationMS}
	} else {
		var err error
		identity, err = videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
		if err != nil {
			return ref, speech, err
		}
	}
	if err := videoingest.ValidateSpeech(speech, identity); err != nil {
		return ref, speech, err
	}
	ref, err = saveJSON(ctx, store, speech)
	return ref, speech, err
}

func asrExecutionConfig() (string, string, error) {
	device := strings.TrimSpace(os.Getenv("AF_ASR_DEVICE"))
	if device == "" {
		device = "cpu"
	}
	if device != "cpu" && device != "cuda" {
		return "", "", errors.New("AF_ASR_DEVICE must be cpu or cuda")
	}
	computeType := strings.TrimSpace(os.Getenv("AF_ASR_COMPUTE_TYPE"))
	if computeType == "" {
		if device == "cuda" {
			computeType = "float16"
		} else {
			computeType = "int8"
		}
	}
	switch computeType {
	case "int8", "int8_float32", "int8_float16", "float16", "float32", "bfloat16":
		return device, computeType, nil
	default:
		return "", "", errors.New("AF_ASR_COMPUTE_TYPE is unsupported")
	}
}

// Explicit pause-only mode cannot approve any content candidate. Prefer
// longer measured gaps; record candidates skipped by existing EDL gates.
func localPauseApproval(plan videoingest.RoughCutPlan, ref artifact.Ref) (videoingest.CutApproval, []string, error) {
	out := videoingest.CutApproval{Plan: ref, IDs: []string{}}
	var candidates []videoingest.CutCandidate
	for _, c := range plan.Candidates {
		if c.Kind == "pause" {
			candidates = append(candidates, c)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].Range.EndMS-candidates[i].Range.StartMS > candidates[j].Range.EndMS-candidates[j].Range.StartMS
	})
	var skipped []string
	for _, c := range candidates {
		ids := append(append([]string{}, out.IDs...), c.ID)
		if _, err := videoingest.BuildRoughCutEDL(plan, ids); err != nil {
			skipped = append(skipped, c.ID)
			continue
		}
		out.IDs = ids
	}
	_, err := videoingest.BuildRoughCutEDL(plan, out.IDs)
	return out, skipped, err
}

// Use the existing production registry and StepHarbor binding. This is a
// host-authored starter graph, not a claim of learned/autonomous planning.
func localVideoGraph(catalog []productionHandler) (recipeProposal, error) {
	p := recipeProposal{Inputs: []recipeField{
		contractField("plan", "artifact-roughcut-plan"), contractField("approval", "artifact-cut-approval"),
		contractField("title", "string"), contractField("layout", "string"),
	}}
	byID := map[string]productionCapabilityDescriptor{}
	for _, h := range catalog {
		if h.Descriptor.Domain == "video" {
			byID[h.Descriptor.ID] = h.Descriptor
		}
	}
	req := func(field string) recipeBinding {
		return recipeBinding{Input: field, Source: "request", Output: field}
	}
	link := func(input, step, output string) recipeBinding {
		return recipeBinding{Input: input, Source: "step_output", StepID: step, Output: output}
	}
	add := func(id, capability string, parents []string, bindings ...recipeBinding) error {
		d, ok := byID[capability]
		if !ok {
			return errors.New("local video capability unavailable: " + capability)
		}
		p.Steps = append(p.Steps, recipeStep{ID: id, Owner: "plugin", Execution: "tool",
			CapabilityID: capability, Inputs: d.Inputs, Outputs: d.Outputs, DependsOn: parents, Bindings: bindings})
		return nil
	}
	transcriptCapability := "roughcut_reasr"
	if _, ok := byID["roughcut_project_original"]; ok {
		transcriptCapability = "roughcut_project_original"
	}
	err := errors.Join(
		add("decision", "roughcut_decision", nil, req("plan"), req("approval")),
		add("roughcut", "roughcut_render", []string{"decision"}, link("decision", "decision", "decision")),
		add("reasr", transcriptCapability, []string{"roughcut"}, link("media", "roughcut", "media")),
	)
	planArgs := []recipeBinding{link("media", "roughcut", "media"), link("transcript", "reasr", "transcript"), req("title"), req("layout")}
	if _, required := byID["paragraph_visual_plan"]; required {
		err = errors.Join(err,
			add("captions", "video_caption_prepare", []string{"roughcut", "reasr"}, planArgs...),
			add("paragraph", "paragraph_visual_plan", []string{"captions"}, link("caption_plan", "captions", "caption_plan")),
			add("prepare-assets", "video_editorial_assets_prepare", []string{"paragraph"}, link("paragraph_plan", "paragraph", "paragraph_plan")),
			add("lock-assets", "video_editorial_assets_lock", []string{"prepare-assets"}, link("prepared_assets", "prepare-assets", "prepared_assets")),
			add("editing", "video_storyboard_from_prepared_assets", []string{"lock-assets"}, link("locked_assets", "lock-assets", "locked_assets")),
		)
	} else {
		err = errors.Join(err, add("editing", "hyperframes_plan", []string{"roughcut", "reasr"}, planArgs...))
	}
	err = errors.Join(err, add("render", "hyperframes_render", []string{"editing"}, link("editing_plan", "editing", "editing_plan")))

	if err != nil {
		return p, err
	}
	return p, validateRecipeBindings(p.Inputs, p.Steps)
}

func runVideoProduce(args []string) (retErr error) {
	fs := flag.NewFlagSet("video-produce", flag.ContinueOnError)
	bgm := addBGMFlags(fs)
	source := fs.String("source", "", "private original oral-presentation video")
	template := fs.String("template", "", "private reference video for measured experimental scene planning")
	frameSpec := fs.String("frame-acceptance", "", "trusted prelocked decoded-frame YAML contract for publication")
	framePin := fs.String("frame-acceptance-sha256", "", "independently pinned contract SHA-256")
	templateRule := fs.String("template-rule", "", "use immutable name@version instead of measuring a template")
	templateRuleDB := fs.String("template-rule-db", "", "application-level SQLite rule library")
	projectDB := fs.String("project-db", "", "target SQLite YAML project library; frozen native author defaults to the job state directory")
	releaseSHA := fs.String("frozen-template-sha256", "", "require exact offline template-rule-freeze release; no reference CAS or original media")
	expectedRuleSHA := fs.String("expected-template-rule-sha256", "", "reject a template rule with a different digest")
	directorSkill := fs.Bool("director-skill", false, "use the fixed-rule director Skill for source-bound storyboard planning")
	replicaComparison := fs.String("replica-comparison-approval", "", "immutable reviewed comparison approval ref; fresh template run with no scene repairs")
	observedReveal := fs.Bool("observed-reveal-experiment", false, "explicit source-bound candidate-only overview reveal using the selected SQLite observed principle")
	observedVoice := fs.String("approved-synthetic-narration", "", "approved exact text for the fixed synthetic source, audited against original ASR")
	observedASR := fs.String("observed-original-asr", "", "actual original ASR JSON bound by the approved voice receipt")

	observedWindowApproval := fs.String("observed-window-sources", "", "narration-bound official sources for supported evidence windows")
	observedWindowDir := fs.String("observed-window-files", "", "directory of approved official evidence files named by SHA")
	observedFactApproval := fs.String("observed-facts-approval", "", "pin local official PDF page and date to the scoped narration")
	observedFactPDF := fs.String("observed-facts-pdf", "", "local approved exact official statement PDF")
	observedCache := fs.String("observed-exact-reasr-cache", "", "optional previously measured re-ASR receipt for exact-byte keep only")
	observedPriorASR := fs.String("observed-prior-reasr-json", "", "exact earlier measured re-ASR transcript named by the cache receipt")

	templateKnowledgePath := fs.String("template-knowledge-facts", "", "absolute JSON file of promoted Knowledge artifact refs from the same artifact store")
	wikiCheckout := fs.String("resource2skill-checkout", os.Getenv("AF_RESOURCE2SKILL_CHECKOUT"), "trusted pinned Resource2Skill checkout")
	wikiRoot := fs.String("resource2skill-wiki", os.Getenv("AF_RESOURCE2SKILL_WIKI"), "private Resource2Skill video wiki")
	output := fs.String("output", "", "new private run directory")
	artifacts := fs.String("artifacts", "data/artifacts", "local artifact store")
	templateReviewRevision := fs.String("template-reviewer-revision", "", "pinned external reviewer revision enabling exact reference reuse")
	model := fs.String("model-dir", "", "already downloaded faster-whisper model directory")
	python := fs.String("python", "python3", "local Python with faster-whisper")
	language := fs.String("language", "zh", "ASR language")
	executable := fs.String("hf-executable", "", "absolute trusted Node or HyperFrames CLI executable")
	entry := fs.String("hf-entry", "", "absolute installed HyperFrames CLI .mjs entry")
	title := fs.String("title", "", "optional short title")
	layout := fs.String("layout", "explain", "full, panel, explain or runtime")
	autoAssets := fs.Bool("auto-assets", false, "enable source-bound automatic illustration generation")
	assetMotion := fs.Bool("asset-motion", false, "enable bounded illustration fade in/out and automatic assets")
	assetLibrary := fs.String("asset-library", "", "optional private asset library reference JSON")
	assetSceneCues := fs.Bool("asset-scene-cues", false, "stage authorized private images for every exact approved caption instead of decoration cadence")
	assetRevealPath := fs.String("asset-reveal-approval", "", "local operator-approved exact image fact/word timing JSON (required with asset-scene-cues)")
	assetRevealSHA := fs.String("asset-reveal-sha256", "", "independently pinned SHA-256 of the image reveal approval file")
	carryPath := fs.String("asset-carry-approval", "", "trusted same-family continuity approval for exact scene assets")
	carrySHA := fs.String("asset-carry-sha256", "", "independently pinned SHA-256 of the continuity approval")
	projectPath := fs.String("project-yaml", "", "project files are imported using video-project-register, not used as production input")
	authorTables := fs.Bool("author-source-tables", false, "author neutral first-sentence table frames and disclose verified rows at their spoken anchors")
	readingRepairPath := fs.String("author-repair-reading", "", "pinned prior director YAML row receipt; only unbound reading foci may change in a new version")
	authorProject := fs.String("author-project", "", "ask the local director Skill to author a new immutable SQLite YAML project name@version")
	authorEvidenceRule := fs.String("author-evidence-rule", "", "witnessed SQLite YAML evidence-layout rule for native project authoring")
	projectCoverage := fs.String("coverage-inventory", "", "independently selected immutable inventory ref for an existing YAML project")
	projectVersion := fs.String("project", "", "pinned SQLite YAML video project name@version")
	projectSHA := fs.String("project-sha256", "", "expected exact YAML body digest of the registered project")
	projectPreview := fs.Bool("project-preview-only", false, "validate and compile the source-bound project; no video encoding")
	independentMCP := fs.String("independent-review-mcp", "", "private reviewed candidate: isolated A/V-only MCP reviewer, separate from agent-pull planning")
	privateCandidate := fs.Bool("private-candidate", false, "render a private MP4 after full evidence and storyboard validation, never publish")
	ledgerContinuity := fs.Bool("private-ledger-continuity", false, "preserve the full presenter camera through verified private spoken tables")
	privatePlanOnly := fs.Bool("private-candidate-plan-only", false, "save a validated private storyboard checkpoint before rendering")
	openingExhibit := fs.String("private-opening-exhibit", "", "exact independently approved CC0 physical prop for the first native table only; private candidate")
	openingExhibitPin := fs.String("private-opening-exhibit-sha256", "", "independent private opening exhibit YAML SHA-256")
	nativeRoute := fs.String("private-native-route", "", "approved evidence-bound source illustrations projected as one private native route scene")
	nativeRoutePin := fs.String("private-native-route-sha256", "", "independent private native route YAML SHA-256")
	photoMattes := fs.String("private-photo-mattes", "", "exact local source-bound YAML outlines for an authorized photo comparison, never automatic segmentation")
	photoMattePin := fs.String("private-photo-mattes-sha256", "", "independently pinned YAML photo-matte SHA-256")
	altReveal := fs.String("private-local-alternative-reveal", "", "second exact original photo approval, never a newly authored approval")
	altRevealPin := fs.String("private-local-alternative-reveal-sha256", "", "independent digest of the original alternate photo approval")
	altRevealCues := fs.String("private-local-alternative-reveal-cues", "", "comma-separated independently approved photo cues to select")
	localDirector := fs.Bool("private-local-director", false, "compile the locked cue outline and verified materials without a model; private candidate only")
	paragraphPath := fs.String("paragraph-visual-plan", "", "reviewed source-bound paragraph-to-visual handoff; required assets gate scene planning")
	paragraphSHA := fs.String("paragraph-visual-sha256", "", "independently pinned SHA-256 of the paragraph visual plan")
	candidateSkillPath := fs.String("candidate-paragraph-skill", "", "offline acceptance: explicit candidate planning Skill text")
	candidateSkillSHA := fs.String("candidate-paragraph-skill-sha256", "", "pin candidate Skill bytes before launching a fresh holdout")
	assetModel := fs.String("asset-model", "", "optional exact installed local Ollama embedding tag")
	assetEndpoint := fs.String("asset-endpoint", "http://127.0.0.1:11434", "local Ollama endpoint")
	assetCalls := fs.Int("asset-max-calls", 0, "explicit local embedding batch budget")
	assetCommons := fs.String("asset-commons-user-agent", "", "opt in to public-topic Commons search with descriptive user agent/contact")
	imageProvider := fs.String("asset-image-provider", "", "optional comfyui or images-api generator")
	imageEndpoint := fs.String("asset-image-endpoint", "", "trusted image provider origin")
	imageModel := fs.String("asset-image-model", "", "installed checkpoint filename or API model")
	imageCalls := fs.Int("asset-image-max-calls", 0, "explicit image generation budget 1..8")
	imageLocal := fs.Bool("asset-image-local-captions", false, "allow private caption excerpts only to trusted loopback generator")
	fineCatalogPath := fs.String("finecut-catalog", "data/finecut-runtime.json", "approved finecut runtime catalog")
	mode := fs.String("cuts", "pauses", "pauses, keep, reviewed, runtime or autonomous")
	decisionKind := fs.String("decision-provider", "external", "external host (default) or explicitly configured local model")
	allowUnverifiedASRCandidate := fs.Bool("allow-unverified-asr-candidate", false, "continue candidate-only production with the measured base transcript when ASR review remains uncertain; never publish as final")
	decisionMCP := fs.String("decision-mcp", "", "trusted local stdio MCP review configuration")
	agentPull := fs.Bool("agent-pull", false, "let a local agent pull and submit decisions without a model API or bridge")
	checkReady := fs.Bool("check-ready", false, "check local rendering and fixed-rule inputs without starting a video job")
	decisionWait := fs.Duration("decision-wait", 10*time.Minute, "per external decision deadline, bounded by production phase deadline")
	repairs := fs.Int("max-retake-repairs", 3, "autonomous roughcut repair budget 1..3")
	fineRepairs := fs.Int("max-scene-repairs", 3, "template finecut repair budget 0..3")
	retakeGate := fs.Bool("retake-gate", true, "recall adjacent retakes and block finecut on residual retake hypotheses")
	catalogPath := fs.String("runtime-catalog", "data/roughcut-runtime.json", "approved runtime policy catalog")
	from := fs.String("plan", "", "optional previously prepared immutable plan reference")
	captionScript := fs.String("caption-source-script", "", "authorized local source-bound original script or verified timed excerpt JSON")
	captionResolutionOnly := fs.Bool("caption-resolution-only", false, "resolve disputed cues from prior measured preflight, without rendering or auditory approval")
	captionPreflightOnly := fs.Bool("caption-preflight-only", false, "review text and independently recognize disputed captions, without rendering")
	reuseEditingPath := fs.String("reuse-editing-checkpoint", "", "immutable editing plan reference to refresh only host-owned storyboard while preserving verified inputs")
	reuseResolved := fs.String("reuse-caption-resolution", "", "reuse exact focused caption resolution draft in template review")
	reuseCaption := fs.String("reuse-caption-preflight", "", "reuse exact caption preflight evidence for template planning")
	captionAuditOnly := fs.Bool("caption-audit-only", false, "stop after actual roughcut checkpoint and aligned caption evidence; no rendering")
	reviewRenderPath := fs.String("resume-rendered-candidate", "", "reuse exact source-bound rendered-candidate checkpoint for unfinished editorial review")
	resumeFrom := fs.String("resume-from", "", "recover verified checkpoints from a stopped prior run")
	reuseRough := fs.String("reuse-roughcut-attempt", "", "reverify and reuse an actual clean roughcut attempt")
	reuseRoot := fs.String("reuse-roughcut-root", "", "private prior roughcut run directory")
	tailApprovalPath := fs.String("source-tail-approval", "", "local reviewed original source tail approval JSON for a fresh autonomous run")
	reuseASR := fs.String("reuse-asr-plan", "", "reuse original source-bound ASR from an older plan, remeasure current candidates")
	screenSeams := fs.Bool("screen-source-seams", true, "listen to flagged original retake edges before the first autonomous roughcut render")
	seamReview := fs.String("source-asr-seam-review", "", "locally reviewed original-source retake edge manifest; remeasure audio and render a new candidate")
	reuseASRReview := fs.String("reuse-asr-review", "", "replay completed original ASR review evidence against the exact base transcript")
	reuseReview := fs.Bool("reuse-source-review", false, "reuse the exact source review from -reuse-asr-plan, remeasure candidate boundaries")
	approvalPath := fs.String("approval", "", "explicit reviewed approval JSON")
	prepare := fs.Bool("prepare-only", false, "run original ASR and prepare reviewable plan only")
	execute := fs.Bool("execute", false, "authorize local production")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *source == "" || *output == "" || (!*localDirector && *model == "") || *prepare == *execute ||
		(*prepare && (*from != "" || *approvalPath != "")) ||
		(*mode != "pauses" && *mode != "keep" && *mode != "reviewed" && *mode != "runtime" && *mode != "autonomous") ||
		(*execute && ((*mode == "reviewed") != (*approvalPath != "") || (*mode == "reviewed" && *from == ""))) {
		return errors.New("require source, new output, local model and exactly one of -prepare-only or -execute; reviewed mode requires -plan and -approval")
	}
	sourceOnly := *execute && *mode == "autonomous" && !*observedReveal && !*captionAuditOnly && !*captionPreflightOnly && !*captionResolutionOnly
	if sourceOnly && (*reuseASR != "" || *reuseReview || *reuseCaption != "" || *reuseResolved != "" || *reuseASRReview != "" || *seamReview != "" || *allowUnverifiedASRCandidate) {
		return errors.New("native workflow only accepts text corrections bound to the one original ASR; publication gates cannot be skipped")
	}
	if (*privatePlanOnly && !*privateCandidate) || *privateCandidate &&
		(!sourceOnly || !*directorSkill || (*templateRule == "" && *projectVersion == "") || *releaseSHA == "" || *projectPreview || *reviewRenderPath != "" ||
			*replicaComparison != "" || *frameSpec != "" || *agentPull || *assetCommons != "" ||
			*imageProvider != "" || *imageEndpoint != "" || *assetModel != "" || !isolatedReviewNetwork()) {
		return errors.New("private-candidate requires a frozen autonomous pipeline, isolated local automatic decisions, and existing evidence gates")
	}
	if *ledgerContinuity && (!*localDirector || !*privateCandidate || !*authorTables) {
		return errors.New("ledger continuity requires private local director and verified source tables")
	}
	if (*openingExhibit != "" || *openingExhibitPin != "") && (!*ledgerContinuity || !*privateCandidate || !filepath.IsAbs(*openingExhibit) || !canonicalEditorialHash(*openingExhibitPin)) {
		return errors.New("opening exhibit requires verified private ledger continuity and an exact approved YAML pin")
	}
	if (*nativeRoute != "" || *nativeRoutePin != "") && (!*localDirector || !*privateCandidate || !*authorTables || !filepath.IsAbs(*nativeRoute) || !canonicalEditorialHash(*nativeRoutePin)) {
		return errors.New("native route needs the exact approved YAML and private local director")
	}
	if (*photoMattes != "" || *photoMattePin != "") && (!*localDirector || !*privateCandidate || !*authorTables || !filepath.IsAbs(*photoMattes) || !canonicalEditorialHash(*photoMattePin)) {
		return errors.New("photo matte requires exact authorized YAML and pinned private local director")
	}
	directRoughcut := *reuseRough != "" && *reuseRoot != ""
	if (*altReveal != "" || *altRevealPin != "" || *altRevealCues != "") && (!*localDirector || *altReveal == "" || *altRevealCues == "" || !canonicalEditorialHash(*altRevealPin)) {
		return errors.New("alternate photo requires the private local director and the original independent file, pin and cue selection")
	}
	if *localDirector && (!*privateCandidate || *decisionMCP != "" || *decisionKind != "external" || !directRoughcut && *resumeFrom == "" ||
		*authorProject == "" || *projectVersion != "" || *projectDB == "" || *readingRepairPath != "" || !*assetSceneCues || *projectCoverage == "") {
		return errors.New("private-local-director requires only a verified roughcut, pinned coverage, approved scene material and a new separate SQLite project")
	}
	if *privateCandidate && !*localDirector && *decisionMCP == "" && (*projectVersion == "" || *resumeFrom == "" || *decisionKind != "external") {
		return errors.New("private candidate blocked before ASR: configure an automatic local director with -decision-mcp, or provide both a reverified roughcut and a pinned SQLite YAML -project")
	}
	if *captionScript != "" && !sourceOnly {
		return errors.New("caption script requires the original-source autonomous workflow")
	}
	if *authorTables && (*authorProject == "" || *readingRepairPath != "") {
		return errors.New("source table authoring needs one new director decision, not a focus repair")
	}
	var readingRepair *templaterules.YAMLRecord
	if *readingRepairPath != "" {
		var row templaterules.YAMLRecord
		if *authorProject == "" || *resumeFrom == "" || decodeCutFile(*readingRepairPath, &row) != nil || row.Selection != *authorProject || !canonicalEditorialHash(row.SHA256) || row.Encoding != "yaml/v1" {
			return errors.New("reading repair requires the exact original author, checkpoint and pinned YAML row")
		}
		readingRepair = &row
	}
	var authorRevision templaterules.Selection
	if *authorProject != "" || *authorEvidenceRule != "" {
		var err error
		authorRevision, err = templaterules.Parse(*authorProject)
		if err != nil || *authorEvidenceRule == "" || *templateRule == "" || *templateRuleDB == "" ||
			!*execute || (!*agentPull && !*privateCandidate) || *mode != "autonomous" || *projectVersion != "" || *projectSHA != "" ||
			*paragraphPath != "" || *paragraphSHA != "" || *candidateSkillPath != "" || *candidateSkillSHA != "" ||
			(*layout != "explain-semantic" && *layout != "explain-semantic-large-caption") || *assetMotion || *autoAssets || *allowUnverifiedASRCandidate ||
			*captionAuditOnly || *captionPreflightOnly || *captionResolutionOnly || *observedReveal || *replicaComparison != "" ||
			*reuseEditingPath != "" {
			return errors.New("native YAML author requires fixed-rule agent-pull or an isolated automatic private candidate, independent caption checks, and no supplied director plan")
		}
	}
	pinnedCoverage, err := parseRecipeArtifactRef(*projectCoverage)
	if err != nil || pinnedCoverage != nil && *projectVersion == "" && !*localDirector {
		return errors.New("select an independent coverage inventory with a pinned project or private local director")
	}
	var project videoProject
	var projectRaw []byte
	var projectRow templaterules.YAMLRecord
	targetDB := *templateRuleDB
	if *projectDB != "" {
		if *releaseSHA == "" || *authorProject == "" && *projectVersion == "" {
			return errors.New("explicit -project-db is for a frozen release and an authored or existing YAML project")
		}
		targetDB, err = separateProjectDB(*templateRuleDB, *projectDB)
		if err != nil {
			return err
		}
	}
	if *projectPath != "" {
		return errors.New("import YAML using video-project-register, then run from the immutable SQLite -project and -project-sha256")
	}
	if *projectVersion != "" || *projectSHA != "" {
		if !*execute || *mode != "autonomous" || *templateRule != "" || *expectedRuleSHA != "" ||
			*paragraphPath != "" || *paragraphSHA != "" || *assetLibrary != "" || *assetRevealPath != "" || *assetRevealSHA != "" ||
			*carryPath != "" || *carrySHA != "" || *assetSceneCues || *assetMotion || *autoAssets ||
			*assetCommons != "" || *assetModel != "" || *assetCalls != 0 || *imageProvider != "" || *imageEndpoint != "" ||
			*imageModel != "" || *imageCalls != 0 || *imageLocal || *candidateSkillPath != "" || *candidateSkillSHA != "" ||
			*observedReveal || *replicaComparison != "" || *allowUnverifiedASRCandidate ||
			*captionPreflightOnly || *captionResolutionOnly || *captionAuditOnly {
			return errors.New("project YAML owns evidence-directed director inputs; do not combine with replacement paragraph, asset or template settings")
		}
		sel, err := templaterules.Parse(*projectVersion)
		if err != nil {
			return err
		}
		if *releaseSHA != "" && *projectDB == "" {
			return errors.New("existing frozen project requires its exact -project-db")
		}
		projectRaw, projectRow, err = templaterules.ReadProjectYAML(context.Background(), targetDB, sel, *projectSHA)
		if err != nil {
			return fmt.Errorf("read SQLite video project: %w", err)
		}
		project, err = decodeVideoProject(projectRaw)
		if err != nil {
			return err
		}
		if pinnedCoverage == nil || project.Paragraph.CoverageInventory == nil || *pinnedCoverage != *project.Paragraph.CoverageInventory {
			return errors.New("existing YAML project requires its exact independent -coverage-inventory pin")
		}
		if project.Paragraph.LocalDirector != "" && !*privateCandidate {
			return errors.New("private local director projects are not formal release inputs")
		}
		if pinnedCoverage.MediaType != filmCoverageMedia {
			return errors.New("existing YAML project requires a YAML coverage inventory; legacy JSON is not accepted")
		}
		*templateRule, *expectedRuleSHA, *layout = project.Template, project.Paragraph.RuleSHA, project.Layout
	} else if *projectPreview && *authorProject == "" {
		return errors.New("project-preview-only requires a pinned SQLite YAML project")
	}
	if *expectedRuleSHA != "" && (*templateRule == "" || !canonicalEditorialHash(*expectedRuleSHA)) {
		return errors.New("expected template digest requires a fixed template rule")
	}
	if (*templateRule == "") != (*templateRuleDB == "") || (*templateRule != "" && (*template != "" || *templateReviewRevision != "" || *templateKnowledgePath != "" || *wikiCheckout != "" || *wikiRoot != "")) {
		return errors.New("use exactly one of raw template inputs or a fixed template-rule with template-rule-db")
	}
	if *templateRule != "" {
		if _, err := templaterules.Parse(*templateRule); err != nil {
			return err
		}
	}
	hasTemplate := *template != "" || *templateRule != ""
	reuseEditing := *reuseEditingPath
	// Normal fixed-rule production always includes the editorial Skill.
	// Reference studies, replica evaluations and caption-only diagnostics do not.
	if *templateRule != "" && *execute && *replicaComparison == "" && !*observedReveal &&
		!*captionPreflightOnly && !*captionResolutionOnly && !*captionAuditOnly {
		*directorSkill = true
	}
	if *directorSkill && *execute && *templateRule != "" && *releaseSHA == "" {
		return errors.New("fixed-rule production requires -frozen-template-sha256 from template-rule-freeze; do not mount private learning evidence")
	}
	if *directorSkill && (*templateRule == "" || !*execute ||
		*replicaComparison != "" || *observedReveal || *captionPreflightOnly || *captionResolutionOnly || *captionAuditOnly) {
		return errors.New("director-skill requires authorized fixed-rule scene planning without replica or caption-only modes")
	}
	var reviewRender *templateCandidateQualityCheckpoint
	if *reviewRenderPath != "" {
		if !*authorTables || !*execute || *resumeFrom == "" || *projectPreview {
			return errors.New("rendered-candidate resume requires fixed table production and the same prior work inputs")
		}
		c, _, err := readTemplateCandidateQualityCheckpoint(*reviewRenderPath)
		if err != nil {
			return fmt.Errorf("rendered-candidate resume: %w", err)
		}
		reviewRender = &c
	}
	var resume videoResumeSelection
	if *resumeFrom != "" {
		candidateKeep := *mode == "keep" && *allowUnverifiedASRCandidate
		if !*execute || (*mode != "autonomous" && !candidateKeep) || *decisionKind != "external" || *from != "" || *reuseRough != "" || *reuseRoot != "" || *reuseASR != "" || *reuseASRReview != "" || *reuseReview || *reuseCaption != "" || *reuseResolved != "" || os.Getenv("AF_DECISION_REPLAY_ROOT") != "" {
			return errors.New("resume-from requires autonomous external execution or explicit candidate-only keep mode, without competing reuse options")
		}
		var err error
		resume, err = selectVideoResume(*resumeFrom, *output)
		if err != nil {
			return err
		}
		if resume.TemplateProfile != "" && !hasTemplate {
			return errors.New("prior run has template checkpoints; resume with the same reference or fixed template rule")
		}
		if *directorSkill {
			if reuseEditing != "" {
				return errors.New("fixed-rule delivery must re-enter caption, story, assets and storyboard hooks; prior editing plan cannot be selected")
			}
			// Keep the independently reverified roughcut; rebuild all editorial evidence in order.
		} else if reuseEditing == "" {
			reuseEditing = resume.FinePlan
		}
		hasPrivateSpeechCheckpoint := (*privateCandidate || *independentMCP != "") && resume.ASRPlan != "" ||
			*independentMCP != "" && resume.OriginalASR != ""
		if *directorSkill && (resume.Roughcut == "" && !hasPrivateSpeechCheckpoint || filepath.Base(resume.TemplateProfile) != videoResumeTemplateProfileFile ||
			*allowUnverifiedASRCandidate) {
			return errors.New("director Skill resume requires completed fixed-rule and reviewed roughcut checkpoints; publication gates cannot be skipped")
		}
		if reuseEditing != "" && (resume.Roughcut == "" || filepath.Base(resume.TemplateProfile) != videoResumeTemplateProfileFile || *wikiCheckout != "" || *wikiRoot != "" || *templateKnowledgePath != "") {
			return errors.New("editing checkpoint requires accepted roughcut, complete prior template, and unchanged production evidence options")
		}
		if resume.Roughcut != "" {
			*reuseRough, *reuseRoot = resume.Roughcut, resume.Root
		} else if resume.ASRPlan != "" {
			*reuseASR = resume.ASRPlan
		}
		for _, path := range []string{resume.Roughcut, resume.ASRPlan} {
			if path != "" {
				if _, err := parseRecipeArtifactRef(path); err != nil {
					return fmt.Errorf("invalid resume artifact: %w", err)
				}
			}
		}
	}
	if (*observedWindowApproval == "") != (*observedWindowDir == "") || (!*observedReveal && *observedWindowApproval != "") {
		return errors.New("official windows require both exact local evidence arguments and observed experiment")
	}
	if (!*observedReveal && (*observedFactApproval != "" || *observedFactPDF != "")) || (*observedReveal && (*observedFactApproval == "" || *observedFactPDF == "")) {
		return errors.New("scoped observed reveal requires local approved official facts and PDF; no blank chart fallback")
	}
	if (*observedCache == "") != (*observedPriorASR == "") || (!*observedReveal && *observedCache != "") {
		return errors.New("exact re-ASR cache requires both proof files and scoped observed reveal experiment")
	}

	if *observedReveal || *observedVoice != "" || *observedASR != "" {
		if !*observedReveal || *observedVoice == "" || *observedASR == "" || *templateRule == "" || !*execute || *mode != "keep" ||
			!*allowUnverifiedASRCandidate || *from == "" || *fineRepairs != 0 || *resumeFrom != "" || reuseEditing != "" ||
			*replicaComparison != "" || *reuseRough != "" || *autoAssets || *assetMotion || *assetLibrary != "" || *assetCommons != "" || *imageProvider != "" ||
			*captionPreflightOnly || *captionResolutionOnly || *captionAuditOnly {
			return errors.New("observed reveal is a candidate-only fixed-rule keep experiment with original measured plan and reviewed source transcript; no resume, repair, generic asset or caption modes")
		}
	}

	if *replicaComparison != "" && (!hasTemplate || !*execute || *resumeFrom != "" || reuseEditing != "" || *reuseRough != "" || *fineRepairs != 0 || *captionPreflightOnly || *captionResolutionOnly || *captionAuditOnly) {
		return errors.New("comparison replica requires a fresh template production run with -max-scene-repairs 0; resume/repair and caption-only modes are not yet supported")
	}

	if reuseEditing != "" && (resume.Root == "" || !hasTemplate || *captionPreflightOnly || *captionResolutionOnly || *captionAuditOnly || *mode != "autonomous") {
		return errors.New("reuse-editing-checkpoint requires autonomous template resume")
	}
	if *reuseResolved != "" && (*reuseCaption == "" || !hasTemplate || *captionResolutionOnly || *captionPreflightOnly || *captionAuditOnly) {
		return errors.New("reuse-caption-resolution requires template and reuse-caption-preflight in full production")
	}
	if *captionResolutionOnly && (*reuseCaption == "" || *captionPreflightOnly || *captionAuditOnly) {
		return errors.New("caption-resolution-only requires reuse-caption-preflight and no other caption-only mode")
	}
	if (*captionResolutionOnly || *captionAuditOnly || *captionPreflightOnly || *reuseCaption != "") && *reuseRough == "" {
		return errors.New("caption audit only requires an actual roughcut checkpoint")
	}
	if (*reuseRough == "") != (*reuseRoot == "") || (*reuseRough != "" && (!*execute || *mode != "autonomous" || *from != "" || *reuseASR != "" || *reuseASRReview != "" || *reuseReview || *approvalPath != "")) {
		return errors.New("roughcut reuse requires autonomous execution, both reuse flags and no competing source plan or approval")
	}
	if *reuseASR != "" && (!*execute || (*mode != "autonomous" && !(*mode == "keep" && *allowUnverifiedASRCandidate)) || *from != "") {
		return errors.New("reuse-asr-plan requires autonomous execution without -plan")
	}
	if *seamReview != "" && (!*execute || *mode != "autonomous" || *decisionKind != "external" || *reuseASR == "" || *reuseASRReview == "" ||
		*resumeFrom != "" || *reuseRough != "" || *from != "" || *allowUnverifiedASRCandidate) {
		return errors.New("source-asr-seam-review requires a fresh autonomous external run and the exact prior source ASR plan/review; verification cannot be skipped")
	}
	if *reuseASRReview != "" && (*reuseASR == "" || *reuseReview) {
		return errors.New("reuse-asr-review requires reuse-asr-plan without reuse-source-review")
	}
	if *reuseReview && *reuseASR == "" {
		return errors.New("reuse-source-review requires -reuse-asr-plan")
	}
	if *tailApprovalPath != "" && (!*execute || *mode != "autonomous" || *resumeFrom != "" || *reuseRough != "" || *from != "" || *allowUnverifiedASRCandidate) {
		return errors.New("source-tail-approval requires fresh autonomous production and full acceptance")
	}
	if !*retakeGate && *execute {
		return errors.New("production cannot disable the residual retake gate")
	}
	if *fineRepairs < 0 || *fineRepairs > 3 {
		return errors.New("max-scene-repairs must be 0..3")
	}
	if *repairs < 1 || *repairs > 3 {
		return errors.New("max-retake-repairs must be 1..3")
	}
	if hasTemplate && (!*execute || (*mode != "autonomous" && !(*mode == "keep" && *allowUnverifiedASRCandidate)) || !filepath.IsAbs(*entry)) {
		return errors.New("template production requires autonomous execution or explicit candidate-only keep mode, and pinned HyperFrames entry")
	}
	if *agentPull && (!*execute || *mode != "autonomous" || *decisionKind != "external" || *decisionMCP != "" ||
		*assetCommons != "" || *assetCalls != 0 || *imageCalls != 0 || *assetModel != "" || *imageProvider != "" || *imageEndpoint != "" ||
		os.Getenv("AF_DECISION_REPLAY_ROOT") != "") {
		return errors.New("agent-pull requires autonomous external decisions without an MCP bridge, replay, or external asset provider")
	}
	if *independentMCP != "" && (!*agentPull || !*execute || !sourceOnly || !*directorSkill || *templateRule == "" || *releaseSHA == "" ||
		*privateCandidate || *projectPreview || *reviewRenderPath != "" || *replicaComparison != "" || os.Getenv("AF_LOCAL_AESTHETIC_MODEL") != "") {
		return fmt.Errorf("%w: split candidate requires frozen-rule agent-pull production, independent AV only, no old render reuse or competing reviewer", errReferencePreflight)
	}
	if *checkReady && (!*agentPull || *templateRule == "") {
		return errors.New("check-ready requires an executable fixed-rule -agent-pull order")
	}
	var retakeModel *decisionProvider
	if *execute && (*mode == "autonomous" || (*mode == "keep" && *allowUnverifiedASRCandidate)) {
		var err error
		retakeModel, err = newDecisionProvider(*decisionKind, *decisionWait)
		if err != nil {
			return err
		}
		retakeModel.directorSkill = *directorSkill
		retakeModel.agentPull = *agentPull
		retakeModel.noNewDecisions = *privateCandidate && *decisionMCP == ""
	}
	if *candidateSkillPath != "" || *candidateSkillSHA != "" {
		if retakeModel == nil || !*directorSkill || !*execute || *mode != "autonomous" || *templateRule == "" ||
			*allowUnverifiedASRCandidate || *captionAuditOnly || *captionPreflightOnly || *captionResolutionOnly ||
			*resumeFrom != "" || *reuseEditingPath != "" || *reuseRough != "" || *reuseASR != "" ||
			*reuseResolved != "" || *reuseCaption != "" || *reuseASRReview != "" || *from != "" ||
			*paragraphPath != "" || *paragraphSHA != "" || !canonicalEditorialHash(*candidateSkillSHA) {
			return errors.New("candidate Skill acceptance requires a fresh fixed-rule director run with full reviews")
		}
		data, readErr := readScopedAssetLocal(*candidateSkillPath, 16<<10)
		if readErr != nil || len(strings.TrimSpace(string(data))) < 20 || digest(data) != *candidateSkillSHA || !utf8.Valid(data) {
			return errors.New("candidate Skill text is missing, invalid or differs from its pinned digest")
		}
		retakeModel.paragraphSkill = string(data)
	}
	if !fineLayout(*layout) && *layout != "runtime" {
		return errors.New("invalid local video layout")
	}
	var assetConfig *fineAssetConfig
	if *assetSceneCues && (!*directorSkill || *assetLibrary == "" || *assetRevealPath == "" || !canonicalEditorialHash(*assetRevealSHA)) {
		return errors.New("asset-scene-cues requires the fixed-rule director Skill, private image library and pinned asset-reveal approval")
	}
	if !*assetSceneCues && (*assetRevealPath != "" || *assetRevealSHA != "") {
		return errors.New("asset reveal approval requires asset-scene-cues")
	}
	var carryApproval privateCarryApproval
	if *carryPath != "" || *carrySHA != "" {
		if !*assetSceneCues || *carryPath == "" || !canonicalEditorialHash(*carrySHA) {
			return errors.New("image carry requires exact scene staging and independently pinned continuity approval")
		}
		data, err := readScopedAssetLocal(*carryPath, 24<<10)
		if err != nil || digest(data) != *carrySHA || decodeNarrative(data, &carryApproval) != nil || carryApproval.Schema != privateCarrySchema {
			return errors.New("invalid or changed image continuity approval")
		}
	}
	var paragraph paragraphVisualPlan
	if *paragraphPath != "" || *paragraphSHA != "" {
		if !*directorSkill || *paragraphPath == "" || !canonicalEditorialHash(*paragraphSHA) {
			return errors.New("paragraph visual plan requires the fixed-rule director Skill and a pinned contract")
		}
		data, err := readScopedAssetLocal(*paragraphPath, 32<<10)
		if err != nil || digest(data) != *paragraphSHA || decodeNarrative(data, &paragraph) != nil || paragraph.Schema != paragraphEditorialSchema {
			return errors.New("invalid or changed paragraph visual plan")
		}
		if paragraph.EvidenceStudy != nil || paragraph.Project != nil {
			return errors.New("evidence-directed production takes its director recipe from a validated SQLite YAML project, not legacy paragraph JSON")
		}
	}
	var revealApproval assetRevealApproval
	if *assetSceneCues {
		data, readErr := readScopedAssetLocal(*assetRevealPath, 24<<10)
		if readErr != nil || digest(data) != *assetRevealSHA || decodeNarrative(data, &revealApproval) != nil || revealApproval.Schema != assetRevealSchema || revealApproval.PrivateSelection != nil {
			return errors.New("invalid or changed image reveal approval")
		}
	}
	if *autoAssets || *assetMotion || *assetLibrary != "" || *assetCommons != "" || *assetModel != "" || *assetCalls != 0 || *imageProvider != "" || *imageEndpoint != "" || *imageModel != "" || *imageCalls != 0 || *imageLocal {
		if *prepare || (*layout != "explain-semantic" && *layout != "explain-semantic-large-caption") {
			return errors.New("assets require explicit semantic layout execution, not approved runtime or prepare mode")
		}
		cfg := fineAssetConfig{Model: *assetModel, Endpoint: *assetEndpoint, MaxCalls: *assetCalls, CommonsUserAgent: *assetCommons, Generate: *autoAssets || *assetMotion || *assetCommons != "", Motion: *assetMotion,
			ImageProvider: *imageProvider, ImageEndpoint: *imageEndpoint, ImageModel: *imageModel, ImageMaxCalls: *imageCalls, ImageLocalCaptions: *imageLocal}
		if *assetLibrary != "" {
			r, err := parseRecipeArtifactRef(*assetLibrary)
			if err != nil || r == nil {
				return errors.New("invalid asset library reference")
			}
			cfg.Library = *r
		}
		if *templateRule != "" && privateEditingImageOnly(cfg) {
			cfg.SceneOnly = true
		}
		cfg.SceneCueCoverage = *assetSceneCues
		if err := validateFineAssetConfig(cfg); err != nil {
			return err
		}
		assetConfig = &cfg
	}
	if projectRaw != nil {
		assetConfig = &fineAssetConfig{Library: project.Library, RevealApproval: &project.Reveal, CarryApproval: project.Carry,
			SceneOnly: true, SceneCueCoverage: true}
		if err := validateFineAssetConfig(*assetConfig); err != nil {
			return err
		}
	}
	if reuseEditing != "" {
		if *templateReviewRevision != "" {
			return errors.New("editing checkpoint fixes the approved reference revision")
		}
		if assetConfig != nil {
			if *templateRule == "" || !privateEditingImageOnly(*assetConfig) {
				return errors.New("editing asset replacement requires a fixed template rule and an explicit private image library only")
			}
			assetConfig.SceneOnly = true
		}
	}

	approvedBGM, err := bgm.load()
	if err != nil {
		return err
	}
	if approvedBGM != nil && (!*execute || *observedReveal || *projectPreview || !*directorSkill || *authorProject == "") {
		return errors.New("BGM is supported only on executing native source-bound director jobs; use video-bgm-review for a locked existing candidate")
	}
	absSource, err := filepath.Abs(*source)
	if err != nil {
		return err
	}
	var absModel, py string
	if !*localDirector {
		absModel, err = filepath.Abs(*model)
		if err != nil {
			return err
		}
		if info, err := os.Stat(filepath.Join(absModel, "model.bin")); err != nil || !info.Mode().IsRegular() {
			return errors.New("local faster-whisper model.bin not found")
		}
		py, err = exec.LookPath(*python)
		if err != nil {
			return err
		}
		py, err = filepath.Abs(py)
		if err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	if *releaseSHA != "" {
		if *template != "" || *templateRule == "" || *templateRuleDB == "" {
			cancel()
			return errors.New("frozen transfer requires only an explicit released template and SQLite database")
		}
		ctx, err = bindFrozenTemplate(ctx, *templateRuleDB, *releaseSHA, *templateRule)
		if err != nil {
			cancel()
			return err
		}
	}
	if *decisionMCP != "" {
		closeBridge, err := connectDecisionBridge(ctx, *decisionMCP, retakeModel)
		if err != nil {
			cancel()
			return err
		}
		defer closeBridge()
	}
	defer cancel()
	tools := videoingest.FFmpegToolchain{}
	identity, err := videoingest.RoughCutSource(ctx, absSource, tools)
	if err != nil {
		return err
	}
	recoveryEnabled := retakeModel != nil && retakeModel.kind == "external"
	resumeIdentity := videoResumeIdentity{Schema: "agentfactory.video-resume/v1", SourceSHA256: identity.SHA256, Language: *language}
	if resume.Root != "" {
		if !recoveryEnabled {
			return errors.New("resume-from requires an external provider")
		}
		if err := checkVideoResumeIdentity(resume.Root, resumeIdentity); err != nil {
			return err
		}
		// File-handoff resume starts new decisions as needed; only opt-in
		// bridged runs replay exact prior decision envelopes.
		if retakeModel.bridge != nil && reuseEditing == "" && !*directorSkill {
			retakeModel.replay, err = openDecisionReplay(resume.Root)
			if err != nil {
				return err
			}
		}
	}
	if *execute {
		h := videoingest.HyperFrames{Executable: *executable, Entry: *entry}
		if err := h.CheckVersion(ctx); err != nil {
			return err
		}
	}
	root, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	if *releaseSHA != "" && *authorProject != "" && *projectDB == "" {
		projectRoot := root
		if resume.Root != "" {
			projectRoot, err = videoResumeWorkflowRoot(resume.Root)
			if err != nil {
				return err
			}
		}
		targetDB, err = separateProjectDB(*templateRuleDB, filepath.Join(projectRoot, videoProjectDatabaseFile))
		if err != nil {
			return err
		}
	}
	if *authorProject != "" || projectRaw != nil {
		ctx = videoProjectContext(ctx, targetDB)
	}
	if *independentMCP != "" {
		var stop func() error
		ctx, stop, err = setupCandidateReviewer(ctx, retakeModel, *independentMCP)
		if err != nil {
			return err
		}
		defer stop()
	}
	if *checkReady {
		if *independentMCP != "" {
			if err := preflightReferenceReview(ctx, retakeModel); err != nil {
				return err
			}
		}
		if err := verifyLocalRenderRuntime(ctx, py); err != nil {
			return err
		}
		ready, err := localReadinessReport(ctx, identity.SHA256, *templateRuleDB, *templateRule, *expectedRuleSHA, *artifacts, root, &paragraph, assetConfig, revealApproval)
		if err != nil {
			return err
		}
		return writeLocalVideoReadiness(ready)
	}
	if err := os.MkdirAll(filepath.Dir(root), 0700); err != nil {
		return err
	}
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	report := localVideoRun{SourceSHA256: identity.SHA256, SchemaVersion: "agentfactory.local-video-run/v1", Status: "incomplete", ResumedFrom: resume.Root}
	var localCandidateResume bool
	if *privateCandidate {
		route := runtimeRelease(ctx)
		state := privateCandidateStart{Schema: "agentfactory.private-candidate-start/v1", Source: identity.SHA256, Pin: route.pin, Selection: route.active.entry.Selector}
		var err error
		localCandidateResume, err = rememberPrivateCandidateStart(root, resume.Root, state)
		if err != nil {
			return err
		}
	}
	if *execute && *mode == "keep" && *allowUnverifiedASRCandidate {
		report.ASRReviewStatus = "not_run_candidate_only_all_source_content_retained"
		report.ASRReviewFailure = "semantic source review was not run; source content is retained without content cuts"
	}
	runStartedAt := time.Now()
	setLocalVideoStage(&report, "prepare")
	if retakeModel != nil {
		if err := retakeModel.bind(root); err != nil {
			return err
		}
	}
	if err := bindCandidateReviewer(ctx, root); err != nil {
		return err
	}
	if recoveryEnabled {
		// Record the parent before any stage can write output that depends on
		// ancestor media; an abrupt shutdown may never write run.json.
		resumeIdentity.ResumedFrom = &resume.Root
		if err := writeDecision(filepath.Join(root, videoResumeIdentityFile), resumeIdentity); err != nil {
			return err
		}
	}
	defer func() {
		if retErr != nil {
			report.Failure = retErr.Error()
			if retakeModel != nil && retakeModel.pending.Load() != 0 {
				report.Status = "external_decision_incomplete"
			}
		}
		if *directorSkill && !*privateCandidate && retErr != nil && !errors.Is(retErr, errReferencePreflight) {
			baseline := paragraphPlanningSkill
			if *authorProject != "" {
				baseline = nativeDirectorYAMLSkill
			} else if retakeModel != nil && retakeModel.paragraphSkill != "" {
				baseline = retakeModel.paragraphSkill
			}
			if err := videoSkillFailureHook(root, &report, baseline, retErr); err != nil {
				report.SkillFeedbackStatus = "optimization_evidence_blocked"
				retErr = errors.Join(retErr, fmt.Errorf("Skill failure hook: %w", err))
			} else if report.SkillFeedbackStatus == "optimization_pending" {
				if err := saveVideoSkillBaseline(root, baseline); err != nil {
					report.SkillFeedbackStatus = "optimization_evidence_blocked"
					retErr = errors.Join(retErr, fmt.Errorf("Skill feedback baseline: %w", err))
				} else {
					var status string
					var dispatchErr error
					if retakeModel != nil && retakeModel.agentPull {
						status, dispatchErr = "local_feedback_ready", publishLocalSkillTriage(root, time.Now())
						if dispatchErr != nil {
							status = "optimization_evidence_blocked"
						}
					} else {
						status, dispatchErr = dispatchVideoSkillFeedback(root, *python, os.Getenv("AF_SKILLOPT_ENTRY"), retakeModel.bridge)
					}
					report.SkillFeedbackStatus = status
					if dispatchErr != nil {
						retErr = errors.Join(retErr, fmt.Errorf("Skill feedback dispatch: %w", dispatchErr))
					}
				}
			}
		}
		report.endStage(time.Now(), retErr == nil && report.AssetWait == nil)
		fmt.Fprintf(os.Stderr, "Video run ended: status=%s stage=%s elapsed=%s error=%t\n", report.Status, report.Stage, time.Since(runStartedAt).Round(time.Second), retErr != nil)
		retErr = errors.Join(retErr, writeLocalVideoJSON(filepath.Join(root, "run.json"), report))
		fmt.Fprintln(os.Stderr, "Local run report:", filepath.Join(root, "run.json"))
	}()
	// Do not transcribe, generate assets or render when this selected template
	// cannot be privately reviewed. Explicit preparation/preview modes remain
	// non-deliverables and cannot enter the shared publication path.
	if !*privateCandidate && *execute && runtimeRelease(ctx) != nil && *mode == "autonomous" && !*prepare && !*projectPreview && !*captionAuditOnly && !*captionPreflightOnly && !*captionResolutionOnly {
		setLocalVideoStage(&report, "private_template_review_preflight")
		if os.Getenv("AF_LOCAL_AESTHETIC_MODEL") != "" {
			q, err := loadQualifiedQwen(ctx)
			if err != nil {
				return fmt.Errorf("%w: %v", errReferencePreflight, err)
			}
			if retakeModel == nil || retakeModel.agentPull || retakeModel.bridge == nil {
				return fmt.Errorf("%w: no autonomous planning provider; a local visual reviewer replaces only the final review", errReferencePreflight)
			}
			ctx = context.WithValue(ctx, localAestheticKey{}, q)
		}
		if err := preflightReferenceReview(ctx, retakeModel); err != nil {
			return err
		}
	}
	store, err := artifact.NewFilesystem(*artifacts, maxArtifact)
	if err != nil {
		return err
	}
	if *assetSceneCues {
		var revealRef artifact.Ref
		if *altReveal != "" {
			revealRef, err = privatePhotoAlternate(ctx, store, *assetRevealPath, *assetRevealSHA, *altReveal, *altRevealPin, *altRevealCues)
		} else {
			revealRef, err = saveJSON(ctx, store, revealApproval)
		}
		if err != nil {
			return err
		}
		assetConfig.RevealApproval = &revealRef
		if *carryPath != "" {
			carryRef, err := saveJSON(ctx, store, carryApproval)
			if err != nil {
				return err
			}
			assetConfig.CarryApproval = &carryRef
		}
	}
	var openingRef *artifact.Ref
	if *openingExhibit != "" {
		openingRef, err = pinPrivateOpeningExhibit(ctx, store, *openingExhibit, *openingExhibitPin)
		if err != nil {
			return err
		}
	}
	var routeRef *artifact.Ref
	if *nativeRoute != "" {
		routeRef, err = pinPrivateNativeRoute(ctx, store, *nativeRoute, *nativeRoutePin)
		if err != nil {
			return err
		}
	}
	var matteRef *artifact.Ref
	if *photoMattes != "" {
		matteRef, err = pinPrivatePhotoMattes(ctx, store, *photoMattes, *photoMattePin)
		if err != nil {
			return err
		}
	}
	var projectAuthor *directorProjectAuthor
	if *authorProject != "" {
		projectAuthor, err = prepareDirectorProjectAuthor(ctx, store, *templateRuleDB, authorRevision,
			*templateRule, *authorEvidenceRule, *layout)
		if err != nil {
			return err
		}
	}
	if *localDirector {
		projectAuthor.Header.Paragraph.LocalDirector = localDirectorPolicy
	}
	var paragraphRef *artifact.Ref
	if projectRaw != nil {
		ref, err := store.Put(ctx, bytes.NewReader(projectRaw), videoProjectMedia)
		if err != nil {
			return err
		}
		if err := verifyProjectRules(ctx, store, *templateRuleDB, project); err != nil {
			return err
		}
		paragraph = project.Paragraph
		paragraph.Project, paragraph.ProjectEntry = &ref, &projectRow
	}
	if *paragraphPath != "" || projectRaw != nil {
		ref, err := saveJSON(ctx, store, paragraph)
		if err != nil {
			return err
		}
		paragraphRef = &ref
	}
	var frameLock *frameproof.Locked
	if (*frameSpec == "") != (*framePin == "") || (*frameSpec != "" && *templateRule == "") {
		return errors.New("frame acceptance requires spec, independent pin and fixed rule")
	}
	var fixedRuleRef, fixedProfileRef *artifact.Ref
	if *templateRule != "" {
		setLocalVideoStage(&report, "resolve_template_rule")
		ref, evidence, err := resolveTemplateRuleProduction(ctx, store, *templateRuleDB, *templateRule)
		if err != nil {
			return fmt.Errorf("resolve fixed template rule: %w", err)
		}
		if *expectedRuleSHA != "" && *expectedRuleSHA != evidence.Selection.Digest {
			return errors.New("selected template rule differs from the pinned evaluation digest")
		}
		if !*directorSkill && assetConfig != nil && evidence.Selection.Rule.RequiresFactImageProof() && assetConfig.RevealApproval == nil {
			return errors.New("selected template requires exact private image staging with an independently pinned image reveal approval")
		}
		if evidence.Selection.TemplateSHA256 == identity.SHA256 {
			return errors.New("template rule source is not independent of original input")
		}
		if *frameSpec != "" {
			frameLock, err = frameproof.Lock(*frameSpec, *framePin, identity.SHA256, evidence.Selection.Digest)
			if err != nil {
				return fmt.Errorf("lock frame acceptance before planning: %w", err)
			}
		}
		fixedRuleRef, fixedProfileRef = &ref, &evidence.Profile
		report.TemplateRule, report.Template = fixedRuleRef, fixedProfileRef
		if *directorSkill && resume.Root != "" {
			if err := validateDirectorResumeRule(resume, ref, evidence); err != nil {
				return err
			}
		}
		if err := writeDecision(filepath.Join(root, videoResumeFixedRuleFile), ref); err != nil {
			return err
		}
		if err := writeVideoTemplateCheckpoint(root, "profile", evidence.Selection.TemplateSHA256, evidence.Profile); err != nil {
			return err
		}

	}

	if *execute && *layout == "runtime" {
		catalog, head, err := loadFineCatalog(ctx, store, *fineCatalogPath)
		if err != nil || head == nil {
			return errors.New("initialize the finecut runtime catalog first")
		}
		version := catalog.Active
		*layout = catalog.Versions[version].Layout
		report.FineCatalog, report.FineVersion, report.FineLayout = head, &version, *layout
	}
	captionScriptRef, err := loadOperatorSourceCaptionScript(ctx, store, *captionScript, identity)
	if err != nil {
		return err
	}
	var plan videoingest.RoughCutPlan
	var planRef, approvalRef artifact.Ref
	var seamApproval videoingest.CutApproval
	var acceptedRough map[string]productionValues
	var acceptedRetakeAttempt *artifact.Ref
	if *localDirector && *reuseRough == "" {
		return errors.New("private local director has no accepted roughcut checkpoint; it will not rerun speech analysis")
	}
	if *reuseRough != "" {
		setLocalVideoStage(&report, "roughcut_checkpoint_verify")
		r, err := parseRecipeArtifactRef(*reuseRough)
		if err != nil || r == nil {
			return errors.New("invalid roughcut attempt reference")
		}
		if err := restoreVideoASRPublication(&report, *reuseRoot, identity.SHA256, *r); err != nil {
			return err
		}
		if sourceOnly && (report.ASRReviewStatus != "source_words_reviewed" || report.ASRReview == nil) {
			return errors.New("roughcut checkpoint has no single-pass original-caption provenance; start from raw source")
		}
		if *directorSkill && report.ASRReviewStatus != "reviewed" && report.ASRReviewStatus != "source_words_reviewed" {
			return errors.New("director Skill roughcut reuse requires prior source-bound ASR approval")
		}
		if *directorSkill && report.ASRReview != nil {
			if _, err := readProductionBlob(ctx, store, *report.ASRReview, maxArtifact); err != nil {
				return errors.New("director Skill roughcut reuse is missing verified ASR review bytes")
			}
		}
		a, export, review, err := reuseRoughcutAttempt(ctx, store, *reuseRoot, root, absSource, *r)
		if err != nil {
			return err
		}
		if sourceOnly {
			plan, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, export.Plan, maxArtifact)
			if err != nil {
				return err
			}
			t, err := capabilityRef(a.Results["reasr"], "transcript")
			if err != nil {
				return err
			}
			s, err := artifact.ReadJSON[videoingest.Speech](ctx, store, t, maxArtifact)
			if err != nil || s.Provider != projectionProvider {
				return errors.New("roughcut checkpoint contains prior output ASR rather than original word projection")
			}
			if err := validateSourceCaptionEvidence(ctx, store, *report.ASRReview, plan, captionScriptRef); err != nil {
				if *localDirector {
					return fmt.Errorf("private local director requires the original source-caption binding: %w", err)
				}
				// Rebind new text against the exact reverified original ledger. No
				// recognition is repeated to replace a stale editorial decision.
				setLocalVideoStage(&report, "original_caption_text_review")
				ref, err := reviewSourceCaptionWords(ctx, store, retakeModel, plan, captionScriptRef)
				if err != nil {
					return err
				}
				report.ASRReview = &ref
			}
			if err := writeDecision(filepath.Join(root, sourceCaptionReviewFile), *report.ASRReview); err != nil {
				return err
			}
		}
		planRef, approvalRef = export.Plan, export.Approval
		acceptedRough, acceptedRetakeAttempt = a.Results, r
		report.Plan, report.Approval, report.RoughReview, report.ReusedRoughcut = &planRef, &approvalRef, &review, r
	} else {
		if *from == "" {
			setLocalVideoStage(&report, "original_offline_asr")
			var ref artifact.Ref
			var speech videoingest.Speech
			if *reuseASR != "" {
				priorRef, err := parseRecipeArtifactRef(*reuseASR)
				if err != nil || priorRef == nil {
					return errors.New("invalid original ASR plan reference")
				}
				prior, err := artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, *priorRef, maxArtifact)
				if err != nil || prior.Source != identity {
					return errors.New("original ASR plan source mismatch")
				}
				ref = prior.Transcript
				if sourceOnly {
					origin, err := parseRecipeArtifactRef(filepath.Join(resume.Root, originalASRRefFile))
					if err != nil || origin == nil || *origin != ref {
						return errors.New("resumable transcript is not the prior single-pass ASR; restart from the original media")
					}
				}
				speech, err = artifact.ReadJSON[videoingest.Speech](ctx, store, ref, maxArtifact)
				if err != nil {
					return err
				}
			} else if *independentMCP != "" && resume.OriginalASR != "" {
				priorRef, err := parseRecipeArtifactRef(resume.OriginalASR)
				if err != nil || priorRef == nil {
					return errors.New("invalid prior single-pass original ASR checkpoint")
				}
				ref = *priorRef
				speech, err = artifact.ReadJSON[videoingest.Speech](ctx, store, ref, maxArtifact)
				if err != nil || videoingest.ValidateSpeech(speech, identity) != nil {
					return errors.New("single-pass original ASR evidence no longer verifies")
				}
			} else {
				var err error
				ref, speech, err = localVideoASR(ctx, store, py, absModel, absSource, root, "original", *language)
				if err != nil {
					return err
				}
			}
			if sourceOnly {
				if err := writeDecision(filepath.Join(root, originalASRRefFile), ref); err != nil {
					return err
				}
			}
			policy := videoingest.DefaultRoughCutPolicy()
			policy.RecallRetakeSequences = *retakeGate
			plan, err = videoingest.PlanRoughCut(ctx, absSource, tools, speech, ref, policy)
			if err != nil {
				return err
			}
			planRef, err = saveJSON(ctx, store, plan)
			if err != nil {
				return err
			}
		} else {
			ref, err := parseRecipeArtifactRef(*from)
			if err != nil || ref == nil {
				return errors.New("invalid prepared plan reference")
			}
			planRef = *ref
			plan, err = artifact.ReadJSON[videoingest.RoughCutPlan](ctx, store, planRef, maxArtifact)
			if err != nil || plan.Source != identity {
				return errors.New("prepared plan is not bound to this source")
			}
			speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
			if err != nil {
				return err
			}
			rebuilt, err := rebuildRoughCutPlan(ctx, store, absSource, tools, speech, plan)
			if err != nil || !sameRecipeJSON(rebuilt, plan) {
				return errors.New("prepared plan differs from freshly measured source")
			}
		}
		if recoveryEnabled {
			if err := writeDecision(filepath.Join(root, videoResumeASRFile), planRef); err != nil {
				return err
			}
		}
		if *execute && *mode == "autonomous" {
			if sourceOnly {
				setLocalVideoStage(&report, "original_caption_text_review")
				ref, err := reuseSourceCaptionReview(ctx, store, resume.Root, plan, captionScriptRef)
				if err != nil {
					return err
				}
				if ref == nil {
					r, err := reviewSourceCaptionWords(ctx, store, retakeModel, plan, captionScriptRef)
					if err != nil {
						return err
					}
					ref = &r
				}
				report.ASRReviewStatus, report.ASRReview = "source_words_reviewed", ref
				if err := writeDecision(filepath.Join(root, sourceCaptionReviewFile), *ref); err != nil {
					return err
				}
			} else {
				setLocalVideoStage(&report, "source_asr_window_review")
				var revised, evidence artifact.Ref
				if *reuseASRReview != "" {
					r, parseErr := parseRecipeArtifactRef(*reuseASRReview)
					if parseErr != nil || r == nil {
						return errors.New("invalid ASR review reference")
					}
					evidence = *r
					revised, err = replayASRWindowReview(ctx, store, identity, plan.Transcript, evidence)
				} else {
					revised, evidence, err = reviewOriginalASR(ctx, store, retakeModel, py, absModel, absSource, root, identity, plan.Transcript)
				}
				if err != nil {
					if !*allowUnverifiedASRCandidate {
						return err
					}
					revised = plan.Transcript
					report.ASRReviewStatus = "unverified_candidate_only"
					report.ASRReviewFailure = err.Error()
					fmt.Fprintf(os.Stderr, "ASR review unresolved; continuing with measured base transcript for candidate only: %v\n", err)
				} else {
					report.ASRReviewStatus = "reviewed"
				}
				if evidence.SHA256 != "" {
					report.ASRReview = &evidence
					if err := writeLocalVideoJSON(filepath.Join(root, "asr-review-ref.json"), evidence); err != nil {
						return err
					}
				}
				if revised != plan.Transcript {
					if *reuseReview {
						return errors.New("ASR review changed word ledger; rerun without -reuse-source-review")
					}
					speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, revised, maxArtifact)
					if err != nil {
						return err
					}
					plan, err = videoingest.PlanRoughCut(ctx, absSource, tools, speech, revised, plan.Policy)
					if err != nil {
						return err
					}
					planRef, err = saveJSON(ctx, store, plan)
					if err != nil {
						return err
					}
				}
			}
			setLocalVideoStage(&report, "source_retake_review")
			// Preserve the remeasured base even when the external review stops.
			if err := writeLocalVideoJSON(filepath.Join(root, "base-plan-ref.json"), planRef); err != nil {
				return err
			}
			if *seamReview != "" {
				setLocalVideoStage(&report, "source_asr_seam_review")
				var m roughcutSeamManifest
				if err := decodeCutFile(*seamReview, &m); err != nil {
					return err
				}
				plan, planRef, seamApproval, err = reviewRoughcutSeams(ctx, store, retakeModel, py, absModel, absSource, root, m, identity, plan.Transcript)
			} else if *reuseReview {
				prior, err := parseRecipeArtifactRef(*reuseASR)
				if err != nil || prior == nil {
					return errors.New("invalid prior source review plan reference")
				}
				plan, planRef, err = reuseOriginalSpeechReview(ctx, store, absSource, tools, plan, planRef, *prior)
				if err != nil {
					return err
				}
			} else {
				plan, planRef, err = reviewOriginalSpeech(ctx, store, retakeModel, absSource, tools, plan, planRef)
			}
			if err != nil {
				return err
			}
		}
		report.Plan = &planRef
		if err := writeLocalVideoJSON(filepath.Join(root, "plan-ref.json"), planRef); err != nil {
			return err
		}
		if err := writeLocalVideoJSON(filepath.Join(root, "plan.json"), plan); err != nil {
			return err
		}
		if *prepare {
			report.Status = "prepared_for_review"
			setLocalVideoStage(&report, "prepared")
			return json.NewEncoder(os.Stdout).Encode(planRef)
		}
		setLocalVideoStage(&report, "approval")
		approved := videoingest.CutApproval{Plan: planRef, IDs: []string{}}
		switch *mode {
		case "pauses":
			approved, report.SkippedCuts, err = localPauseApproval(plan, planRef)
			if err != nil {
				return err
			}
		case "autonomous":
			if plan.SeamReview != nil {
				if seamApproval.Plan != planRef {
					return errors.New("seam approval does not match revised source cut")
				}
				approved = seamApproval
				break
			}
			if plan.SourceReview == nil {
				return errors.New("missing original speech review")
			}
			evidence, err := artifact.ReadJSON[sourceReviewEvidence](ctx, store, *plan.SourceReview, maxArtifact)
			if err != nil {
				return err
			}
			var blocked []sourceCutBlocked
			approved, blocked, err = initialSourceApproval(plan, planRef, len(evidence.Proposals))
			if err != nil {
				return err
			}
			if err := writeLocalVideoJSON(filepath.Join(root, "source-cut-blocked.json"), blocked); err != nil {
				return err
			}
		case "reviewed":
			if err := decodeCutFile(*approvalPath, &approved); err != nil {
				return err
			}
			if approved.Plan != planRef || approved.IDs == nil {
				return errors.New("reviewed approval must bind the prepared plan")
			}
		case "runtime":
			catalog, head, err := loadCutRuntimeCatalog(ctx, store, *catalogPath)
			if err != nil || head == nil {
				return errors.New("initialize and evaluate the runtime catalog first")
			}
			active, err := loadCutRuntimePolicy(ctx, store, catalog.Active)
			if err != nil {
				return err
			}
			approved = videoingest.CutApproval{Plan: planRef, IDs: selectRuntimeCuts(plan, active), RuntimePolicy: &catalog.Active, RuntimeCatalog: head}
		}
		// One initial preflight and, only after independently verified
		// correction, one preflight of the new plan. Never re-edit a seam.
		for pass := 0; pass < 2; pass++ {
			if *execute && *mode == "autonomous" {
				setLocalVideoStage(&report, "roughcut_projected_preflight")
				plan, planRef, approved, err = preflightRoughcut(ctx, store, retakeModel, absSource, root, tools, plan, planRef, approved)
				if err != nil {
					return err
				}
				report.Plan = &planRef
				if err := writeLocalVideoJSON(filepath.Join(root, "plan-ref.json"), planRef); err != nil {
					return err
				}
				if err := writeLocalVideoJSON(filepath.Join(root, "plan.json"), plan); err != nil {
					return err
				}
			}
			if _, err := videoingest.BuildRoughCutEDL(plan, approved.IDs); err != nil {
				return err
			}
			if err := checkRuntimeApproval(ctx, store, *catalogPath, approved, plan); err != nil {
				return err
			}
			approvalRef, err = saveJSON(ctx, store, approved)
			if err != nil {
				return err
			}
			report.Approval = &approvalRef
			if sourceOnly || pass > 0 || !*screenSeams || !*execute || *mode != "autonomous" || plan.SeamReview != nil {
				break
			}
			setLocalVideoStage(&report, "source_retake_seam_screen")
			proposal, err := screenOriginalRetakeSeams(ctx, store, retakeModel, absSource, root, plan, planRef, approved, approvalRef)
			if err != nil {
				return err
			}
			if proposal == nil {
				break
			}
			setLocalVideoStage(&report, "source_asr_seam_review")
			plan, planRef, approved, err = reviewRoughcutSeams(ctx, store, retakeModel, py, absModel, absSource, root, *proposal, plan.Source, plan.Transcript)
			if err != nil {
				return err
			}
			if plan.SeamReview == nil || approved.Plan != planRef {
				return errors.New("missing verified source seam approval")
			}
		}
		if *tailApprovalPath != "" {
			var tail videoingest.SourceTailApproval
			if err := decodeCutFile(*tailApprovalPath, &tail); err != nil {
				return err
			}
			if tail.Audio != (artifact.Ref{}) || tail.Frame != (artifact.Ref{}) {
				return errors.New("source-tail input must not supply derived evidence references")
			}
			tail, err = bindSourceTailApproval(ctx, store, plan, absSource, tools, tail)
			if err != nil {
				return err
			}
			plan.Tail = &tail
			if _, err = videoingest.BuildRoughCutEDL(plan, approved.IDs); err != nil {
				return err
			}
			planRef, err = saveJSON(ctx, store, plan)
			if err != nil {
				return err
			}
			approved.Plan = planRef
			approvalRef, err = saveJSON(ctx, store, approved)
			if err != nil {
				return err
			}
			report.Plan, report.Approval = &planRef, &approvalRef
			if err = writeLocalVideoJSON(filepath.Join(root, "plan-ref.json"), planRef); err != nil {
				return err
			}
			if err = writeLocalVideoJSON(filepath.Join(root, "plan.json"), plan); err != nil {
				return err
			}
		}
		if err := writeLocalVideoJSON(filepath.Join(root, "approval.json"), approved); err != nil {
			return err
		}
	}
	experienceRoot := ""
	if hasTemplate {
		absArtifacts, err := filepath.Abs(*artifacts)
		if err != nil {
			return err
		}
		experienceRoot = filepath.Join(absArtifacts, "scene-experience")
	}
	profileRef := fixedProfileRef
	mediaRoots := []string{root}
	if resume.Root != "" {
		ancestors, err := videoResumeMediaRoots(resume.Root)
		if err != nil {
			return err
		}
		mediaRoots = append(mediaRoots, ancestors...)
	}
	priorAssetWait, err := readEditorialAssetWait(resume.Root)
	if err != nil {
		return err
	}
	if *localDirector && !localCandidateResume {
		// The new local planning scope may reuse speech, not an old model journal.
		priorAssetWait = nil
	}
	if priorAssetWait != nil && (!*directorSkill || reuseEditing != "" || !hasTemplate) {
		return errors.New("resume the waiting asset checkpoint with its fixed director and without replacing the editing plan")
	}
	if resume.Root != "" && projectAuthor != nil && !*localDirector && !localCandidateResume && (priorAssetWait == nil || priorAssetWait.Coverage == nil) {
		return errors.New("native YAML author only resumes from its durable asset wait checkpoint")
	}
	var workflowDatabase string
	if hasTemplate {
		ledgerRoot := resume.Root
		if splitCandidateReview(ctx) == nil && priorAssetWait == nil && !localCandidateResume && (retakeModel.bridge == nil || reuseEditing != "" || *directorSkill) {
			ledgerRoot = ""
		}
		workflowDatabase, err = videoWorkflowDatabase(root, ledgerRoot)
		if err != nil {
			return err
		}
	}
	resources := productionResources{BGM: approvedBGM, Source: absSource, OutputRoot: root, RuntimeCatalog: *catalogPath, SourceOnlyCaptions: sourceOnly, SourceCaptionRef: report.ASRReview,
		MediaRoots: mediaRoots,
		ASRPython:  py, ASRModel: absModel, HFExecutable: *executable, HFEntry: *entry, FineAssets: assetConfig, PhotoMattes: matteRef, NativeRoute: routeRef, LedgerContinuity: *ledgerContinuity, OpeningExhibit: openingRef, RetakeGate: *retakeGate,
		TemplateProfile: profileRef, TemplateModel: retakeModel, ParagraphPlan: paragraphRef, ProjectAuthor: projectAuthor, ReadingRepair: readingRepair, ReviewRender: reviewRender, AuthorSourceTables: *authorTables, ProjectCoverage: pinnedCoverage, TemplateRuleDB: *templateRuleDB, ExperienceRoot: experienceRoot}
	if runtimeRelease(ctx) != nil && projectAuthor != nil {
		resources.ProjectDB = targetDB
	}
	if *mode == "autonomous" && acceptedRough == nil {
		setLocalVideoStage(&report, "autonomous_roughcut")
		cycle, selected, review, err := runAutoRoughcut(ctx, store, resources, planRef, approvalRef, retakeModel, *repairs)
		if err != nil {
			return err
		}
		approvalRef = cycle.Current
		acceptedApproval, err := artifact.ReadJSON[videoingest.CutApproval](ctx, store, approvalRef, maxArtifact)
		if err != nil {
			return err
		}
		if err := writeLocalVideoJSON(filepath.Join(root, "approval-final.json"), acceptedApproval); err != nil {
			return err
		}
		report.Approval = &approvalRef
		report.RoughReview = &review
		acceptedRough = selected
		for _, attempt := range cycle.Attempts {
			if attempt.Candidate == cycle.Current {
				ref := attempt.Receipt
				acceptedRetakeAttempt = &ref
			}
		}
		if acceptedRetakeAttempt == nil {
			return errors.New("accepted roughcut lacks actual retake audit")
		}
		// The cycle reviewed the entire actual transcript, including intentional
		// repetitions. The final output is independently audited again below.
		resources.RetakeGate = false
	}
	if acceptedRough != nil {
		resources.RetakeGate = false
		if acceptedRetakeAttempt == nil {
			return errors.New("roughcut recovery checkpoint lacks accepted attempt")
		}
		// Record eligibility first. A crash must not expose a resumable
		// roughcut without its original publication restriction.
		if err := writeVideoASRPublication(root, identity.SHA256, *acceptedRetakeAttempt, report); err != nil {
			return err
		}
		if recoveryEnabled {
			if err := writeDecision(filepath.Join(root, videoResumeRoughFile), *acceptedRetakeAttempt); err != nil {
				return err
			}
		}
	}
	if *captionAuditOnly || *captionPreflightOnly || *captionResolutionOnly {
		setLocalVideoStage(&report, "caption_hypothesis_alignment")
		m, err := capabilityRef(acceptedRough["roughcut"], "media")
		if err != nil {
			return err
		}
		t, err := capabilityRef(acceptedRough["reasr"], "transcript")
		if err != nil {
			return err
		}
		export, video, _, _, err := loadCompositionMediaFromRoots(ctx, store, mediaRoots, m)
		if err != nil {
			return err
		}
		record, err := compileHFPlan(ctx, store, video, t, &m, *title, *layout)
		if err != nil {
			return err
		}
		e, err := measureCaptionHypotheses(ctx, store, record, export)
		if err != nil {
			return err
		}
		ref, err := saveJSON(ctx, store, e)
		if err != nil {
			return err
		}
		report.CaptionHypotheses = &ref
		if err := writeLocalVideoJSON(filepath.Join(root, "caption-hypotheses.json"), e); err != nil {
			return err
		}
		if *captionResolutionOnly {
			setLocalVideoStage(&report, "caption_focused_resolution")
			prior, err := parseRecipeArtifactRef(*reuseCaption)
			if err != nil || prior == nil {
				return errors.New("invalid caption preflight reference")
			}
			ref, err := resolveCaptionPreflight(ctx, store, retakeModel, record, e, *prior, root)
			if err != nil {
				return err
			}
			report.CaptionPreflight, report.CaptionResolution = prior, &ref
			report.Status = "caption_resolution_ready_not_approved"
			setLocalVideoStage(&report, "caption_review_pending")
			return json.NewEncoder(os.Stdout).Encode(report)
		}
		if *captionPreflightOnly {
			setLocalVideoStage(&report, "caption_text_preflight")
			draft, draftRef, err := buildCaptionPreflight(ctx, store, retakeModel, record, e, video, root, py, absModel)
			if err != nil {
				return err
			}
			report.CaptionPreflight = &draftRef
			if err := writeLocalVideoJSON(filepath.Join(root, "caption-preflight.json"), draft); err != nil {
				return err
			}
			if err := writeLocalVideoJSON(filepath.Join(root, "caption-preflight-ref.json"), draftRef); err != nil {
				return err
			}
		}
		report.Status = "caption_hypotheses_ready_not_approved"
		setLocalVideoStage(&report, "caption_review_pending")
		if *captionPreflightOnly {
			report.Status = "caption_preflight_ready_not_approved"
		}
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	if *template != "" {
		templateSource, err := videoingest.RoughCutSource(ctx, *template, videoingest.FFmpegToolchain{})
		if err != nil {
			return fmt.Errorf("identify template source: %w", err)
		}
		var profile templateReference
		checkpointStage := ""
		var exactProfile *artifact.Ref
		var reuse templateReuseContext
		reuseRoot := filepath.Join(*artifacts, "template-reuse-v1")
		if *templateReviewRevision != "" && resume.TemplateProfile == "" {
			reuse, err = newTemplateReuseContext(templateSource.SHA256, *templateReviewRevision, *executable, *entry, retakeModel)
			if err != nil {
				return err
			}
			prior, ok, err := loadReusableTemplate(ctx, store, reuseRoot, reuse)
			if err != nil {
				return fmt.Errorf("validate exact template reuse: %w", err)
			}
			if ok {
				if prior.Rhythm.SourceSHA == identity.SHA256 {
					return errors.New("template is not independent of raw input")
				}
				profile, checkpointStage = prior, "motion"
				ref, err := saveJSON(ctx, store, profile)
				if err != nil {
					return err
				}
				if err := writeVideoTemplateCheckpoint(root, "motion", templateSource.SHA256, ref); err != nil {
					return err
				}
				fmt.Fprintln(os.Stderr, "Reused exact reference study; independent acceptance remains fresh")
			}
		}
		if resume.TemplateProfile != "" {
			checkpoint, err := readVideoTemplateCheckpoint(resume.TemplateProfile)
			if err != nil {
				return fmt.Errorf("read prior template checkpoint: %w", err)
			}
			if checkpoint.TemplateSHA != templateSource.SHA256 {
				return errors.New("prior template checkpoint belongs to a different template source")
			}
			profile, err = artifact.ReadJSON[templateReference](ctx, store, checkpoint.Profile, maxArtifact)
			if err != nil || profile.Rhythm.SourceSHA != templateSource.SHA256 || profile.Cuts.SourceSHA256 != templateSource.SHA256 {
				return errors.New("prior template checkpoint artifact is missing, corrupt, or source-mismatched")
			}
			discoveryConfigured := *wikiCheckout != "" || *wikiRoot != ""
			if checkpoint.Stage == "profile" && profile.Wiki == nil && profile.WikiStatus == "" && !discoveryConfigured {
				// Older complete checkpoints did not record that optional discovery
				// was intentionally unconfigured.
				profile.WikiStatus = "not_configured"
			}
			if err := validateVideoTemplateCheckpoint(checkpoint.Stage, profile, discoveryConfigured); err != nil {
				return err
			}
			checkpointStage = checkpoint.Stage
			if reuseEditing != "" {
				exactProfile = &checkpoint.Profile
			}
			fmt.Fprintf(os.Stderr, "Resuming template production checkpoint: stage=%s sha256=%s\n", checkpointStage, templateSource.SHA256)
		} else if checkpointStage == "" {
			setLocalVideoStage(&report, "template_measurement")
			profile, err = measureTemplateReference(ctx, videoingest.HyperFrames{Executable: *executable, Entry: *entry}, *template)
			if err != nil {
				return err
			}
			if profile.Rhythm.SourceSHA != templateSource.SHA256 || profile.Rhythm.SourceSHA == identity.SHA256 {
				return errors.New("template changed during measurement or is not independent of raw input")
			}
			ref, err := saveJSON(ctx, store, profile)
			if err != nil {
				return err
			}
			if err := writeVideoTemplateCheckpoint(root, "measured", templateSource.SHA256, ref); err != nil {
				return err
			}
			checkpointStage = "measured"
		}
		if exactProfile != nil {
			if err := validateTemplateEvidenceRefs(ctx, store, templateSource.SHA256, profile.Evidence); err != nil {
				return err
			}
			if err := validateTemplateKnowledgeRefs(ctx, store, templateSource.SHA256, profile.KnowledgeFacts); err != nil {
				return err
			}
			if err := validateTemplateUnknownRefs(ctx, store, templateSource.SHA256, profile.Evidence, profile.KnowledgeFacts, profile.Unknowns); err != nil {
				return err
			}
			if err := writeVideoTemplateCheckpoint(root, "profile", templateSource.SHA256, *exactProfile); err != nil {
				return err
			}
			profileRef, report.Template = exactProfile, exactProfile
		} else {
			profile.Failures, err = loadSceneExperience(ctx, store, experienceRoot, profile.Rhythm.SourceSHA)
			if err != nil {
				return err
			}
			if checkpointStage == "measured" {
				setLocalVideoStage(&report, "template_visual_study")
				profile.Visual, err = studyTemplateVisual(ctx, store, retakeModel, *template, profile.Rhythm.SourceSHA)
				if err != nil {
					return err
				}
				ref, err := saveJSON(ctx, store, profile)
				if err != nil {
					return err
				}
				if err := writeVideoTemplateCheckpoint(root, "visual", templateSource.SHA256, ref); err != nil {
					return err
				}
				checkpointStage = "visual"
			}
			if checkpointStage == "visual" {
				setLocalVideoStage(&report, "template_motion_study")
				profile.Motion, err = studyTemplateMotion(ctx, store, retakeModel, *template, profile.Rhythm.SourceSHA)
				if err != nil {
					return err
				}
				ref, err := saveJSON(ctx, store, profile)
				if err != nil {
					return err
				}
				if err := writeVideoTemplateCheckpoint(root, "motion", templateSource.SHA256, ref); err != nil {
					return err
				}
				checkpointStage = "motion"
			}
			if reuse.Revision != "" && checkpointStage == "motion" {
				if err := saveReusableTemplate(ctx, store, reuseRoot, reuse, profile); err != nil {
					return fmt.Errorf("save exact template reuse: %w", err)
				}
			}
			if checkpointStage != "profile" {
				setLocalVideoStage(&report, "template_skill_discovery")
				profile.Wiki, err = loadSceneWiki(ctx, store, py, *wikiCheckout, *wikiRoot, root)
				if err != nil {
					return err
				}
				if profile.Wiki == nil {
					profile.WikiStatus = "not_configured"
				} else {
					profile.WikiStatus = "completed"
				}
			}
			if len(profile.Evidence) == 0 {
				profile.Evidence, err = registerTemplateEvidence(ctx, store, profile)
				if err != nil {
					return fmt.Errorf("register source-bound template research evidence: %w", err)
				}
			}
			if err := validateTemplateEvidenceRefs(ctx, store, templateSource.SHA256, profile.Evidence); err != nil {
				return fmt.Errorf("validate source-bound template research evidence: %w", err)
			}
			providedKnowledge, err := loadTemplateKnowledgeRefs(*templateKnowledgePath)
			if err != nil {
				return err
			}
			candidateKnowledge, err := registerTemplateKnowledgeFacts(ctx, store, profile, profile.KnowledgeFacts)
			if err != nil {
				return fmt.Errorf("register candidate template laws: %w", err)
			}
			profile.KnowledgeFacts, err = mergeKnowledgeRefs(ctx, store, profile.KnowledgeFacts, candidateKnowledge, providedKnowledge)
			if err != nil {
				return err
			}
			if err := validateTemplateKnowledgeRefs(ctx, store, templateSource.SHA256, profile.KnowledgeFacts); err != nil {
				return fmt.Errorf("validate template knowledge facts: %w", err)
			}
			profile.Unknowns, err = registerTemplateUnknowns(ctx, store, profile, profile.Unknowns)
			if err != nil {
				return fmt.Errorf("register template research unknowns: %w", err)
			}
			if err := validateTemplateUnknownRefs(ctx, store, templateSource.SHA256, profile.Evidence, profile.KnowledgeFacts, profile.Unknowns); err != nil {
				return fmt.Errorf("validate template research unknowns: %w", err)
			}
			ref, err := saveJSON(ctx, store, profile)
			if err != nil {
				return err
			}
			if err := writeVideoTemplateCheckpoint(root, "profile", templateSource.SHA256, ref); err != nil {
				return err
			}
			profileRef, report.Template = &ref, &ref
		}

		// Local mode is optional; the external host uses the phase deadline.
		if retakeModel.local != nil {
			retakeModel.local.Timeout = 4 * time.Minute
		}
	}
	if *reuseCaption != "" {
		ref, err := parseRecipeArtifactRef(*reuseCaption)
		if err != nil || ref == nil {
			return errors.New("invalid caption preflight reference")
		}
		resources.CaptionPreflight = ref
	}
	if *reuseResolved != "" {
		ref, err := parseRecipeArtifactRef(*reuseResolved)
		if err != nil || ref == nil {
			return errors.New("invalid caption resolution reference")
		}
		resources.CaptionResolution = ref
		report.CaptionResolution = ref
	}
	if priorAssetWait != nil {
		resources.CaptionPreflight, resources.CaptionResolution = priorAssetWait.CaptionPreflight, priorAssetWait.CaptionResolution
		if resources.ParagraphPlan == nil {
			resources.ParagraphPlan = priorAssetWait.FixedParagraph
		}
	}
	resources.TemplateProfile = profileRef
	resources.FrameAcceptance = frameLock
	resources.TemplateRule = fixedRuleRef
	if *observedReveal {
		resources.ObservedReveal, err = loadObservedRevealExperiment(ctx, store, *observedVoice, *observedASR, absSource, plan)
		if err != nil {
			return err
		}
		resources.ObservedReveal.Facts, err = loadObservedFacts(ctx, store, *observedFactApproval, *observedFactPDF, plan.Source.SHA256)
		if err != nil {
			return err
		}
		resources.ObservedReveal.Windows, err = loadObservedWindowSources(ctx, store, *observedWindowApproval, *observedWindowDir, plan.Source.SHA256)
		if err != nil {
			return err
		}
		report.ObservedExperiment = map[string]any{"status": "candidate_only", "observation": "overview_then_reveal", "asset": "original authored vector; generic stock cannot verify the source data", "voice_approval": resources.ObservedReveal.ApprovedRef, "unedited_source_asr": resources.ObservedReveal.OriginalSpeech, "approval_uses_measured_asr_windows": true}
		if *observedCache != "" {
			if err = resources.ObservedReveal.loadExactCache(ctx, store, *observedCache, *observedPriorASR, py, absModel, *language); err != nil {
				return err
			}
			report.ObservedExperiment["exact_byte_reasr_cache"] = resources.ObservedReveal.CacheRef
		}

	}

	if *replicaComparison != "" {
		ref, err := parseRecipeArtifactRef(*replicaComparison)
		if err != nil || ref == nil {
			return errors.New("expected a pinned replica comparison approval artifact")
		}
		if _, err := loadReplicaComparison(ctx, store, *ref); err != nil {
			return err
		}
		resources.ReplicaApproval = ref
	}

	if paragraphStageRequired(resources) && !*privateCandidate {
		// Keep the render files with the shared finecut journal, not whichever
		// fresh attempt directory happened to trigger the accepted handoff.
		resources.RenderRoot = filepath.Dir(workflowDatabase)
	}
	handlers := applicationProductionCatalog(store, resources)
	// Emit stage names, not raw transcript contents or local credentials.
	for i := range handlers {
		h := handlers[i]
		handlers[i].Execute = func(ctx context.Context, input productionValues) (productionValues, error) {
			started := time.Now()
			if h.Descriptor.ID == "hyperframes_render" {
				report.RenderNodeInvocations++
			}
			fmt.Fprintln(os.Stderr, "Production node started:", h.Descriptor.ID)
			output, err := h.Execute(ctx, input)
			if err != nil {
				var missing *missingEditorialAssets
				if errors.As(err, &missing) {
					fmt.Fprintf(os.Stderr, "Production node waiting for verified assets: id=%s cues=%v\n", h.Descriptor.ID, missing.cues)
				} else {
					fmt.Fprintf(os.Stderr, "Production node failed: id=%s elapsed=%s (details saved in run report)\n", h.Descriptor.ID, time.Since(started).Round(time.Second))
				}
				return output, err
			}
			fmt.Fprintf(os.Stderr, "Production node completed: id=%s elapsed=%s\n", h.Descriptor.ID, time.Since(started).Round(time.Second))
			return output, nil
		}
	}
	graph, err := localVideoGraph(handlers)
	if err != nil {
		return err
	}
	in := productionValues{}
	for key, value := range map[string]any{"plan": planRef, "approval": approvalRef, "title": *title, "layout": *layout} {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		in[key] = raw
	}
	if acceptedRough != nil {
		graph, err = localVideoFineGraph(handlers)
		if err != nil {
			return err
		}
		delete(in, "plan")
		delete(in, "approval")
		in["media"] = acceptedRough["roughcut"]["media"]
		in["transcript"] = acceptedRough["reasr"]["transcript"]
	}
	setLocalVideoStage(&report, "production_dag")
	var results map[string]productionValues
	var versions map[string]string
	if profileRef != nil && !*observedReveal {
		setLocalVideoStage(&report, "template_scene_planning")
		var initial artifact.Ref
		if reuseEditing != "" {
			priorRef, err := parseRecipeArtifactRef(reuseEditing)
			if err != nil || priorRef == nil {
				return errors.New("invalid reused editing plan reference")
			}
			initial, err = resumeEditingCheckpoint(ctx, store, resources, *priorRef, in, *title, *layout)
			if err != nil {
				return err
			}
			results = make(map[string]productionValues)
			versions = map[string]string{"editing": "video/verified-storyboard-resume@v1"}
			if resources.TemplateRule != nil {
				if initial == *priorRef {
					fmt.Fprintln(os.Stderr, "Reverified exact same-rule storyboard checkpoint; render remains new")
				} else {
					fmt.Fprintln(os.Stderr, "Reused verified source inputs; planned a fresh storyboard with the fixed rule")
				}
			} else {
				fmt.Fprintln(os.Stderr, "Reused verified editing inputs and refreshed host-owned storyboard; render and acceptance remain new")
			}
		} else {
			planGraph := graph
			// Both graph variants end with render; the finecut cycle owns it.
			// Keep the complete planning chain, not a fixed number of steps.
			planGraph.Steps = planGraph.Steps[:len(planGraph.Steps)-1]
			boundCapabilities, err := bindProductionHandlers(planGraph, "video", handlers)
			if err != nil {
				return err
			}
			capabilityVersions := make(map[string]string, len(boundCapabilities))
			for stepID, handler := range boundCapabilities {
				capabilityVersions[stepID] = handler.Descriptor.Version
			}
			asrDevice, asrComputeType, err := asrExecutionConfig()
			if err != nil {
				return err
			}
			planIdentity := map[string]any{
				"source_sha256": identity.SHA256, "template_profile": resources.TemplateProfile,
				"provider": retakeModel.identity(), "mode": *mode, "retake_gate": *retakeGate,
				"caption_policy":      captionAutomationSchema,
				"capability_versions": capabilityVersions,
				"asr_device":          asrDevice, "asr_compute_type": asrComputeType,
			}
			if *privateCandidate {
				planIdentity["private_candidate_scope"] = "no-release/v1"
			}
			if *localDirector {
				planIdentity["private_local_director"] = localDirectorPolicy
			}
			if resources.TemplateRule != nil {
				planIdentity["template_rule"] = resources.TemplateRule
			}
			if *directorSkill {
				planIdentity["fixed_editorial_contract_sha256"] = digest([]byte(strings.Join([]string{
					paragraphDecisionPrompt(), audienceDirectorPromptPrefix(true),
					editorialDiagramAuthorInstruction, editorialDiagramReviewInstruction, retakeModel.paragraphSkill,
				}, "\x00")))
			}
			if resources.ReplicaApproval != nil {
				planIdentity["replica_comparison_approval"] = resources.ReplicaApproval
			}
			var waiting *editorialAssetWait
			results, versions, waiting, err = executeVideoPlanning(ctx, store, planGraph, in, planIdentity, resources, handlers, workflowDatabase, priorAssetWait)
			if err != nil {
				return err
			}
			if waiting != nil {
				report.Status = "waiting_for_editorial_assets"
				report.AssetWait = waiting
				setLocalVideoStage(&report, "prepare_assets_wait")
				return json.NewEncoder(os.Stdout).Encode(report)
			}
			initial, err = capabilityRef(results["editing"], "editing_plan")
			if err != nil {
				return err
			}
		}
		if recoveryEnabled && acceptedRough != nil {
			if err := writeDecision(filepath.Join(root, videoResumeFinePlanFile), initial); err != nil {
				return err
			}
		}

		if *projectPreview {
			record, err := artifact.ReadJSON[hfPlanRecord](ctx, store, initial, maxArtifact)
			if err != nil || record.Media == nil {
				return errors.New("project preview requires a source-bound editing plan")
			}
			_, file, _, _, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), *record.Media)
			if err != nil {
				return err
			}
			if err = verifyHFPlanForRender(ctx, store, record, file); err != nil {
				return err
			}
			previewDir := filepath.Join(root, "project-preview")
			if err = videoingest.PrepareHyperFramesPreview(ctx, videoingest.HyperFrames{Executable: *executable, Entry: *entry}, videoingest.FFmpegToolchain{}, record.Plan, file, previewDir); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "Private same-plan timeline (not released): hyperframes preview --foreground --no-open --no-proxy %q\n", previewDir)
			report.Status = "project_preflight_passed_not_rendered"
			setLocalVideoStage(&report, "project_preview")
			return json.NewEncoder(os.Stdout).Encode(report)
		}

		if *privateCandidate {
			setLocalVideoStage(&report, "private_candidate_checkpoint")
			c, err := newPrivateCandidatePlan(ctx, initial, report, approvedBGM)
			if err != nil {
				return err
			}
			if _, err := verifyPrivateCandidatePlan(ctx, store, c, resources.mediaRoots()); err != nil {
				return err
			}
			pin, err := savePrivateCandidatePlan(root, c)
			if err != nil {
				return err
			}
			if *privatePlanOnly {
				report.Status = "private_storyboard_checkpoint_no_render"
				return json.NewEncoder(os.Stdout).Encode(map[string]string{"status": report.Status, "checkpoint_sha256": pin})
			}
			setLocalVideoStage(&report, "private_candidate_render")
			result, err := renderPrivateCandidate(ctx, store, resources, handlers, c, pin)
			if err != nil {
				return err
			}
			report.Status = "private_candidate_not_for_delivery"
			report.Candidate = filepath.Join(root, privateCandidateMediaFile)
			return emitPrivateCandidate(os.Stdout, result, root)
		}

		setLocalVideoStage(&report, "template_finecut_cycle")
		fineIdentity := map[string]any{
			"schema": "agentfactory.template-finecut-cycle/v1", "initial": initial, "profile": *resources.TemplateProfile,
			"decision_provider": retakeModel.identity(), "repairs": *fineRepairs, "caption_policy": captionAutomationSchema,
		}
		if q := splitCandidateReview(ctx); q != nil {
			fineIdentity["independent_review_config_sha256"] = q.Review.bridge.configDigest
			fineIdentity["independent_review_run_challenge"] = q.RunChallenge
		}
		if resources.TemplateRule != nil {
			fineIdentity["template_rule"] = resources.TemplateRule
		}
		if resources.ReplicaApproval != nil {
			fineIdentity["replica_comparison_approval"] = resources.ReplicaApproval
		}
		var renderCapabilityVersion string
		for _, handler := range handlers {
			if handler.Descriptor.Domain == "video" && handler.Descriptor.ID == "hyperframes_render" {
				renderCapabilityVersion = handler.Descriptor.Domain + "/" + handler.Descriptor.ID + "@" + handler.Descriptor.Version
				break
			}
		}
		if renderCapabilityVersion == "" {
			return errors.New("template run requires a registered renderer")
		}
		if frameLock != nil {
			fineIdentity["frame_contract"] = frameLock.Digest()
		}
		fineIdentity["render_capability"] = renderCapabilityVersion
		if approvedBGM != nil {
			fineIdentity["background_music_approval"] = approvedBGM.Pin
		}
		journalCapability := renderCapabilityVersion
		if approvedBGM != nil {
			journalCapability += ":" + approvedBGM.Pin
		}
		if *authorTables {
			fineIdentity["story_review"] = spokenStoryReviewVersion
			journalCapability += ":" + spokenStoryReviewVersion
		}
		journalPath := filepath.Join(root, "template-finecut-cycle-journal")
		// The durable planning graph is keyed to the stable order. Fresh
		// independent-review attempts must not replay a previous verdict or
		// contend for its review journal on an eligible private resume.
		if paragraphStageRequired(resources) && splitCandidateReview(ctx) == nil {
			journalPath = filepath.Join(filepath.Dir(workflowDatabase), "template-finecut-cycle-"+initial.SHA256+"-"+digest([]byte(journalCapability))[:12])
		}
		journal, err := productioncycle.OpenJournal(journalPath, fineIdentity)
		if err != nil {
			return err
		}
		selected, evidence, err := runTemplateFineCycle(ctx, store, resources, handlers, initial, identity.SHA256, *fineRepairs, journal)
		closeErr := journal.Close()
		err = errors.Join(err, closeErr)
		if err != nil {
			return err
		}
		report.TemplateCheck = &evidence
		results["editing"] = productionValues{"editing_plan": selected["editing_plan"]}
		results["render"] = productionValues{"render": selected["render"]}
		versions["render"] = renderCapabilityVersion
	} else {
		results, versions, err = executeVideoProductionGraph(ctx, graph, in, handlers)
		if err != nil {
			return err
		}
	}
	for id, value := range acceptedRough {
		results[id] = value
	}
	if acceptedRough != nil {
		roughCapabilities := map[string]string{"decision": "roughcut_decision", "roughcut": "roughcut_render", "reasr": "roughcut_reasr"}
		if sourceOnly {
			roughCapabilities["reasr"] = "roughcut_project_original"
		}
		for id, capability := range roughCapabilities {
			for _, h := range handlers {
				if h.Descriptor.Domain == "video" && h.Descriptor.ID == capability {
					versions[id] = h.Descriptor.Domain + "/" + h.Descriptor.ID + "@" + h.Descriptor.Version
				}
			}
		}
	}
	report.Versions, report.Steps = versions, map[string]artifact.Ref{}
	for id, values := range results {
		report.Steps[id], err = saveJSON(ctx, store, values)
		if err != nil {
			return err
		}
	}
	renderRef, err := capabilityRef(results["render"], "render")
	if err != nil {
		return err
	}
	render, err := artifact.ReadJSON[hfRenderRecord](ctx, store, renderRef, maxArtifact)
	if err != nil || render.Receipt.Status != "rendered_structural_checks_passed" {
		return errors.New("no structurally checked HyperFrames render")
	}
	if approvedBGM != nil && (render.Receipt.Music == nil || render.Receipt.Music.ApprovalSHA != approvedBGM.Pin || !render.Receipt.Music.Validate(render.Receipt.VideoSHA256, render.Receipt.VideoFrames)) {
		return errors.New("BGM was requested: dry/changed output cannot pass delivery")
	}
	editingOutput, err := capabilityRef(results["editing"], "editing_plan")
	if err != nil {
		return err
	}
	editingAtReview, err := artifact.ReadJSON[hfPlanRecord](ctx, store, editingOutput, maxArtifact)
	if err != nil {
		return err
	}
	if err := verifyHFOutputBinding(ctx, store, editingOutput, editingAtReview, render); err != nil {
		return err
	}
	if resources.ObservedReveal != nil && render.Binding != nil && render.Binding.ReplicaComparison != nil {
		report.ObservedExperiment["rule_evaluation"] = render.Binding.ReplicaComparison.ObservedEvaluation
	}

	video, err := containedMediaPath(resources.renderRoot(), filepath.Join(filepath.FromSlash(render.Directory), "final.mp4"))
	if err != nil {
		return err
	}
	report.Candidate = video
	if holdTemplateStudy(&report, hasTemplate, *directorSkill) || applyVideoPublicationHold(&report) {
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	report.Status = "candidate_needs_review"
	setLocalVideoStage(&report, "independent_verification")
	mediaRef, err := capabilityRef(results["roughcut"], "media")
	if err != nil {
		return err
	}
	transcript, err := capabilityRef(results["reasr"], "transcript")
	if err != nil {
		return err
	}
	// Never publish an unverified candidate as final. Keep the render
	// available for inspection even if exact ASR agreement is too strict.
	// Non-template publication still requires exact ASR agreement, since
	// that path does not have a source-bound caption editorial gate.
	if profileRef == nil {
		acceptedRetakeAttempt = nil
	}
	// The render belongs to the durable workflow; the clean media may still be
	// in the exact original checkpoint, not in this new resume output directory.
	_, clean, _, mediaRoot, err := loadCompositionMediaFromRoots(ctx, store, resources.mediaRoots(), mediaRef)
	if err != nil {
		return err
	}
	verified, err := verifyCompositionMedia(ctx, store, mediaRoot, absSource, mediaRef, transcript, acceptedRetakeAttempt)
	if err != nil {
		return fmt.Errorf("roughcut acceptance blocked; candidate retained: %w", err)
	}
	reviewRef, err := capabilityRef(verified, "receipt")
	if err != nil {
		return err
	}
	report.RoughReview = &reviewRef
	cleanSpeech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, transcript, maxArtifact)
	if err != nil {
		return err
	}
	var finalSpeechRef artifact.Ref
	var review any
	tokenMedia := video
	if *directorSkill && (resources.ProjectAuthor != nil || splitCandidateReview(ctx) != nil) {
		if editingAtReview.CaptionEvidence == nil || editingAtReview.CaptionTextEvidence != nil || editingAtReview.Transcript != transcript {
			return errors.New("native final review lacks the approved exact source transcript")
		}
		proof, err := videoingest.ReviewExactPresentationNarration(ctx, clean, video, tools, render.Receipt, cleanSpeech, editingAtReview.Plan.Frames)
		if err != nil {
			return fmt.Errorf("final narration differs from approved speech; candidate retained: %w", err)
		}
		// Keep the actual immutable ASR evidence and its real source identity.
		// Final semantic checks consume these original tokens only after exact equality.
		finalSpeechRef, review, tokenMedia = transcript, proof, clean
	} else {
		got, finalSpeech, err := localVideoASR(ctx, store, py, absModel, video, root, "final", cleanSpeech.Language)
		if err != nil {
			return err
		}
		measured, err := videoingest.ReviewPresentationSpeech(ctx, clean, video, tools, render.Receipt, cleanSpeech, finalSpeech)
		if err != nil {
			return err
		}
		finalSpeechRef, review = got, measured
	}
	finalReviewRef, err := saveJSON(ctx, store, map[string]any{"render": renderRef, "transcript": finalSpeechRef, "review": review})
	if err != nil {
		return err
	}
	report.FinalReview = &finalReviewRef
	if measured, ok := review.(videoingest.RoughCutSpeechReview); ok && measured.Status != "retained_text_agrees_with_output_asr" {
		return errors.New("final speech differs from roughcut ASR; candidate retained for review")
	}
	if *mode == "autonomous" {
		tokens, err := actualRetakeTokens(ctx, store, tokenMedia, finalSpeechRef)
		if err != nil {
			return err
		}
		audit, _, err := auditAutoRetakes(ctx, retakeModel, "final-retake-audit", tokens)
		if err != nil {
			return err
		}
		if err := writeLocalVideoJSON(filepath.Join(root, "final-retake-audit.json"), audit); err != nil {
			return err
		}
		if audit.Status != "clean" {
			return errors.New("final semantic retake audit blocked publication; candidate retained")
		}
	} else {
		if err := gateResidualRetakes(ctx, store, root, tokenMedia, finalSpeechRef); err != nil {
			return err
		}
	}
	if report.FineCatalog != nil || *layout == "explain-semantic" || *layout == "explain-semantic-large-caption" {
		editing, err := artifact.ReadJSON[hfPlanRecord](ctx, store, render.Plan, maxArtifact)
		if err != nil {
			return err
		}
		measured, err := measureFinePlan(ctx, editing.Plan, clean, video, render.Receipt.VideoSHA256)
		if err != nil {
			return fmt.Errorf("finecut visual verification incomplete: %w", err)
		}
		measuredRef, err := saveJSON(ctx, store, measured)
		if err != nil {
			return err
		}
		report.FineVisual = &measuredRef
		if !measured.Passed {
			return errors.New("finecut visual gate failed; candidate retained")
		}
	}
	if profileRef != nil {
		setLocalVideoStage(&report, "template_quality_review")
		if report.TemplateCheck == nil {
			return errors.New("template acceptance receipt missing")
		}
		if err := verifyTemplateAcceptance(ctx, store, *report.TemplateCheck, *profileRef, renderRef, render); err != nil {
			return err
		}
	}
	if report.FineCatalog != nil {
		lock, err := os.OpenFile(*fineCatalogPath+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return fmt.Errorf("finecut publication lock: %w", err)
		}
		defer os.Remove(*fineCatalogPath + ".lock")
		defer lock.Close()
		_, current, err := loadFineCatalog(ctx, store, *fineCatalogPath)
		if err != nil || current == nil || *current != *report.FineCatalog {
			return errors.New("finecut runtime head changed; candidate retained, rerun with current policy")
		}
	}
	if *candidateSkillSHA != "" {
		if retakeModel == nil || !retakeModel.paragraphSkillAccepted.Load() {
			return errors.New("candidate Skill did not participate in the accepted planning run")
		}
		report.CandidateSkillSHA256 = *candidateSkillSHA
	}
	if *directorSkill {
		if report.TemplateRule == nil || report.RoughReview == nil {
			return errors.New("fixed-rule video delivery is missing source or caption hook evidence")
		}
		var fp []studioengine.FrozenProof
		if rel := runtimeRelease(ctx); rel != nil {
			fp = []studioengine.FrozenProof{{Pin: rel.pin, ProfileSHA: rel.active.profileRef().SHA256}}
		}
		if report.TemplateCheck == nil {
			return errors.New("candidate only: missing final playback verdict")
		}
		if _, err := studioengine.VerifyPlaybackPair(ctx, store, editingOutput, renderRef, *report.TemplateCheck, render.Receipt.VideoSHA256); err != nil {
			return fmt.Errorf("candidate only: %w", err)
		}
		if err := studioengine.VerifyFixedVideoHandoff(ctx, store, report.Steps, report.SourceSHA256, *report.TemplateRule, *report.RoughReview, fp...); err != nil {
			return err
		}
	}
	if frameLock != nil {
		proof, err := proveDelivery(ctx, frameLock, video, render.Receipt.VideoSHA256)
		if err != nil {
			return err
		}
		ref, err := saveJSON(ctx, store, proof)
		if err != nil {
			return err
		}
		report.FrameProof = &ref
	}
	if splitCandidateReview(ctx) != nil {
		dest := filepath.Join(root, "independently-reviewed-candidate.mp4")
		if err := copyAcceptedVideoVerified(video, dest, render.Receipt.VideoSHA256); err != nil {
			return err
		}
		report.Candidate, report.Stage, report.Status = dest, "complete", "independently_reviewed_private_candidate_not_for_delivery"
		return json.NewEncoder(os.Stdout).Encode(report)
	}
	dest := filepath.Join(root, "final.mp4")
	if err := copyAcceptedVideoVerified(video, dest, render.Receipt.VideoSHA256); err != nil {
		return err
	}
	accepted, err := videoingest.RoughCutSource(ctx, dest, tools)
	if err != nil || accepted.SHA256 != render.Receipt.VideoSHA256 {
		return errors.New("published video verification failed; destination not removed")
	}
	report.Final, report.Stage, report.Status = dest, "complete", "scoped_checks_passed"
	if profileRef != nil {
		report.Status = "template_editorial_checks_passed"
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}

func copyAcceptedVideo(source, destination string) error {
	return copyAcceptedVideoVerified(source, destination, "")
}

// Stage on the destination filesystem. A hard link establishes the complete
// name atomically and fails if it already exists. Never copy directly into
// the final name, and do not silently downgrade on unsupported filesystems.
func copyAcceptedVideoVerified(source, destination, expectedSHA string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("video publication source must be a regular file")
	}
	dir := filepath.Dir(destination)
	out, err := os.CreateTemp(dir, ".af-publication-*")
	if err != nil {
		return err
	}
	temp := out.Name()
	defer os.Remove(temp)
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), in)
	if err == nil && n != info.Size() {
		err = errors.New("publication source size changed")
	}
	if err == nil && expectedSHA != "" && hex.EncodeToString(h.Sum(nil)) != expectedSHA {
		err = errors.New("publication source digest changed")
	}
	if err != nil {
		return errors.Join(err, out.Close())
	}
	if err := errors.Join(out.Sync(), out.Close()); err != nil {
		return err
	}
	if err := os.Link(temp, destination); err != nil {
		return fmt.Errorf("atomic no-clobber video publication requires a same-filesystem hard link: %w", err)
	}
	// Windows does not support FlushFileBuffers on an ordinary directory
	// handle. The file itself was flushed and link creation is no-clobber.
	if runtime.GOOS != "windows" {
		d, err := os.Open(dir)
		if err != nil {
			return err
		}
		if err := errors.Join(d.Sync(), d.Close()); err != nil {
			return fmt.Errorf("complete video exists but publication directory sync failed: %w", err)
		}
	}
	return nil
}

// The media budget applies regardless of treatment. Generic StepHarbor jobs
// default to 20s; that cancels an otherwise healthy sixty-second film render.
func executeVideoProductionGraph(ctx context.Context, graph recipeProposal, in productionValues, handlers []productionHandler) (map[string]productionValues, map[string]string, error) {
	return executeBoundProductionTimed(ctx, graph, "video", in, handlers, 45*time.Minute)
}
