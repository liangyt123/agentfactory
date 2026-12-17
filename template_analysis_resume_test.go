package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

type templateResumeFixture struct {
	input, prior, output, cas string
	store                     artifact.Store
	src                       videoingest.Source
	profile, measured         templateReference
}

func makeTemplateResumeFixture(t *testing.T) templateResumeFixture {
	t.Helper()
	ctx := context.Background()
	for _, exe := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(exe); err != nil {
			t.Skip("requires ffmpeg and ffprobe")
		}
	}
	base := t.TempDir()
	f := templateResumeFixture{input: filepath.Join(base, "reference.mp4"), prior: filepath.Join(base, "prior"), output: filepath.Join(base, "out"), cas: filepath.Join(base, "cas")}
	if b, err := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=red:size=96x160:rate=30", "-f", "lavfi", "-i", "sine=frequency=220", "-t", "4", "-threads", "1", "-c:v", "mpeg4", "-c:a", "aac", f.input).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	var err error
	f.store, err = artifact.NewFilesystem(f.cas, maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	f.src, err = videoingest.RoughCutSource(ctx, f.input, videoingest.FFmpegToolchain{})
	if err != nil {
		t.Fatal(err)
	}
	sha := f.src.SHA256
	if err = os.MkdirAll(filepath.Join(f.prior, "decisions", "000002-template-visual-review"), 0700); err != nil {
		t.Fatal(err)
	}
	cuts := json.RawMessage(`{"ok":true,"shots":[{"seconds":4}],"not_cuts":[]}`)
	f.measured = templateReference{Rhythm: finevisual.Rhythm{SourceSHA: sha, Samples: 15}, Cuts: videoingest.HyperFramesMeasurement{SchemaVersion: "agentfactory.hyperframes-measure/v1", Version: videoingest.HyperFramesVersion, SourceSHA256: sha, Kind: "cuts", Observation: cuts, Status: "provider_observation_unverified"}, ShotFrames: 120, ShotCadence: []int64{120}}
	if err = saveTemplateRuleAnalysisStage(ctx, f.store, f.prior, "measured", sha, f.measured); err != nil {
		t.Fatal(err)
	}
	f.profile = f.measured
	f.profile.Visual = &templateVisualStudy{SourceSHA: sha, ReviewProtocol: "template-finding-review/v1"}
	finding := visualFinding{Observation: "Test finding", Transfer: "Test transfer", Applicability: []string{"presenter-led"}, Predictions: []string{"Visible geometry"}, Falsifiers: []string{"Changed geometry"}, Status: "reviewed"}
	var samples []map[string]any
	var at []decisionAttachment
	for i := 0; i < 18; i++ {
		ref, err := f.store.Put(ctx, strings.NewReader("test fixture still "+strconv.Itoa(i)), "image/jpeg")
		if err != nil {
			t.Fatal(err)
		}
		center := int64(2*(i/3)+1) * f.src.DurationMS * 30 / 1000 / 12
		frame := min(f.src.DurationMS*30/1000-1, max(int64(0), center+int64(i%3-1)*8))
		f.profile.Visual.Stills = append(f.profile.Visual.Stills, templateStill{Frame: frame, Image: ref})
		finding.Samples = append(finding.Samples, i)
		samples = append(samples, map[string]any{"sample_id": i, "source_frame_30fps": frame, "attachment_index": i, "media_type": "image/jpeg", "media_sha256": ref.SHA256, "evidence_artifact_sha256": ref.SHA256})
		name := "evidence-" + strconv.Itoa(i+1) + ".jpg"
		if i < 9 {
			name = "evidence-0" + strconv.Itoa(i+1) + ".jpg"
		}
		at = append(at, decisionAttachment{Name: name, Type: "image/jpeg", Role: "fixture only", SHA256: ref.SHA256})
	}
	f.profile.Visual.Findings = []visualFinding{finding}
	draft := templateFindingReviewItem{Finding: 0, Observation: finding.Observation, Conclusion: finding.Transfer, Applicability: finding.Applicability, Predictions: finding.Predictions, Falsifiers: finding.Falsifiers, Status: finding.Status, Evidence: map[string]any{"source_sha256": sha, "samples": samples}}
	in, _ := json.Marshal(map[string]any{"source_sha256": sha, "review_round": 1, "findings": []templateFindingReviewItem{draft}})
	id := "000002-template-visual-review"
	m := filepath.Join(f.prior, "decisions", id)
	req := decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: id, Purpose: "template-visual-review", Prompt: "Review INPUT:\n" + string(in), Attachments: at}
	if err = writeDecision(filepath.Join(m, "request.json"), req); err != nil {
		t.Fatal(err)
	}
	b, err := readDecision(filepath.Join(m, "request.json"))
	if err != nil {
		t.Fatal(err)
	}
	review := templateFindingReview{Round: 1, Finding: 0, Status: "reviewed", DecisionID: id, RequestSHA256: digest(b), Reviewer: "unit-test-fixture", ConclusionVerdict: "adequate", UncertaintyVerdict: "not_applicable", Reason: "Synthetic result to validate the acceptance contract."}
	i := 0
	result, _ := json.Marshal([]templateFindingChoice{{Finding: &i, ConclusionVerdict: review.ConclusionVerdict, UncertaintyVerdict: review.UncertaintyVerdict, Reason: review.Reason}})
	if err = writeDecision(filepath.Join(m, "response.json"), decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: review.RequestSHA256, Reviewer: review.Reviewer, Result: result}); err != nil {
		t.Fatal(err)
	}
	b, err = readDecision(filepath.Join(m, "response.json"))
	if err != nil {
		t.Fatal(err)
	}
	review.ResponseSHA256 = digest(b)
	f.profile.Visual.ReviewHistory = []templateFindingReview{review}
	if err = writeDecision(filepath.Join(m, "accepted.json"), map[string]string{"request_sha256": review.RequestSHA256, "response_sha256": review.ResponseSHA256, "reviewer": review.Reviewer, "scope": acceptedLiveDecisionScope}); err != nil {
		t.Fatal(err)
	}
	if err = saveTemplateRuleAnalysisStage(ctx, f.store, f.prior, "visual", sha, f.profile); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTemplateAnalysisResumeValidVisualAndRetainJournalAcrossPause(t *testing.T) {
	ctx := context.Background()
	f := makeTemplateResumeFixture(t)
	r, err := loadTemplateAnalysisResume(ctx, f.store, f.prior, f.output, f.input)
	if err != nil || r.checkpoint.Stage != "visual" || len(r.journals) != 1 {
		t.Fatal(err, r.checkpoint)
	}
	if _, err = os.Stat(f.output); !os.IsNotExist(err) {
		t.Fatal("preflight created output")
	}
	if err = os.Mkdir(f.output, 0700); err != nil {
		t.Fatal(err)
	}
	if err = r.persist(f.output); err != nil {
		t.Fatal(err)
	}
	second, err := loadTemplateAnalysisResume(ctx, f.store, f.output, filepath.Join(filepath.Dir(f.output), "second"), f.input)
	if err != nil || second.checkpoint != r.checkpoint || !sameRecipeJSON(second.profile, f.profile) {
		t.Fatal(err, second.checkpoint)
	}
	// An operator cannot accidentally write under the prior job or on top of it.
	for _, out := range []string{f.prior, filepath.Join(f.prior, "new"), f.output} {
		if _, err = loadTemplateAnalysisResume(ctx, f.store, f.prior, out, f.input); err == nil {
			t.Fatal("accepted unsafe output", out)
		}
	}
}

func TestTemplateAnalysisResumeMeasuredAndFailClosed(t *testing.T) {
	for _, mode := range []string{"only-measured", "wrong-source", "cadence", "checkpoint-artifact", "attachment", "absent-review", "replayed", "changed-final", "corrupt-latest"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			f := makeTemplateResumeFixture(t)
			visualFile := filepath.Join(f.prior, videoResumeTemplateVisualFile)
			r := f.profile.Visual.ReviewHistory[0]
			switch mode {
			case "only-measured":
				if err := os.Remove(visualFile); err != nil {
					t.Fatal(err)
				}
			case "wrong-source":
				other := filepath.Join(filepath.Dir(f.input), "alternate.mp4")
				b, err := os.ReadFile(f.input)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(other, append(b, 0), 0600); err != nil {
					t.Fatal(err)
				}
				f.input = other
			case "cadence", "replayed", "changed-final":
				switch mode {
				case "cadence":
					f.profile.ShotFrames++
				case "changed-final":
					f.profile.Visual.Findings[0].Transfer = "different final finding"
				case "replayed":
					f.profile.Visual.ReviewHistory[0].Replayed = true
				}
				if err := saveTemplateRuleAnalysisStage(ctx, f.store, f.prior, "visual", f.src.SHA256, f.profile); err != nil {
					t.Fatal(err)
				}
			case "checkpoint-artifact":
				cp, err := readVideoTemplateCheckpoint(visualFile)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(f.cas, cp.Profile.SHA256), []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			case "attachment":
				if err := os.WriteFile(filepath.Join(f.cas, f.profile.Visual.Stills[2].Image.SHA256), []byte("changed"), 0600); err != nil {
					t.Fatal(err)
				}
			case "absent-review":
				if err := os.Remove(filepath.Join(f.prior, "decisions", r.DecisionID, "accepted.json")); err != nil {
					t.Fatal(err)
				}
			case "corrupt-latest":
				if err := os.WriteFile(filepath.Join(f.prior, videoResumeTemplateMotionFile), []byte("invalid checkpoint"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := loadTemplateAnalysisResume(ctx, f.store, f.prior, f.output, f.input)
			if mode == "only-measured" {
				if err != nil || got.checkpoint.Stage != "measured" {
					t.Fatal(err, got.checkpoint)
				}
			} else if err == nil {
				t.Fatal("accepted invalid checkpoint", got.checkpoint)
			}
			if _, err = os.Stat(f.output); !os.IsNotExist(err) {
				t.Fatal("preflight touched the output")
			}
		})
	}
}
