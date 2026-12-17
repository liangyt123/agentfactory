package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type templateAnalysisResume struct {
	checkpoint videoTemplateCheckpoint
	profile    templateReference
	journals   map[string]map[string][]byte
}

const templateInheritedDecisions = "resumed-decisions"
const acceptedLiveDecisionScope = "validated response contract, not authenticated model identity"

var templateAnalysisDecisionID = regexp.MustCompile(`^[0-9]{6}-(template-visual|reference-motion)-(review|correction)$`)

func loadTemplateAnalysisResume(ctx context.Context, store artifact.Store, prior, output, source string) (templateAnalysisResume, error) {
	var out templateAnalysisResume
	if !filepath.IsAbs(prior) || filepath.Clean(prior) != prior {
		return out, errors.New("resume-analysis requires an absolute canonical prior directory")
	}
	real, e := filepath.EvalSymlinks(prior)
	if e != nil || real != prior {
		return out, errors.New("resume-analysis requires an existing private non-symlink directory")
	}
	if st, e := os.Lstat(prior); e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return out, errors.New("resume-analysis requires an existing private directory")
	}
	parent, e := filepath.EvalSymlinks(filepath.Dir(output))
	if e != nil || parent != filepath.Dir(output) {
		return out, errors.New("resume output must have a canonical existing parent")
	}
	if output == prior || strings.HasPrefix(output, prior+string(filepath.Separator)) {
		return out, errors.New("resume requires a fresh output outside the prior directory")
	}
	if _, e = os.Lstat(output); !errors.Is(e, os.ErrNotExist) {
		return out, errors.New("resume output already exists or cannot be checked")
	}
	src, err := videoingest.RoughCutSource(ctx, source, videoingest.FFmpegToolchain{})
	if err != nil {
		return out, fmt.Errorf("identify reference for resume: %w", err)
	}
	for _, file := range []string{videoResumeTemplateProfileFile, videoResumeTemplateMotionFile, videoResumeTemplateVisualFile, videoResumeTemplateMeasuredFile} {
		cp, err := readVideoTemplateCheckpoint(filepath.Join(prior, file))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return out, fmt.Errorf("read latest template analysis checkpoint: %w", err)
		}
		if cp.TemplateSHA != src.SHA256 || cp.Profile.MediaType != "application/json" {
			return out, errors.New("template checkpoint is not for the supplied source")
		}
		raw, err := readProductionBlob(ctx, store, cp.Profile, maxArtifact)
		if err != nil {
			return out, fmt.Errorf("read checkpoint from original private CAS: %w", err)
		}
		if err = json.Unmarshal(raw, &out.profile); err != nil {
			return out, err
		}
		out.checkpoint = cp
		out.journals = make(map[string]map[string][]byte)
		if err = out.validate(ctx, store, prior, src); err != nil {
			return out, fmt.Errorf("reject latest template analysis checkpoint %s: %w", cp.Stage, err)
		}
		return out, nil
	}
	return out, errors.New("no completed template analysis checkpoint in prior directory")
}

func (u *templateAnalysisResume) validate(ctx context.Context, store artifact.Store, prior string, src videoingest.Source) error {
	p, stage := u.profile, u.checkpoint.Stage
	if err := validateVideoTemplateCheckpoint(stage, p, false); err != nil {
		return err
	}
	if p.Rhythm.SourceSHA != src.SHA256 || p.Rhythm.Samples < 4 || p.Rhythm.Samples > 7201 || p.Cuts.SchemaVersion != "agentfactory.hyperframes-measure/v1" ||
		p.Cuts.Version != videoingest.HyperFramesVersion || p.Cuts.Kind != "cuts" || p.Cuts.Status != "provider_observation_unverified" || p.Wiki != nil || p.WikiStatus != "" ||
		len(p.Evidence)+len(p.KnowledgeFacts)+len(p.Unknowns)+len(p.Failures) > 0 {
		return errors.New("incompatible standalone analysis checkpoint")
	}
	if _, err := readLearningWiki(ctx, store, p.LearningWiki); err != nil {
		return err
	}
	median, cadence, flashes, err := projectReferenceCuts(p.Cuts.Observation)
	if err != nil || median != p.ShotFrames || flashes != p.FlashCount || !sameRecipeJSON(cadence, p.ShotCadence) {
		return errors.New("template shot evidence does not match its measured projection")
	}
	if stage == "measured" {
		return nil
	}
	frames := src.DurationMS * 30 / 1000
	if frames < 30 || len(p.Visual.Stills) != 18 || p.Visual.ReviewProtocol != "template-finding-review/v1" {
		return errors.New("resume requires complete current visual evidence")
	}
	refs := make([]artifact.Ref, 0, 18)
	for i, still := range p.Visual.Stills {
		center := int64(2*(i/3)+1) * frames / 12
		if still.Frame != min(frames-1, max(int64(0), center+int64(i%3-1)*8)) || still.Image.MediaType != "image/jpeg" {
			return errors.New("visual still differs from source sampling clock")
		}
		if err = readStudyArtifact(ctx, store, still.Image); err != nil {
			return err
		}
		refs = append(refs, still.Image)
	}
	visualDraft := make([]templateFindingReviewItem, len(p.Visual.Findings))
	for i, f := range p.Visual.Findings {
		if len(f.Applicability) == 0 || len(f.Predictions) == 0 || len(f.Falsifiers) == 0 {
			return errors.New("visual finding cannot transfer without a scoped prediction and falsifier")
		}
		for _, scope := range f.Applicability {
			switch scope {
			case "presenter-led", "presenter-with-graphics", "full-screen-graphic", "montage":
			default:
				return errors.New("visual finding scope not supported")
			}
		}
		var evidence []map[string]any
		for _, sample := range f.Samples {
			still := p.Visual.Stills[sample]
			evidence = append(evidence, map[string]any{"sample_id": sample, "source_frame_30fps": still.Frame, "attachment_index": sample, "media_type": still.Image.MediaType, "media_sha256": still.Image.SHA256, "evidence_artifact_sha256": still.Image.SHA256})
		}
		visualDraft[i] = templateFindingReviewItem{Finding: i, Observation: f.Observation, Conclusion: f.Transfer, Applicability: f.Applicability, Predictions: f.Predictions, Falsifiers: f.Falsifiers, Status: f.Status, UncertaintyReason: f.UncertaintyReason, Evidence: map[string]any{"source_sha256": src.SHA256, "samples": evidence}}
	}
	if err = u.validateJournal(prior, "template-visual", src.SHA256, p.Visual.ReviewHistory, visualDraft, refs); err != nil {
		return err
	}
	if stage == "visual" {
		if p.Motion != nil {
			return errors.New("visual checkpoint contains later motion evidence")
		}
		return nil
	}
	if err = validateReusableTemplate(ctx, store, p, src.SHA256); err != nil {
		return err
	}
	motionDraft := make([]templateFindingReviewItem, len(p.Motion.Findings))
	refs = nil
	for i, clip := range p.Motion.Clips {
		center := int64(2*i+1) * frames / 12
		if clip.StartFrame != max(int64(0), center-60) || clip.EndFrame != min(frames, center+60) {
			return errors.New("motion clip differs from source sampling clock")
		}
		var evidence map[string]any
		if clip.Media != nil {
			evidence = map[string]any{"sample": i, "start_frame": clip.StartFrame, "end_frame": clip.EndFrame, "video_attachment_index": len(refs), "video_attachment_sha256": clip.Media.SHA256, "video_evidence_artifact_sha256": clip.Media.SHA256, "audio_review_status": p.Motion.AudioStatus, "audio_reviewed_in_video": true, "audio_derivative_artifact_sha256": clip.Audio.SHA256}
			refs = append(refs, *clip.Media)
		} else {
			evidence = map[string]any{"sample": i, "start_frame": clip.StartFrame, "end_frame": clip.EndFrame, "ordered_sample_frames": clip.SampleFrames, "frame_attachment_index": len(refs), "frame_attachment_sha256": clip.FrameSheet.SHA256, "frame_evidence_artifact_sha256": clip.FrameSheet.SHA256, "audio_review_status": p.Motion.AudioStatus, "continuous_video_supplied": false, "audio_attachment_index": len(refs) + 1, "audio_attachment_sha256": clip.Audio.SHA256, "audio_evidence_artifact_sha256": clip.Audio.SHA256}
			refs = append(refs, clip.FrameSheet, clip.Audio)
		}
		f := p.Motion.Findings[i]
		motionDraft[i] = templateFindingReviewItem{Finding: i, Observation: f.Motion, Conclusion: f.Motion, AdditionalClaims: map[string]string{"sound": f.Sound}, Status: f.Status, UncertaintyReason: f.UncertaintyReason, Evidence: evidence}
	}
	return u.validateJournal(prior, "reference-motion", src.SHA256, p.Motion.ReviewHistory, motionDraft, refs)
}

func (u *templateAnalysisResume) validateJournal(prior, purpose, sha string, history []templateFindingReview, final []templateFindingReviewItem, refs []artifact.Ref) error {
	// A content address is not a signature. Reuse only the private directory
	// the trusted operator selected, with complete workflow-accepted packets.
	statuses := make([]string, len(final))
	for i, f := range final {
		statuses[i] = f.Status
	}
	if !validateTemplateFindingReviewHistory(history, statuses) {
		return errors.New("missing complete accepted finding review history")
	}
	for _, r := range history {
		if r.Replayed || r.CorrectionReplayed {
			return errors.New("replayed template decisions are not resume evidence")
		}
	}
	rounds := len(history) / len(final)
	for round := 1; round <= rounds; round++ {
		expected := make(map[int]templateFindingReview, len(final))
		for _, r := range history {
			if r.Round == round {
				expected[r.Finding] = r
			}
		}
		first := expected[0]
		req, response, err := u.readJournal(prior, purpose+"-review", first.DecisionID, first.RequestSHA256, first.ResponseSHA256, first.Reviewer, refs)
		if err != nil {
			return err
		}
		_, data, ok := strings.Cut(req.Prompt, "INPUT:\n")
		var input struct {
			Source   string                      `json:"source_sha256"`
			Round    int                         `json:"review_round"`
			Findings []templateFindingReviewItem `json:"findings"`
		}
		if !ok || json.Unmarshal([]byte(data), &input) != nil || input.Source != sha || input.Round != round || !validTemplateReviewItems(input.Findings) {
			return errors.New("review input is not bound to the template source and round")
		}
		if round == rounds && !sameRecipeJSON(input.Findings, final) {
			return errors.New("final reviewed findings differ from the checkpoint")
		}
		var choices []templateFindingChoice
		if decodeDecision(response.Result, &choices) != nil {
			return errors.New("invalid accepted template review result")
		}
		bound, err := bindTemplateFindingChoices(choices, round, input.Findings)
		if err != nil {
			return err
		}
		if len(bound) != len(expected) {
			return errors.New("unexpected number of accepted review findings")
		}
		correctionChecked := false
		for _, item := range bound {
			r, ok := expected[item.Finding]
			if !ok || item.Status != r.Status || item.ConclusionVerdict != r.ConclusionVerdict || item.UncertaintyVerdict != r.UncertaintyVerdict || item.Reason != r.Reason || item.Correction != r.Correction {
				return errors.New("checkpoint review history differs from the accepted result")
			}
			if r.CorrectionID != "" && !correctionChecked {
				if _, _, err = u.readJournal(prior, purpose+"-correction", r.CorrectionID, r.CorrectionRequestSHA256, r.CorrectionResponseSHA256, r.CorrectionReviewer, refs); err != nil {
					return err
				}
				correctionChecked = true
			}
		}
	}
	return nil
}

func (u *templateAnalysisResume) readJournal(prior, purpose, id, requestSHA, responseSHA, reviewer string, refs []artifact.Ref) (decisionRequest, decisionResponse, error) {
	var q decisionRequest
	var r decisionResponse
	bad := errors.New("accepted template journal is absent or mismatched")
	if !templateAnalysisDecisionID.MatchString(id) || !strings.HasSuffix(id, "-"+purpose) {
		return q, r, bad
	}
	var dir string
	for _, parent := range []string{templateInheritedDecisions, "decisions"} {
		d := filepath.Join(prior, parent, id)
		if _, err := os.Lstat(d); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return q, r, err
		}
		if real, err := filepath.EvalSymlinks(d); err != nil || real != d || dir != "" {
			return q, r, bad
		}
		dir = d
	}
	if dir == "" {
		return q, r, bad
	}
	files := make(map[string][]byte, 3)
	for _, name := range []string{"request.json", "response.json", "accepted.json"} {
		data, err := readDecision(filepath.Join(dir, name))
		if err != nil {
			return q, r, err
		}
		files[name] = data
	}
	var a struct {
		Request  string `json:"request_sha256"`
		Response string `json:"response_sha256"`
		Reviewer string `json:"reviewer"`
		Scope    string `json:"scope"`
	}
	if digest(files["request.json"]) != requestSHA || digest(files["response.json"]) != responseSHA ||
		decodeDecision(files["request.json"], &q) != nil || decodeDecision(files["response.json"], &r) != nil || decodeDecision(files["accepted.json"], &a) != nil ||
		q.Schema != "agentfactory.external-decision-request/v1" || q.ID != id || q.Purpose != purpose || r.Schema != "agentfactory.external-decision-response/v1" || r.RequestSHA256 != requestSHA || r.Reviewer != reviewer ||
		a.Request != requestSHA || a.Response != responseSHA || a.Reviewer != reviewer || a.Scope != acceptedLiveDecisionScope || len(q.Attachments) != len(refs) {
		return q, r, bad
	}
	for i, ref := range refs {
		att := q.Attachments[i]
		ext := map[string]string{"image/jpeg": "jpg", "audio/wav": "wav", "video/mp4": "mp4"}[ref.MediaType]
		if ext == "" || att.Type != ref.MediaType || att.SHA256 != ref.SHA256 || att.Name != fmt.Sprintf("evidence-%02d.%s", i+1, ext) {
			return q, r, bad
		}
	}
	u.journals[id] = files
	return q, r, nil
}

func (u templateAnalysisResume) persist(root string) error {
	if len(u.journals) > 0 {
		parent := filepath.Join(root, templateInheritedDecisions)
		if err := os.Mkdir(parent, 0700); err != nil {
			return err
		}
		for id, files := range u.journals {
			dir := filepath.Join(parent, id)
			if err := os.Mkdir(dir, 0700); err != nil {
				return err
			}
			for name, b := range files {
				f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					return err
				}
				_, err = f.Write(b)
				if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
					return err
				}
			}
		}
	}
	return writeVideoTemplateCheckpoint(root, u.checkpoint.Stage, u.checkpoint.TemplateSHA, u.checkpoint.Profile)
}
