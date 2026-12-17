package templaterules

// WorkflowSkillSchema versions a source-independent projection consumed as
// data. It grants no tools, schedules no tasks and does not name executable code.
const WorkflowSkillSchema = "agentfactory.video-template-workflow/v1"

type WorkflowSkill struct {
	Schema     string          `json:"schema"`
	Template   string          `json:"template"`
	RuleSHA256 string          `json:"rule_sha256"`
	Steps      []string        `json:"steps"`
	Routes     []WorkflowRoute `json:"routes"`
	Opening    []NarrativeStep `json:"opening_roles,omitempty"`
	Quality    []string        `json:"required_quality_checks,omitempty"`
	Unknown    []string        `json:"unverified_dimensions,omitempty"`
}

type WorkflowRoute struct {
	Role        string   `json:"when_role_is_supported_by_target"`
	Structure   string   `json:"composition"`
	Progression string   `json:"progression"`
	Use         []string `json:"use_skills"`
	OnMissing   string   `json:"if_required_visual_is_missing,omitempty"`
}

// CompileWorkflowSkill does not paraphrase inspection notes or call a model.
// Only verified, closed vocabulary rule mechanisms choose workflow branches.
func CompileWorkflowSkill(v Resolved) (WorkflowSkill, error) {
	if err := v.Verify(); err != nil {
		return WorkflowSkill{}, err
	}
	const (
		story      = "agentfactory-video-story"
		planning   = "agentfactory-video-planning"
		rhythm     = "agentfactory-video-rhythm"
		assets     = "agentfactory-video-assets"
		storyboard = "agentfactory-video-storyboard"
		forecast   = "agentfactory-video-forecast"
	)
	s := WorkflowSkill{
		Schema: WorkflowSkillSchema, Template: v.Name + "@" + v.Version.Version, RuleSHA256: v.Digest,
		Steps:   []string{story, planning, rhythm, storyboard, forecast},
		Quality: append([]string(nil), v.Rule.QualityChecks...),
		Unknown: append([]string(nil), v.Rule.Unknown...),
	}
	needsAssets := false
	for _, m := range v.Rule.Mechanisms {
		route := WorkflowRoute{Role: m.Role, Structure: m.Structure, Progression: m.Progression, Use: []string{storyboard}}
		switch m.Structure {
		case "presenter-with-graphic", "full-graphic", "montage":
			needsAssets = true
			route.Use = []string{assets, storyboard}
			route.OnMissing = "block_selected_visual_and_source"
		}
		s.Routes = append(s.Routes, route)
	}
	if needsAssets {
		s.Steps = []string{story, planning, rhythm, assets, storyboard, forecast}
	}
	if n := v.Rule.Narrative; n != nil && n.Policy == NarrativeFusedOpening {
		s.Opening = append([]NarrativeStep(nil), n.Steps...)
	}
	return s, nil
}
