package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
)

// The author composes scene geometry and timing, not arbitrary HTML, JS,
// executable paths or network resources. The trusted compiler owns the DOM.
type hfLayer struct {
	Kind   string `json:"kind"`
	Asset  string `json:"asset,omitempty"`
	Text   string `json:"text,omitempty"`
	Tone   string `json:"tone"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
	Enter  string `json:"enter"`
	Motion string `json:"motion"`
}
type hfProgram struct {
	Background string    `json:"background"`
	Layers     []hfLayer `json:"layers"`
}
type hfProposal struct {
	Hypothesis string    `json:"hypothesis"`
	Program    hfProgram `json:"program"`
}
type hfAuthorResponse struct {
	Proposals []hfProposal `json:"proposals"`
}

func hfOneOf(s string, v ...string) bool {
	for _, x := range v {
		if x == s {
			return true
		}
	}
	return false
}
func validateHFProgram(p hfProgram, n int) error {
	if !hfOneOf(p.Background, "dark", "upper", "lower") || len(p.Layers) < 2 || len(p.Layers) > 10 {
		return errors.New("invalid HF scene layers or background")
	}
	hasImage, hasText := false, false
	for _, l := range p.Layers {
		if !hfOneOf(l.Kind, "image", "label", "card", "arrow") || !hfOneOf(l.Tone, "teal", "gold", "paper", "dark") || !hfOneOf(l.Enter, "none", "rise", "fade", "slide") || !hfOneOf(l.Motion, "none", "push", "drift") || l.X < 24 || l.Y < 310 || l.W < 32 || l.H < 32 || l.W > 492 || l.H > 495 || l.X > 516-l.W || l.Y > 805-l.H || l.Start < 0 || l.Start >= n || l.End <= l.Start || l.End > n || l.End-l.Start < 12 {
			return errors.New("HF layer geometry or timing outside bounds")
		}
		if l.Kind == "image" {
			if !hfOneOf(l.Asset, "upper", "lower") || l.Text != "" {
				return errors.New("unapproved HF image asset")
			}
			hasImage = true
		} else if l.Asset != "" || l.Motion != "none" {
			return errors.New("nonimage layer has asset or image motion")
		}
		if l.Kind == "label" || l.Kind == "card" {
			if strings.TrimSpace(l.Text) == "" || len([]rune(l.Text)) > 24 || strings.ContainsAny(l.Text, "\r\n\x00") {
				return errors.New("invalid HF visible text")
			}
			hasText = true
		} else if l.Text != "" {
			return errors.New("nontext HF layer has text")
		}
	}
	if !hasImage || !hasText {
		return errors.New("HF scene requires visual subject and explanation")
	}
	return nil
}
func hfCandidate(p hfProgram) routeCandidate {
	return routeCandidate{ID: "hf-agent-" + evolutionDigest(evolutionJSON(p))[:24], HFProgram: &p}
}
func validateHFAuthor(v hfAuthorResponse, n int, tried map[string]bool) ([]routeCandidate, error) {
	if len(v.Proposals) < 1 || len(v.Proposals) > 2 {
		return nil, errors.New("require one or two HF proposals")
	}
	seen := map[string]bool{}
	var out []routeCandidate
	for _, p := range v.Proposals {
		if strings.TrimSpace(p.Hypothesis) == "" || len(p.Hypothesis) > 1600 {
			return nil, errors.New("missing HF research hypothesis")
		}
		if e := validateHFProgram(p.Program, n); e != nil {
			return nil, e
		}
		c := hfCandidate(p.Program)
		if tried[c.ID] || seen[c.ID] {
			return nil, errors.New("duplicate or previously tested HF scene")
		}
		seen[c.ID] = true
		out = append(out, c)
	}
	return out, nil
}

func hfAuthor(ctx context.Context, s routeEvolutionSpec, root string, round int, knowledge, tried map[string]bool, prior []map[string]any, wait time.Duration) ([]routeCandidate, error) {
	dir := filepath.Join(root, fmt.Sprintf("author-%02d", round))
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	if p, e := filepath.EvalSymlinks(dir); e != nil || p != dir {
		return nil, errors.New("invalid author directory")
	}
	n := s.Probe.End - s.Probe.Start
	var media []decisionMedia
	for _, f := range []struct {
		path, role string
		frame      int64
	}{{s.Probe.Reference, "reference appearance", s.ReferenceStart + int64(n/2)}, {s.Probe.Baseline, "current baseline", int64(s.Probe.Start + n/2)}, {s.Probe.Source, "source presenter", int64(s.Probe.Start + n/2)}} {
		b, e := finevisual.SampleJPEG(ctx, f.path, f.frame)
		if e != nil {
			return nil, e
		}
		media = append(media, decisionMedia{b, "image/jpeg", f.role})
	}
	var attachments []decisionAttachment
	for i, m := range media {
		attachments = append(attachments, decisionAttachment{fmt.Sprintf("evidence-%02d.jpg", i+1), m.Type, m.Role, evolutionDigest(m.Bytes)})
	}
	// Prior measurements and review are data, not instructions. The author may
	// change layout, objects, timing and motion together, not just a preset name.
	prompt := `Author one or two materially different editable HyperFrames scene programs. No arbitrary HTML/JS, file paths, external requests, new factual numbers, or approval. Original captions and presenter are fixed by compiler. Use meaningful source-bound visual causality; do not claim illustrative images are real equipment. Output {proposals:[{hypothesis:string,program:{background:dark|upper|lower,layers:[{kind:image|label|card|arrow,asset:upper|lower (image only),text:string (label/card only),tone:teal|gold|paper|dark,x:int,y:int,w:int,h:int,start:int,end:int,enter:none|rise|fade|slide,motion:none|push|drift (nonimage must none)}]}}]}. 2..10 layers in paint order, at least one image and one text, x>=24,y>=310,x+w<=516,y+h<=805, width/height>=32, start/end relative integer frames, duration>=12, end<=beat length. Arrow direction is right if wide, down if tall. Images upper/lower are the authorized scene-specific crops (upper=main subject, lower=secondary subject); don't use a crop that misrepresents the narration. All timing follows the source cues. Prefer mechanism difference rather than cosmetic variants. Reference frames are visual evidence, not exact authoring toolchain proof. ` + string(evolutionJSON(map[string]any{"frames": n, "scene": s.Probe.Scene, "title": s.Probe.Title, "upper_label": s.Probe.UpperLabel, "lower_label": s.Probe.LowerLabel, "source_start": s.Probe.Start, "captions": s.Probe.Captions, "knowledge": knowledge, "tried": tried, "prior_feedback": prior, "study_sha256": s.StudySHA, "source_sha256": s.Probe.SourceSHA, "asset_sha256": s.Probe.AssetSHA}))
	req := decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: fmt.Sprintf("hf-author-%02d", round), Purpose: "hf-scene-author", Prompt: prompt, Attachments: attachments}
	req = withOutputSpecification[hfAuthorResponse](req)
	path := filepath.Join(dir, "request.json")
	raw, specErr := compatibleDecisionBytes(path, req, false)
	if specErr != nil {
		return nil, specErr
	}
	if _, e := os.Stat(path); os.IsNotExist(e) {
		if _, e = stageDecisionMedia(dir, media); e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	}
	if e := checkDecisionMedia(dir, attachments); e != nil {
		return nil, e
	}
	if e := experimentWriteOrMatch(path, raw); e != nil {
		return nil, e
	}
	fmt.Fprintln(os.Stderr, "HyperFrames author requested:", path)
	deadline := time.Now().Add(wait)
	for {
		b, e := readDecision(filepath.Join(dir, "response.json"))
		if e == nil {
			var envelope decisionResponse
			var v hfAuthorResponse
			if decodeDecision(b, &envelope) != nil || envelope.Schema != "agentfactory.external-decision-response/v1" || envelope.RequestSHA256 != evolutionDigest(raw) || strings.TrimSpace(envelope.Reviewer) == "" || len(envelope.Reviewer) > 128 || decodeDecision(envelope.Result, &v) != nil {
				return nil, errors.New("invalid HF author response")
			}
			cs, e := validateHFAuthor(v, n, tried)
			if e != nil {
				return nil, e
			}
			if e = checkDecisionMedia(dir, attachments); e != nil {
				return nil, e
			}
			if e = experimentWriteOrMatch(filepath.Join(dir, "accepted.json"), evolutionJSON(evolutionDecisionReceipt{evolutionDigest(raw), evolutionDigest(b), envelope.Reviewer})); e != nil {
				return nil, e
			}
			return cs, nil
		}
		if !os.IsNotExist(e) {
			return nil, e
		}
		if !time.Now().Before(deadline) {
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
func hfAuthorGraph(ctx context.Context, s routeEvolutionSpec, root string, round int, knowledge, tried map[string]bool, prior []map[string]any, wait time.Duration) ([]routeCandidate, error) {
	g, h := evolutionGraph([]string{"hf-scene-author"}, func(ctx context.Context, _ int) (json.RawMessage, error) {
		v, e := hfAuthor(ctx, s, root, round, knowledge, tried, prior, wait)
		return evolutionJSON(map[string]any{"candidates": v}), e
	})
	res, _, e := executeBoundProductionParallel(ctx, g, "director", productionValues{}, h, wait+time.Minute, 1)
	if e != nil {
		return nil, e
	}
	var report struct {
		Rows []struct {
			Candidates []routeCandidate `json:"candidates"`
		} `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &report) != nil || len(report.Rows) != 1 {
		return nil, errors.New("invalid HF author join")
	}
	return report.Rows[0].Candidates, nil
}

type hfCompileReceipt struct {
	Schema           string            `json:"schema"`
	Route            string            `json:"route"`
	ProjectSHA       string            `json:"project_sha256"`
	ProjectFiles     map[string]string `json:"project_files"`
	ProgramSHA       string            `json:"program_sha256"`
	Version          string            `json:"version"`
	Status           string            `json:"status"`
	PromotionAllowed *bool             `json:"promotion_allowed"`
}

func hfCompileGraph(ctx context.Context, s routeProbeSpec, cs []routeCandidate, root, prov, py string, parallel int) ([]hfCompileReceipt, error) {
	labels := make([]string, len(cs))
	for i, c := range cs {
		labels[i] = c.ID
	}
	g, h := evolutionGraph(labels, func(ctx context.Context, i int) (json.RawMessage, error) {
		c := cs[i]
		dir := filepath.Join(root, c.ID)
		path := filepath.Join(dir, "compile.json")
		var r hfCompileReceipt
		b, e := readDecision(path)
		if os.IsNotExist(e) {
			if _, e = os.Stat(dir); !os.IsNotExist(e) {
				return nil, errors.New("partial HF compile requires quarantine")
			}
			var req map[string]any
			_ = json.Unmarshal(evolutionJSON(s), &req)
			req["route"] = c.ID
			req["output"] = dir
			req["hf_program"] = c.HFProgram
			req["compile_only"] = true
			req["program_sha256"] = evolutionDigest(evolutionJSON(c.HFProgram))
			cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(prov, "director_route_probe.py"))
			cmd.Stdin = bytes.NewReader(evolutionJSON(req))
			cmd.Stderr = os.Stderr
			b, e = cmd.Output()
		}
		if e != nil {
			return nil, e
		}
		if decodeDecision(b, &r) != nil || r.Schema != "director-hf-compile/v1" || r.Route != c.ID || r.Version != "0.10.30" || r.Status != "lint_pass_browser_not_checked" || r.ProgramSHA != evolutionDigest(evolutionJSON(c.HFProgram)) || r.PromotionAllowed == nil || *r.PromotionAllowed {
			return nil, errors.New("invalid HF compile receipt")
		}
		expected := []string{"index.html", "assets/upper.jpg", "assets/lower.jpg", "assets/font.ttc", "assets/gsap.min.js", "assets/presenter.mp4", "compositions/heading.html", "compositions/captions.html"}
		if c.HFProgram.Background != "dark" {
			expected = append(expected, "compositions/background.html")
		}
		for i := range c.HFProgram.Layers {
			expected = append(expected, fmt.Sprintf("compositions/scene-%d.html", i))
		}
		if len(r.ProjectFiles) != len(expected) || r.ProjectFiles["index.html"] != r.ProjectSHA {
			return nil, errors.New("incomplete HF project inventory")
		}
		for _, f := range expected {
			v, e := jointFileHash(filepath.Join(dir, "project", f))
			if e != nil || v != r.ProjectFiles[f] {
				return nil, errors.New("HF project asset changed")
			}
		}
		v, e := jointFileHash(filepath.Join(dir, "project", "index.html"))
		if e != nil || v != r.ProjectSHA {
			return nil, errors.New("HF compiled project changed")
		}
		return b, experimentWriteOrMatch(path, b)
	})
	res, _, e := executeBoundProductionParallel(ctx, g, "director", productionValues{}, h, 3*time.Minute, parallel)
	if e != nil {
		return nil, e
	}
	var report struct {
		Rows []hfCompileReceipt `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &report) != nil || len(report.Rows) != len(cs) {
		return nil, errors.New("invalid HF compile join")
	}
	return report.Rows, nil
}
