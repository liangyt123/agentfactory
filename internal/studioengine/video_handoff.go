package studioengine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// AutomatedCaptionEvidenceSchema records objective source and ASR reconciliation, not a listening approval.
const AutomatedCaptionEvidenceSchema = "agentfactory.caption-automation/v1"
const OriginalCaptionProjectionSchema = "agentfactory.original-caption-projection/v1"

// FixedVideoHandoff verifies existing StepHarbor outputs, not a second
// scheduler or a caller-supplied list of green statuses. It is shared by the
// production copy gate, Studio delivery gate and candidate validator.
func VerifyFixedVideoHandoff(ctx context.Context, store artifact.Store, steps map[string]artifact.Ref, sourceSHA string, rule, roughReview artifact.Ref, frozen ...FrozenProof) error {
	if !hashPattern.MatchString(sourceSHA) {
		return handoffError("source")
	}
	var selected struct {
		Profile artifact.Ref           `json:"template_profile"`
		Pin     string                 `json:"frozen_release_sha256"`
		Rule    templaterules.Resolved `json:"template_rule"`
	}
	if !readHandoff(ctx, store, rule, &selected) || selected.Rule.Verify() != nil || selected.Profile.Validate() != nil {
		return handoffError("template rule")
	}
	if len(frozen) == 1 {
		fp := frozen[0]
		if !hashPattern.MatchString(fp.Pin) || !hashPattern.MatchString(fp.ProfileSHA) || selected.Pin != fp.Pin || selected.Profile.SHA256 != fp.ProfileSHA {
			return handoffError("trusted frozen projection")
		}
		if _, err := verifiedBlob(ctx, store, selected.Profile); err != nil {
			return handoffError("missing frozen projection")
		}
	} else if len(frozen) != 0 || selected.Pin != "" || selected.Profile.SHA256 != selected.Rule.Evidence.SHA256 || selected.Profile.Size != selected.Rule.Evidence.Size || selected.Profile.MediaType != selected.Rule.Evidence.MediaType {
		return handoffError("template rule")
	}
	media, err := stepHandoff(ctx, store, steps, "roughcut", "media")
	if err != nil {
		return err
	}
	speech, err := stepHandoff(ctx, store, steps, "reasr", "transcript")
	if err != nil {
		return err
	}
	var rough struct {
		Schema string       `json:"schema_version"`
		Media  artifact.Ref `json:"media"`
		Speech artifact.Ref `json:"transcript"`
		Passed bool         `json:"passed"`
	}
	if !readHandoff(ctx, store, roughReview, &rough) || rough.Schema != "agentfactory.roughcut-composition-verification/v1" ||
		!rough.Passed || rough.Media != media || rough.Speech != speech {
		return handoffError("roughcut and speech")
	}
	var m struct {
		Schema string       `json:"schema_version"`
		Export artifact.Ref `json:"export"`
		SHA    string       `json:"video_sha256"`
	}
	var cut struct {
		Plan     artifact.Ref `json:"plan"`
		Approval artifact.Ref `json:"approval"`
		Receipt  struct {
			SHA string `json:"video_sha256"`
		} `json:"receipt"`
	}
	var original struct {
		Transcript artifact.Ref `json:"transcript"`
		Source     struct {
			SHA string `json:"sha256"`
		} `json:"source"`
	}
	var recognized struct {
		Provider  string `json:"provider"`
		SourceSHA string `json:"source_sha256"`
	}
	if !readHandoff(ctx, store, media, &m) || m.Schema != "agentfactory.rendered-media/v1" || !hashPattern.MatchString(m.SHA) ||
		!readHandoff(ctx, store, m.Export, &cut) || cut.Receipt.SHA != m.SHA ||
		!readHandoff(ctx, store, cut.Plan, &original) || original.Source.SHA != sourceSHA ||
		!readHandoff(ctx, store, speech, &recognized) || recognized.SourceSHA != m.SHA {
		return handoffError("original source and roughcut identity")
	}

	captions, err := planHandoff(ctx, store, steps, "captions", "caption_plan")
	if err != nil {
		return err
	}
	var proof struct {
		Schema     string       `json:"schema"`
		Source     string       `json:"source_sha256"`
		Speech     artifact.Ref `json:"transcript"`
		Base       string       `json:"base_plan_sha256"`
		Projection *struct {
			Media    artifact.Ref `json:"media"`
			Plan     artifact.Ref `json:"plan"`
			Approval artifact.Ref `json:"approval"`
			Evidence artifact.Ref `json:"source_caption_evidence"`
		} `json:"original_projection"`
		Automation *struct {
			Hypotheses artifact.Ref `json:"aligned_asr_hypotheses"`
			Preflight  artifact.Ref `json:"text_preflight"`
			Resolution artifact.Ref `json:"focused_text_resolution"`
		} `json:"automation"`
		Verdicts []struct {
			Cue    int    `json:"cue"`
			After  string `json:"after"`
			Status string `json:"status"`
		} `json:"verdicts"`
	}
	if !sameHandoffMedia(captions, media, speech, m.SHA) ||
		!readHandoffPtr(ctx, store, captions.Caption, &proof) ||
		proof.Source != m.SHA ||
		proof.Speech != speech || !hashPattern.MatchString(proof.Base) ||
		len(proof.Verdicts) == 0 ||
		len(proof.Verdicts) != len(captions.Plan.Captions) {
		return handoffError("automatically verified captions")
	}
	switch proof.Schema {
	case AutomatedCaptionEvidenceSchema:
		if proof.Projection != nil || proof.Automation == nil || proof.Automation.Hypotheses.Validate() != nil ||
			proof.Automation.Preflight.Validate() != nil || proof.Automation.Resolution.Validate() != nil || recognized.Provider == "original_word_clock_projection" {
			return handoffError("re-recognition caption evidence")
		}
	case OriginalCaptionProjectionSchema:
		var originalReview struct {
			Schema   string       `json:"schema"`
			Original artifact.Ref `json:"original_asr"`
			Source   struct {
				SHA string `json:"sha256"`
			} `json:"original_source"`
		}
		p := proof.Projection
		if p == nil || proof.Automation != nil || p.Media != media || p.Plan != cut.Plan || p.Approval != cut.Approval ||
			recognized.Provider != "original_word_clock_projection" || !readHandoff(ctx, store, p.Evidence, &originalReview) ||
			originalReview.Schema != "agentfactory.original-caption-corrections/v2" || originalReview.Original != original.Transcript || originalReview.Source.SHA != sourceSHA {
			return handoffError("original word caption evidence")
		}
	default:
		return handoffError("unknown caption evidence")
	}
	for i, verdict := range proof.Verdicts {
		if verdict.Cue != i || (verdict.Status != "retain" && verdict.Status != "correct") || verdict.After != captions.Plan.Captions[i].Text {
			return handoffError("automatically verified caption wording")
		}
	}
	paragraph, err := planHandoff(ctx, store, steps, "paragraph", "paragraph_plan")
	if err != nil {
		return err
	}
	var editorial struct {
		Schema string `json:"schema"`
		Source string `json:"source_sha256"`
		Rule   string `json:"resolved_rule_sha256"`
		Clock  string `json:"caption_clock_sha256"`
		Beats  []struct {
			Visual     string `json:"visual"`
			RevealCues []int  `json:"reveal_cues"`
			ImageSlots []struct {
				Cue int `json:"cue"`
			} `json:"image_slots"`
		} `json:"beats"`
	}
	if !sameHandoffMedia(paragraph, media, speech, m.SHA) || !sameRef(paragraph.Caption, captions.Caption) ||
		!hasRef(paragraph.Rule, rule) || !readHandoffPtr(ctx, store, paragraph.Paragraph, &editorial) ||
		editorial.Schema != "agentfactory.paragraph-visual-plan/v2" || editorial.Source != m.SHA ||
		editorial.Rule != selected.Rule.Digest || editorial.Clock != handoffJSONDigest(paragraph.Plan.Captions) || len(editorial.Beats) == 0 || !sameJSON(captions.Plan.Captions, paragraph.Plan.Captions) {
		return handoffError("paragraph story and approved caption clock")
	}
	editing, err := planHandoff(ctx, store, steps, "editing", "editing_plan")
	if err != nil {
		return err
	}
	if !sameHandoffMedia(editing, media, speech, m.SHA) || !sameRef(editing.Caption, captions.Caption) ||
		!sameRef(editing.Paragraph, paragraph.Paragraph) || !hasRef(editing.Rule, rule) ||
		!sameJSON(paragraph.Plan.Captions, editing.Plan.Captions) {
		return handoffError("storyboard and narrative binding")
	}
	var requiredCues []int
	for _, b := range editorial.Beats {
		switch b.Visual {
		case "required_images":
			if len(b.ImageSlots) == 0 || len(b.RevealCues) != 0 {
				return handoffError("declared image slots")
			}
			for _, slot := range b.ImageSlots {
				requiredCues = append(requiredCues, slot.Cue)
			}
		case "required_progression":
			if len(b.RevealCues) < 2 || len(b.ImageSlots) != 0 {
				return handoffError("declared progressive reveals")
			}
			requiredCues = append(requiredCues, b.RevealCues...)
		case "presenter":
			if len(b.ImageSlots)+len(b.RevealCues) != 0 {
				return handoffError("declared presenter-only passage")
			}
		default:
			return handoffError("declared visual treatment")
		}
	}
	if len(requiredCues) != len(editing.Plan.PrivateImageRanges) || (len(requiredCues) != 0 && editing.Assets == nil) {
		return handoffError("all required approved assets")
	}
	lastCue := -1
	for i, cue := range requiredCues {
		if cue <= lastCue || cue >= len(editing.Plan.Captions) {
			return handoffError("required asset order")
		}
		lastCue = cue
		clock := editing.Plan.Captions[cue]
		if start := editing.Plan.PrivateImageRanges[i].Start; start < clock.StartFrame || start >= clock.EndFrame {
			return handoffError("required asset reveal timing")
		}
	}
	if editing.Assets != nil {
		if _, err := verifiedBlobUpTo(ctx, store, *editing.Assets, 32<<20); err != nil {
			return handoffError("approved asset receipt")
		}
	}
	var scene struct {
		Reference artifact.Ref             `json:"reference"`
		Program   videoingest.SceneProgram `json:"program"`
	}
	if editing.Plan.SceneProgram == nil || editing.Plan.Validate() != nil ||
		!readHandoffPtr(ctx, store, editing.Scene, &scene) || scene.Reference != selected.Profile ||
		!sameJSON(scene.Program, editing.Plan.SceneProgram) {
		return handoffError("compiled scene receipt")
	}

	plan, err := stepHandoff(ctx, store, steps, "editing", "editing_plan")
	if err != nil {
		return err
	}
	render, err := stepHandoff(ctx, store, steps, "render", "render")
	if err != nil {
		return err
	}
	var rendered struct {
		Plan    artifact.Ref `json:"plan"`
		Binding struct {
			Source string        `json:"source_sha256"`
			Scene  *artifact.Ref `json:"scene_evidence"`
			Assets *artifact.Ref `json:"asset_evidence"`
			Rule   string        `json:"registered_rule_sha256"`
		} `json:"input_binding"`
	}
	if !readHandoff(ctx, store, render, &rendered) || rendered.Plan != plan ||
		rendered.Binding.Source != m.SHA || rendered.Binding.Rule != selected.Rule.Digest ||
		!sameRef(rendered.Binding.Scene, editing.Scene) || !sameRef(rendered.Binding.Assets, editing.Assets) {
		return handoffError("render inputs and scene identity")
	}
	return nil
}

type stageEditingHandoff struct {
	Schema    string                  `json:"schema_version"`
	Media     *artifact.Ref           `json:"media"`
	Speech    artifact.Ref            `json:"transcript"`
	Caption   *artifact.Ref           `json:"caption_evidence"`
	TextOnly  *artifact.Ref           `json:"caption_text_evidence"`
	Paragraph *artifact.Ref           `json:"paragraph_visual_plan"`
	Rule      *artifact.Ref           `json:"template_rule"`
	Scene     *artifact.Ref           `json:"scene_evidence"`
	Assets    *artifact.Ref           `json:"asset_evidence"`
	Plan      videoingest.EditingPlan `json:"plan"`
}

func planHandoff(ctx context.Context, store artifact.Store, steps map[string]artifact.Ref, stage, field string) (stageEditingHandoff, error) {
	var h stageEditingHandoff
	ref, err := stepHandoff(ctx, store, steps, stage, field)
	if err != nil {
		return h, err
	}
	if !readHandoff(ctx, store, ref, &h) || h.Schema != "agentfactory.hyperframes-plan/v1" || h.TextOnly != nil {
		return h, handoffError(stage)
	}
	return h, nil
}

func stepHandoff(ctx context.Context, store artifact.Store, steps map[string]artifact.Ref, stage, field string) (artifact.Ref, error) {
	var outputs map[string]artifact.Ref
	if !readHandoff(ctx, store, steps[stage], &outputs) || outputs[field].Validate() != nil {
		return artifact.Ref{}, handoffError(stage)
	}
	return outputs[field], nil
}

func readHandoff(ctx context.Context, store artifact.Store, ref artifact.Ref, output any) bool {
	raw, err := verifiedBlobUpTo(ctx, store, ref, 32<<20)
	return err == nil && json.Unmarshal(raw, output) == nil
}

func readHandoffPtr(ctx context.Context, store artifact.Store, ref *artifact.Ref, output any) bool {
	return ref != nil && readHandoff(ctx, store, *ref, output)
}

func sameHandoffMedia(h stageEditingHandoff, media, speech artifact.Ref, source string) bool {
	return hasRef(h.Media, media) && h.Speech == speech && h.Plan.SourceSHA256 == source
}

func hasRef(a *artifact.Ref, b artifact.Ref) bool { return a != nil && *a == b }

func sameRef(a, b *artifact.Ref) bool {
	return a == nil && b == nil || a != nil && hasRef(b, *a)
}

func sameJSON(a, b any) bool {
	x, xErr := json.Marshal(a)
	y, yErr := json.Marshal(b)
	return xErr == nil && yErr == nil && string(x) == string(y)
}

func handoffError(stage string) error {
	return fmt.Errorf("missing, skipped or mismatched %s hook evidence", stage)
}

func handoffJSONDigest(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type deliveryVerdict struct {
	Story       artifact.Ref `json:"story_playback"`
	StoryStatus string       `json:"story_playback_status"`
	Scene       *int         `json:"scene"`
	Samples     []string     `json:"sample_sha256"`
	Composition string       `json:"composition"`
	Relevance   string       `json:"relevance"`
	Legibility  string       `json:"legibility"`
	Style       string       `json:"style"`
	Motion      string       `json:"motion"`
	Sound       string       `json:"sound"`
	Continuity  string       `json:"continuity"`
}

func verifiedDeliveryVerdicts(scenes []deliveryVerdict, expected int) bool {
	if expected <= 0 || len(scenes) != expected {
		return false
	}
	seen := make(map[int]bool, expected)
	for _, v := range scenes {
		if v.Scene == nil || *v.Scene < 0 || *v.Scene >= expected || seen[*v.Scene] || len(v.Samples) == 0 {
			return false
		}
		for _, hash := range v.Samples {
			if !hashPattern.MatchString(hash) {
				return false
			}
		}
		for _, verdict := range []string{v.Composition, v.Relevance, v.Legibility, v.Style, v.Motion, v.Sound, v.Continuity} {
			if verdict != "pass" {
				return false
			}
		}
		seen[*v.Scene] = true
	}
	return true
}
