package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const roughcutSeamSchema = "agentfactory.source-retake-seams/v1"

// The operator proposes a bounded correction on the original source clock.
// It is a request to remeasure and listen, not approval and not new ASR text.
type roughcutSeamManifest struct {
	Schema            string         `json:"schema"`
	SourceSHA         string         `json:"source_sha256"`
	TranscriptSHA     string         `json:"reviewed_transcript_sha256"`
	PriorAttempt      *artifact.Ref  `json:"prior_roughcut_attempt,omitempty"`
	ProjectedDecision *artifact.Ref  `json:"projected_cut_decision,omitempty"`
	Seams             []roughcutSeam `json:"seams"`
}
type roughcutSeam struct {
	CandidateID string `json:"candidate_id"`
	StartMS     int64  `json:"original_start_ms"`
	OldEndMS    int64  `json:"original_end_ms"`
	NewEndMS    int64  `json:"proposed_end_ms"`
}
type roughcutSeamVerdict struct {
	CandidateID string `json:"candidate_id"`
	Status      string `json:"status"`
	Reason      string `json:"reason"`
}
type roughcutSeamProof struct {
	Window  asrWindow               `json:"window"`
	Audio   artifact.Ref            `json:"actual_source_wav"`
	Verdict roughcutSeamVerdict     `json:"verdict"`
	Receipt externalDecisionReceipt `json:"receipt"`
}
type roughcutSeamEvidence struct {
	Manifest   roughcutSeamManifest `json:"manifest"`
	Approval   artifact.Ref         `json:"original_approval"`
	Hypotheses artifact.Ref         `json:"independent_hypotheses"`
	Proofs     []roughcutSeamProof  `json:"proofs"`
}

// Choose complete segments, including context to the right of the proposed
// end. Probe IDs are based on the original reviewed transcript, not output time.
func bindRoughcutSeams(plan videoingest.RoughCutPlan, approval videoingest.CutApproval, speech videoingest.Speech, m roughcutSeamManifest) ([]asrWindow, error) {
	if m.Schema != roughcutSeamSchema || m.SourceSHA != plan.Source.SHA256 || m.TranscriptSHA != plan.Transcript.SHA256 ||
		(m.PriorAttempt == nil) == (m.ProjectedDecision == nil) || plan.SourceReview == nil || plan.SeamReview != nil || len(m.Seams) == 0 || len(m.Seams) > 16 {
		return nil, errors.New("invalid seam authorization, source, transcript, or batch size")
	}
	tokens, err := videoingest.CutTokens(speech, plan.Source)
	if err != nil || !sameRecipeJSON(tokens, plan.Tokens) {
		return nil, errors.New("seam authorization differs from reviewed word ledger")
	}
	oldEDL, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
	if err != nil {
		return nil, err
	}
	var windows []asrWindow
	var lastEnd int64
	for _, s := range m.Seams {
		i := slices.IndexFunc(plan.Candidates, func(c videoingest.CutCandidate) bool { return c.ID == s.CandidateID })
		if i < 0 || !slices.Contains(approval.IDs, s.CandidateID) || s.StartMS < lastEnd || s.OldEndMS <= s.StartMS ||
			s.NewEndMS <= s.OldEndMS || s.NewEndMS-s.OldEndMS > 500 || s.NewEndMS > plan.Source.DurationMS {
			return nil, fmt.Errorf("%s: invalid, overlapping or unapproved seam", s.CandidateID)
		}
		c := plan.Candidates[i]
		if (c.Kind != "retake" && c.Kind != "semantic_retake") || len(c.Tokens) == 0 || len(c.Compare) == 0 ||
			c.Range.StartMS != s.StartMS || c.Range.EndMS != s.OldEndMS {
			return nil, fmt.Errorf("%s: seam must match the exact old lexical retake", s.CandidateID)
		}
		last := c.Tokens[len(c.Tokens)-1]
		if last < 0 || last >= len(tokens)-1 || s.NewEndMS+60 > tokens[last+1].StartMS {
			return nil, fmt.Errorf("%s: tail extension is not clear of the next source word", s.CandidateID)
		}
		next, err := seamNextRetainedWord(tokens, oldEDL.DeletedWords, last)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.CandidateID, err)
		}
		firstSeg, endSeg := tokens[last].Segment, next.Segment+1
		a := int64(math.Round(speech.Segments[firstSeg].Start * 1000))
		b := int64(math.Round(speech.Segments[endSeg-1].End * 1000))
		if a >= s.OldEndMS || b <= s.NewEndMS || b-a > 30000 {
			return nil, fmt.Errorf("%s: no bounded complete source recognition window", s.CandidateID)
		}
		windows = append(windows, asrWindow{First: firstSeg, End: endSeg, StartMS: a, EndMS: b})
		lastEnd = s.NewEndMS
	}
	return windows, nil
}

func seamNextRetainedWord(tokens []videoingest.CutToken, deleted []int, last int) (videoingest.CutToken, error) {
	for i := last + 1; i < len(tokens); i++ {
		if _, gone := slices.BinarySearch(deleted, i); !gone {
			return tokens[i], nil
		}
	}
	return videoingest.CutToken{}, errors.New("no following retained word; an independent tail edit is required")
}

func seamWAVBounds(firstMS, oldEndMS, newEndMS, nextWordEndMS, sourceEndMS int64) (int64, int64, error) {
	first := max(firstMS, oldEndMS-1600)
	end := max(newEndMS+1600, nextWordEndMS+450)
	if first >= oldEndMS || end > sourceEndMS || end-first > 12000 {
		return 0, 0, errors.New("bounded listening clip cannot cover the old seam and 450 ms past the following retained word")
	}
	return first * 30 / 1000, (end*30 + 999) / 1000, nil
}

func seamSpeechText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// Independent ASR protects the nearest original word and can veto additional
// speech at the boundary; the human audio verdict identifies the earlier tail.
// Extremely short residual syllables need not be recognized as text.
func validateSeamHypothesis(plan videoingest.RoughCutPlan, s roughcutSeam, w asrWindow, h asrHypothesis) error {
	if h.Window != w || len(h.Alternative) == 0 {
		return errors.New("independent seam recognition missing")
	}
	i := slices.IndexFunc(plan.Candidates, func(c videoingest.CutCandidate) bool { return c.ID == s.CandidateID })
	last := plan.Candidates[i].Tokens[len(plan.Candidates[i].Tokens)-1]
	oldTail := seamSpeechText(plan.Tokens[last].Text)
	next := seamSpeechText(plan.Tokens[last+1].Text)
	following := false
	for _, seg := range h.Alternative {
		for _, word := range seg.Words {
			t := seamSpeechText(word.Text)
			a, b := int64(math.Round(word.Start*1000)), int64(math.Round(word.End*1000))
			if b <= a || a < w.StartMS || b > w.EndMS {
				return errors.New("independent seam word clock outside request")
			}
			if t == "" {
				continue
			}
			if a < s.NewEndMS+40 && b > s.OldEndMS {
				if b > s.NewEndMS || (a >= s.OldEndMS && (t == next || b-a > 180 && !strings.HasSuffix(t, oldTail))) {
					return errors.New("independent ASR found unaccounted speech at the proposed splice")
				}
			}
			if a >= s.NewEndMS+40 && a <= plan.Tokens[last+1].StartMS+300 && next != "" && strings.HasPrefix(t, next) {
				following = true
			}
		}
	}
	if !following || oldTail == "" {
		return errors.New("independent ASR could not ground the protected next word")
	}
	return nil
}

func applyRoughcutSeams(plan videoingest.RoughCutPlan, approval videoingest.CutApproval, speech videoingest.Speech, e roughcutSeamEvidence, h []asrHypothesis, ref artifact.Ref) (videoingest.RoughCutPlan, error) {
	windows, err := bindRoughcutSeams(plan, approval, speech, e.Manifest)
	if err != nil {
		return plan, err
	}
	if len(e.Proofs) != len(windows) || len(h) != len(windows) || ref.Validate() != nil {
		return plan, errors.New("incomplete seam evidence")
	}
	old, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
	if err != nil {
		return plan, err
	}
	out := plan
	out.Candidates = slices.Clone(plan.Candidates)
	for i, s := range e.Manifest.Seams {
		p := e.Proofs[i]
		if p.Window != windows[i] || p.Audio.Validate() != nil || p.Audio.MediaType != "audio/wav" ||
			p.Verdict.CandidateID != s.CandidateID || p.Verdict.Status != "verified_old_tail" ||
			strings.TrimSpace(p.Verdict.Reason) == "" || len(p.Verdict.Reason) > asrReviewReasonMaxBytes ||
			p.Receipt.ID == "" || len(p.Receipt.RequestSHA256) != 64 || len(p.Receipt.ResponseSHA256) != 64 || p.Receipt.Reviewer == "" {
			return plan, fmt.Errorf("%s: no exact bound actual-audio seam verdict", s.CandidateID)
		}
		if err := validateSeamHypothesis(plan, s, windows[i], h[i]); err != nil {
			return plan, fmt.Errorf("%s: %w", s.CandidateID, err)
		}
		k := slices.IndexFunc(out.Candidates, func(c videoingest.CutCandidate) bool { return c.ID == s.CandidateID })
		out.Candidates[k].Range.EndMS = s.NewEndMS
		out.Candidates[k].AcousticFrames = nil
	}
	newEDL, err := videoingest.BuildRoughCutEDL(out, approval.IDs)
	if err != nil {
		return plan, err
	}
	if err := ensureSeamsOnly(old, newEDL, e.Manifest.Seams); err != nil {
		return plan, err
	}
	out.SeamReview = &ref
	return out, nil
}

// Compare original-source deletion ranges, not output ordinals (which must
// shift after a successful removal). The sample-vs-frame method cannot change
// silently, even when a new round otherwise passes structural validation.
func ensureSeamsOnly(old, next videoingest.RoughCutEDL, patches []roughcutSeam) error {
	ranges := func(e videoingest.RoughCutEDL) []videoingest.SampleRange {
		if len(e.DeleteAudio) != 0 {
			return e.DeleteAudio
		}
		out := make([]videoingest.SampleRange, len(e.Delete))
		for i, f := range e.Delete {
			out[i] = videoingest.SampleRange{Start: f.Start * 1600, End: f.End * 1600}
		}
		return out
	}
	a, b := ranges(old), ranges(next)
	if len(a) != len(b) || (len(old.DeleteAudio) == 0) != (len(next.DeleteAudio) == 0) || !slices.Equal(old.DeletedWords, next.DeletedWords) {
		return errors.New("seam correction changed unrelated editorial decisions or clock method")
	}
	matched := make(map[string]bool)
	for i := range a {
		if a[i] == b[i] {
			continue
		}
		found := false
		for _, s := range patches {
			start, end, updated := s.StartMS*48, s.OldEndMS*48, s.NewEndMS*48
			if len(old.DeleteAudio) == 0 {
				start = s.StartMS * 30 / 1000 * 1600
				end = (s.OldEndMS*30 + 999) / 1000 * 1600
				updated = (s.NewEndMS*30 + 999) / 1000 * 1600
			}
			if a[i].Start != start || a[i].End != end || b[i].Start != start || b[i].End != updated || matched[s.CandidateID] {
				continue
			}
			found, matched[s.CandidateID] = true, true
			break
		}
		if !found {
			return errors.New("seam correction moved a non-authorized source boundary")
		}
	}
	if len(matched) != len(patches) {
		return errors.New("seam correction did not change every authorized edge")
	}
	return nil
}

// This creates a NEW plan and approval, not a new approval of old output.
// The ordinary roughcut render, independent ASR and publication audits follow.
func reviewRoughcutSeams(ctx context.Context, store artifact.Store, p *decisionProvider, python, model, sourcePath, root, path string,
	source videoingest.Source, reviewed artifact.Ref) (videoingest.RoughCutPlan, artifact.Ref, videoingest.CutApproval, error) {
	var plan videoingest.RoughCutPlan
	var approval videoingest.CutApproval
	var empty artifact.Ref
	var m roughcutSeamManifest
	if p == nil || p.kind != "external" {
		return plan, empty, approval, errors.New("seam review requires actual audio-capable external review")
	}
	if err := decodeCutFile(path, &m); err != nil {
		return plan, empty, approval, err
	}
	old, plan, approval, err := loadRoughcutSeamPrior(ctx, store, m)
	if err != nil || plan.Source != source || plan.Transcript != reviewed || approval.RuntimeCatalog != nil || approval.RuntimePolicy != nil {
		return plan, empty, approval, errors.New("prior seam decision differs from approved original source or reviewed ASR")
	}
	speech, err := artifact.ReadJSON[videoingest.Speech](ctx, store, reviewed, maxArtifact)
	if err != nil {
		return plan, empty, approval, err
	}
	windows, err := bindRoughcutSeams(plan, approval, speech, m)
	if err != nil {
		return plan, empty, approval, err
	}
	h, err := recognizeASRWindows(ctx, python, model, sourcePath, filepath.Join(root, "source-seam-asr"), speech, windows, asrWindowBatchLimit)
	if err != nil {
		return plan, empty, approval, err
	}
	if len(h) != len(windows) {
		return plan, empty, approval, errors.New("incomplete local seam ASR")
	}
	measured, err := saveJSON(ctx, store, h)
	if err != nil {
		return plan, empty, approval, err
	}
	proofs, err := parallelDecisions(ctx, p, len(windows), func(ctx context.Context, i int) (roughcutSeamProof, error) {
		w, patch := windows[i], m.Seams[i]
		var proof roughcutSeamProof
		if err := validateSeamHypothesis(plan, patch, w, h[i]); err != nil {
			return proof, fmt.Errorf("%s: %w", patch.CandidateID, err)
		}
		k := slices.IndexFunc(plan.Candidates, func(c videoingest.CutCandidate) bool { return c.ID == patch.CandidateID })
		last := plan.Candidates[k].Tokens[len(plan.Candidates[k].Tokens)-1]
		next, err := seamNextRetainedWord(plan.Tokens, old.EDL.DeletedWords, last)
		if err != nil {
			return proof, err
		}
		a, b, err := seamWAVBounds(w.StartMS, patch.OldEndMS, patch.NewEndMS, next.EndMS, plan.Source.DurationMS)
		if err != nil {
			return proof, fmt.Errorf("%s: %w", patch.CandidateID, err)
		}
		raw, err := captionAudio(ctx, sourcePath, a, b)
		if err != nil {
			return proof, err
		}
		clip, err := store.Put(ctx, bytes.NewReader(raw), "audio/wav")
		if err != nil {
			return proof, err
		}
		proof.Window, proof.Audio = w, clip
		spec := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "source_retake_seam", Constraints: map[string]any{
			"candidate_id": patch.CandidateID, "status_values": []string{"verified_old_tail", "uncertain", "reject"}, "reason_max_bytes": asrReviewReasonMaxBytes,
		}}
		input, err := decisionInput(map[string]any{"source_sha256": m.SourceSHA, "reviewed_transcript_sha256": m.TranscriptSHA,
			"seam": patch, "actual_wav": clip, "wav_source_start_frame": a, "wav_source_end_frame": b, "nearest_original_word": plan.Tokens[last+1], "following_retained_word": next,
			"reviewed_segments": speech.Segments[w.First:w.End], "independent_recognition": h[i]}, spec)
		if err != nil {
			return proof, err
		}
		prompt := "Listen to the actual ORIGINAL source WAV before judging this narrowly proposed right-edge change to an already-reviewed retake. Coordinates are source milliseconds, not output time. Verify that the added interval removes only the audible tail of the earlier discarded take and adjacent gap, without removing any later spoken syllable or needed context; the next take must begin intact. The `nearest_original_word` may itself be dropped by a separate approved cut; the `following_retained_word` is separately identified, and the WAV includes it. Listen through that retained word. Text ASR can support where the following words begin, not replace listening. Do not approve an unrelated filler, a pause-only speed edit, a clipped next word, or an ambiguous interval. If you cannot hear the WAV, return uncertain. Return {candidate_id,status,reason}; status verified_old_tail only when heard and safe, reject when unsafe, otherwise uncertain. No timestamps, text substitutions, or altered candidate ID. INPUT:\n" + string(input)
		result, err := externalMediaDecisionWithReceipt(ctx, p, "source-asr-seam-review", prompt, []decisionMedia{{Bytes: raw, Type: "audio/wav", Role: "original source retake seam and later protected speech"}},
			func(v roughcutSeamVerdict) error {
				if v.CandidateID != patch.CandidateID || (v.Status != "verified_old_tail" && v.Status != "uncertain" && v.Status != "reject") ||
					strings.TrimSpace(v.Reason) == "" || len(v.Reason) > asrReviewReasonMaxBytes {
					return errors.New("invalid source seam verdict")
				}
				return nil
			}, &proof.Receipt, spec)
		proof.Verdict = result
		return proof, err
	})
	if err != nil {
		return plan, empty, approval, err
	}
	after, err := videoingest.RoughCutSource(ctx, sourcePath, videoingest.FFmpegToolchain{})
	if err != nil || after != source {
		return plan, empty, approval, errors.New("source changed during seam review")
	}
	e := roughcutSeamEvidence{Manifest: m, Approval: old.Approval, Hypotheses: measured, Proofs: proofs}
	ref, err := saveJSON(ctx, store, e)
	if err != nil {
		return plan, empty, approval, err
	}
	out, err := applyRoughcutSeams(plan, approval, speech, e, h, ref)
	if err != nil {
		return plan, empty, approval, err
	}
	next, err := saveJSON(ctx, store, out)
	if err != nil {
		return plan, empty, approval, err
	}
	approval.Plan = next
	return out, next, approval, writeLocalVideoJSON(filepath.Join(root, "roughcut-seam-review-ref.json"), ref)
}

func replayRoughcutSeams(ctx context.Context, store artifact.Store, plan videoingest.RoughCutPlan, speech videoingest.Speech,
	ref artifact.Ref) (videoingest.RoughCutPlan, error) {
	e, err := artifact.ReadJSON[roughcutSeamEvidence](ctx, store, ref, maxArtifact)
	if err != nil {
		return plan, err
	}
	d, original, a, err := loadRoughcutSeamPrior(ctx, store, e.Manifest)
	if err != nil || d.Approval != e.Approval || !sameRoughcutPlanExceptToolVersions(plan, original) {
		return plan, errors.New("seam replay original source plan differs")
	}
	h, err := artifact.ReadJSON[[]asrHypothesis](ctx, store, e.Hypotheses, maxArtifact)
	if err != nil {
		return plan, err
	}
	for _, proof := range e.Proofs {
		r, err := store.Open(ctx, proof.Audio)
		if err != nil {
			return plan, err
		}
		if err = r.Close(); err != nil {
			return plan, err
		}
	}
	return applyRoughcutSeams(plan, a, speech, e, h, ref)
}

// The first-run scan can stop before producing a flawed render. That case
// references the precise projected/structurally approved cut instead of
// pretending that an earlier output was accepted.
func loadRoughcutSeamPrior(ctx context.Context, store artifact.Store, m roughcutSeamManifest) (cutDecisionArtifact, videoingest.RoughCutPlan, videoingest.CutApproval, error) {
	if (m.PriorAttempt == nil) == (m.ProjectedDecision == nil) {
		return cutDecisionArtifact{}, videoingest.RoughCutPlan{}, videoingest.CutApproval{}, errors.New("exactly one original seam decision is required")
	}
	if m.ProjectedDecision != nil {
		return loadCutDecision(ctx, store, *m.ProjectedDecision)
	}
	a, err := artifact.ReadJSON[autoCutAttempt](ctx, store, *m.PriorAttempt, maxArtifact)
	if err != nil || a.Audit.Status != "clean" {
		return cutDecisionArtifact{}, videoingest.RoughCutPlan{}, videoingest.CutApproval{}, errors.New("seam review requires prior clean actual roughcut")
	}
	r, err := capabilityRef(a.Results["decision"], "decision")
	if err != nil {
		return cutDecisionArtifact{}, videoingest.RoughCutPlan{}, videoingest.CutApproval{}, err
	}
	d, p, approval, err := loadCutDecision(ctx, store, r)
	if err == nil && d.Approval != a.Approval {
		err = errors.New("seam decision differs from prior actual attempt")
	}
	return d, p, approval, err
}
