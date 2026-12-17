package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
	"github.com/liangyt123/agentfactory/templaterules"
	"github.com/liangyt123/agentfactory/videoingest"
	"github.com/liangyt123/stepharbor/plugins/artifact"
)

const visualTrialLimit = 2 << 20

// Edge states are semantic classifications of exact already-reviewed source
// observations. They must not assert a word trigger or bridge unsampled time.
type continuityEdge struct {
	From     int    `json:"from_sample"`
	To       int    `json:"to_sample"`
	Base     string `json:"base"`
	Caption  string `json:"caption"`
	Emphasis string `json:"emphasis"`
}

type continuityObservation struct {
	Finding int              `json:"finding"`
	Edges   []continuityEdge `json:"edges"`
}

type continuityDecisionFiles struct {
	Request  []byte
	Response []byte
	Accepted []byte
}

type continuityTrialProof struct {
	Schema          string
	BaseSHA         string
	VisualSHA       string
	Initial, Review continuityDecisionFiles
	Observations    []continuityObservation
}

type continuityAttachment struct {
	Name string `json:"name"`
	Type string `json:"media_type"`
	Role string `json:"role"`
	SHA  string `json:"sha256"`
}

func decodeContinuityDecision(files continuityDecisionFiles, purpose string, out any) ([]continuityAttachment, string, error) {
	var request struct {
		Attachments []continuityAttachment `json:"attachments"`
		Purpose     string                 `json:"purpose"`
		Schema      string                 `json:"schema"`
		Prompt      string                 `json:"prompt"`
	}
	var response struct {
		Schema   string          `json:"schema"`
		Request  string          `json:"request_sha256"`
		Reviewer string          `json:"reviewer"`
		Result   json.RawMessage `json:"result"`
	}
	var accepted externalDecisionReceipt
	if json.Unmarshal(files.Request, &request) != nil || json.Unmarshal(files.Response, &response) != nil || json.Unmarshal(files.Accepted, &accepted) != nil ||
		request.Purpose != purpose || request.Schema != "agentfactory.external-decision-request/v1" || response.Schema != "agentfactory.external-decision-response/v1" ||
		digest(files.Request) != response.Request || accepted.RequestSHA256 != response.Request || digest(files.Response) != accepted.ResponseSHA256 ||
		response.Reviewer == "" || response.Reviewer != accepted.Reviewer || accepted.Scope != acceptedLiveDecisionScope || json.Unmarshal(response.Result, out) != nil {
		return nil, "", errors.New("continuity trial requires exact workflow-accepted study and review packets")
	}
	_, input, ok := strings.Cut(request.Prompt, "INPUT:\n")
	if !ok || !json.Valid([]byte(input)) || len(request.Attachments) != 18 {
		return nil, "", errors.New("continuity study inputs must contain 18 bound stills")
	}
	return request.Attachments, input, nil
}

func projectContinuityEdges(obs []continuityObservation, findings []visualFinding, approvals []templateFindingAssessment) ([]int, error) {
	ok := make(map[int]bool, len(approvals))
	for _, a := range approvals {
		ok[a.Finding] = a.Status == "reviewed" && a.ConclusionVerdict == "adequate"
	}
	state := func(s string) bool { return s == "same" || s == "changed" || s == "unknown" }
	if len(obs) > len(findings) {
		return nil, errors.New("too many typed findings")
	}
	seen := map[int]bool{}
	stills := map[int]bool{}
	for _, o := range obs {
		if o.Finding < 0 || o.Finding >= len(findings) || seen[o.Finding] || !ok[o.Finding] || len(o.Edges) < 1 || len(o.Edges) > 2 {
			return nil, errors.New("typed edges require one independently accepted observation")
		}
		seen[o.Finding] = true
		f := findings[o.Finding]
		prior := -1
		for _, e := range o.Edges {
			if e.From < 0 || e.To >= 18 || e.From < prior || e.To != e.From+1 || e.From/3 != e.To/3 ||
				!slices.Contains(f.Samples, e.From) || !slices.Contains(f.Samples, e.To) ||
				!state(e.Base) || !state(e.Caption) || !state(e.Emphasis) {
				return nil, errors.New("typed edge is unordered, crosses observation boundaries, or claims unknown vocabulary")
			}
			prior = e.To
		}
		if len(o.Edges) == 2 {
			a, b := o.Edges[0], o.Edges[1]
			if a.To == b.From && a.Base == "same" && b.Base == "same" && a.Caption == "changed" && a.Emphasis == "same" && b.Caption == "same" && b.Emphasis == "changed" {
				stills[a.From], stills[b.From], stills[b.To] = true, true, true
			}
		}
	}
	var out []int
	for i := 0; i < 18; i++ {
		if stills[i] {
			out = append(out, i)
		}
	}
	return out, nil
}

func deriveContinuityTrial(proof continuityTrialProof, base templaterules.Resolved) (templaterules.Rule, []continuityAttachment, error) {
	rule := base.Rule
	if proof.Schema != "agentfactory.visual-continuity-trial/v1" || proof.BaseSHA != base.Digest ||
		base.ContinuityTrialEvidence != nil || !validDecisionSHA256(proof.VisualSHA) {
		return rule, nil, errors.New("typed trial is not bound to its base version")
	}
	var findings []visualFinding
	attachments, initialInput, err := decodeContinuityDecision(proof.Initial, "template-visual-study", &findings)
	if err != nil {
		return rule, nil, err
	}
	if err = validateVisualFindings(findings, len(attachments)); err != nil {
		return rule, nil, err
	}
	var choices []templateFindingChoice
	reviewAttachments, reviewInput, err := decodeContinuityDecision(proof.Review, "template-visual-review", &choices)
	if err != nil {
		return rule, nil, err
	}
	var initial struct {
		Source string `json:"source_sha256"`
	}
	var review struct {
		Source   string                      `json:"source_sha256"`
		Findings []templateFindingReviewItem `json:"findings"`
		Round    int                         `json:"review_round"`
	}
	if !slices.Equal(attachments, reviewAttachments) || json.Unmarshal([]byte(initialInput), &initial) != nil ||
		json.Unmarshal([]byte(reviewInput), &review) != nil || initial.Source != proof.VisualSHA || review.Source != initial.Source ||
		len(review.Findings) != len(findings) || review.Round != 1 {
		return rule, nil, errors.New("review and first observations do not bind identical source samples")
	}
	for i, f := range findings {
		r := review.Findings[i]
		wantSamples := make([]map[string]any, 0, len(f.Samples))
		for _, j := range f.Samples {
			var id int
			var frame int64
			if _, err = fmt.Sscanf(attachments[j].Role, "reference sample %d, requested frame %d at 30fps", &id, &frame); err != nil || id != j {
				return rule, nil, errors.New("invalid reference sample clock")
			}
			sha := attachments[j].SHA
			wantSamples = append(wantSamples, map[string]any{"sample_id": j, "source_frame_30fps": frame, "attachment_index": j, "media_type": "image/jpeg", "media_sha256": sha, "evidence_artifact_sha256": sha})
		}
		want := templateFindingReviewItem{Finding: i, Observation: f.Observation, Conclusion: f.Transfer, Applicability: f.Applicability, Predictions: f.Predictions, Falsifiers: f.Falsifiers,
			Status: f.Status, UncertaintyReason: f.UncertaintyReason, Evidence: map[string]any{"source_sha256": initial.Source, "samples": wantSamples}}
		if !sameRecipeJSON(r, want) {
			return rule, nil, errors.New("review did not bind exact first observation and samples")
		}
	}
	approvals, err := bindTemplateFindingChoices(choices, 1, review.Findings)
	if err != nil {
		return rule, nil, err
	}
	stills, err := projectContinuityEdges(proof.Observations, findings, approvals)
	if err != nil {
		return rule, nil, err
	}
	return continuityRuleWithStills(rule, stills), attachments, nil
}

func continuityRuleWithStills(rule templaterules.Rule, stills []int) templaterules.Rule {
	if len(stills) > 0 {
		rule.Details = append(slices.Clone(rule.Details), templaterules.Detail{Attribute: "continuity", Value: templaterules.DetailIndependentEmphasis, Stills: stills})
		rule.Unknown = slices.DeleteFunc(slices.Clone(rule.Unknown), func(v string) bool { return v == "continuity" })
	}
	return rule
}

func verifyContinuityTrialProjection(ctx context.Context, store artifact.Store, base, branch templaterules.Resolved) error {
	if err := base.Verify(); err != nil {
		return err
	}
	if err := branch.Verify(); err != nil {
		return err
	}
	if branch.TemplateSHA256 != base.TemplateSHA256 || branch.Evidence != base.Evidence || branch.ContinuityTrialEvidence == nil {
		return errors.New("typed trial must share the verified base rule evidence")
	}
	rule, err := replayContinuityTrialRule(ctx, store, narrativeArtifact(*branch.ContinuityTrialEvidence), base)
	if err != nil {
		return err
	}
	if !sameRecipeJSON(branch.Rule, rule) {
		return errors.New("typed trial SQLite rule differs from its exact projection")
	}
	return nil
}

func readContinuityDecisionFiles(dir string) (continuityDecisionFiles, error) {
	var out continuityDecisionFiles
	for i, f := range []string{"request.json", "response.json", "accepted.json"} {
		p := filepath.Join(dir, f)
		st, e := os.Lstat(p)
		if e != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > visualTrialLimit/4 {
			return out, errors.New("trial decision packet absent or outside size budget")
		}
		b, e := os.ReadFile(p)
		if e != nil {
			return out, e
		}
		switch i {
		case 0:
			out.Request = b
		case 1:
			out.Response = b
		case 2:
			out.Accepted = b
		}
	}
	return out, nil
}

func runTemplateContinuityTrialRegister(args []string) error {
	fs := flag.NewFlagSet("template-continuity-trial-register", flag.ContinueOnError)
	db := fs.String("template-rule-db", "", "SQLite template library")
	baseName := fs.String("base-rule", "", "verified name@version shared by both arms")
	name := fs.String("template-rule", "", "immutable name@version for trial arm")
	cas := fs.String("artifacts", "", "private CAS directory")
	dir := fs.String("analysis", "", "private approved first-pass visual-analysis directory")
	path := fs.String("typed-observations", "", "typed first-pass observation conversion JSON")
	refpath := fs.String("reference", "", "original private template, available only on learning/registration side")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *db == "" || *cas == "" || *dir == "" || *path == "" || *refpath == "" || fs.NArg() != 0 {
		return errors.New("continuity trial registration requires base DB, private CAS, visual packets, typed observations and exact original reference")
	}
	a, err := templaterules.Parse(*baseName)
	if err != nil {
		return err
	}
	b, err := templaterules.Parse(*name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := artifact.NewFilesystem(*cas, maxArtifact)
	if err != nil {
		return err
	}
	base, err := templaterules.Resolve(ctx, *db, a)
	if err != nil {
		return err
	}
	if _, err = verifyRegisteredTemplate(ctx, store, base); err != nil {
		return err
	}
	orig, err := videoingest.RoughCutSource(ctx, *refpath, videoingest.FFmpegToolchain{})
	if err != nil {
		return err
	}
	if orig.SHA256 != base.TemplateSHA256 {
		return errors.New("trial original differs from verified base")
	}
	p := continuityTrialProof{Schema: "agentfactory.visual-continuity-trial/v1", BaseSHA: base.Digest}
	p.Initial, err = readContinuityDecisionFiles(filepath.Join(*dir, "decisions", "000001-template-visual-study"))
	if err != nil {
		return err
	}
	p.Review, err = readContinuityDecisionFiles(filepath.Join(*dir, "decisions", "000002-template-visual-review"))
	if err != nil {
		return err
	}
	var discard []visualFinding
	_, input, err := decodeContinuityDecision(p.Initial, "template-visual-study", &discard)
	if err != nil {
		return err
	}
	var data struct {
		Source string `json:"source_sha256"`
	}
	if err = json.Unmarshal([]byte(input), &data); err != nil {
		return err
	}
	p.VisualSHA = data.Source
	if err = readNarrativeFile(*path, 12<<10, &p.Observations); err != nil {
		return err
	}
	rule, attachments, err := deriveContinuityTrial(p, base)
	if err != nil {
		return err
	}
	for i, a := range attachments {
		var id int
		var frame int64
		_, err = fmt.Sscanf(a.Role, "reference sample %d, requested frame %d at 30fps", &id, &frame)
		if err != nil || id != i || frame < 0 || frame >= 1800 || a.Type != "image/jpeg" || !validDecisionSHA256(a.SHA) {
			return errors.New("trial reference still outside permitted acquisition")
		}
		raw, e := finevisual.SampleJPEG(ctx, *refpath, frame)
		if e != nil || digest(raw) != a.SHA {
			return fmt.Errorf("reference still %d does not match registered template's decoded prefix", i)
		}
	}
	proofRef, err := saveJSON(ctx, store, p)
	if err != nil {
		return err
	}
	v := base.Version
	v.Name, v.Version, v.Rule = b.Name, b.Version, rule
	v.ContinuityTrialEvidence = &templaterules.Ref{SHA256: proofRef.SHA256, Size: proofRef.Size, MediaType: proofRef.MediaType}
	out, err := templaterules.Register(ctx, *db, v)
	if err != nil {
		return err
	}
	if err = verifyContinuityTrialProjection(ctx, store, base, out); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}
