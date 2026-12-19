package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/liangyt123/agentfactory/fineassets"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

// This is the exact production render input identity, not replica approval or
// a visual verdict. It is derived again on the common render path, after the
// existing exact source/transcript/captions/scene reconstruction.
type hfInputBinding struct {
	Schema            string                  `json:"schema"`
	SourceSHA         string                  `json:"source_sha256"`
	Scene             *artifact.Ref           `json:"scene_evidence,omitempty"`
	Profile           *artifact.Ref           `json:"profile,omitempty"`
	ReferenceSHA      string                  `json:"reference_sha256,omitempty"`
	RegisteredRuleSHA string                  `json:"registered_rule_sha256,omitempty"`
	ProgramSHA        string                  `json:"program_sha256"`
	CaptionsSHA       string                  `json:"captions_sha256"`
	AssetsSHA         string                  `json:"asset_placements_sha256"`
	AssetEvidence     *artifact.Ref           `json:"asset_evidence,omitempty"`
	FactsSHA          string                  `json:"facts_sha256,omitempty"`
	NativeRoute       *artifact.Ref           `json:"private_native_route,omitempty"`
	LedgerContinuity  bool                    `json:"private_ledger_continuity,omitempty"`
	OpeningExhibit    *artifact.Ref           `json:"private_opening_exhibit,omitempty"`
	PhotoMattes       *artifact.Ref           `json:"private_photo_mattes,omitempty"`
	ReplicaComparison *replicaComparisonProof `json:"replica_comparison,omitempty"`
}

func renderIdentityJSON(x any) (string, error) {
	b, err := json.Marshal(x)
	if err != nil {
		return "", err
	}
	return digest(b), nil
}

func verifyHFInputBinding(ctx context.Context, store artifact.Store, r hfPlanRecord) (hfInputBinding, error) {
	b := hfInputBinding{Schema: "agentfactory.hyperframes-input-binding/v1", SourceSHA: r.Plan.SourceSHA256, Scene: r.SceneEvidence, AssetEvidence: r.AssetEvidence, PhotoMattes: r.PhotoMattes, NativeRoute: r.NativeRoute, LedgerContinuity: r.LedgerContinuity, OpeningExhibit: r.OpeningExhibit}
	var err error
	if r.Plan.LedgerContinuity != r.LedgerContinuity || (r.Plan.OpeningLedgerExhibit == nil) != (r.OpeningExhibit == nil) {
		return b, errors.New("render ledger or opening presentation differs from its approved plan binding")
	}
	if b.ProgramSHA, err = renderIdentityJSON(r.Plan.SceneProgram); err != nil {
		return b, err
	}
	if b.CaptionsSHA, err = renderIdentityJSON(r.Plan.Captions); err != nil {
		return b, err
	}
	for _, a := range r.Plan.Assets {
		if !fineassets.ValidImage(a.SHA, a.JPEG) {
			return b, errors.New("render asset bytes do not match verified JPEG placement")
		}
	}
	if b.AssetsSHA, err = renderIdentityJSON(r.Plan.Assets); err != nil {
		return b, err
	}
	if r.SceneEvidence == nil {
		if r.TemplateRule != nil || r.ReplicaApproval != nil || r.OpeningExhibit != nil {
			return b, errors.New("fixed rule or replica requires source-bound scene evidence")
		}
		return b, nil
	}
	s, err := artifact.ReadJSON[templateSceneEvidence](ctx, store, *r.SceneEvidence, maxArtifact)
	if err != nil || r.Plan.SceneProgram == nil || !sameRecipeJSON(s.Program, *r.Plan.SceneProgram) {
		return b, errors.New("render program differs from recorded scene evidence")
	}
	p, err := artifact.ReadJSON[templateReference](ctx, store, s.Reference, maxArtifact)
	if err != nil || !canonicalEditorialHash(p.Rhythm.SourceSHA) || p.Cuts.SourceSHA256 != p.Rhythm.SourceSHA || p.Rhythm.SourceSHA == r.Plan.SourceSHA256 {
		return b, errors.New("render scene reference is not an independently bound measurement")
	}
	b.Profile = &s.Reference
	b.ReferenceSHA = p.Rhythm.SourceSHA
	if b.FactsSHA, err = renderIdentityJSON(p.KnowledgeFacts); err != nil {
		return b, err
	}
	var observedRule *ruleEvidence
	if r.TemplateRule != nil {
		f, err := readRuleResolution(ctx, store, *r.TemplateRule)
		if err != nil || f.Profile != s.Reference || f.Selection.TemplateSHA256 != b.ReferenceSHA {
			return b, errors.New("fixed rule version does not resolve to this render reference and scene proof")
		}
		b.RegisteredRuleSHA = f.Selection.Digest
		observedRule = &f
	}
	if r.OpeningExhibit != nil {
		if err := verifyPinnedOpeningExhibit(ctx, store, *r.OpeningExhibit, r.Plan, b.RegisteredRuleSHA); err != nil {
			return b, err
		}
	}
	for _, f := range p.KnowledgeFacts {
		if f.Validate() != nil {
			return b, errors.New("invalid nominated knowledge reference in bound profile")
		}
		if _, err := readProductionBlob(ctx, store, f, maxArtifact); err != nil {
			return b, errors.New("missing nominated knowledge bytes in bound profile")
		}
	}
	if r.ReplicaApproval != nil {
		a, err := loadReplicaComparison(ctx, store, *r.ReplicaApproval)
		if err != nil {
			return b, err
		}
		if err := verifyReplicaObservation(a, observedRule); err != nil {
			return b, err
		}
		proof, err := verifyReplicaComparison(r.Plan, b, a, *r.ReplicaApproval)
		if err != nil {
			return b, err
		}
		b.ReplicaComparison = &proof
	}

	return b, nil
}

type hfRenderer func(context.Context, videoingest.HyperFrames, videoingest.FFmpegToolchain, videoingest.EditingPlan, string, string) (videoingest.HyperFramesReceipt, error)

// New production/holdout reviews consume same-plan, same-input binding. The
// caller separately rehashes the rendered media against Receipt.VideoSHA256.
func verifyHFOutputBinding(ctx context.Context, store artifact.Store, plan artifact.Ref, record hfPlanRecord, out hfRenderRecord) error {
	if out.SchemaVersion != "agentfactory.hyperframes-export/v2" || out.Plan != plan || out.Binding == nil || out.BindingSHA == "" {
		return errors.New("render receipt missing current bound input identity")
	}
	expected, err := verifyHFInputBinding(ctx, store, record)
	if err != nil {
		return err
	}
	h, err := renderIdentityJSON(expected)
	if err != nil || out.BindingSHA != h || !sameRecipeJSON(*out.Binding, expected) {
		return errors.New("render receipt inputs do not match the supplied scene, facts, or assets")
	}
	return nil
}
