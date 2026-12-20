package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	videoProjectSchema = "agentfactory.video-project/v1"
	videoProjectMedia  = "application/yaml"
	videoProjectLimit  = 64 << 10
)

// The YAML envelope adds immutable inputs to the existing typed paragraph
// recipe. Field names come from the canonical JSON types, not YAML copies.
type videoProject struct {
	Schema           string `json:"schema"`
	Template         string `json:"template_rule"`
	TemplateBodySHA  string `json:"template_yaml_sha256"`
	EvidenceTemplate string `json:"evidence_template_rule"`
	EvidenceBodySHA  string `json:"evidence_template_yaml_sha256"`

	Layout    string              `json:"layout"`
	Library   artifact.Ref        `json:"asset_library"`
	Reveal    artifact.Ref        `json:"asset_reveal_approval"`
	Carry     *artifact.Ref       `json:"asset_carry_approval,omitempty"`
	Paragraph paragraphVisualPlan `json:"paragraph"`
}

type projectMomentProof struct {
	Asset  string                `json:"asset"`
	Window *projectReadingWindow `json:"reading,omitempty"`
	Scope  *projectSourceScope   `json:"source_scope,omitempty"`
}

type projectReadingWindow struct {
	Trigger string `json:"private_material_words,omitempty"`
	Open    *int64 `json:"open_frame"`
	Ready   *int64 `json:"stable_from_frame"`
	Until   *int64 `json:"stable_until_frame"`
	Close   *int64 `json:"exit_frame"`
	Exit    string `json:"exit"`
	Clock   string `json:"anchor_clock"`
}

type projectSourceScope struct {
	Publisher   string `json:"publisher"`
	URL         string `json:"primary_url"`
	Period      string `json:"period"`
	Unit        string `json:"unit"`
	PriorPeriod string `json:"prior_period,omitempty"`
}

func decodeVideoProject(raw []byte) (videoProject, error) {
	var p videoProject
	if len(raw) == 0 || len(raw) > videoProjectLimit {
		return p, errors.New("video project YAML is empty or exceeds 64 KiB")
	}
	if err := strictyaml.Decode(raw, videoProjectLimit, &p); err != nil {
		return p, fmt.Errorf("video project schema: %w", err)
	}
	if p.Schema != videoProjectSchema || p.Paragraph.Schema != paragraphEditorialSchema || p.Paragraph.Project != nil ||
		p.Paragraph.EvidenceStudy == nil || p.Paragraph.ProjectEntry != nil || !canonicalEditorialHash(p.TemplateBodySHA) || !canonicalEditorialHash(p.EvidenceBodySHA) || !canonicalEditorialHash(p.Paragraph.RuleSHA) ||
		!canonicalEditorialHash(p.Paragraph.SourceSHA) || !canonicalEditorialHash(p.Paragraph.CaptionSHA) ||
		p.Paragraph.EvidenceStudy.Validate() != nil || p.Reveal.Validate() != nil || p.Library.Validate() != nil ||
		p.Carry != nil && p.Carry.Validate() != nil {
		return p, errors.New("versioned video project requires an exact source, caption clock, witnessed rule and approved CAS inputs")
	}
	if _, err := templaterules.Parse(p.Template); err != nil {
		return p, fmt.Errorf("video project template: %w", err)
	}
	if _, err := templaterules.Parse(p.EvidenceTemplate); err != nil {
		return p, fmt.Errorf("video project evidence template: %w", err)
	}
	if p.Layout != "explain-semantic" && p.Layout != "explain-semantic-large-caption" {
		return p, errors.New("video project must use the existing evidence composition layout")
	}
	if (p.Paragraph.SourcePresentation == spokenTablePolicy) != (len(p.Paragraph.SpokenTables) > 0) || (p.Paragraph.SourcePresentation != "" && p.Paragraph.SourcePresentation != spokenTablePolicy) {
		return p, errors.New("selected source presentation requires its authored table groups")
	}
	if p.Paragraph.LocalDirector != "" && p.Paragraph.LocalDirector != localDirectorPolicy {
		return p, errors.New("unsupported private local director policy")
	}
	if len(p.Paragraph.Beats) == 0 {
		return p, errors.New("video project missing director beats")
	}
	for _, b := range p.Paragraph.Beats {
		if b.Audience == nil || len(b.Audience.Moments) == 0 || b.Visual == "required_progression" && p.Carry == nil {
			return p, fmt.Errorf("cue %d video project requires audience purpose, moments and any applicable continuity approval", b.FirstCue)
		}
		for _, m := range b.Audience.Moments {
			if m.ProjectProof != nil && m.ProjectProof.Window != nil && m.ProjectProof.Window.Trigger != "" && ((m.Treatment != "evidence" && m.Treatment != "diagram" && m.Treatment != licensedPhoto) || p.Paragraph.LocalDirector != localDirectorPolicy) {
				return p, fmt.Errorf("cue %d: separate spoken trigger is for verified private material only", m.Cue)
			}
			if err := validateProjectMoment(m); err != nil {
				return p, fmt.Errorf("cue %d video project: %w", m.Cue, err)
			}
		}
	}
	return p, nil
}

func validateProjectMoment(m audienceMoment) error {
	p := m.ProjectProof
	if p == nil {
		return errors.New("missing shot proof (mark inapplicable explicitly)")
	}
	switch m.Treatment {
	case "presenter", "caption_tail", "retained_evidence":
		if p.Asset != "not_applicable" || p.Window != nil || p.Scope != nil {
			return errors.New("no new picture here: set asset not_applicable without a new timing or source")
		}
		return nil
	case licensedPhoto:
		if p.Asset != licensedPhoto || p.Scope != nil {
			return errors.New("licensed photo is an example, not a primary source or synthetic diagram")
		}
	case "diagram":
		if p.Asset != "illustration" || p.Scope != nil {
			return errors.New("diagram must be an illustration without a factual source scope")
		}
	case "evidence":
		if p.Asset != "primary_source" || p.Scope == nil || strings.TrimSpace(p.Scope.Unit) == "" ||
			p.Scope.URL == "" || p.Scope.Publisher == "" || p.Scope.Period == "" {
			return errors.New("evidence needs publisher, primary URL, period and unit or explicit not_applicable")
		}
	default:
		return errors.New("unknown visual treatment")
	}
	return validateProjectReadingWindow(p.Window)
}

func validateProjectReadingWindow(w *projectReadingWindow) error {
	if w == nil || w.Open == nil || w.Ready == nil || w.Until == nil || w.Close == nil || w.Exit == "" {
		return errors.New("visual needs an explicit opening, stable readable interval and exit")
	}
	if *w.Open < 0 || *w.Ready < *w.Open || *w.Ready >= *w.Until || *w.Until > *w.Close {
		return errors.New("reading interval must be ordered and finish before exit")
	}
	if w.Clock != "word" && w.Clock != "cue" {
		return errors.New("shot needs a verified word anchor or an explicitly cue-bound reveal")
	}
	switch w.Exit {
	case "hard_cut", "same_scene", "end_of_clip", "dissolve":
	default:
		return errors.New("unsupported exit; do not invent transitions")
	}
	return nil
}

func readVideoProjectArtifact(ctx context.Context, store artifact.Store, ref artifact.Ref) (videoProject, error) {
	var p videoProject
	if ref.Validate() != nil || ref.MediaType != videoProjectMedia || ref.Size > videoProjectLimit {
		return p, errors.New("video project reference is not a bounded YAML artifact")
	}
	in, err := store.Open(ctx, ref)
	if err != nil {
		return p, err
	}
	defer in.Close()
	b, err := io.ReadAll(io.LimitReader(in, videoProjectLimit+1))
	if err != nil || int64(len(b)) != ref.Size || digest(b) != ref.SHA256 {
		return p, errors.New("YAML project bytes differ from the locked reference")
	}
	return decodeVideoProject(b)
}

func bindYAMLParagraph(ctx context.Context, store artifact.Store, p paragraphVisualPlan, selected string) (videoProject, error) {
	if p.Project == nil {
		return videoProject{}, errors.New("evidence-directed product requires the validated YAML project; legacy paragraph JSON cannot substitute")
	}
	project, err := readVideoProjectArtifact(ctx, store, *p.Project)
	if err != nil {
		return project, err
	}
	expect := project.Paragraph
	expect.Project, expect.ProjectEntry = p.Project, p.ProjectEntry
	if project.Template != selected || !sameRecipeJSON(expect, p) {
		return project, errors.New("compiled paragraph or template differs from its authoritative YAML project")
	}
	return project, nil
}

func checkProjectRenderWindows(ctx context.Context, store artifact.Store, p *paragraphVisualPlan, e fineAssetEvidence, clip videoingest.EditingPlan, windows []privateCarryWindow) error {
	if p == nil || p.Project == nil {
		return nil
	}
	project, err := verifySQLiteVideoProject(ctx, store, *p)
	if err != nil {
		return err
	}
	if project.Layout != clip.Layout || project.Library != e.Library || e.RevealApproval == nil ||
		*e.RevealApproval != project.Reveal || !sameRecipeJSON(e.CarryApproval, project.Carry) {
		return errors.New("staged visual provenance or layout differs from the YAML project")
	}
	reveal, err := readVerifiedAssetReveals(ctx, store, project.Reveal)
	if err != nil {
		return err
	}
	if err := replayStandaloneDiagramSlots(ctx, store, *p, clip, reveal); err != nil {
		return err
	}
	index := make(map[int]int, len(windows))
	for i, x := range windows {
		index[x.Cue] = i
	}
	display, err := clip.DisplayCaptions()
	if err != nil {
		return fmt.Errorf("source reading caption display: %w", err)
	}
	var readingErrors []error
	approved := make(map[int]assetRevealImage, len(reveal.Images))
	for _, a := range reveal.Images {
		approved[a.Cue] = a
	}
	for _, b := range p.Beats {
		for _, m := range b.Audience.Moments {
			q := m.ProjectProof
			if q.Window == nil {
				continue
			}
			i, ok := index[m.Cue]
			if !ok {
				return fmt.Errorf("cue %d YAML requires a locked shot", m.Cue)
			}
			w := windows[i]
			a := approved[m.Cue]
			if err := verifyLocalMaterialTrigger(*p, m, a); err != nil {
				return err
			}
			if err := verifyProjectShot(m, w, a, windows[i+1:], clip.Frames); err != nil {
				return fmt.Errorf("cue %d YAML: %w", m.Cue, err)
			}
			if w.SourceEvidence != nil && !(p.LocalDirector == localDirectorPolicy && clip.IsTableAsset(w.Asset)) {
				if err := validateSourceReading(m, *w.SourceEvidence, display); err != nil {
					readingErrors = append(readingErrors, fmt.Errorf("cue %d YAML: %w", m.Cue, err))
				}
			}
			if (q.Asset == "illustration") != clip.Assets[w.Asset-1].Synthetic {
				return fmt.Errorf("cue %d picture type differs from its locked origin", m.Cue)
			}
		}
	}
	return errors.Join(readingErrors...)
}

func verifyProjectShot(m audienceMoment, w privateCarryWindow, approval assetRevealImage, later []privateCarryWindow, clipEnd int64) error {
	q := m.ProjectProof
	t := q.Window
	if *t.Open != w.Start || *t.Close != w.End || w.AssetSHA != approval.SHA {
		return errors.New("open/exit/asset differs from the original cue-bound placement")
	}
	if t.Clock == "word" {
		match := false
		anchor := m.Anchor
		if t.Trigger != "" {
			anchor = t.Trigger
		}
		for _, a := range approval.Anchors {
			match = match || a.Words == anchor && a.Frame == w.Start
		}
		if !match {
			return errors.New("opening lacks the exact independently approved spoken word")
		}
	} else if approval.Mode != "no_timed_claim" {
		return errors.New("cue-only timing cannot authorize a word-bound claim")
	}
	if *t.Until-*t.Ready < briefReadFrames(m) {
		return fmt.Errorf("declared stable reading is %d frames; needs %d", *t.Until-*t.Ready, briefReadFrames(m))
	}
	motion, fade := false, int64(0)
	if w.Timing != nil {
		x := min(w.End, w.Start+w.Timing.Dwell)
		motion = w.Timing.Enter != 0 && *t.Ready < x+w.Timing.Enter && *t.Until > x
		fade = w.Timing.Exit
	}
	if motion || *t.Ready < w.Start || *t.Until > w.End-fade {
		return errors.New("stable period overlaps entry motion, disappearance or a cut")
	}
	same := len(later) > 0 && later[0].Start == w.End && w.Family != "" && later[0].Family == w.Family
	exit := "hard_cut"
	switch {
	case fade > 0:
		exit = "dissolve"
	case same:
		exit = "same_scene"
	case w.End == clipEnd:
		exit = "end_of_clip"
	}
	if t.Exit != exit {
		return fmt.Errorf("exit %q differs from locked %s", t.Exit, exit)
	}
	if m.Treatment == licensedPhoto && (approval.Photo == nil || w.Photo == nil || *approval.Photo != *w.Photo || m.Readable != w.Photo.Subject || w.SourceEvidence != nil) {
		return errors.New("rendered photo must retain the verified non-factual subject and exact credit")
	}
	if scope := q.Scope; scope != nil {
		if w.SourceEvidence == nil || approval.SourceEvidence == nil {
			return errors.New("documentary shot has no verified original source")
		}
		d := w.SourceEvidence
		unit := d.Metric == scope.Unit || scope.Unit == "%" && strings.HasSuffix(d.Value, "%") ||
			scope.Unit == "not_applicable" && d.Job == videoingest.EvidenceIndex
		if d.Source != scope.Publisher || approval.SourceEvidence.Origin != scope.URL || !unit ||
			d.Period != scope.Period || d.PriorPeriod != scope.PriorPeriod ||
			d.Job == videoingest.EvidenceCompare && scope.PriorPeriod == "" {
			return errors.New("publisher, original URL, comparative period or units differ from verified evidence")
		}
	}
	return nil
}

func writeProjectAudienceSummary(w io.Writer, p paragraphVisualPlan) error {
	for _, b := range p.Beats {
		if _, err := fmt.Fprintf(w, "线索 %d–%d：%s\n  进入前：%s\n  留到切出：%s\n", b.FirstCue, b.LastCue,
			b.Audience.Insight, b.Audience.Before, b.Audience.Keep); err != nil {
			return err
		}
		for _, m := range b.Audience.Moments {
			if m.ProjectProof.Window != nil {
				q := m.ProjectProof.Window
				if _, err := fmt.Fprintf(w, "  %d「%s」%s，%d–%d 稳定可读，第%d帧 %s\n", m.Cue,
					m.Anchor, m.Readable, *q.Ready, *q.Until, *q.Close, q.Exit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
