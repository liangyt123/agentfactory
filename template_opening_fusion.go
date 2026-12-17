package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const openingFusionSchema = "agentfactory.template-opening-fusion/v1"
const openingClockSchema = "agentfactory.approved-template-opening-clock/v1"

type approvedOpeningClock struct {
	Schema       string          `json:"schema"`
	ReferenceSHA string          `json:"reference_sha256"`
	TargetSHA    string          `json:"target_sha256"`
	Approval     string          `json:"approval"`
	Target       narrativeTarget `json:"target"`
}
type openingFusionProof struct {
	Schema        string       `json:"schema"`
	ReferenceSHA  string       `json:"reference_sha256"`
	VisualRequest artifact.Ref `json:"visual_request"`
	VisualReceipt artifact.Ref `json:"visual_receipt"`
	ApprovedClock artifact.Ref `json:"approved_clock"`
	RoleReceipt   artifact.Ref `json:"role_receipt"`
}
type fusedOpeningOutput struct {
	Reference       string                        `json:"reference_sha256"`
	RegistrationRef artifact.Ref                  `json:"registration_ref"`
	Rule            *templaterules.NarrativeGroup `json:"opening_group"`
}

// Only observed layout/continuity structures are eligible, never a fabricated
// role or the reference's subject. The role classifier establishes discourse;
// visual evidence establishes presentation. They retain separate clocks.
func openingRoleObservation(role string, o openingObservation) bool {
	switch role {
	case "claim":
		return o.Before == "presenter_full" && o.After == "presenter_full" && o.Transition == "unknown"
	case "reported_claim":
		return o.Before == "presenter_full" && o.After == "subject_full" && (o.Transition == "cut" || o.Transition == "sampled_change")
	case "reframe":
		return o.Before == "subject_full" && o.After == "subject_with_presenter" && o.SubjectContinuity == "same_visible_subject" && o.Transition == "sampled_change"
	case "viewer_stakes":
		return o.Before == "subject_with_presenter" && o.After == "presenter_full" && (o.Transition == "cut" || o.Transition == "sampled_change")
	}
	return false
}

func bindOpeningFusion(v openingRequest, r openingReceipt, clock approvedOpeningClock, role narrativeClassifierReceipt) ([]templaterules.NarrativeStep, []string, error) {
	if clock.Schema != openingClockSchema || clock.ReferenceSHA != v.SourceSHA || clock.Approval != "editor_approved" || clock.Target.Frames > int64(v.Frames) {
		return nil, nil, errors.New("approved opening clock is not bound to this reviewed reference window")
	}
	targetHash, e := narrativeTargetDigest(clock.Target)
	if e != nil || targetHash != clock.TargetSHA {
		return nil, nil, errors.New("approved opening target clock digest mismatch")
	}
	req, idx, e := classifyNarrative(clock.Target)
	if e != nil {
		return nil, nil, e
	}
	if role.Schema != autoNarrativeSchema || role.RequestSHA256 != req.RequestSHA256 {
		return nil, nil, errors.New("opening role receipt not bound to exactly this approved clock and current classifier request")
	}
	bound, e := bindNarrativeRoles(clock.Target, idx, role.Result)
	if e != nil {
		return nil, nil, e
	}
	if len(bound.Beats) == 0 {
		return nil, nil, errors.New("opening narrative is unknown; do not register an invented structure")
	}
	if len(r.Result.Observations) != len(v.Candidates) {
		return nil, nil, errors.New("opening visual receipt coverage mismatch")
	}
	byRole := map[string]int{}
	for i, b := range bound.Beats {
		byRole[b.Role] = i
	}
	var steps []templaterules.NarrativeStep
	unknown := []string{"subsequent_groups", "empirical_transition_timing"}
	last := -1
	reportMatched := false
	for _, step := range templaterules.FusedOpeningSteps() {
		index, ok := byRole[step.Role]
		if !ok || step.Role == "reframe" && !reportMatched {
			unknown = append(unknown, step.Role)
			continue
		}
		b := bound.Beats[index]
		earliest := clock.Target.Cues[b.Cue].StartFrame
		if span := role.Result.Roles[index].Evidence; len(span) > 0 {
			earliest = clock.Target.Cues[idx[span[0].Cue].Cue].StartFrame
		}
		upper := int64(v.Frames)
		if index+1 < len(bound.Beats) {
			upper = clock.Target.Words[bound.Beats[index+1].First].At
		}
		match, distance := -1, 151
		for j := last + 1; j < len(v.Candidates); j++ {
			c, o := v.Candidates[j], r.Result.Observations[j]
			if len(c.Samples) == 0 || o.ID != c.ID || !openingRoleObservation(step.Role, o) {
				continue
			}
			x := c.Samples[min(2, len(c.Samples)-1)].Frame
			if int64(x) >= upper || step.Role == "claim" && (c.Kind != "anchor" || x != 0) {
				continue
			}
			// Template presentation may anticipate a semantic pivot. The role may
			// refer to the nearby observed arrangement, but no visual frame becomes
			// a target reveal time. The verified target word/cue clock owns timing.
			d := absOpening(x - int(earliest))
			if d < distance {
				match, distance = j, d
			}
		}
		if match < 0 {
			unknown = append(unknown, step.Role)
			continue
		}
		steps = append(steps, step)
		last = match
		if step.Role == "reported_claim" {
			reportMatched = true
		}
	}
	if len(steps) == 0 || steps[0].Role != "claim" {
		return nil, nil, errors.New("opening claim has no independently verified presenter anchor")
	}
	return steps, unknown, nil
}

func readOpeningFusionPart[T any](ctx context.Context, store artifact.Store, ref artifact.Ref, limit int64) (T, error) {
	var x T
	data, e := readProductionBlob(ctx, store, ref, limit)
	if e != nil || ref.MediaType != "application/json" || digest(data) != ref.SHA256 {
		return x, errors.New("opening fusion evidence is missing or changed")
	}
	if e = decodeNarrative(data, &x); e != nil {
		return x, e
	}
	return x, nil
}

func buildFusedOpening(ctx context.Context, store artifact.Store, ref artifact.Ref, expectedSHA string) (*templaterules.NarrativeGroup, error) {
	p, e := readOpeningFusionPart[openingFusionProof](ctx, store, ref, 16<<10)
	if e != nil {
		return nil, e
	}
	if p.Schema != openingFusionSchema || p.ReferenceSHA != expectedSHA {
		return nil, errors.New("opening fusion proof does not belong to the registered reference")
	}
	v, e := readOpeningFusionPart[openingRequest](ctx, store, p.VisualRequest, 64<<10)
	if e != nil {
		return nil, e
	}
	r, e := readOpeningFusionPart[openingReceipt](ctx, store, p.VisualReceipt, 32<<10)
	if e != nil {
		return nil, e
	}
	if v.SourceSHA != p.ReferenceSHA {
		return nil, errors.New("opening visual request source substitution")
	}
	if e = verifyOpening(ctx, store, v, r); e != nil {
		return nil, e
	}
	clock, e := readOpeningFusionPart[approvedOpeningClock](ctx, store, p.ApprovedClock, 2<<20)
	if e != nil {
		return nil, e
	}
	role, e := readOpeningFusionPart[narrativeClassifierReceipt](ctx, store, p.RoleReceipt, 32<<10)
	if e != nil {
		return nil, e
	}
	steps, unknown, e := bindOpeningFusion(v, r, clock, role)
	if e != nil {
		return nil, e
	}
	return &templaterules.NarrativeGroup{Policy: templaterules.NarrativeFusedOpening, Evidence: narrativeRuleRef(ref), Steps: steps, Unrecorded: unknown}, nil
}

func runOpeningFusion(args []string, w io.Writer) error {
	f := flag.NewFlagSet("template-opening-fuse", flag.ContinueOnError)
	source := f.String("template", "", "the exact local reference media")
	cas := f.String("artifacts", "", "private CAS root")
	request := f.String("visual-request", "", "C1 opening evidence request")
	visual := f.String("visual-response", "", "unchanged C1 visual response")
	clock := f.String("approved-clock", "", "editor-approved reference/clock binding JSON")
	role := f.String("role-response", "", "unchanged B2 role response, wrapped in its current request identity")
	if e := f.Parse(args); e != nil {
		if errors.Is(e, flag.ErrHelp) {
			return nil
		}
		return e
	}
	if f.NArg() != 0 || *source == "" || *cas == "" || *request == "" || *visual == "" || *clock == "" || *role == "" {
		return errors.New("fusion requires same local template, private CAS, C1 request/response, approved clock and B2 receipt")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, e := artifact.NewFilesystem(*cas, maxArtifact)
	if e != nil {
		return e
	}
	var v openingEnvelope
	var r openingReceipt
	var a approvedOpeningClock
	var s narrativeClassifierReceipt
	if e = readNarrativeFile(*request, 64<<10, &v); e != nil {
		return e
	}
	if e = readNarrativeFile(*visual, 32<<10, &r); e != nil {
		return e
	}
	if e = readNarrativeFile(*clock, 2<<20, &a); e != nil {
		return e
	}
	if e = readNarrativeFile(*role, 32<<10, &s); e != nil {
		return e
	}
	measured, e := requestOpening(ctx, store, *source)
	if e != nil {
		return e
	}
	if !sameRecipeJSON(measured, v.openingRequest) || !sameRecipeJSON(v.Prompt, publicOpeningPrompt(measured)) {
		return errors.New("opening evidence request does not match local remeasurement")
	}
	if e = verifyOpening(ctx, store, v.openingRequest, r); e != nil {
		return e
	}
	if _, _, e = bindOpeningFusion(v.openingRequest, r, a, s); e != nil {
		return e
	}
	p := openingFusionProof{Schema: openingFusionSchema, ReferenceSHA: measured.SourceSHA}
	p.VisualRequest, e = saveJSON(ctx, store, v.openingRequest)
	if e != nil {
		return e
	}
	p.VisualReceipt, e = saveJSON(ctx, store, r)
	if e != nil {
		return e
	}
	p.ApprovedClock, e = saveJSON(ctx, store, a)
	if e != nil {
		return e
	}
	p.RoleReceipt, e = saveJSON(ctx, store, s)
	if e != nil {
		return e
	}
	ref, e := saveJSON(ctx, store, p)
	if e != nil {
		return e
	}
	out, e := buildFusedOpening(ctx, store, ref, measured.SourceSHA)
	if e != nil {
		return e
	}
	return json.NewEncoder(w).Encode(fusedOpeningOutput{measured.SourceSHA, ref, out})
}
