package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func videoProjectSample() string {
	h := strings.Repeat("a", 64)
	return `schema: agentfactory.video-project/v1
template_rule: sample@1
template_yaml_sha256: ` + h + `
evidence_template_rule: sample@evid1
evidence_template_yaml_sha256: ` + h + `
layout: explain-semantic
asset_library: {sha256: ` + h + `, size: 1, media_type: application/json}
asset_reveal_approval: {sha256: ` + h + `, size: 1, media_type: application/json}
paragraph:
  schema: agentfactory.paragraph-visual-plan/v2
  source_sha256: ` + h + `
  caption_clock_sha256: ` + h + `
  resolved_rule_sha256: ` + h + `
  evidence_study_rule: {sha256: ` + h + `, size: 1, media_type: application/json}
  beats:
    - first_cue: 0
      last_cue: 0
      goal: 比较报告数据
      visual_reason: 保持来源与数字同屏
      visual: required_images
      image_slots:
        - {cue: 0, purpose: 两期成本对比, min_hold_frames: 42, use: source_evidence, evidence_job: period_comparison}
      audience:
        before: 观众尚不清楚哪两期
        understand: 同一量纲才能比较
        keep_until_cut: 要保留日期和单位
        moments:
          - cue: 0
            spoken_anchor: 第二期
            treatment: evidence
            readable_text: 人民币
            project_proof:
              asset: primary_source
              reading:
                open_frame: 10
                stable_from_frame: 40
                stable_until_frame: 100
                exit_frame: 100
                exit: hard_cut
                anchor_clock: word
              source_scope:
                publisher: 原始公告
                primary_url: https://example.com/report
                period: 本期季度
                prior_period: 上期季度
                unit: 人民币
`
}

func TestVideoProjectYAMLRejectsMalformedOrIncompleteAuthoring(t *testing.T) {
	sample := videoProjectSample()
	if _, err := decodeVideoProject([]byte(sample)); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct{ data, want string }{
		"typo":                   {strings.Replace(sample, "stable_until_frame", "stable_untl_frame", 1), "unknown field"},
		"case":                   {strings.Replace(sample, "stable_until_frame", "Stable_Until_Frame", 1), "lower-case"},
		"duplicate":              {strings.Replace(sample, "exit: hard_cut", "exit: hard_cut\n                exit: dissolve", 1), "duplicate key"},
		"unknown mode":           {strings.Replace(sample, "exit: hard_cut", "exit: zoom_out", 1), "unsupported exit"},
		"missing exit":           {strings.Replace(sample, "                exit: hard_cut\n", "", 1), "explicit opening, stable readable interval and exit"},
		"missing unit":           {strings.Replace(sample, "                unit: 人民币\n", "", 1), "period and unit"},
		"missing scope":          {strings.Replace(sample, "                period: 本期季度\n", "", 1), "period and unit"},
		"not applicable missing": {strings.Replace(sample, "asset: primary_source", "asset: not_applicable", 1), "evidence needs"},
		"alias":                  {strings.Replace(sample, "template_rule: sample@1", "template_rule: &alias sample@1", 1), "anchors"},
		"merge":                  {strings.Replace(sample, "template_rule: sample@1", "<<: {template_rule: sample@1}", 1), "keys"},
		"extra document":         {sample + "---\nschema: other\n", "exactly one"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := decodeVideoProject([]byte(c.data))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v; want %q", err, c.want)
			}
		})
	}
}

func TestYAMLProjectBindsExactCompiledParagraphAndRequiresPreviewLock(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(videoProjectSample())
	p, err := decodeVideoProject(raw)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := store.Put(ctx, bytes.NewReader(raw), videoProjectMedia)
	if err != nil {
		t.Fatal(err)
	}
	v := p.Paragraph
	v.Project = &ref
	if _, err := bindYAMLParagraph(ctx, store, v, p.Template); err != nil {
		t.Fatal(err)
	}
	v.CaptionSHA = strings.Repeat("f", 64)
	if _, err := bindYAMLParagraph(ctx, store, v, p.Template); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatal("stale caption CAS bind passed", err)
	}
	v.Project = nil
	if _, err := bindYAMLParagraph(ctx, store, v, p.Template); err == nil || !strings.Contains(err.Error(), "legacy paragraph JSON") {
		t.Fatal("bare legacy document passed", err)
	}
	rec := hfPlanRecord{DirectorPolicy: audienceSkillStoryboardPolicy, ParagraphEvidence: &ref}
	if err := verifyPreviewProjectEvidence(ctx, store, rec); err == nil || !strings.Contains(err.Error(), "locked editorial assets") {
		t.Fatal("preview skipped absent lock", err)
	}
	rec = hfPlanRecord{Plan: videoingest.EditingPlan{PrivateImageRanges: []videoingest.PrivateImageRange{
		{EvidenceScene: &videoingest.SourceEvidenceScene{}},
	}}}
	if err := verifyPreviewProjectEvidence(ctx, store, rec); err == nil || !strings.Contains(err.Error(), "validated project and lock") {
		t.Fatal("preview accepted an unbound manually supplied evidence page", err)
	}
}

func TestYAMLProjectUsesStableWindowAndApprovedComparativeScope(t *testing.T) {
	p, err := decodeVideoProject([]byte(videoProjectSample()))
	if err != nil {
		t.Fatal(err)
	}
	m := p.Paragraph.Beats[0].Audience.Moments[0]
	e := &videoingest.SourceEvidenceScene{Job: videoingest.EvidenceCompare, Source: "原始公告", Metric: "人民币", Period: "本期季度", PriorPeriod: "上期季度"}
	w := privateCarryWindow{Start: 10, End: 100, AssetSHA: "asset", SourceEvidence: e, Timing: &videoingest.PrivateExhibitTiming{Dwell: 24, Enter: 4}}
	a := assetRevealImage{SHA: "asset", Mode: "facts", Anchors: []assetRevealAnchor{{Words: "第二期", Frame: 10}}, SourceEvidence: &sourceEvidenceApproval{Origin: "https://example.com/report"}}
	check := func() error { return verifyProjectShot(m, w, a, nil, 110) }
	if err := check(); err != nil {
		t.Fatal(err)
	}
	short := int64(76)
	m.ProjectProof.Window.Ready = &short
	if err := check(); err == nil || !strings.Contains(err.Error(), "24 frames") {
		t.Fatal("24 stable frames passed", err)
	}
	motion := int64(32)
	m.ProjectProof.Window.Ready = &motion
	if err := check(); err == nil || !strings.Contains(err.Error(), "entry motion") {
		t.Fatal("motion counted as stable", err)
	}
	steady := int64(40)
	m.ProjectProof.Window.Ready = &steady
	m.ProjectProof.Scope.Unit = "美元"
	if err := check(); err == nil || !strings.Contains(err.Error(), "units differ") {
		t.Fatal("wrong unit passed", err)
	}
	m.ProjectProof.Scope.Unit = "人民币"
	m.ProjectProof.Window.Exit = "dissolve"
	if err := check(); err == nil || !strings.Contains(err.Error(), "differs from locked") {
		t.Fatal("false fade passed", err)
	}
}
