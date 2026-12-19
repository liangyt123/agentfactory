package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/liangyt123/agentfactory/internal/storyplayback"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type qualifiedQwen struct {
	q             qwenEnvironment
	qualification string
	diagnostic    io.Writer
}

type localAestheticKey struct{}

func localAesthetic(ctx context.Context) *qualifiedQwen {
	q, _ := ctx.Value(localAestheticKey{}).(*qualifiedQwen)
	return q
}

func loadQualifiedQwen(ctx context.Context) (*qualifiedQwen, error) {
	env, err := checkedQwenEnvironment()
	if err != nil {
		return nil, err
	}
	r := runtimeRelease(ctx)
	raw, err := readDecision(os.Getenv("AF_LOCAL_AESTHETIC_QUALIFICATION"))
	pin := os.Getenv("AF_LOCAL_AESTHETIC_QUALIFICATION_SHA256")
	var q trialQualification
	if r == nil || err != nil || !canonicalEditorialHash(pin) || digest(raw) != pin ||
		decodeDecision(raw, &q) != nil || !q.valid(r.active.rule.Digest) {
		return nil, errors.New("selected template lacks a pinned real-model blind qualification; diagnostic inference may not release a film")
	}
	return &qualifiedQwen{q: env, qualification: pin}, nil
}

type qwenBeatChoice struct {
	Status         string                 `json:"status"`
	Reason         string                 `json:"reason"`
	Role           string                 `json:"role"`
	ReferenceID    *int                   `json:"reference_id"`
	CandidateFrame *int64                 `json:"candidate_frame"`
	ReferenceFrame *int64                 `json:"reference_frame"`
	Aspects        []storyplayback.Aspect `json:"comparisons"`
}

func reviewLocalAesthetics(ctx context.Context, store artifact.Store, q *qualifiedQwen, plan videoingest.EditingPlan, path, sha string, holdout bool, beats []storyplayback.Beat, editorial *paragraphVisualPlan) (storyPlaybackVerdict, error) {
	rel := runtimeRelease(ctx)
	var empty storyPlaybackVerdict
	if rel == nil || !isolatedReviewNetwork() || len(beats) == 0 || len(beats) > 40 || plan.SceneProgram == nil {
		return empty, errors.New("no qualified isolated template-specific reviewer or beat clock")
	}
	ref, witnesses, err := privateReferenceWitnesses(rel.active, os.Getenv("AF_PRIVATE_TEMPLATE_REVIEW_LIBRARY"))
	if err != nil {
		return empty, err
	}
	r := storyplayback.Receipt{Schema: storyplayback.LocalSchema, Reference: ref, Video: sha, Frames: plan.Frames, Holdout: holdout, Beats: beats}
	e := &storyplayback.LocalEvidence{ModelRevision: storyplayback.QwenRevision, Weights: storyplayback.QwenWeights,
		Worker: digest([]byte(qwenWorker)), Qualification: q.qualification}
	r.Local = e
	if q.diagnostic != nil {
		r.Schema = storyplayback.PrivateDiagnosticSchema
	}
	save := func(status, why string) (storyPlaybackVerdict, error) {
		r.Verdict.Access, r.Verdict.Status, r.Verdict.Reason = storyplayback.LocalAccess, status, why
		if q.diagnostic != nil {
			return r.Verdict, json.NewEncoder(q.diagnostic).Encode(r)
		}
		ref, err := saveJSON(ctx, store, r)
		if err == nil {
			r.Verdict.Receipt = &ref
		}
		return r.Verdict, err
	}
	e.Candidate, err = fullPhoneDecode(ctx, path, sha, plan.Frames)
	if err != nil {
		return save("uncertain", "Decoded candidate cannot establish real A/V coverage: "+err.Error())
	}
	root, err := os.MkdirTemp("", "af-private-aesthetic-")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(root)
	var refSpans [][]qwenSample
	offset := int64(15)
	if holdout {
		offset = 8
	}
	for i, w := range witnesses {
		c := ref.Clips[i]
		dir, err := os.MkdirTemp(root, "reference-")
		if err != nil {
			return empty, err
		}
		f := filepath.Join(dir, "reference.mp4")
		if err := os.WriteFile(f, w.Bytes, 0600); err != nil {
			return empty, err
		}
		d, err := fullPhoneDecode(ctx, f, c.SHA, c.End-c.Start)
		if err != nil {
			return save("uncertain", "Selected template witness could not fully decode in the A/V clock: "+err.Error())
		}
		e.Reference = append(e.Reference, d)
		at := min((c.End-c.Start)/3, max(0, c.End-c.Start-46))
		samples, err := phoneJPEGs(ctx, f, sampleClock(at, min(c.End-c.Start, at+46), offset), c.Start, dir)
		if err != nil {
			return save("uncertain", "Selected template has insufficient sampled visual evidence.")
		}
		refSpans = append(refSpans, samples)
	}
	p, err := startQwen(ctx, q.q)
	if err != nil {
		return save("uncertain", err.Error())
	}
	defer p.close()
	for i, b := range beats {
		if b.End-b.Start < 2 || b.End > plan.Frames || b.Start < 0 {
			return save("uncertain", "Missing exact visual frames for a spoken beat.")
		}
		dir, err := os.MkdirTemp(root, "candidate-")
		if err != nil {
			return empty, err
		}
		clock := sampleClock(b.Start, b.End, offset)
		for _, s := range plan.SceneProgram.Scenes {
			clock = append(clock, s.StartFrame-1, s.StartFrame, s.StartFrame+1, s.EndFrame-1)
		}
		for _, material := range plan.PrivateImageRanges {
			if f := material.Focus; f != nil {
				clock = append(clock, f.Start-1, f.Start, f.Start+f.Enter, f.Start+f.Enter+f.Hold-1)
			}
		}
		clock = sortedUniqueFrames(clock, b.Start, b.End)
		samples, err := phoneJPEGs(ctx, path, clock, 0, dir)
		if err != nil {
			return save("uncertain", "Actual candidate sample budget or extraction did not cover the spoken beat.")
		}
		v := labeledSequence("CANDIDATE", samples)
		for j, group := range refSpans {
			v = append(v, labeledSequence(fmt.Sprintf("REFERENCE ID %d", j), group)...)
		}
		fmt.Fprintf(os.Stderr, "Local sampled template comparison: beat %d/%d frames [%d,%d)\n", i+1, len(beats), b.Start, b.End)
		prompt := fmt.Sprintf("Use actual ordered phone pixels only, not equal topics. Match the CANDIDATE to a comparable role in one REFERENCE. Candidate intended role: %s. No audio. You cannot infer what is between samples. If the counterpart or evidence is unclear, return uncertain. Required dimensions %v. Return JSON {\"status\":\"pass|repair|uncertain\",\"reason\":\"visible fact\",\"role\":\"shared editorial role\",\"reference_id\":0,\"candidate_frame\":123,\"reference_frame\":11,\"comparisons\":[{\"dimension\":\"focal_hierarchy_and_space\",\"candidate_frame\":123,\"reference_frame\":11,\"result\":\"matches|intentional_improvement\",\"observed_reference\":\"visible feature\",\"observed_candidate\":\"different visible feature\",\"reason\":\"why this matches or improves\"}]}. Cite actual frame labels. For motion and story handoff include candidate_end_exclusive and reference_end_exclusive (last observed label plus one) to show change; do not invent motion. All six dimensions must have unique actual observations. Repair only for a directly visible issue; cite both frames.", editorial.Beats[i].Goal, storyplayback.Dimensions())
		var x qwenBeatChoice
		if err := p.ask(prompt, v, &x); err != nil {
			return save("uncertain", err.Error())
		}
		has := func(seq []qwenSample, f *int64) bool {
			return f != nil && slices.ContainsFunc(seq, func(s qwenSample) bool { return s.Frame == *f })
		}
		if (x.Status != "pass" && x.Status != "repair") || !latestMeaning(x.Role) || !latestMeaning(x.Reason) ||
			x.ReferenceID == nil || *x.ReferenceID < 0 || *x.ReferenceID >= len(refSpans) ||
			!has(samples, x.CandidateFrame) || !has(refSpans[*x.ReferenceID], x.ReferenceFrame) {
			return save("uncertain", "Verdict could not cite evidence from the actual candidate and comparable selected-reference role.")
		}
		k := *x.ReferenceID
		s := storyplayback.VisualSpan{ReferenceClip: k, Aspects: x.Aspects}
		for _, m := range samples {
			s.Media = append(s.Media, m.PhoneSample)
		}
		for _, m := range refSpans[k] {
			s.Reference = append(s.Reference, m.PhoneSample)
		}
		for j := range s.Aspects {
			s.Aspects[j].Role, s.Aspects[j].Witness = x.Role, ref.Clips[k].SHA
		}
		e.Spans = append(e.Spans, s)
		r.Verdict.Observations = append(r.Verdict.Observations, storyplayback.Observation{Frame: *x.CandidateFrame, Reason: x.Reason,
			Issue: x.Status == "repair", ReferenceClip: ref.Clips[k].SHA, ReferenceFrame: x.ReferenceFrame, Role: x.Role})
		if x.Status == "repair" {
			return save("repair", x.Reason)
		}
	}
	if err := checkMediaDigest(path, sha); err != nil {
		return save("uncertain", "Candidate bytes changed after sampled review.")
	}
	r.Verdict.Reference = ref.Digest()
	r.Verdict.Aspects = e.Spans[0].Aspects
	r.Verdict.Access, r.Verdict.Status = storyplayback.LocalAccess, "pass"
	r.Verdict.Reason = "Continuous media clocks decoded; separate sampled vision comparisons cite each beat. Audio semantics and subjective mix taste were not modeled."
	if !r.Accepted(sha, plan.Frames, holdout) && (q.diagnostic == nil || !r.DiagnosticVisualEvidence()) {
		return save("uncertain", "Candidate did not establish all beat-scoped sampled comparisons and decoded-media integrity.")
	}
	return save("pass", r.Verdict.Reason)
}

func coveredLocalScenes(ctx context.Context, store artifact.Store, scenes []videoingest.Scene, v storyPlaybackVerdict) ([]sceneVisualVerdict, error) {
	if v.Receipt == nil {
		return nil, errors.New("missing local split evidence")
	}
	r, err := artifact.ReadJSON[storyplayback.Receipt](ctx, store, *v.Receipt, maxArtifact)
	if err != nil || !r.Accepted(r.Video, r.Frames, r.Holdout) || r.Local == nil {
		return nil, errors.New("unbound local split evidence")
	}
	var out []sceneVisualVerdict
	for i, s := range scenes {
		var hashes []string
		for _, b := range r.Local.Spans {
			for _, f := range b.Media {
				if f.Frame >= s.StartFrame && f.Frame < s.EndFrame {
					hashes = append(hashes, f.SHA)
				}
			}
		}
		if len(hashes) < 2 {
			return unpassedSpokenStory(scenes, storyPlaybackVerdict{
				Status: "uncertain", Reason: "Scene lacks at least two actual visual observations; whole-audio decode cannot supply them.",
			}), nil
		}
		out = append(out, sceneVisualVerdict{Scene: i, Samples: hashes, Story: v.Receipt, StoryStatus: "pass",
			Composition: "pass", Relevance: "pass", Legibility: "pass", Style: "pass", Motion: "pass", Sound: "pass", Continuity: "pass",
			Reason: "Beat comparisons cover sampled scene pixels. Sound refers only to verified decoded track/timing, not model listening.",
		})
	}
	return out, nil
}
