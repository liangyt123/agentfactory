package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

func projectTemplateRule(sel templaterules.Selection, ref artifact.Ref, p templateReference) (templaterules.Version, error) {
	// These are conservative affordances from reviewed structural applicability.
	// Never copy the findings' free-text observations, reference titles or scripts.
	scopes := map[string]bool{}
	if p.Visual == nil {
		return templaterules.Version{}, errors.New("template rule requires reviewed visual findings")
	}
	for _, f := range p.Visual.Findings {
		if f.Status != "reviewed" {
			continue
		}
		for _, s := range f.Applicability {
			scopes[s] = true
		}
	}
	var mechanisms []templaterules.Mechanism
	if scopes["presenter-led"] {
		mechanisms = append(mechanisms, templaterules.Mechanism{Role: "establish", Structure: "presenter", Progression: "clean-cut"}, templaterules.Mechanism{Role: "recap", Structure: "presenter", Progression: "clean-cut"})
	}
	if scopes["presenter-with-graphics"] {
		mechanisms = append(mechanisms, templaterules.Mechanism{Role: "explain", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"}, templaterules.Mechanism{Role: "compare", Structure: "presenter-with-graphic", Progression: "reveal-when-supported"})
	}
	if scopes["full-screen-graphic"] {
		mechanisms = append(mechanisms, templaterules.Mechanism{Role: "explain", Structure: "full-graphic", Progression: "reveal-when-supported"})
	}
	if len(mechanisms) == 0 {
		return templaterules.Version{}, errors.New("no reviewed, transferable visual structures")
	}
	details, unknown := templateStructuralDetails(p.Visual.Findings)
	var cadence *templaterules.Cadence
	if len(p.ShotCadence) > 0 {
		frames := append([]int64(nil), p.ShotCadence...)
		sort.Slice(frames, func(i, j int) bool { return frames[i] < frames[j] })
		q := func(percent int) int64 { return frames[(len(frames)-1)*percent/100] }
		cadence = &templaterules.Cadence{Samples: len(frames), P25Frames: q(25), P75Frames: q(75), P90Frames: q(90)}
	}
	return templaterules.Version{Name: sel.Name, Version: sel.Version, TemplateSHA256: p.Rhythm.SourceSHA, Evidence: templaterules.Ref{SHA256: ref.SHA256, Size: ref.Size, MediaType: ref.MediaType},
		Rule: templaterules.Rule{Policy: templaterules.Policy, MedianShotFrames: max(int64(12), min(int64(240), p.ShotFrames)), Mechanisms: mechanisms, Cadence: cadence, Details: details, Unknown: unknown}}, nil
}

// Match only explicit non-negated structural observations, not proposed
// transfers. Nonmatching qualitative findings remain in the cited private
// profile; they do not become production constraints implicitly.
func templateStructuralDetails(findings []visualFinding) ([]templaterules.Detail, []string) {
	types := []struct {
		k, v    string
		phrases []string
	}{
		{"presenter-placement", "upper-left", []string{"presenter in upper left", "presenter at the upper-left", "人物在左上", "口播在左上", "左上角圆形"}},
		{"presenter-placement", "upper-right", []string{"presenter in upper right", "presenter at the upper-right", "人物在右上", "口播在右上", "右上角圆形"}},
		{"presenter-placement", "center", []string{"presenter centered", "centered presenter", "人物居中", "口播居中"}},
		{"presenter-placement", "full-frame", []string{"full-frame presenter", "真人全屏", "全屏口播"}},
		{"graphic-placement", "above-caption", []string{"graphic above the captions", "图表在字幕上方", "卡片在字幕上方"}},
		{"graphic-placement", "beside-presenter", []string{"graphic next to the presenter", "图在口播人物旁边", "图表位于人物旁边"}},
		{"graphic-placement", "full-frame", []string{"full-screen graphic", "全屏图表", "整屏图解"}},
		{"text-hierarchy", "headline-and-labels", []string{"headline and smaller labels", "大标题和小标签", "标题大于标签"}},
		{"text-hierarchy", "emphasize-key-value", []string{"large numerical value", "highlighted number", "大字号数字", "突出关键数字"}},
		{"continuity", "stable-graphic-anchor", []string{"same layout persists", "same graphic panel persists", "同一张图表保持", "保持同一张图", "布局保持不变"}},
		{"entry-exit", "progressive-reveal", []string{"appears one at a time", "sequential reveal", "逐项出现", "依次出现", "逐项高亮"}},
		{"transition", "direct-cut", []string{"direct cut", "hard cut", "直接切换", "硬切"}},
	}
	var out []templaterules.Detail
	known := map[string]bool{}
	for _, a := range types {
		ids := map[int]bool{}
		for _, f := range findings {
			text := strings.ToLower(f.Observation)
			if f.Status != "reviewed" || strings.Contains(text, "not ") || strings.Contains(text, "unclear") || strings.Contains(text, "没有") || strings.Contains(text, "不是") || strings.Contains(text, "不确定") {
				continue
			}
			for _, s := range a.phrases {
				if strings.Contains(text, s) {
					for _, i := range f.Samples {
						if i >= 0 && i < 18 {
							ids[i] = true
						}
					}
					break
				}
			}
		}
		samples := []int{}
		for i := 0; i < 18; i++ {
			if ids[i] {
				samples = append(samples, i)
			}
		}
		if len(samples) > 0 {
			out = append(out, templaterules.Detail{Attribute: a.k, Value: a.v, Stills: samples})
			known[a.k] = true
		}
	}
	var unknown []string
	for _, k := range []string{"presenter-placement", "graphic-placement", "text-hierarchy", "continuity", "entry-exit", "transition", "audio-style"} {
		if !known[k] {
			unknown = append(unknown, k)
		}
	}
	return out, unknown
}

type ruleEvidence struct {
	Profile   artifact.Ref           `json:"template_profile"`
	Selection templaterules.Resolved `json:"template_rule"`
}

func verifyRegisteredTemplate(ctx context.Context, store artifact.Store, selection templaterules.Resolved) (ruleEvidence, error) {
	var out ruleEvidence
	if err := selection.Verify(); err != nil {
		return out, err
	}
	ref := artifact.Ref{SHA256: selection.Evidence.SHA256, Size: selection.Evidence.Size, MediaType: selection.Evidence.MediaType}
	b, err := readProductionBlob(ctx, store, ref, maxArtifact)
	if err != nil || digest(b) != ref.SHA256 {
		return out, errors.New("registered reference profile absent or does not match its digest")
	}
	var p templateReference
	if err = json.Unmarshal(b, &p); err != nil {
		return out, err
	}
	if err = validateReusableTemplate(ctx, store, p, selection.TemplateSHA256); err != nil {
		return out, err
	}
	projected, err := projectTemplateRule(templaterules.Selection{Name: selection.Name, Version: selection.Version.Version}, ref, p)
	if err == nil && selection.Rule.Style != nil {
		projected.Rule.Style, err = projectTemplateStyle(p)
		if err == nil && selection.Rule.Style.Continuity != nil && selection.Rule.Style.Continuity.Origin == "editorial-override" {
			err = styleHandoffOverride(projected.Rule.Style)
		}
	}
	if err == nil && selection.Rule.Narrative != nil {
		if selection.Rule.Narrative.Policy == templaterules.NarrativeFusedOpening {
			projected.Rule.Narrative, err = buildFusedOpening(ctx, store, narrativeArtifact(selection.Rule.Narrative.Evidence), selection.TemplateSHA256)
		} else {
			projected.Rule.Narrative, err = buildNarrativeGroup(ctx, store, narrativeArtifact(selection.Rule.Narrative.Evidence), selection.TemplateSHA256)
		}
	}
	if err != nil || !sameRecipeJSON(projected, selection.Version) {
		return out, errors.New("registered rule differs from its verified typed projection")
	}
	return ruleEvidence{Profile: ref, Selection: selection}, nil
}

func runTemplateRules(command string, args []string) error {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	cas := fs.String("artifacts", "data/artifacts", "private CAS root")
	if command == "template-rule-analyze" {
		source := fs.String("template", "", "private reference video")
		out := fs.String("output", "", "new private template analysis directory")
		exe := fs.String("hf-executable", "", "absolute trusted HyperFrames executable")
		entry := fs.String("hf-entry", "", "absolute pinned HyperFrames entry")
		mcp := fs.String("decision-mcp", "", "optional trusted local decision bridge")
		wait := fs.Duration("decision-wait", 10*time.Minute, "bounded external response wait")
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		if fs.NArg() != 0 || *source == "" || *out == "" || !filepath.IsAbs(*exe) || !filepath.IsAbs(*entry) {
			return errors.New("template-rule-analyze requires reference, new output, and pinned absolute HyperFrames executable and entry")
		}
		p, err := newDecisionProvider("external", *wait)
		if err != nil {
			return err
		}
		root, err := filepath.Abs(*out)
		if err != nil {
			return err
		}
		if err = os.Mkdir(root, 0700); err != nil {
			return err
		}
		if err = p.bind(root); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		if *mcp != "" {
			closeBridge, err := connectDecisionBridge(ctx, *mcp, p)
			if err != nil {
				return err
			}
			defer closeBridge()
		}
		store, err := artifact.NewFilesystem(*cas, maxArtifact)
		if err != nil {
			return err
		}
		h := videoingest.HyperFrames{Executable: *exe, Entry: *entry}
		if err = h.CheckVersion(ctx); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Template rule stage: measuring original reference")
		profile, err := measureTemplateReference(ctx, h, *source)
		if err != nil {
			return err
		}
		sha := profile.Rhythm.SourceSHA
		if err = saveTemplateRuleAnalysisStage(ctx, store, root, "measured", sha, profile); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Template rule stage: collecting and reviewing original reference stills")
		profile.Visual, err = studyTemplateVisual(ctx, store, p, *source, sha)
		if err != nil {
			return err
		}
		if err = saveTemplateRuleAnalysisStage(ctx, store, root, "visual", sha, profile); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Template rule stage: collecting and reviewing ordered frames and synchronized audio")
		profile.Motion, err = studyTemplateMotion(ctx, store, p, *source, sha)
		if err != nil {
			return err
		}
		if err = saveTemplateRuleAnalysisStage(ctx, store, root, "motion", sha, profile); err != nil {
			return err
		}
		if err = validateReusableTemplate(ctx, store, profile, sha); err != nil {
			return err
		}
		if err = saveTemplateRuleAnalysisStage(ctx, store, root, "profile", sha, profile); err != nil {
			return err
		}
		fmt.Fprintln(os.Stdout, filepath.Join(root, videoResumeTemplateProfileFile))
		return nil
	}
	db := fs.String("template-rule-db", "", "independent application-level SQLite rules file")
	name := fs.String("template-rule", "", "explicit immutable name@version")
	ease := fs.Bool("ease-presenter-handoff", false, "explicit target editorial override (requires -style-package)")
	style := fs.Bool("style-package", false, "project executable style only from reviewed evidence; register as a new version")
	narrative := fs.String("narrative-evidence", "", "checked private opening manifest")
	fused := fs.String("narrative-fused", "", "private registration_ref JSON from template-opening-fuse")
	narrativeImages := fs.String("narrative-images", "", "optional directory of hash-named JPEG/PNG evidence for offline import")
	checkpoint := fs.String("analysis", "", "completed template-rule-analyze profile checkpoint")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *db == "" || *checkpoint == "" {
		return errors.New("template-rule-register requires database, name@version and completed analysis")
	}
	sel, err := templaterules.Parse(*name)
	if err != nil {
		return err
	}
	profileRef, err := readVideoTemplateCheckpoint(*checkpoint)
	if err != nil {
		return err
	}
	if profileRef.Stage != "profile" {
		return errors.New("cannot register an incomplete template analysis")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	ref := profileRef.Profile
	b, err := readProductionBlob(ctx, store, ref, maxArtifact)
	if err != nil || digest(b) != ref.SHA256 {
		return errors.New("analysis profile absent or does not match its digest")
	}
	var p templateReference
	if err = json.Unmarshal(b, &p); err != nil {
		return err
	}
	if err = validateReusableTemplate(ctx, store, p, profileRef.TemplateSHA); err != nil {
		return err
	}
	spec, err := projectTemplateRule(sel, ref, p)
	if err != nil {
		return err
	}
	if *ease && !*style {
		return errors.New("presenter handoff override requires -style-package")
	}
	if *style {
		spec.Rule.Style, err = projectTemplateStyle(p)
		if err == nil && *ease {
			err = styleHandoffOverride(spec.Rule.Style)
		}
		if err != nil {
			return err
		}
	}
	if *fused != "" {
		if *narrative != "" || *narrativeImages != "" {
			return errors.New("choose one of verified fused or legacy manually reviewed opening evidence")
		}
		var proof artifact.Ref
		if err = readNarrativeFile(*fused, 8<<10, &proof); err != nil {
			return err
		}
		spec.Rule.Narrative, err = buildFusedOpening(ctx, store, proof, profileRef.TemplateSHA)
		if err != nil {
			return err
		}
	}
	if *narrativeImages != "" && *narrative == "" {
		return errors.New("opening image import requires -narrative-evidence")
	}
	if *narrative != "" {
		spec.Rule.Narrative, err = registerNarrativeManifest(ctx, store, *narrative, *narrativeImages, profileRef.TemplateSHA)
		if err != nil {
			return err
		}
	}
	resolved, err := templaterules.Register(ctx, *db, spec)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(resolved)
}

func saveTemplateRuleAnalysisStage(ctx context.Context, store artifact.Store, root, stage, sha string, p templateReference) error {
	ref, err := saveJSON(ctx, store, p)
	if err != nil {
		return err
	}
	return writeVideoTemplateCheckpoint(root, stage, sha, ref)
}

const ruleSelectionField = "template_rule_selector"
const ruleResolutionField = "resolved_template_rule"

func resolveTemplateRuleProduction(ctx context.Context, store artifact.Store, path, selector string) (artifact.Ref, ruleEvidence, error) {
	var empty artifact.Ref
	inField := contractField(ruleSelectionField, "string")
	resultField := contractField(ruleResolutionField, "artifact-template-rule")
	g := recipeProposal{Inputs: []recipeField{inField}, Steps: []recipeStep{{
		ID: "resolve_template_rule", Owner: "plugin", Execution: "tool", CapabilityID: "resolve_template_rule", Inputs: []recipeField{inField}, Outputs: []recipeField{resultField},
		Bindings: []recipeBinding{{Input: ruleSelectionField, Source: "request", Output: ruleSelectionField}},
	}}}
	b, _ := json.Marshal(selector)
	handlers := applicationProductionCatalog(store, productionResources{TemplateRuleDB: path})
	out, _, err := executeBoundProduction(ctx, g, "video", productionValues{ruleSelectionField: b}, handlers)
	if err != nil {
		return empty, ruleEvidence{}, err
	}
	ref, err := capabilityRef(out["resolve_template_rule"], ruleResolutionField)
	if err != nil {
		return empty, ruleEvidence{}, err
	}
	v, err := readRuleResolution(ctx, store, ref)
	return ref, v, err
}

func readRuleResolution(ctx context.Context, store artifact.Store, ref artifact.Ref) (ruleEvidence, error) {
	b, err := readProductionBlob(ctx, store, ref, maxArtifact)
	if err != nil || digest(b) != ref.SHA256 {
		return ruleEvidence{}, errors.New("resolved rule artifact absent or corrupt")
	}
	var out ruleEvidence
	if err = json.Unmarshal(b, &out); err != nil {
		return out, err
	}
	if err = out.Selection.Verify(); err != nil {
		return out, err
	}
	e := out.Selection.Evidence
	if out.Profile.SHA256 != e.SHA256 || out.Profile.Size != e.Size || out.Profile.MediaType != e.MediaType {
		return out, errors.New("resolved rule profile binding differs")
	}
	return out, nil
}
