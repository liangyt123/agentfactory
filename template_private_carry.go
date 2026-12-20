package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const privateCarryCommand = "template-private-carry-check"
const privateCarrySchema = "agentfactory.private-scene-carry-approval/v1"

type privateCarryApproval struct {
	PresenterLocalGrade *videoingest.PresenterGrade `json:"source_bound_presenter_local_grade,omitempty"`
	PresenterInset      *rhetoricalInsetApproval    `json:"presenter_rhetorical_inset,omitempty"`
	Schema              string                      `json:"schema"`
	Approved            string                      `json:"approved_scope"`
	Rule                artifact.Ref                `json:"resolved_rule"`
	RuleSHA             string                      `json:"rule_sha256"`
	SourceSHA           string                      `json:"target_media_sha256"`
	Speech              artifact.Ref                `json:"target_speech"`
	Caption             artifact.Ref                `json:"caption_audio_review"`
	CaptionSHA          string                      `json:"caption_clock_sha256"`
	Library             artifact.Ref                `json:"approved_asset_library"`
	Families            []privateCarryFamily        `json:"families"`
}

type privateCarryFamily struct {
	ID          string               `json:"id"`
	Reveals     []privateCarryReveal `json:"reveals"`
	CaptionTail *documentaryField    `json:"reviewed_caption_tail,omitempty"`
}

type privateCarryReveal struct {
	Cue       int    `json:"cue"`
	Claim     string `json:"approved_claim_excerpt"`
	Anchor    string `json:"exact_spoken_anchor"`
	FirstWord int    `json:"first_word"`
	LastWord  int    `json:"last_word"`
	Frame     int64  `json:"reveal_frame_30fps"`
	ID        string `json:"asset_id"`
	SHA       string `json:"asset_sha256"`
}

type privateCarryWindow struct {
	RhetoricalInset bool
	CenteredExhibit bool `json:"centered_exhibit,omitempty"`

	Photo          *videoingest.LicensedPhoto        `json:"licensed_photo,omitempty"`
	SourceEvidence *videoingest.SourceEvidenceScene  `json:"source_evidence,omitempty"`
	Timing         *videoingest.PrivateExhibitTiming `json:"exhibit_timing,omitempty"`
	ExhibitInset   bool                              `json:"exhibit_inset,omitempty"`
	ExhibitGroup   string                            `json:"exhibit_group,omitempty"`
	CaptionTail    *documentaryField                 `json:"reviewed_caption_tail,omitempty"`
	Family         string                            `json:"family"`
	Asset          int                               `json:"asset_index"`
	AssetSHA       string                            `json:"asset_sha256"`
	Cue            int                               `json:"cue"`
	Start          int64                             `json:"start_frame_30fps"`
	End            int64                             `json:"end_exclusive_30fps"`
	BaseEnd        int64                             `json:"normal_caption_end_exclusive_30fps"`
	FullGraphic    bool                              `json:"full_graphic,omitempty"`
}

var privateCarryID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func captionClockSHA(cues []videoingest.EditingCaption) (string, error) {
	b, err := json.Marshal(cues)
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

// Compile only explicit authorizations. The media/staged library have already
// passed the normal source-bound asset and caption checks before this adapter.
func compilePrivateCarry(a privateCarryApproval, r hfPlanRecord, clock directorClock, lib fineassets.Library, ruleSHA string, library artifact.Ref, planned ...[]cueVisualIntent) ([]privateCarryWindow, error) {
	p := r.Plan
	var intents []cueVisualIntent
	if len(planned) > 0 {
		intents = planned[0]
	}
	bad := errors.New("private carry approval does not match the exact rule, target, captions and staged assets")
	capSHA, err := captionClockSHA(p.Captions)
	if err != nil || a.Schema != privateCarrySchema || a.Approved != "same-family-continuity" ||
		r.DirectorPolicy != audienceSkillStoryboardPolicy || !p.SceneImagesOnly || p.SceneAssetQueryPolicy != fineassets.SceneCaptionRanker ||
		r.TemplateRule == nil || r.CaptionEvidence == nil || r.CaptionTextEvidence != nil || r.ReplicaApproval != nil ||
		a.Rule != *r.TemplateRule || a.RuleSHA != ruleSHA || !canonicalEditorialHash(ruleSHA) ||
		!canonicalEditorialHash(a.SourceSHA) || a.SourceSHA != p.SourceSHA256 || a.Speech != r.Transcript ||
		a.Caption != *r.CaptionEvidence || a.CaptionSHA != capSHA || a.Library != library ||
		a.Rule.Validate() != nil || a.Library.Validate() != nil || a.Speech.Validate() != nil || a.Caption.Validate() != nil ||
		len(a.Families) < 1 || len(a.Families) > fineassets.MaxPlacements/2 ||
		!sameRecipeJSON(clock.Cues, p.Captions) || lib.Validate() != nil {
		return nil, bad
	}
	staged := map[string]int{}
	approvedAssets := map[string]fineassets.Asset{}
	for _, asset := range lib.Assets {
		approvedAssets[asset.ID] = asset
	}
	for i, asset := range p.Assets {
		own, ok := approvedAssets[asset.ID]
		_, duplicate := staged[asset.ID]
		if !ok || duplicate || own.SHA != asset.SHA || own.Synthetic != asset.Synthetic || asset.Motion || !fineassets.ValidImage(asset.SHA, asset.JPEG) {
			return nil, bad
		}
		staged[asset.ID] = i
	}
	families := map[string]bool{}
	usedAssets := map[string]bool{}
	out := []privateCarryWindow{}
	lastCue := -1
	for _, family := range a.Families {
		if !privateCarryID.MatchString(family.ID) || families[family.ID] || len(family.Reveals) < 2 || len(out)+len(family.Reveals) > fineassets.MaxPlacements {
			return nil, errors.New("invalid, duplicated or oversized private visual family")
		}
		families[family.ID] = true
		for i, reveal := range family.Reveals {
			if reveal.Cue <= lastCue || reveal.Cue >= len(p.Captions) || i > 0 && !authorizedCueGap(lastCue, reveal.Cue, intents) || usedAssets[reveal.ID] {
				return nil, errors.New("carry requires ordered same-subject cues, verified continuation gaps and one use of each approved asset")
			}
			idx, ok := staged[reveal.ID]
			cue := p.Captions[reveal.Cue]
			if !ok || !canonicalEditorialHash(reveal.SHA) || p.Assets[idx].SHA != reveal.SHA ||
				p.Assets[idx].Start != cue.StartFrame || p.Assets[idx].End != cue.EndFrame || p.Assets[idx].Text != cue.Text ||
				!matchPrivateCarryWord(cue, clock.Words, reveal) {
				return nil, fmt.Errorf("private carry anchor for cue %d does not bind its staged image and exact approved word onset", reveal.Cue)
			}
			if i > 0 {
				// Extend only the already-revealed previous image of this same
				// family, never the incoming asset or the last image of a group.
				past := &out[len(out)-1]
				if past.Family != family.ID || past.BaseEnd > reveal.Frame || reveal.Frame <= past.Start {
					return nil, errors.New("private carry intervals cannot overlap, rewind or cross a family")
				}
				past.End = reveal.Frame
			}
			out = append(out, privateCarryWindow{Family: family.ID, Asset: idx + 1, AssetSHA: reveal.SHA, Cue: reveal.Cue,
				Start: reveal.Frame, End: cue.EndFrame, BaseEnd: cue.EndFrame})
			lastCue = reveal.Cue
			usedAssets[reveal.ID] = true
		}
		if tail := family.CaptionTail; tail != nil {
			if tail.Cue != lastCue+1 || tail.Cue >= len(p.Captions) ||
				!exactBriefAnchor(p.Captions[tail.Cue].Text, tail.Excerpt) ||
				p.Captions[lastCue].EndFrame != p.Captions[tail.Cue].StartFrame {
				return nil, errors.New("caption-only exhibit tail must bind the next contiguous reviewed cue")
			}
			end := &out[len(out)-1]
			end.End = p.Captions[tail.Cue].EndFrame
			end.CaptionTail = tail
			lastCue = tail.Cue
		}
	}
	return out, nil
}

func matchPrivateCarryWord(c videoingest.EditingCaption, words []sourceOnset, r privateCarryReveal) bool {
	// The approved claim includes the original qualifiers. Separately pin the
	// audible anchor, so ASR spelling outside it cannot move a correct frame.
	if r.Claim == "" || r.Anchor == "" || len(r.Claim) > 256 || len(r.Anchor) > 128 ||
		strings.Count(c.Text, r.Claim) != 1 || strings.Count(r.Claim, r.Anchor) != 1 ||
		r.FirstWord < 0 || r.LastWord < r.FirstWord || r.LastWord-r.FirstWord >= 24 || r.LastWord >= len(words) ||
		r.Frame != words[r.FirstWord].Frame || r.Frame < c.StartFrame || r.Frame >= c.EndFrame {
		return false
	}
	want := normalizedOnset(r.Anchor)
	if want == "" || strings.Count(normalizedOnset(c.Text), want) != 1 {
		return false
	}
	i := sort.Search(len(words), func(i int) bool { return words[i].Frame >= c.StartFrame })
	var cueText strings.Builder
	var from, to int
	for ; i < len(words) && words[i].Frame < c.EndFrame; i++ {
		if i == r.FirstWord {
			from = cueText.Len()
		}
		s := normalizedOnset(words[i].Text)
		if i >= r.FirstWord && i <= r.LastWord && s == "" {
			return false
		}
		cueText.WriteString(s)
		if i == r.LastWord {
			to = cueText.Len()
		}
	}
	text := cueText.String()
	return to > from && text[from:to] == want && strings.Count(text, want) == 1
}

// The operator supplies a pinned approval separately from the existing
// editing-plan checkpoint. Never treat proposal data as permission, and never
// publish/render the computed carry from this verification command.
func runPrivateCarryCheck(args []string, w io.Writer) error {
	fs := flag.NewFlagSet(privateCarryCommand, flag.ContinueOnError)
	planFile := fs.String("plan", "", "verified existing editing plan reference")
	source := fs.String("source", "", "exact normalized roughcut MP4")
	approval := fs.String("approval", "", "owner-approved local continuity manifest")
	hash := fs.String("approval-sha256", "", "independently pinned exact manifest SHA-256")
	cas := fs.String("artifacts", "data/artifacts", "private artifact store")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 || *planFile == "" || *source == "" || *approval == "" || !canonicalEditorialHash(*hash) {
		return errors.New("private carry check requires editing plan, exact roughcut, pinned operator approval and same private CAS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	raw, err := readScopedAssetLocal(*approval, 24<<10)
	var a privateCarryApproval
	if err != nil || digest(raw) != *hash || decodeNarrative(raw, &a) != nil {
		return errors.New("invalid or changed private carry approval")
	}
	r, err := parseRecipeArtifactRef(*planFile)
	if err != nil || r == nil {
		return errors.New("invalid private carry editing plan reference")
	}
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	plan, err := readPrivateCarryJSON[hfPlanRecord](ctx, store, *r, maxArtifact)
	if err != nil {
		return err
	}
	if err = verifyHFPlanForRender(ctx, store, plan, *source); err != nil {
		return err
	}
	if plan.TemplateRule == nil || plan.AssetEvidence == nil {
		return errors.New("private carry requires rule and asset evidence")
	}
	rule, err := readRuleResolution(ctx, store, *plan.TemplateRule)
	if err != nil {
		return err
	}
	staged, err := readPrivateCarryJSON[fineAssetEvidence](ctx, store, *plan.AssetEvidence, maxArtifact)
	if err != nil || !staged.SceneOnly || staged.Ledger.Ranker != fineassets.SceneCaptionRanker || len(staged.Acquisition) != 0 {
		return errors.New("private carry requires exact caption staging without acquisition")
	}
	lib, err := readPrivateCarryJSON[fineassets.Library](ctx, store, staged.Library, maxArtifact)
	if err != nil {
		return err
	}
	s, err := readPrivateCarryJSON[videoingest.Speech](ctx, store, plan.Transcript, maxArtifact)
	if err != nil {
		return err
	}
	clock, err := newDirectorClock(plan.Plan, s)
	if err != nil {
		return err
	}
	windows, err := compilePrivateCarry(a, plan, clock, lib, rule.Selection.Digest, staged.Library)
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(map[string]any{
		"schema": "agentfactory.private-scene-carry-proof/v1",
		"status": "authorized_windows_verified_not_rendered",
		"plan":   r, "approval_sha256": *hash, "windows": windows,
		"render_allowed_by_this_command": false,
	})
}

func readPrivateCarryJSON[T any](ctx context.Context, store artifact.Store, r artifact.Ref, maxBytes int64) (T, error) {
	var v T
	if r.MediaType != "application/json" {
		return v, errors.New("private carry evidence requires JSON CAS references")
	}
	raw, err := readProductionBlob(ctx, store, r, maxBytes)
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(raw, &v)
	return v, err
}
