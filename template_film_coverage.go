package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const (
	filmCoverageSchema = "agentfactory.film-coverage/v2"
	filmCoverageMedia  = "application/yaml"
	filmCoverageLimit  = 32 << 10
)

//go:embed .agents/skills/agentfactory-video-planning/references/whole-film-coverage.md
var filmCoverageSkill string

type filmCoverageItem struct {
	Cue     int    `json:"cue"`
	Anchor  string `json:"spoken_anchor"`
	Channel string `json:"channel"`
	Need    string `json:"need"`
}

// An omitted index is not cue zero. The strict YAML parser uses these same
// JSON field tags only to decode its validated YAML node mapping into Go.
func (x *filmCoverageItem) UnmarshalJSON(raw []byte) error {
	type fields filmCoverageItem
	v := struct {
		*fields
		Cue *int `json:"cue"`
	}{fields: (*fields)(x)}
	if err := decodeDecision(raw, &v); err != nil {
		return err
	}
	if v.Cue == nil {
		return errors.New("whole-film coverage item requires an explicit cue")
	}
	x.Cue = *v.Cue
	return nil
}

type filmCoverageInventory struct {
	Schema     string             `json:"schema"`
	SourceSHA  string             `json:"source_sha256"`
	CaptionSHA string             `json:"caption_clock_sha256"`
	Caption    artifact.Ref       `json:"caption_approval"`
	Speech     artifact.Ref       `json:"speech"`
	Items      []filmCoverageItem `json:"must_cover,omitempty"`
	CueIntents []cueVisualIntent  `json:"cue_intents,omitempty"`
}

func coverageID(i int) string { return fmt.Sprintf("cover-%03d", i+1) }

func validateFilmCoverageItems(items []filmCoverageItem, cues []videoingest.EditingCaption) error {
	if len(items) == 0 || len(items) > 96 {
		return errors.New("whole-film coverage needs 1–96 independent must-cover items")
	}
	prev := -1
	seen := map[string]bool{}
	for i, x := range items {
		if x.Cue < 0 || x.Cue >= len(cues) || x.Cue < prev ||
			!exactBriefAnchor(cues[x.Cue].Text, x.Anchor) || !editorialReason(x.Need, 140) {
			return fmt.Errorf("whole-film %s: invalid or ungrounded exact spoken anchor at cue %d", coverageID(i), x.Cue)
		}
		switch x.Channel {
		case "caption", "evidence", "diagram", licensedPhoto:
		default:
			return fmt.Errorf("whole-film %s at cue %d: unsupported realization channel", coverageID(i), x.Cue)
		}
		key := fmt.Sprintf("%d\x00%s", x.Cue, x.Anchor)
		if seen[key] {
			return fmt.Errorf("whole-film %s at cue %d: duplicate evidence anchor", coverageID(i), x.Cue)
		}
		seen[key], prev = true, x.Cue
	}
	return nil
}

func decodeFilmCoverageYAML(raw []byte) (filmCoverageInventory, error) {
	var inv filmCoverageInventory
	if json.Valid(raw) {
		return inv, errors.New("whole-film inventory must be authored as YAML, not JSON")
	}
	if err := strictyaml.Decode(raw, filmCoverageLimit, &inv); err != nil {
		return inv, fmt.Errorf("whole-film inventory YAML: %w", err)
	}
	if inv.Schema != filmCoverageSchema || !canonicalEditorialHash(inv.SourceSHA) ||
		!canonicalEditorialHash(inv.CaptionSHA) || inv.Caption.Validate() != nil || inv.Speech.Validate() != nil ||
		len(inv.Items) == 0 || len(inv.Items) > 96 {
		return inv, errors.New("whole-film YAML needs its version, locked source and caption identities, and 1–96 must-cover items")
	}
	return inv, nil
}

func validateFilmCoverageYAML(raw []byte, header filmCoverageInventory, cues []videoingest.EditingCaption) (filmCoverageInventory, error) {
	inv, err := decodeFilmCoverageYAML(raw)
	if err != nil {
		return inv, err
	}
	got := inv
	got.Items, got.CueIntents = nil, nil
	if !sameRecipeJSON(got, header) {
		return inv, errors.New("whole-film inventory differs from the approved source, speech or caption clock")
	}
	if err := validateFilmCoverageItems(inv.Items, cues); err != nil {
		return inv, err
	}
	if len(inv.CueIntents) > 0 {
		return inv, validateCueOutline(inv, cues)
	}
	return inv, nil
}

func filmCoverageHeader(record hfPlanRecord) (filmCoverageInventory, error) {
	if record.CaptionEvidence == nil || record.CaptionTextEvidence != nil || len(record.Plan.Captions) == 0 {
		return filmCoverageInventory{}, errors.New("whole-film coverage requires the complete approved caption clock")
	}
	sha, err := captionClockSHA(record.Plan.Captions)
	if err != nil {
		return filmCoverageInventory{}, err
	}
	return filmCoverageInventory{filmCoverageSchema, record.Plan.SourceSHA256, sha, *record.CaptionEvidence, record.Transcript, nil, nil}, nil
}

type filmCoverageAnswer struct {
	YAML string `json:"inventory_yaml"`
}

func planFilmCoverage(ctx context.Context, store artifact.Store, record hfPlanRecord, provider *decisionProvider, output string, native ...ruleEvidence) (artifact.Ref, error) {
	var empty artifact.Ref
	if record.ParagraphEvidence != nil || record.SceneEvidence != nil {
		return empty, errors.New("whole-film coverage must be locked before directing")
	}
	header, err := filmCoverageHeader(record)
	if err != nil {
		return empty, err
	}
	// The host supplies identity fields only. The Skill authors the YAML
	// inventory entries directly; there is no editorial JSON intermediate.
	scaffold, err := strictyaml.Encode(header)
	if err != nil {
		return empty, err
	}
	input := map[string]any{"exact_yaml_header": string(scaffold), "approved_cues_zero_indexed": record.Plan.Captions}
	if len(native) > 0 {
		input["template_editorial_rule"] = native[0].Selection.Rule
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > decisionLimit/2 {
		return empty, errors.New("whole-film approved captions exceed bounded planning context")
	}
	answer, err := decideJSON(ctx, provider, "film-coverage-planning", filmCoverageSkill+"\nINPUT:\n"+string(raw), func(r filmCoverageAnswer) error {
		inv, err := validateFilmCoverageYAML([]byte(r.YAML), header, record.Plan.Captions)
		if err == nil && len(native) > 0 {
			err = validateCueOutline(inv, record.Plan.Captions)
		}
		return err
	}, decisionSpecification{
		Schema: "agentfactory.decision-spec/v1", OutputKind: "whole_film_coverage_yaml",
		RequiredInputFields: []string{"exact_yaml_header", "approved_cues_zero_indexed"},
		Constraints:         map[string]any{"authoring_format": "yaml", "max_body_bytes": filmCoverageLimit, "host_header_immutable": true},
	})
	if err != nil {
		return empty, fmt.Errorf("whole-film Planning Skill: %w", err)
	}
	body := []byte(answer.YAML)
	ref, err := store.Put(ctx, bytes.NewReader(body), filmCoverageMedia)
	if err != nil {
		return empty, err
	}
	if output != "" {
		if err := os.WriteFile(filepath.Join(output, "film-coverage-inventory.yaml"), body, 0600); err != nil {
			return empty, err
		}
		if err := writeLocalVideoJSON(filepath.Join(output, "film-coverage-ref.json"), ref); err != nil {
			return empty, err
		}
	}
	return ref, nil
}

func readFilmCoverageArtifact(ctx context.Context, store artifact.Store, ref artifact.Ref) (filmCoverageInventory, error) {
	var inv filmCoverageInventory
	if ref.MediaType != filmCoverageMedia {
		return inv, errors.New("whole-film coverage requires an immutable YAML reference; legacy JSON is not accepted")
	}
	b, err := readProductionBlob(ctx, store, ref, filmCoverageLimit)
	if err != nil || digest(b) != ref.SHA256 {
		return inv, errors.New("whole-film coverage inventory bytes differ from the immutable pin")
	}
	return decodeFilmCoverageYAML(b)
}

func readFilmCoverage(ctx context.Context, store artifact.Store, record hfPlanRecord) (filmCoverageInventory, error) {
	var inv filmCoverageInventory
	if record.CoverageInventory == nil {
		return inv, errors.New("missing independently locked whole-film coverage inventory")
	}
	header, err := filmCoverageHeader(record)
	if err != nil {
		return inv, err
	}
	inv, err = readFilmCoverageArtifact(ctx, store, *record.CoverageInventory)
	if err != nil {
		return inv, err
	}
	got := inv
	got.Items, got.CueIntents = nil, nil
	if !sameRecipeJSON(got, header) {
		return inv, errors.New("whole-film coverage inventory differs from the approved source, speech or caption clock")
	}
	if err := validateFilmCoverageItems(inv.Items, record.Plan.Captions); err != nil {
		return inv, err
	}
	if len(inv.CueIntents) > 0 {
		return inv, validateCueOutline(inv, record.Plan.Captions)
	}
	return inv, nil
}

func bindFilmCoverageParagraph(p paragraphVisualPlan, inv filmCoverageInventory) ([]audienceMoment, error) {
	if err := bindCueActions(p, inv); err != nil {
		return nil, err
	}
	index := make(map[string]int, len(inv.Items))
	for i := range inv.Items {
		index[coverageID(i)] = i
	}
	out, seen := make([]audienceMoment, len(inv.Items)), make([]bool, len(inv.Items))
	for _, beat := range p.Beats {
		if beat.Audience == nil {
			continue
		}
		for _, m := range beat.Audience.Moments {
			for _, id := range m.CoverageIDs {
				i, ok := index[id]
				if !ok || seen[i] {
					return nil, fmt.Errorf("whole-film coverage: unexpected or repeated storyboard binding %q", id)
				}
				item := inv.Items[i]
				if m.Cue != item.Cue || !strings.Contains(m.Anchor, item.Anchor) ||
					item.Channel != "caption" && m.Treatment != item.Channel {
					return nil, fmt.Errorf("whole-film coverage %s at cue %d (%q): wrong anchor or missing %s treatment", id, item.Cue, item.Anchor, item.Channel)
				}
				seen[i], out[i] = true, m
			}
		}
	}
	for i, ok := range seen {
		if !ok {
			x := inv.Items[i]
			return nil, fmt.Errorf("whole-film coverage missing %s at cue %d (%q): %s [%s]", coverageID(i), x.Cue, x.Anchor, x.Need, x.Channel)
		}
	}
	return out, nil
}

func verifyParagraphCoverage(ctx context.Context, store artifact.Store, record hfPlanRecord, p paragraphVisualPlan) (filmCoverageInventory, []audienceMoment, error) {
	var empty filmCoverageInventory
	if p.CoverageInventory == nil || record.CoverageInventory == nil || *p.CoverageInventory != *record.CoverageInventory {
		return empty, nil, errors.New("director YAML cannot replace or omit the upstream whole-film inventory")
	}
	inv, err := readFilmCoverage(ctx, store, record)
	if err != nil {
		return inv, nil, err
	}
	moments, err := bindFilmCoverageParagraph(p, inv)
	return inv, moments, err
}

type filmCoverageRealization struct {
	ID         string `json:"id"`
	Cue        int    `json:"cue"`
	Channel    string `json:"channel"`
	FirstScene int    `json:"first_scene"`
	LastScene  int    `json:"last_scene"`
	Start      int64  `json:"start_frame"`
	End        int64  `json:"end_frame_exclusive"`
	AssetSHA   string `json:"asset_sha256,omitempty"`
	Surface    string `json:"visible_surface,omitempty"`
}

func realizeFilmCoverage(ctx context.Context, store artifact.Store, record hfPlanRecord, p *paragraphVisualPlan, program videoingest.SceneProgram) ([]filmCoverageRealization, error) {
	if (p == nil || p.Project == nil) && record.CoverageInventory == nil {
		return nil, nil
	}
	if p == nil {
		return nil, errors.New("storyboard lost the coverage-bound director project")
	}
	inv, moments, err := verifyParagraphCoverage(ctx, store, record, *p)
	if err != nil {
		return nil, err
	}
	out, err := bindFilmCoverageScenes(inv, moments, record.Plan, program)
	if err != nil {
		return nil, err
	}
	if len(p.CueActions) > 0 || record.DirectorPolicy == audienceSkillStoryboardPolicy {
		if err := checkStoryBeatSurfaces(*p, record.Plan, program, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func bindFilmCoverageScenes(inv filmCoverageInventory, moments []audienceMoment, plan videoingest.EditingPlan, program videoingest.SceneProgram) ([]filmCoverageRealization, error) {
	out := make([]filmCoverageRealization, 0, len(inv.Items))
	for i, x := range inv.Items {
		r := filmCoverageRealization{ID: coverageID(i), Cue: x.Cue, Channel: x.Channel, FirstScene: -1, LastScene: -1}
		fail := func() error {
			return fmt.Errorf("storyboard missing %s at cue %d (%q): must realize %s", r.ID, r.Cue, x.Anchor, x.Channel)
		}
		if x.Cue < 0 || x.Cue >= len(plan.Captions) || !exactBriefAnchor(plan.Captions[x.Cue].Text, x.Anchor) {
			return nil, fail()
		}
		cue := plan.Captions[x.Cue]
		r.Start, r.End = cue.StartFrame, cue.EndFrame
		asset := 0
		if x.Channel != "caption" {
			m := moments[i]
			if m.ProjectProof == nil || m.ProjectProof.Window == nil {
				return nil, fail()
			}
			w := m.ProjectProof.Window
			if w.Ready == nil || w.Until == nil {
				return nil, fail()
			}
			r.Start, r.End = *w.Ready, *w.Until
			for _, v := range plan.PrivateImageRanges {
				if v.Start <= r.Start && r.End <= v.End && v.Asset > 0 && v.Asset <= len(plan.Assets) {
					a := plan.Assets[v.Asset-1]
					if (x.Channel == "diagram" && a.Synthetic && v.Photo == nil) || (x.Channel == "evidence" && !a.Synthetic && v.EvidenceScene != nil && v.Photo == nil) || (x.Channel == licensedPhoto && !a.Synthetic && v.Photo != nil && v.EvidenceScene == nil) {
						asset, r.AssetSHA = v.Asset, a.SHA
						break
					}
				}
			}
			if asset == 0 {
				return nil, fail()
			}
		}
		if r.End <= r.Start {
			return nil, fail()
		}
		at := r.Start
		for j, scene := range program.Scenes {
			if scene.EndFrame <= at {
				continue
			}
			if scene.StartFrame > at {
				break
			}
			if asset != 0 {
				shown := false
				for _, layer := range scene.Layers {
					shown = shown || layer.Asset == asset && layer.Kind == "image" && layer.Box.W > 0 && layer.Box.H > 0
				}
				if plan.IsTableAsset(asset) {
					// The image layer is a proof reservation, not what actually
					// appears on screen. Use the same temporal states as HTML.
					shown = false
					states, err := plan.TableStates()
					if err != nil {
						return nil, err
					}
					for _, st := range states {
						if st.Asset == asset && st.Start <= at && st.End >= min(r.End, scene.EndFrame) {
							shown = true
							r.Surface = "native_table"
							break
						}
					}
				}
				if !shown {
					return nil, fail()
				}
			}
			if r.FirstScene < 0 {
				r.FirstScene = j
			}
			r.LastScene, at = j, scene.EndFrame
			if at >= r.End {
				break
			}
		}
		if r.FirstScene < 0 || at < r.End {
			return nil, fail()
		}
		out = append(out, r)
	}
	return out, nil
}

// Nonvisual narration may intentionally keep a clean presenter or a relevant
// display. In contrast, source/evidence beats must have the specified
// semantic material on the compiled timeline, not arbitrary motion in its
// place. This is a structural check; the playback review judges quality.
func checkStoryBeatSurfaces(p paragraphVisualPlan, plan videoingest.EditingPlan, program videoingest.SceneProgram, observed []filmCoverageRealization) error {
	if len(p.CueActions) != len(plan.Captions) || len(p.CueActions) == 0 || len(program.Scenes) == 0 {
		return errors.New("full-story check needs every locked cue and compiled scene")
	}
	established := make(map[int]string)
	for _, b := range observed {
		if b.AssetSHA != "" {
			established[b.Cue] = b.Channel
		}
	}
	for i, a := range p.CueActions {
		if a.Cue == nil || *a.Cue != i {
			return fmt.Errorf("story beat %d lost cue identity", i)
		}
		if a.Material != "" {
			if established[i] != a.Material {
				return fmt.Errorf("story beat %d lacks its playable %s; decorative movement is not evidence", i, a.Material)
			}
			continue
		}
		q := plan.Captions[i]
		for _, scene := range program.Scenes {
			if q.EndFrame <= scene.StartFrame || q.StartFrame >= scene.EndFrame {
				continue
			}
			// Check purely added layers at the opening of this beat. Carried
			// material or established presenter treatment is still legitimate.
			if scene.StartFrame < q.StartFrame || len(scene.Layers) == 0 {
				continue
			}
			sem := false
			for _, l := range scene.Layers {
				if l.Kind == "image" || l.Kind == "graphic" || l.Kind == "infographic" || l.Text != "" {
					sem = true
					break
				}
			}
			if !sem {
				return fmt.Errorf("story beat %d adds an ungrounded decorative-only layer; use the intentional hold or explain the beat", i)
			}
		}
	}
	return nil
}
