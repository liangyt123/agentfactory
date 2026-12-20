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
	"slices"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/internal/strictyaml"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

//go:embed .agents/skills/agentfactory-video-planning/references/author-project-yaml.md
var nativeDirectorYAMLSkill string

// Applied after material verification; independent picture offers are not an upstream
// speech/inventory input. Only these final native director requests gain this suffix.
//
//go:embed .agents/skills/agentfactory-video-planning/references/standalone-diagram-offer.md
var standaloneDiagramOfferSkill string

// Compiled only into the post-asset director request; changing table display
// cannot invalidate independently checked upstream speech and source evidence.
//
//go:embed .agents/skills/agentfactory-video-planning/references/spoken-source-tables.md
var spokenTableSkill string

type directorProjectAuthor struct {
	Revision     templaterules.Selection
	Header       videoProject
	WordPriority bool
}

type directorProjectAnswer struct {
	YAML    string                 `json:"project_yaml,omitempty"`
	Blocked []directorProjectBlock `json:"blocked,omitempty"`
}

type directorProjectBlocked string

func (e directorProjectBlocked) Error() string { return string(e) }

type directorProjectBlock struct {
	Cue    int    `json:"cue"`
	Need   string `json:"need"`
	Detail string `json:"detail"`
}

func prepareDirectorProjectAuthor(ctx context.Context, store artifact.Store, db string, revision templaterules.Selection, active, study, layout string) (*directorProjectAuthor, error) {
	rule, err := templaterules.Parse(active)
	if err != nil {
		return nil, err
	}
	verified, activeBody, err := resolveProjectRuleBody(ctx, db, rule)
	if err != nil {
		return nil, fmt.Errorf("native author active template YAML: %w", err)
	}
	studySelection, err := templaterules.Parse(study)
	if err != nil {
		return nil, err
	}
	studyRule, studyBody, err := resolveProjectRuleBody(ctx, db, studySelection)
	if err != nil {
		return nil, fmt.Errorf("native author evidence template YAML: %w", err)
	}
	if studyRule.TemplateSHA256 != verified.TemplateSHA256 || studyRule.Rule.EvidenceStudy == nil {
		return nil, errors.New("native author evidence layout must be witnessed for the active template")
	}
	resolved, err := prepareProductionTemplate(ctx, store, studyRule)
	if err != nil {
		return nil, err
	}
	studyRef, err := saveJSON(ctx, store, resolved)
	if err != nil {
		return nil, err
	}
	p := videoProject{
		Schema: videoProjectSchema, Template: rule.String(), TemplateBodySHA: activeBody,
		EvidenceTemplate: studySelection.String(), EvidenceBodySHA: studyBody, Layout: layout,
		Paragraph: paragraphVisualPlan{Schema: paragraphEditorialSchema, RuleSHA: verified.Digest, EvidenceStudy: &studyRef},
	}
	if err := verifyProjectRules(ctx, store, db, p); err != nil {
		return nil, err
	}
	return &directorProjectAuthor{Revision: revision, Header: p}, nil
}

func validateDirectorProjectAnswer(answer directorProjectAnswer, header videoProject, edit videoingest.EditingPlan, rule templaterules.Rule) (videoProject, error) {
	if len(answer.Blocked) != 0 {
		if answer.YAML != "" || len(answer.Blocked) > 12 {
			return videoProject{}, errors.New("a director blocker cannot be used as an authored project")
		}
		for _, b := range answer.Blocked {
			if b.Cue < 0 || b.Cue >= len(edit.Captions) ||
				(b.Need != "anchor" && b.Need != "material" && b.Need != "time" && b.Need != "scope" && b.Need != "layout") ||
				!editorialReason(b.Detail, 140) {
				return videoProject{}, errors.New("director blocker must specify the exact approved cue, missing input and reason")
			}
		}
		return videoProject{}, directorProjectBlocked(fmt.Sprintf("director cannot finish cue %d (%s): %s", answer.Blocked[0].Cue, answer.Blocked[0].Need, answer.Blocked[0].Detail))
	}
	raw := []byte(answer.YAML)
	if json.Valid(raw) {
		return videoProject{}, errors.New("native director must author YAML, not an editorial JSON document")
	}
	p, err := decodeVideoProject(raw)
	if err != nil {
		return p, err
	}
	got := p
	got.Paragraph.SpokenTables = nil
	got.Paragraph.Beats, got.Paragraph.Joins, got.Paragraph.CueActions = nil, nil, nil
	if !sameRecipeJSON(got, header) {
		return p, errors.New("authored YAML cannot replace any host rule, source, caption or approved CAS identity")
	}
	if err := validateParagraphVisualPlan(p.Paragraph, edit, header.Paragraph.RuleSHA); err != nil {
		return p, err
	}
	if err := requireFullGraphicTemplate(p.Paragraph, rule); err != nil {
		return p, err
	}
	if raw, err := json.Marshal(p.Paragraph); err != nil || len(raw) > (30<<10) {
		return p, errors.New("compiled director project exceeds existing paragraph artifact bounds")
	}
	return p, requireEditorialVisualFloor(p.Paragraph, rule)
}

func decideDirectorProjectYAML(ctx context.Context, store artifact.Store, base hfPlanRecord, fixed ruleEvidence, r productionResources) (paragraphVisualPlan, error) {
	var empty paragraphVisualPlan
	header := r.ProjectAuthor.Header
	if r.AuthorSourceTables {
		header.Paragraph.SourcePresentation = spokenTablePolicy
	}
	if base.CaptionEvidence == nil || base.CaptionTextEvidence != nil || len(base.Plan.Captions) == 0 ||
		header.Paragraph.RuleSHA != fixed.Selection.Digest {
		return empty, errors.New("native YAML author requires exact approved captions and template")
	}
	inventory, err := readFilmCoverage(ctx, store, base)
	if err != nil {
		return empty, err
	}
	display, err := base.Plan.DisplayCaptions()
	if err != nil {
		return empty, fmt.Errorf("director reading caption display: %w", err)
	}
	header.Paragraph.CoverageInventory = base.CoverageInventory
	header.Paragraph.SourceSHA = base.Plan.SourceSHA256
	header.Paragraph.CaptionSHA, err = captionClockSHA(base.Plan.Captions)
	if err != nil {
		return empty, err
	}
	reveal, err := readVerifiedAssetReveals(ctx, store, header.Reveal)
	if err != nil || reveal.Source != base.Plan.SourceSHA256 || reveal.Speech != base.Transcript ||
		reveal.Caption != *base.CaptionEvidence || reveal.Library != header.Library {
		return empty, errors.New("native YAML author asset offers are not approved for this exact source, reviewed speech and caption clock")
	}
	lib, err := artifact.ReadJSON[fineassets.Library](ctx, store, header.Library, maxArtifact)
	if err != nil || lib.Validate() != nil {
		return empty, errors.New("native YAML author asset library is missing or invalid")
	}
	var carry *privateCarryApproval
	if header.Carry != nil {
		approval, err := readPrivateCarryJSON[privateCarryApproval](ctx, store, *header.Carry, 24<<10)
		if err != nil {
			return empty, err
		}
		carry = &approval
	}
	standalone, err := verifiedStandaloneDiagrams(ctx, store, base.Plan, reveal, inventory)
	if err != nil {
		return empty, err
	}
	type offer struct {
		ReadingTarget string `json:"verified_reading_target,omitempty"`
		assetRevealImage
		Description  string `json:"verified_asset_description"`
		Illustration bool   `json:"is_illustration"`
	}
	photos := map[int]assetRevealImage{}
	assets := make(map[string]fineassets.Asset, len(lib.Assets))
	for _, image := range lib.Assets {
		assets[image.ID] = image
	}
	offers := make([]offer, 0, len(reveal.Images))
	var media []decisionMedia
	for _, item := range reveal.Images {
		image, ok := assets[item.ID]
		if !ok || image.SHA != item.SHA || item.Cue < 0 || item.Cue >= len(base.Plan.Captions) {
			return empty, errors.New("native YAML author received an asset without exact approved pixels and cue")
		}
		if item.Photo != nil {
			photos[item.Cue] = item
		}
		offers = append(offers, offer{standalone[item.Cue], item, image.Description, image.Synthetic})
		media = append(media, decisionMedia{Bytes: image.JPEG, Type: "image/jpeg", Role: fmt.Sprintf("approved asset %s in cue %d", image.ID, item.Cue)})
	}
	clock, err := loadDirectorClock(ctx, store, base)
	if err != nil {
		return empty, err
	}
	type wordClockInput struct {
		Frame int64  `json:"start_frame"`
		Word  string `json:"word"`
	}
	words := make([]wordClockInput, 0, len(clock.Words))
	for _, w := range clock.Words {
		words = append(words, wordClockInput{w.Frame, w.Text})
	}
	if r.ProjectAuthor.WordPriority {
		if r.NativeRoute == nil || carry == nil || carry.PresenterLocalGrade == nil || !editorialRecoveryRule(fixed.Selection.Rule) {
			return empty, errors.New("word priority is only allowed on the independently source-bound recovery route")
		}
		question, err := derivePresenterQuestion(clock, inventory)
		if err != nil {
			return empty, err
		}
		header.Paragraph.PresenterQuestion = &question
	}
	if fixed.Selection.Rule.RhetoricalPresentation.PresenterOnly() {
		beats, e := deriveRhetoricalObligations(fixed.Selection.Rule, clock, base.Plan, header.Paragraph.PresenterQuestion != nil)
		if e != nil {
			return empty, e
		}
		for _, beat := range beats {
			for _, offer := range reveal.Images {
				cue := clock.Cues[offer.Cue]
				if cue.StartFrame < beat.Exit && cue.EndFrame > beat.Exclusion {
					return empty, fmt.Errorf("presenter-only exclude_then_reveal cue %d conflicts with independently approved offer at cue %d; update the scoped upstream coverage and approval, not the screen geometry", beat.Cue, offer.Cue)
				}
			}
		}
		header.Paragraph.PresenterComposition = directorPresentation(fixed.Selection.Rule, beats)
	}
	if carry != nil && carry.PresenterLocalGrade != nil {
		if header.Paragraph.LocalDirector != localDirectorPolicy || !recoveryGradeAuthorized(fixed.Selection.Rule, base.Plan.SourceSHA256, carry.PresenterLocalGrade) {
			return empty, errors.New("presenter grade lacks its frozen policy and independently reviewed source track")
		}
		header.Paragraph.PresenterLocalGrade = carry.PresenterLocalGrade
	}
	if carry != nil && carry.PresenterInset != nil {
		if header.Paragraph.LocalDirector != localDirectorPolicy {
			return empty, errors.New("reviewed rhetorical inset layout requires the private source-bound director")
		}
		header.Paragraph.RhetoricalLayout, err = planRhetoricalInset(carry.PresenterInset, fixed.Selection.Rule, clock, base.Plan)
		if err != nil {
			return empty, err
		}
	}
	workflow, err := templaterules.CompileWorkflowSkill(fixed.Selection)
	if err != nil {
		return empty, err
	}
	// Only the host's header is serialized. Beats and joins may originate
	// solely as YAML; neither this request nor the CLI accepts an editorial JSON intermediate.
	headerExample := header
	headerExample.Paragraph.Beats = []paragraphVisualBeat{}
	scaffold, err := strictyaml.Encode(headerExample)
	if err != nil {
		return empty, err
	}
	type identified struct {
		ID string `json:"id"`
		filmCoverageItem
	}
	must := make([]identified, 0, len(inventory.Items))
	for i, item := range inventory.Items {
		must = append(must, identified{coverageID(i), item})
	}
	_, readWindows, err := readingSelection(ctx, store, base)
	if err != nil {
		return empty, err
	}
	if short := shortReadings(readWindows); len(short) > 0 && header.Paragraph.LocalDirector != localDirectorPolicy {
		return empty, short
	}
	payload, err := json.Marshal(struct {
		ReadWindows []materialReadWindow         `json:"material_read_windows"`
		Coverage    []identified                 `json:"locked_must_cover"`
		Intents     []cueVisualIntent            `json:"locked_cue_intents"`
		Header      string                       `json:"exact_yaml_header"`
		Captions    []videoingest.EditingCaption `json:"approved_cues_zero_indexed"`
		Words       []wordClockInput             `json:"approved_word_onsets"`
		Assets      []offer                      `json:"approved_asset_offers"`
		Carry       *privateCarryApproval        `json:"approved_carried_sequences,omitempty"`
		Workflow    any                          `json:"template_workflow_skill"`
		Timing      *templaterules.ExhibitTiming `json:"observed_exhibit_timing,omitempty"`
	}{readWindows, must, inventory.CueIntents, string(scaffold), base.Plan.Captions, words, offers, carry, workflow, fixed.Selection.Rule.ExhibitTiming})
	if err != nil || len(payload) > decisionLimit/2 {
		return empty, errors.New("native YAML author input exceeds bounded approved cue context")
	}
	spec := decisionSpecification{
		Schema: "agentfactory.decision-spec/v1", OutputKind: "video_project_yaml",
		RequiredInputFields: []string{"exact_yaml_header", "approved_cues_zero_indexed", "locked_must_cover", "locked_cue_intents", "approved_word_onsets", "approved_asset_offers", "template_workflow_skill"},
		Constraints:         map[string]bool{"complete_ordered_coverage": true, "renderer_code_allowed": false},
	}
	holds := map[int]int{}
	limits, err := assetRevealLimits(ctx, store, base, clock, holds)
	if err != nil {
		return empty, err
	}
	var preparedCarry []privateCarryWindow
	if carry != nil {
		preparedCarry, err = compilePrivateCarry(*carry, base, clock, lib, fixed.Selection.Digest, header.Library, inventory.CueIntents)
		if err != nil {
			return empty, err
		}
	}
	authorSkill := nativeDirectorYAMLSkill + "\nRead material_read_windows. They are authorized maximum intervals, not final stable times. Use the actual original fields plus competing captions after entry and before exit. A verified pause_tail ends at the next caption START; use approved_hold with no hold_through_cue for that tail. For a new material scene, keep the locked action spoken_anchor and if its selected word onset differs use entry_spoken_anchor equal to the verified material spoken span (anchor_clock word). Do not replace the locked subject or evidence with that entry. No time defaults."
	if len(standalone) != 0 {
		authorSkill += "\n" + standaloneDiagramOfferSkill
	}
	if r.AuthorSourceTables {
		authorSkill += "\n" + spokenTableSkill
	}
	if len(photos) > 0 {
		authorSkill += "\nFor a verified licensed_photo offer only: choose required_images, image_slots[].use=licensed_photo, audience treatment=licensed_photo, project_proof.asset=licensed_photo without source_scope; readable_text must be the exact licensed_photo.subject. Never label it an illustration or proof of a claim. Use a reviewed pause_tail only through the verified silence before a same-scene photo replacement (next_layer); never hold over another statement, reuse a photo, or borrow evidence. The exact verified word-onset excerpt may be the unchanged prefix of a longer approved caption claim containing the object."
	}
	prompt := authorSkill + "\n" + editorialRhythmSkillInstruction + "\n" + editorialStorySkill + "\nINPUT:\n" + string(payload)
	// The author gets the same budget before staging. Actual motion and
	// exact caption/asset placement still gate in checkProjectRenderWindows.
	readingEvidence := make(map[int]videoingest.SourceEvidenceScene)
	for _, o := range reveal.Images {
		if o.SourceEvidence != nil {
			readingEvidence[o.Cue] = o.SourceEvidence.Display
		}
	}
	checkReading := func(p paragraphVisualPlan) error {
		for _, b := range p.Beats {
			for _, m := range b.Audience.Moments {
				if e, ok := readingEvidence[m.Cue]; ok && m.Treatment == "evidence" {
					if err := validateSourceReading(m, e, display); err != nil {
						return fmt.Errorf("cue %d documentary reading: %w", m.Cue, err)
					}
				}
			}
		}
		return nil
	}
	revision := r.ProjectAuthor.Revision
	if r.AuthorSourceTables {
		revision.Version += "-tables-" + digest([]byte(spokenTableSkill))[:12]
		if _, err := templaterules.Parse(revision.String()); err != nil {
			return empty, err
		}
	}
	var original *videoProject
	projectDB := videoProjectDB(ctx)
	if projectDB == "" {
		return empty, errors.New("native YAML author requires a target project database")
	}
	if release := runtimeRelease(ctx); release != nil {
		var err error
		if projectDB, err = separateProjectDB(release.path, projectDB); err != nil {
			return empty, err
		}
	}
	if row := r.ReadingRepair; row != nil {
		raw, prior, err := templaterules.ReadProjectYAML(ctx, projectDB, revision, row.SHA256)
		if err != nil || prior != *row {
			return empty, errors.New("prior reading repair row is not the exact stored project")
		}
		project, err := validateDirectorProjectAnswer(directorProjectAnswer{YAML: string(raw)}, header, base.Plan, fixed.Selection.Rule)
		if err != nil {
			return empty, fmt.Errorf("repair source does not bind to this run: %w", err)
		}
		if !hasUnboundFocus(project, readingEvidence) {
			return empty, errors.New("reading repair source has no failed exact visible focus")
		}
		original = &project
		revision.Version += "-reading-" + row.SHA256[:12]
		if _, err = templaterules.Parse(revision.String()); err != nil {
			return empty, err
		}
		prompt += "\nREADING REPAIR: keep the following original project semantically identical except for readable_text strings on source shots where that focus is not part of any single approved field. Choose a real exact text span.\n" + string(raw)
	}
	validate := func(x directorProjectAnswer) error {
		project, err := validateDirectorProjectAnswer(x, header, base.Plan, fixed.Selection.Rule)
		var blocked directorProjectBlocked
		if errors.As(err, &blocked) {
			// An accurate "cannot complete" is valid transport, never a project
			// or a Skill regression. The host below still stops this workflow.
			return nil
		}
		if err != nil {
			return err
		}
		if original != nil {
			if err := checkFocusRepair(*original, project, readingEvidence); err != nil {
				return err
			}
		}
		if err = bindStandaloneDiagramSlots(project.Paragraph, standalone); err != nil {
			return err
		}
		if err = bindLicensedPhotoMoments(project.Paragraph, photos); err != nil {
			return err
		}
		if _, err = bindFilmCoverageParagraph(project.Paragraph, inventory); err != nil {
			return err
		}
		specs, err := intendedTransitions(&project.Paragraph)
		if err != nil {
			return err
		}
		if project.Paragraph.LocalDirector == localDirectorPolicy {
			for _, b := range project.Paragraph.Beats {
				for _, slot := range b.ImageSlots {
					if slot.PublisherAsTitle {
						d, ok := readingEvidence[slot.Cue]
						ai := slices.IndexFunc(reveal.Images, func(x assetRevealImage) bool { return x.Cue == slot.Cue })
						if !ok || ai < 0 || reveal.Images[ai].SourceEvidence == nil || !canCompactEvidencePublisher(d, reveal.Images[ai].SourceEvidence.Origin) {
							return fmt.Errorf("cue %d: compact publisher is not the full original source label", slot.Cue)
						}
						d.PublisherAsTitle = true
						readingEvidence[slot.Cue] = d
					}
				}
			}
		}
		windows, err := compileEditorialWindows(project.Paragraph, base.Plan, preparedCarry, limits, exhibitScope{fixed.Selection.Rule.ExhibitTiming, holds})
		if err != nil {
			return err
		}
		attachPhotoWindows(windows, reveal)
		if err := bindRhetoricalInsetWindows(project.Paragraph.RhetoricalLayout, windows); err != nil {
			return err
		}
		tables, err := bindSpokenTables(project.Paragraph, base.Plan, reveal, windows, clock, fixed.Selection.Rule)
		if err != nil {
			return err
		}
		verifiedClock := withSpokenTableClock(clock, project.Paragraph, base.Plan, tables)
		for _, s := range specs {
			if err := verifyTransitionClock(s.Evidence, verifiedClock); err != nil {
				return err
			}
		}
		if err := compileCueActions(&project.Paragraph, base.Plan, verifiedClock, windows); err != nil {
			return err
		}
		for i := range windows {
			if e, ok := readingEvidence[windows[i].Cue]; ok {
				windows[i].SourceEvidence = &e
			}
		}
		if err := validateRenderedBriefWindows(&project.Paragraph, base.Plan.Captions, windows); err != nil {
			return err
		}
		for _, beat := range project.Paragraph.Beats {
			for _, m := range beat.Audience.Moments {
				if m.ProjectProof == nil || m.ProjectProof.Window == nil {
					continue
				}
				ix := slices.IndexFunc(windows, func(w privateCarryWindow) bool { return w.Cue == m.Cue })
				ai := slices.IndexFunc(reveal.Images, func(i assetRevealImage) bool { return i.Cue == m.Cue })
				if ix < 0 || ai < 0 {
					return fmt.Errorf("cue %d missing material reading window", m.Cue)
				}
				w := windows[ix]
				if action := project.Paragraph.CueActions[m.Cue]; action.EntryAnchor != "" && action.EntryAnchor != m.Anchor {
					return fmt.Errorf("cue %d: entry_spoken_anchor must be the exact independently verified shot opening", m.Cue)
				}
				if err := verifyLocalMaterialTrigger(project.Paragraph, m, reveal.Images[ai]); err != nil {
					return err
				}
				if err := verifyProjectShot(m, w, reveal.Images[ai], windows[ix+1:], base.Plan.Frames); err != nil {
					return fmt.Errorf("cue %d: %w", m.Cue, err)
				}
			}
		}
		if project.Paragraph.LocalDirector == localDirectorPolicy && len(tables) != 0 {
			return nil // The exact native ledger and its own visible fields were checked above.
		}
		return checkReading(project.Paragraph)
	}
	// Publish completed validated bytes before inserting the immutable project.
	// A repeated/reopened asset release reuses those bytes, not a new decision.
	key, err := json.Marshal([]any{revision, header, digest([]byte(prompt))})
	if err != nil {
		return empty, err
	}
	ready := filepath.Join(filepath.Dir(projectDB), "director-yaml-ready-"+digest(key)+".json")
	readReady := func() (directorProjectAnswer, error) {
		var x directorProjectAnswer
		raw, err := readDecision(ready)
		if err != nil {
			return x, err
		}
		if err := decodeDecision(raw, &x); err != nil {
			return x, err
		}
		return x, validate(x)
	}
	answer, err := readReady()
	if errors.Is(err, os.ErrNotExist) {
		if header.Paragraph.LocalDirector == localDirectorPolicy {
			answer, err = compileLocalDirector(header, base.Plan, clock, inventory, reveal, standalone, preparedCarry, limits, holds, fixed.Selection.Rule)
			if err == nil {
				err = validate(answer)
			}
		} else {
			answer, err = externalMediaDecision(ctx, r.TemplateModel, "director-project-yaml", prompt, media, validate, spec)
		}
		if err == nil && answer.YAML != "" {
			err = writeDecision(ready, answer)
			if errors.Is(err, os.ErrExist) {
				answer, err = readReady()
			}
		}
	}
	if err != nil {
		return empty, fmt.Errorf("native YAML director: %w", err)
	}
	p, err := validateDirectorProjectAnswer(answer, header, base.Plan, fixed.Selection.Rule)
	if err != nil {
		return empty, err
	}
	if _, err := bindFilmCoverageParagraph(p.Paragraph, inventory); err != nil {
		return empty, err
	}
	raw := []byte(answer.YAML)
	ref, err := store.Put(ctx, bytes.NewReader(raw), videoProjectMedia)
	if err != nil {
		return empty, err
	}
	row, err := templaterules.RegisterProjectYAML(ctx, projectDB, revision, raw)
	if err != nil {
		return empty, err
	}
	p.Paragraph.Project, p.Paragraph.ProjectEntry = &ref, &row
	if _, err := verifySQLiteVideoProject(ctx, store, p.Paragraph); err != nil {
		return empty, err
	}
	if err := os.WriteFile(filepath.Join(r.OutputRoot, "director-project.yaml"), raw, 0600); err != nil {
		return empty, err
	}
	if err := writeLocalVideoJSON(filepath.Join(r.OutputRoot, "director-project-row.json"), row); err != nil {
		return empty, err
	}
	fmt.Fprintln(os.Stderr, "Director Skill authored SQLite YAML project:", row.Selection, row.SHA256)
	return p.Paragraph, nil
}
