// Package studioengine adapts the production CLI to the authenticated Studio.
// It doesn't decide that a scene, template or video is good: it consumes the
// existing workflow's receipts and enforces the publication boundary.
package studioengine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type Engine interface {
	Run(context.Context, Request, func(stage string) error) (Result, error)
}

type Request struct {
	Kind, SourcePath, SourceSHA256, Workspace, OutputDir, Selection, RuleSHA256, SkillSHA256 string
}
type Result struct {
	RuleSHA256, SkillSHA256, FinalSHA256 string
	TemplateSummary                      *TemplateSummary
}
type Blocked struct{ Code string }

func (b *Blocked) Error() string { return b.Code }
func blocked(code string) error  { return &Blocked{Code: code} }

type engine struct{ cli, python, model, hyperframes, entry, decisions string }

func New() Engine {
	return engine{os.Getenv("AF_STUDIO_CLI"), os.Getenv("AF_STUDIO_PYTHON"), os.Getenv("AF_STUDIO_ASR_MODEL"),
		os.Getenv("AF_STUDIO_HF_EXECUTABLE"), os.Getenv("AF_STUDIO_HF_ENTRY"), os.Getenv("AF_STUDIO_DECISION_MCP")}
}

var selectorPattern = regexp.MustCompile(`^tmpl_[a-f0-9]{32}@[1-9][0-9]{0,15}$`)
var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

const receiptLimit = 4 << 20

func (e engine) configured(kind string) bool {
	if !fileConfig(e.cli, false) || !fileConfig(e.hyperframes, false) || !fileConfig(e.entry, false) || !fileConfig(e.decisions, false) {
		return false
	}
	return kind != "render" || filepath.IsAbs(e.model) && fileConfig(e.python, false) && fileConfig(filepath.Join(e.model, "model.bin"), false)
}
func fileConfig(path string, dir bool) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	s, err := os.Stat(path)
	return err == nil && (dir && s.IsDir() || !dir && s.Mode().IsRegular())
}

func (e engine) Run(ctx context.Context, r Request, stage func(string) error) (Result, error) {
	var empty Result
	if r.Kind != "learn" && r.Kind != "render" || !selectorPattern.MatchString(r.Selection) ||
		!hashPattern.MatchString(r.SourceSHA256) || !privatePath(r.Workspace, r.SourcePath) || !privatePath(r.Workspace, r.OutputDir) {
		return empty, blocked("invalid_job")
	}
	if !e.configured(r.Kind) {
		return empty, blocked("engine_unavailable")
	}
	if _, err := os.Lstat(r.OutputDir); !errors.Is(err, os.ErrNotExist) {
		return empty, blocked("output_conflict")
	}
	if r.Kind == "render" && (!hashPattern.MatchString(r.RuleSHA256) || !hashPattern.MatchString(r.SkillSHA256)) {
		return empty, blocked("template_unavailable")
	}
	if stage == nil {
		stage = func(string) error { return nil }
	}
	if err := stage("inspect"); err != nil {
		return empty, err
	}
	if check, err := fileSHA(ctx, r.SourcePath); err != nil || check != r.SourceSHA256 {
		return empty, blocked("source_changed")
	}
	rules := filepath.Join(r.Workspace, "rules.sqlite")
	cas := filepath.Join(r.Workspace, "rule-cas")
	store, err := artifact.NewFilesystem(cas, 64<<20)
	if err != nil {
		return empty, blocked("storage_unavailable")
	}
	sel, _ := templaterules.Parse(r.Selection)
	hf := []string{"-artifacts", cas, "-hf-executable", e.hyperframes, "-hf-entry", e.entry, "-decision-mcp", e.decisions}
	if r.Kind == "learn" {
		if err = stage("analyze"); err != nil {
			return empty, err
		}
		args := append([]string{"template-rule-analyze", "-template", r.SourcePath, "-output", r.OutputDir}, hf...)
		if err = e.run(ctx, r.Workspace, r.OutputDir, args, stage); err != nil {
			return empty, err
		}
		if err = stage("verify_template"); err != nil {
			return empty, err
		}
		args = []string{"template-rule-register", "-analysis", filepath.Join(r.OutputDir, "template-profile-ref.json"),
			"-artifacts", cas, "-template-rule", r.Selection, "-template-rule-db", rules, "-style-package"}
		if err = e.run(ctx, r.Workspace, r.OutputDir, args, stage); err != nil {
			return empty, err
		}
	}
	v, err := templaterules.Resolve(ctx, rules, sel)
	if err != nil || v.Rule.Style == nil || r.Kind == "learn" && v.TemplateSHA256 != r.SourceSHA256 {
		return empty, blocked("template_unavailable")
	}
	if _, err = verifiedBlob(ctx, store, artifact.Ref{SHA256: v.Evidence.SHA256, Size: v.Evidence.Size, MediaType: v.Evidence.MediaType}); err != nil {
		return empty, blocked("template_unavailable")
	}
	skill, err := templateSkill(v)
	if err != nil {
		return empty, blocked("template_unavailable")
	}
	skillBytes := sha256.Sum256(skill)
	summary, err := summarizeTemplate(v.Rule)
	if err != nil {
		return empty, blocked("template_unavailable")
	}
	result := Result{RuleSHA256: v.Digest, SkillSHA256: hex.EncodeToString(skillBytes[:]), TemplateSummary: summary}
	if r.Kind == "learn" {
		ref, err := store.Put(ctx, bytes.NewReader(skill), "application/json")
		if err != nil || ref.SHA256 != result.SkillSHA256 {
			return empty, blocked("storage_unavailable")
		}
		return result, nil
	}
	if result.RuleSHA256 != r.RuleSHA256 || result.SkillSHA256 != r.SkillSHA256 {
		return empty, blocked("template_changed")
	}
	if _, err = verifiedBlob(ctx, store, artifact.Ref{SHA256: r.SkillSHA256, Size: int64(len(skill)), MediaType: "application/json"}); err != nil {
		return empty, blocked("template_unavailable")
	}
	// Selection is immutable; the target-side CLI never receives the reference path.
	if err = stage("transcribe"); err != nil {
		return empty, err
	}
	args := append([]string{"video-produce", "-source", r.SourcePath, "-output", r.OutputDir,
		"-template-rule", r.Selection, "-template-rule-db", rules, "-model-dir", e.model, "-python", e.python,
		"-execute", "-cuts", "autonomous", "-layout", "explain-semantic", "-director-skill"}, hf...)
	if err = e.run(ctx, r.Workspace, r.OutputDir, args, stage); err != nil {
		return empty, err
	}
	if err = stage("verify"); err != nil {
		return empty, err
	}
	result.FinalSHA256, err = verifyFinal(ctx, store, r.OutputDir, v)
	if err != nil {
		return empty, blocked("quality_not_accepted")
	}
	return result, nil
}

// templateSkill pins the closed, typed style the built-in director consumes.
// It does not package reference footage, examples, filenames or timestamps.
func templateSkill(v templaterules.Resolved) ([]byte, error) {
	var opening []templaterules.NarrativeStep
	if n := v.Rule.Narrative; n != nil && n.Policy == templaterules.NarrativeFusedOpening {
		opening = n.Steps
	}
	return json.Marshal(struct {
		Schema     string                        `json:"schema"`
		Director   string                        `json:"director"`
		Selection  string                        `json:"selection"`
		RuleSHA256 string                        `json:"rule_sha256"`
		Hints      map[string]any                `json:"director_policy"`
		Style      map[string]any                `json:"executable_style"`
		Opening    []templaterules.NarrativeStep `json:"verified_opening_roles,omitempty"`
	}{"agentfactory.studio.template-skill/v1", "audience-director/v1", v.Name + "@" + v.Version.Version,
		v.Digest, templaterules.DirectorHints(v.Rule), templaterules.DirectorStyle(v.Rule), opening})
}

func privatePath(root, p string) bool {
	if !filepath.IsAbs(root) || !filepath.IsAbs(p) || filepath.Clean(p) != p || filepath.Clean(root) != root {
		return false
	}
	rel, err := filepath.Rel(root, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil || resolved != root {
		return false
	}
	for d := p; d != root; d = filepath.Dir(d) {
		st, err := os.Lstat(d)
		if err != nil && !errors.Is(err, os.ErrNotExist) || err == nil && st.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

func fileSHA(ctx context.Context, path string) (string, error) {
	s, err := os.Lstat(path)
	if err != nil || !s.Mode().IsRegular() || s.Size() == 0 {
		return "", errors.New("expected a nonempty regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 128<<10)
	for {
		if err = ctx.Err(); err != nil {
			return "", err
		}
		n, e := f.Read(buf)
		if n > 0 {
			_, _ = h.Write(buf[:n])
		}
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return "", e
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifiedBlob(ctx context.Context, store artifact.Store, ref artifact.Ref) ([]byte, error) {
	if ref.Validate() != nil || ref.Size <= 0 || ref.Size > receiptLimit {
		return nil, errors.New("invalid receipt reference")
	}
	f, err := store.Open(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, ref.Size+1))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	if int64(len(b)) != ref.Size || hex.EncodeToString(sum[:]) != ref.SHA256 {
		return nil, errors.New("invalid receipt digest")
	}
	return b, nil
}

type finalReport struct {
	SourceSHA256         string                  `json:"source_sha256"`
	CandidateSkillSHA256 string                  `json:"candidate_skill_sha256"`
	ResumedFrom          string                  `json:"resumed_from"`
	Schema               string                  `json:"schema_version"`
	Stage                string                  `json:"stage"`
	Status               string                  `json:"status"`
	Final                string                  `json:"final"`
	Failure              string                  `json:"failure"`
	SkipAudio            bool                    `json:"caption_audio_review_skipped"`
	TemplateCheck        artifact.Ref            `json:"template_check"`
	FinalReview          artifact.Ref            `json:"final_review"`
	Rule                 artifact.Ref            `json:"resolved_template_rule"`
	Steps                map[string]artifact.Ref `json:"step_outputs"`
}

func verifyFinal(ctx context.Context, store artifact.Store, output string, v templaterules.Resolved) (string, error) {
	return verifyFinalBound(ctx, store, output, v, "", "")
}

// VerifyCandidateVideo uses the same delivery gate as Studio, with additional
// fresh-source and candidate identity requirements. It does not promote a Skill.
func VerifyCandidateVideo(ctx context.Context, store artifact.Store, output string, v templaterules.Resolved, sourceSHA, skillSHA string) (string, error) {
	if !hashPattern.MatchString(sourceSHA) || !hashPattern.MatchString(skillSHA) || sourceSHA == v.TemplateSHA256 {
		return "", errors.New("candidate verification requires an independent source and exact Skill digest")
	}
	return verifyFinalBound(ctx, store, output, v, sourceSHA, skillSHA)
}

func verifyFinalBound(ctx context.Context, store artifact.Store, output string, v templaterules.Resolved, sourceSHA, skillSHA string) (string, error) {
	bad := errors.New("missing, mismatched or unaccepted production receipt")
	var r finalReport
	f, err := os.Open(filepath.Join(output, "run.json"))
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, receiptLimit+1))
	f.Close()
	final := filepath.Join(output, "final.mp4")
	if err != nil || len(b) > receiptLimit || json.Unmarshal(b, &r) != nil ||
		r.Schema != "agentfactory.local-video-run/v1" || r.Stage != "complete" || r.Status != "template_editorial_checks_passed" ||
		r.Final != final || r.Failure != "" || r.SkipAudio {
		return "", bad
	}
	if skillSHA != "" && (r.ResumedFrom != "" || r.SourceSHA256 != sourceSHA || r.CandidateSkillSHA256 != skillSHA) {
		return "", errors.New("acceptance report does not bind the fresh source and candidate Skill")
	}

	var selected struct {
		Rule templaterules.Resolved `json:"template_rule"`
	}
	b, err = verifiedBlob(ctx, store, r.Rule)
	if err != nil || json.Unmarshal(b, &selected) != nil || selected.Rule.Verify() != nil || selected.Rule.Digest != v.Digest {
		return "", bad
	}
	var step struct {
		Render artifact.Ref `json:"render"`
	}
	b, err = verifiedBlob(ctx, store, r.Steps["render"])
	if err != nil || json.Unmarshal(b, &step) != nil {
		return "", bad
	}
	var record struct {
		Plan    artifact.Ref `json:"plan"`
		Receipt struct {
			Status      string `json:"status"`
			VideoSHA256 string `json:"video_sha256"`
		} `json:"receipt"`
	}
	b, err = verifiedBlob(ctx, store, step.Render)
	if err != nil || json.Unmarshal(b, &record) != nil || record.Receipt.Status != "rendered_structural_checks_passed" {
		return "", bad
	}
	var editorial struct {
		Reference artifact.Ref `json:"reference"`
		Candidate artifact.Ref `json:"candidate"`
		VideoSHA  string       `json:"video_sha256"`
	}
	b, err = verifiedBlob(ctx, store, r.TemplateCheck)
	expectedReference := artifact.Ref{SHA256: v.Evidence.SHA256, Size: v.Evidence.Size, MediaType: v.Evidence.MediaType}
	if err != nil || json.Unmarshal(b, &editorial) != nil || editorial.Reference != expectedReference ||
		record.Plan.Validate() != nil || editorial.Candidate != record.Plan || editorial.VideoSHA != record.Receipt.VideoSHA256 {
		return "", bad
	}
	var speech struct {
		Render artifact.Ref `json:"render"`
		Review struct {
			Status string `json:"status"`
		} `json:"review"`
	}
	b, err = verifiedBlob(ctx, store, r.FinalReview)
	if err != nil || json.Unmarshal(b, &speech) != nil || speech.Render != step.Render || speech.Review.Status != "retained_text_agrees_with_output_asr" {
		return "", bad
	}
	sum, err := fileSHA(ctx, final)
	if err != nil || sum != record.Receipt.VideoSHA256 {
		return "", bad
	}
	return sum, nil
}

func (e engine) run(ctx context.Context, dir, out string, args []string, stage func(string) error) error {
	// Keep bounded private operator diagnostics outside the fresh output
	// directory. They are never exposed through the Studio HTTP API.
	path := filepath.Join(filepath.Dir(out), filepath.Base(out)+"."+args[0]+".stderr")
	diagnostic, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return blocked("storage_unavailable")
	}
	defer diagnostic.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Inherit operator configuration only. Developer replay controls are never
	// accepted as substitutes for the live decision provider in Studio.
	cmd := exec.CommandContext(ctx, e.cli, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 3 * time.Second
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "AF_DECISION_REPLAY_") || strings.HasPrefix(v, "AF_RESOURCE2SKILL_") {
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	writer := &progressWriter{stage: stage, diagnostic: diagnostic, budget: 512 << 10, cancel: cancel}
	cmd.Stderr = writer
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		if writer.err != nil {
			return writer.err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if writer.blocker != "" {
			return blocked(writer.blocker)
		}
		return blocked("workflow_blocked")
	}
	return writer.err
}

// Only allow-listed stage signals become customer-facing events. Untrusted
// diagnostic prose, absolute paths and model output are not returned.
type progressWriter struct {
	diagnostic    io.Writer
	budget        int
	cancel        context.CancelFunc
	stage         func(string) error
	line          []byte
	overflow      bool
	last, blocker string
	err           error
}

func (p *progressWriter) Write(b []byte) (int, error) {
	if p.diagnostic != nil && p.budget > 0 {
		n := min(p.budget, len(b))
		_, _ = p.diagnostic.Write(b[:n])
		p.budget -= n
	}
	for _, c := range b {
		if c != '\n' {
			if len(p.line) < 1024 {
				p.line = append(p.line, c)
			} else {
				p.overflow = true
			}
			continue
		}
		if !p.overflow && p.err == nil {
			p.parse(string(p.line))
		}
		p.line = p.line[:0]
		p.overflow = false
	}
	if p.err != nil {
		if p.cancel != nil {
			p.cancel()
		}
		return 0, p.err
	}
	return len(b), nil
}
func (p *progressWriter) parse(line string) {
	const prefix = "Video stage started: "
	s, _ := strings.CutPrefix(strings.TrimSpace(line), prefix)
	var customer string
	switch s {
	case "original_offline_asr", "source_asr_window_review", "source_asr_seam_review", "source_retake_review", "source_retake_seam_screen", "autonomous_roughcut", "roughcut_projected_preflight", "roughcut_checkpoint_verify":
		customer = "transcribe"
	case "template_scene_planning", "template_skill_discovery", "caption_text_preflight", "caption_focused_resolution", "caption_hypothesis_alignment", "caption_review_pending":
		customer = "direct"
	case "production_dag", "template_finecut_cycle":
		customer = "render"
	case "independent_verification", "template_quality_review":
		customer = "verify"
	}
	if s == "Editorial hook blocked: required_visual_needs_sourcing" {
		p.blocker = "required_visual_needs_sourcing"
	}
	if strings.HasPrefix(s, "Video run ended: status=external_decision_incomplete ") {
		p.blocker = "decision_unavailable"
	}
	if customer != "" && customer != p.last {
		p.err = p.stage(customer)
		p.last = customer
	}
}
