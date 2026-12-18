package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
)

func TestNativeDirectorProjectAuthorChecksActualHandoff(t *testing.T) {
	h := strings.Repeat("a", 64)
	plan := videoingest.EditingPlan{SourceSHA256: h, Captions: []videoingest.EditingCaption{{StartFrame: 0, EndFrame: 100, Text: "第二期与第一期对比"}}}
	d, err := captionClockSHA(plan.Captions)
	if err != nil {
		t.Fatal(err)
	}
	sample := strings.Replace(videoProjectSample(), "caption_clock_sha256: "+h, "caption_clock_sha256: "+d, 1)
	header, err := decodeVideoProject([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	jsonOutput, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	header.Paragraph.Beats = nil
	check := func(body string) error {
		_, err := validateDirectorProjectAnswer(directorProjectAnswer{YAML: body}, header, plan, templaterules.Rule{})
		return err
	}
	if err := check(sample); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, body, want string }{
		{"JSON shortcut", string(jsonOutput), "author YAML"},
		{"wrong source", strings.Replace(sample, "source_sha256: "+h, "source_sha256: "+strings.Repeat("b", 64), 1), "cannot replace"},
		{"unreviewed cue", strings.Replace(sample, "spoken_anchor: 第二期", "spoken_anchor: 第三期", 1), "unique approved spoken excerpt"},
		{"missing exit", strings.Replace(sample, "                exit: hard_cut\n", "", 1), "stable readable interval and exit"},
		{"missing unit", strings.Replace(sample, "                unit: 人民币\n", "", 1), "period and unit"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := check(test.body); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
	a := directorProjectAnswer{Blocked: []directorProjectBlock{{Cue: 0, Need: "material", Detail: "No independently verified source."}}}
	if _, err := validateDirectorProjectAnswer(a, header, plan, templaterules.Rule{}); !errors.As(err, new(directorProjectBlocked)) {
		t.Fatal("valid unresolved state must prevent project registration", err)
	}
	a.YAML = sample
	if _, err := validateDirectorProjectAnswer(a, header, plan, templaterules.Rule{}); err == nil {
		t.Fatal("an unresolved answer also supplied a project")
	}
}

func TestNativeDirectorSkillSpecNamesSupportedExits(t *testing.T) {
	for _, exit := range []string{"hard_cut", "same_scene", "end_of_clip", "dissolve"} {
		if !strings.Contains(nativeDirectorYAMLSkill, exit) {
			t.Fatalf("live YAML author Skill fails to describe %s", exit)
		}
	}
	if !strings.Contains(nativeDirectorYAMLSkill, "project_yaml") || !strings.Contains(nativeDirectorYAMLSkill, "blocked") {
		t.Fatal("the embedded live Skill must tell the author how to hand off YAML or stop")
	}
}
