package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type sourceSeamScreenProof struct {
	Signal  videoingest.RetakeSeamSignal `json:"acoustic_hint"`
	Audio   artifact.Ref                 `json:"actual_source_wav"`
	Verdict roughcutSeamVerdict          `json:"verdict"`
	Receipt externalDecisionReceipt      `json:"receipt"`
}
type sourceSeamScreenResult struct {
	Schema        string                         `json:"schema"`
	SourceSHA     string                         `json:"source_sha256"`
	TranscriptSHA string                         `json:"reviewed_transcript_sha256"`
	Cut           artifact.Ref                   `json:"projected_cut_decision"`
	Signals       []videoingest.RetakeSeamSignal `json:"signals"`
	Reviews       []sourceSeamScreenProof        `json:"reviews"`
}

// A listening result permits only a proposal for the independent seam
// verifier. Missing or mixed evidence stops the whole batch before render.
func (r sourceSeamScreenResult) repairProposal() (*roughcutSeamManifest, error) {
	if len(r.Signals) != len(r.Reviews) || len(r.Signals) > 16 {
		return nil, errors.New("incomplete source seam screen")
	}
	m := roughcutSeamManifest{Schema: roughcutSeamSchema, SourceSHA: r.SourceSHA, TranscriptSHA: r.TranscriptSHA, ProjectedDecision: &r.Cut}
	for i, proof := range r.Reviews {
		s := r.Signals[i]
		if !reflect.DeepEqual(s, proof.Signal) || proof.Verdict.CandidateID != s.CandidateID ||
			proof.Audio.Validate() != nil || proof.Audio.MediaType != "audio/wav" || proof.Receipt.ID == "" ||
			!validDecisionSHA256(proof.Receipt.RequestSHA256) || !validDecisionSHA256(proof.Receipt.ResponseSHA256) {
			return nil, errors.New("unbound source seam evidence")
		}
		if proof.Verdict.Status == "intact" {
			continue
		}
		ms, ok := s.QuietEdgeMS()
		if proof.Verdict.Status != "old_tail" || !ok {
			return nil, fmt.Errorf("source seam %s is %s without a clear next-word guard; see source-retake-seam-screen.json", s.CandidateID, proof.Verdict.Status)
		}
		m.Seams = append(m.Seams, roughcutSeam{CandidateID: s.CandidateID, StartMS: s.StartMS, OldEndMS: s.EndMS, NewEndMS: ms})
	}
	if len(m.Seams) == 0 {
		return nil, nil
	}
	return &m, nil
}

func screenOriginalRetakeSeams(ctx context.Context, store artifact.Store, p *decisionProvider, sourcePath, root string,
	plan videoingest.RoughCutPlan, planRef artifact.Ref, approval videoingest.CutApproval, approvalRef artifact.Ref) (*roughcutSeamManifest, error) {
	edl, err := videoingest.BuildRoughCutEDL(plan, approval.IDs)
	if err != nil {
		return nil, err
	}
	d, err := saveJSON(ctx, store, cutDecisionArtifact{SchemaVersion: "agentfactory.cut-decision/v1", Plan: planRef, Approval: approvalRef, EDL: edl})
	if err != nil {
		return nil, err
	}
	result := sourceSeamScreenResult{Schema: "agentfactory.source-retake-seam-screen/v1", SourceSHA: plan.Source.SHA256,
		TranscriptSHA: plan.Transcript.SHA256, Cut: d, Signals: []videoingest.RetakeSeamSignal{}, Reviews: []sourceSeamScreenProof{}}
	report := func() error {
		return writeLocalVideoJSON(filepath.Join(root, "source-retake-seam-screen.json"), result)
	}
	signals, err := videoingest.ScreenRoughcutRetakeSeams(ctx, sourcePath, videoingest.FFmpegToolchain{}, plan, approval.IDs)
	if err != nil {
		return nil, err
	}
	result.Signals = append(result.Signals, signals...)
	if err := report(); err != nil {
		return nil, err
	}
	if len(signals) == 0 {
		return nil, nil
	}
	if len(signals) > 16 {
		return nil, errors.New("too many flagged seams for this bounded batch; inspect the preflight report")
	}
	if p == nil || p.kind != "external" {
		return nil, errors.New("flagged source seams need an actual audio reviewer")
	}
	result.Reviews, err = parallelDecisions(ctx, p, len(signals), func(ctx context.Context, i int) (sourceSeamScreenProof, error) {
		s := signals[i]
		proof := sourceSeamScreenProof{Signal: s}
		a, b := max(0, s.RightMS-1400), min(plan.Source.DurationMS, max(s.NextWordMS+850, s.RightMS+1350))
		raw, err := captionAudio(ctx, sourcePath, a*30/1000, (b*30+999)/1000)
		if err != nil {
			return proof, err
		}
		proof.Audio, err = store.Put(ctx, bytes.NewReader(raw), "audio/wav")
		if err != nil {
			return proof, err
		}
		spec := decisionSpecification{Schema: "agentfactory.decision-spec/v1", OutputKind: "source_retake_seam_screen", Constraints: map[string]any{
			"candidate_id": s.CandidateID, "status_values": []string{"intact", "old_tail", "uncertain"}, "reason_max_bytes": asrReviewReasonMaxBytes,
		}}
		input, err := decisionInput(map[string]any{"source_sha256": result.SourceSHA, "reviewed_transcript_sha256": result.TranscriptSHA,
			"signal": s, "wav_source_start_frame": a * 30 / 1000, "wav_source_end_frame": (b*30 + 999) / 1000, "actual_wav": proof.Audio}, spec)
		if err != nil {
			return proof, err
		}
		prompt := "Listen to the actual original source WAV. Judge only the retained right edge of a proposed earlier-retake cut, identified in source milliseconds and with the attached clip origin. Threshold and ASR are hints, not evidence of speech identity. Return old_tail only if the retained edge audibly keeps a syllable from the earlier discarded take. Ordinary room noise, inhalation, or the intact new utterance is intact for this question. Mark uncertain if the audio cannot be heard or you cannot tell; do not infer from the numbers. Never propose new timestamps or edits. Return {candidate_id,status,reason}. INPUT:\n" + string(input)
		proof.Verdict, err = externalMediaDecisionWithReceipt(ctx, p, "source-retake-seam-screen", prompt, []decisionMedia{{Bytes: raw, Type: "audio/wav", Role: "original source at a flagged retake edge"}},
			func(v roughcutSeamVerdict) error {
				if v.CandidateID != s.CandidateID || (v.Status != "old_tail" && v.Status != "intact" && v.Status != "uncertain") ||
					strings.TrimSpace(v.Reason) == "" || len(v.Reason) > asrReviewReasonMaxBytes {
					return errors.New("invalid source seam screen verdict")
				}
				return nil
			}, &proof.Receipt, spec)
		return proof, err
	})
	if err != nil {
		return nil, err
	}
	after, err := videoingest.RoughCutSource(ctx, sourcePath, videoingest.FFmpegToolchain{})
	if err != nil || after != plan.Source {
		return nil, errors.New("source changed during listening")
	}
	if err := report(); err != nil {
		return nil, err
	}
	return result.repairProposal()
}
