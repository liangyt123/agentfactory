package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/liangyt123/agentfactory/finevisual"
)

type routeEvolutionSpec struct {
	Probe          routeProbeSpec `json:"probe"`
	Study          string         `json:"study"`
	StudySHA       string         `json:"study_sha256"`
	ReferenceStart int64          `json:"reference_start_frame"`
	WikiCheckout   string         `json:"resource2skill_checkout,omitempty"`
	WikiDir        string         `json:"resource2skill_wiki,omitempty"`
	AuthorHF       bool           `json:"author_hyperframes,omitempty"`
}
type routeSceneProgram struct {
	Layout    string `json:"layout"`
	Reveal    string `json:"reveal"`
	Connector string `json:"connector"`
}
type routeCandidate struct {
	ID        string             `json:"id"`
	Program   *routeSceneProgram `json:"program,omitempty"`
	HFProgram *hfProgram         `json:"hf_program,omitempty"`
}
type routeDecode struct {
	Schema string  `json:"schema"`
	SHA    string  `json:"video_sha256"`
	Audio  string  `json:"audio_pcm_sha256"`
	Frames int     `json:"frames"`
	Motion float64 `json:"median_frame_delta"`
	Edge   float64 `json:"median_edge_density"`
}
type routeEvolutionRow struct {
	Candidate routeCandidate    `json:"candidate"`
	Render    routeProbeReceipt `json:"render"`
	Decode    routeDecode       `json:"decode"`
}
type routeVerdict struct {
	ID          string `json:"id"`
	SHA         string `json:"video_sha256"`
	Composition string `json:"composition"`
	Causality   string `json:"causality"`
	Style       string `json:"style"`
	Motion      string `json:"motion"`
	Sound       string `json:"sound"`
	Continuity  string `json:"continuity"`
	Reason      string `json:"reason"`
}
type routeReview struct {
	Access string         `json:"access"`
	Items  []routeVerdict `json:"items"`
}

func routeReviewValid(v routeReview, rows []routeEvolutionRow) error {
	if (v.Access != "stills_only" && v.Access != "continuous_audio_video") || len(v.Items) != len(rows) {
		return errors.New("incomplete route review")
	}
	for i, x := range v.Items {
		if x.ID != rows[i].Candidate.ID || x.SHA != rows[i].Render.VideoSHA || strings.TrimSpace(x.Reason) == "" || len(x.Reason) > 1600 {
			return errors.New("invalid evidence-bound route review")
		}
		for _, d := range []string{x.Composition, x.Causality, x.Style, x.Motion, x.Sound, x.Continuity} {
			if d != "pass" && d != "repair" && d != "uncertain" {
				return errors.New("invalid review verdict")
			}
		}
		if v.Access == "stills_only" && (x.Motion != "uncertain" || x.Sound != "uncertain" || x.Continuity != "uncertain") {
			return errors.New("stills cannot certify continuous quality")
		}
	}
	return nil
}
func routeNext(v routeReview, tried, knowledge map[string]bool) []routeCandidate {
	// A structural causal failure in the best supported material route warrants a
	// different scene program, not another camera or lighting parameter sweep.
	need := false
	for _, x := range v.Items {
		if x.ID == "layered" && x.Causality == "repair" && x.Style != "repair" {
			need = true
		}
	}
	if !need || !knowledge["cue_level_timing"] || !knowledge["motion_metric_regression"] {
		return nil
	}
	var next []routeCandidate
	for _, c := range []routeCandidate{{ID: "story-staged", Program: &routeSceneProgram{"sequential", "cue", "none"}}, {ID: "story-linked", Program: &routeSceneProgram{"split", "cue", "pulse"}}} {
		if !tried[c.ID] && (c.ID != "story-linked" || knowledge["persistent_anchor_layers"]) {
			next = append(next, c)
		}
	}
	return next
}

// Retrieve actual pinned Resource2Skill Wiki entries through the existing adapter.
// Registry text is never executed and only trusted capability identifiers may
// enable scene programs. Local evidence remains an explicit offline fallback.
func routeKnowledge(ctx context.Context, s routeEvolutionSpec, root, prov, py string) (map[string]bool, error) {
	if (s.WikiCheckout == "") != (s.WikiDir == "") {
		return nil, errors.New("both Wiki paths are required")
	}
	var result []byte
	var err error
	ids := map[string]bool{}
	research := filepath.Join(filepath.Dir(prov), "research")
	if s.WikiCheckout != "" {
		if !filepath.IsAbs(s.WikiCheckout) || !filepath.IsAbs(s.WikiDir) {
			return nil, errors.New("Wiki paths must be absolute")
		}
		cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(research, "video_wiki.py"), "--checkout", s.WikiCheckout, "--wiki", s.WikiDir, "production-context")
		cmd.Stderr = os.Stderr
		result, err = cmd.Output()
		if err != nil {
			return nil, err
		}
		var receipt struct {
			Schema           string `json:"schema"`
			Revision         string `json:"upstream_revision"`
			PromotionAllowed *bool  `json:"promotion_allowed"`
			Entries          []struct {
				ID               string `json:"skill_id"`
				PromotionAllowed *bool  `json:"promotion_allowed"`
			} `json:"entries"`
		}
		if len(result) > decisionLimit || json.Unmarshal(result, &receipt) != nil || receipt.Schema != "agentfactory.video-production-context/v1" || receipt.Revision != "1d562f932f65a7fe7ecfc40f946ad97b4b4dc866" || receipt.PromotionAllowed == nil || *receipt.PromotionAllowed {
			return nil, errors.New("invalid pinned Wiki receipt")
		}
		for _, entry := range receipt.Entries {
			if entry.PromotionAllowed == nil || *entry.PromotionAllowed {
				return nil, errors.New("untrusted admitted Wiki entry")
			}
			if strings.HasPrefix(entry.ID, "experience_") {
				ids[strings.TrimPrefix(entry.ID, "experience_")] = true
			}
		}
	} else {
		result, err = os.ReadFile(filepath.Join(research, "video_experience.json"))
		if err != nil {
			return nil, err
		}
		var rows []struct {
			ID string `json:"id"`
		}
		if len(result) > decisionLimit || json.Unmarshal(result, &rows) != nil {
			return nil, errors.New("invalid local experience")
		}
		for _, row := range rows {
			ids[row.ID] = true
		}
	}
	receipt := map[string]any{"schema": "director-route-knowledge/v1", "upstream_executed": s.WikiCheckout != "", "source_sha256": evolutionDigest(result), "ids": ids, "promotion_allowed": false}
	if err = experimentWriteOrMatch(filepath.Join(root, "knowledge.json"), evolutionJSON(receipt)); err != nil {
		return nil, err
	}
	return ids, nil
}

func routeInitial(s routeEvolutionSpec) ([]routeCandidate, error) {
	if !filepath.IsAbs(s.Study) || !directorMonitorHash.MatchString(s.StudySHA) || s.ReferenceStart < 0 {
		return nil, errors.New("invalid study binding")
	}
	raw, e := readDecision(s.Study)
	if e != nil || evolutionDigest(raw) != s.StudySHA {
		return nil, errors.New("study digest mismatch")
	}
	var study struct {
		Schema           string           `json:"schema"`
		Rejected         string           `json:"rejected_route"`
		Routes           []mechanismRoute `json:"routes"`
		PromotionAllowed *bool            `json:"promotion_allowed"`
	}
	if json.Unmarshal(raw, &study) != nil || study.Schema != "director-mechanism-first/v1" || study.Rejected != "isolated_low_detail_world_icons" || study.PromotionAllowed == nil || *study.PromotionAllowed {
		return nil, errors.New("invalid mechanism study")
	}
	ids := map[string]bool{}
	for _, r := range study.Routes {
		ids[r.ID] = true
	}
	out := []routeCandidate{{ID: "baseline"}}
	if ids["layered_scene_composite"] {
		out = append(out, routeCandidate{ID: "layered"})
	}
	if ids["integrated_3d_scene"] && s.Probe.Scene == "compute_flash" {
		out = append(out, routeCandidate{ID: "integrated"})
	}
	if s.Probe.HyperFrames != nil && ids["layered_scene_composite"] {
		out = append(out, routeCandidate{ID: "hyperframes"})
	}
	if len(out) < 2 {
		return nil, errors.New("no executable study routes")
	}
	return out, nil
}
func routeRenderGraph(ctx context.Context, s routeProbeSpec, candidates []routeCandidate, root, prov, py string, parallel int, externalHF bool) ([]routeEvolutionRow, error) {
	labels := make([]string, len(candidates))
	for i, c := range candidates {
		labels[i] = c.ID
	}
	graph, handlers := evolutionGraph(labels, func(ctx context.Context, i int) (json.RawMessage, error) {
		c := candidates[i]
		dir := filepath.Join(root, c.ID)
		record := filepath.Join(dir, "receipt.json")
		var row routeEvolutionRow
		if raw, e := readDecision(record); e == nil {
			if decodeDecision(raw, &row) != nil || !bytes.Equal(evolutionJSON(row.Candidate), evolutionJSON(c)) {
				return nil, errors.New("candidate receipt mismatch")
			}
		} else if !os.IsNotExist(e) {
			return nil, e
		} else if externalHF && c.HFProgram != nil {
			row.Candidate = c
			row.Render, e = hfImportRender(ctx, s, c, dir)
			if e != nil {
				return nil, e
			}
		} else {
			if _, e = os.Stat(dir); !os.IsNotExist(e) {
				return nil, errors.New("partial route render exists; recover or quarantine partial output")
			}
			var req map[string]any
			_ = json.Unmarshal(evolutionJSON(s), &req)
			req["route"] = c.ID
			req["output"] = dir
			if c.Program != nil {
				req["program"] = c.Program
			}
			if c.HFProgram != nil {
				req["hf_program"] = c.HFProgram
			}
			cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(prov, "director_route_probe.py"))
			cmd.Stdin = bytes.NewReader(evolutionJSON(req))
			cmd.Stderr = os.Stderr
			b, e := cmd.Output()
			if e != nil {
				return nil, e
			}
			if decodeDecision(b, &row.Render) != nil {
				return nil, errors.New("invalid render receipt")
			}
			row.Candidate = c
		}
		r := row.Render
		if r.Schema != "director-route-render/v1" || r.Route != c.ID || r.Frames != s.End-s.Start || r.PromotionAllowed == nil || *r.PromotionAllowed || r.ElapsedMS < 0 || !directorMonitorHash.MatchString(r.VideoSHA) {
			return nil, errors.New("invalid route render")
		}
		path := filepath.Join(dir, "candidate.mp4")
		h, e := jointFileHash(path)
		if e != nil || h != r.VideoSHA {
			return nil, errors.New("candidate bytes changed")
		}
		cmd := exec.CommandContext(ctx, py, "-I", filepath.Join(prov, "director_route_verify.py"))
		cmd.Stdin = bytes.NewReader(evolutionJSON(map[string]any{"path": path, "sha256": h, "frames": r.Frames}))
		cmd.Stderr = os.Stderr
		b, e := cmd.Output()
		if e != nil {
			return nil, e
		}
		var v routeDecode
		if decodeDecision(b, &v) != nil || v.Schema != "director-route-verify/v1" || v.SHA != h || v.Frames != r.Frames || !directorMonitorHash.MatchString(v.Audio) || v.Edge < 0 || v.Edge > 1 || v.Motion < 0 || v.Motion > 255 {
			return nil, errors.New("invalid route decode")
		}
		row.Decode = v
		data := evolutionJSON(row)
		if e = experimentWriteOrMatch(record, data); e != nil {
			return nil, e
		}
		return data, nil
	})
	res, _, e := executeBoundProductionParallel(ctx, graph, "director", productionValues{}, handlers, 3*time.Minute, parallel)
	if e != nil {
		return nil, e
	}
	var joined struct {
		Rows []routeEvolutionRow `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &joined) != nil || len(joined.Rows) != len(candidates) {
		return nil, errors.New("incomplete route experiment")
	}
	return joined.Rows, nil
}
func routeReviewEvidence(ctx context.Context, s routeEvolutionSpec, rows []routeEvolutionRow, root string, round int, wait time.Duration) (*routeReview, error) {
	dir := filepath.Join(root, "review")
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	// Generate the same evidence on replay and verify all stored attachments.
	var media []decisionMedia
	n := int64(s.Probe.End - s.Probe.Start)
	ref := s.Probe.Reference
	for _, k := range []int64{n / 4, 3 * n / 4} {
		b, e := finevisual.SampleJPEG(ctx, ref, s.ReferenceStart+k)
		if e != nil {
			return nil, e
		}
		media = append(media, decisionMedia{b, "image/jpeg", fmt.Sprintf("reference frame %d", s.ReferenceStart+k)})
	}
	b, e := extractMotionClip(ctx, ref, s.ReferenceStart, s.ReferenceStart+n)
	if e != nil {
		return nil, e
	}
	media = append(media, decisionMedia{b, "video/mp4", "reference continuous clip"})
	for _, row := range rows {
		path := filepath.Join(root, row.Candidate.ID, "candidate.mp4")
		for _, k := range []int64{n / 4, 3 * n / 4} {
			b, e := finevisual.SampleJPEG(ctx, path, k)
			if e != nil {
				return nil, e
			}
			media = append(media, decisionMedia{b, "image/jpeg", fmt.Sprintf("%s frame %d", row.Candidate.ID, k)})
		}
		b, e := os.ReadFile(path)
		if e != nil || evolutionDigest(b) != row.Render.VideoSHA {
			return nil, errors.New("candidate evidence changed")
		}
		media = append(media, decisionMedia{b, "video/mp4", row.Candidate.ID + " continuous clip"})
	}
	var attachments []decisionAttachment
	for i, m := range media {
		ext := "jpg"
		if m.Type == "video/mp4" {
			ext = "mp4"
		}
		attachments = append(attachments, decisionAttachment{fmt.Sprintf("evidence-%02d.%s", i+1, ext), m.Type, m.Role, evolutionDigest(m.Bytes)})
	}
	req := decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: fmt.Sprintf("route-round-%02d", round), Purpose: "route-artistic-review", Prompt: "Compare the same source beat against the reference. Use pass|repair|uncertain for composition, causality, style, motion, sound, continuity. Stills cannot verify motion/sound/continuity. Return {access:stills_only|continuous_audio_video,items:[{id,video_sha256,composition,causality,style,motion,sound,continuity,reason}]} in candidate order. No release or promotion. Source cue draft: " + string(evolutionJSON(s.Probe.Captions)) + ". Candidates: " + string(evolutionJSON(rows)), Attachments: attachments}
	req = withOutputSpecification[routeReview](req)
	request := filepath.Join(dir, "request.json")
	raw, specErr := compatibleDecisionBytes(request, req, false)
	if specErr != nil {
		return nil, specErr
	}
	if _, e = os.Stat(request); os.IsNotExist(e) {
		if _, e = stageDecisionMedia(dir, media); e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	}
	if e = checkDecisionMedia(dir, attachments); e != nil {
		return nil, e
	}
	if e = experimentWriteOrMatch(request, raw); e != nil {
		return nil, e
	}
	fmt.Fprintln(os.Stderr, "Route review requested:", request)
	deadline := time.Now().Add(wait)
	for {
		response, e := readDecision(filepath.Join(dir, "response.json"))
		if e == nil {
			var envelope decisionResponse
			var v routeReview
			if decodeDecision(response, &envelope) != nil || envelope.Schema != "agentfactory.external-decision-response/v1" || envelope.RequestSHA256 != evolutionDigest(raw) || strings.TrimSpace(envelope.Reviewer) == "" || len(envelope.Reviewer) > 128 || decodeDecision(envelope.Result, &v) != nil {
				return nil, errors.New("invalid route review response")
			}
			if e = routeReviewValid(v, rows); e != nil {
				return nil, e
			}
			if e = checkDecisionMedia(dir, attachments); e != nil {
				return nil, e
			}
			if e = experimentWriteOrMatch(filepath.Join(dir, "accepted.json"), evolutionJSON(evolutionDecisionReceipt{evolutionDigest(raw), evolutionDigest(response), envelope.Reviewer})); e != nil {
				return nil, e
			}
			return &v, nil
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
func routeReviewGraph(ctx context.Context, s routeEvolutionSpec, rows []routeEvolutionRow, root string, round int, wait time.Duration) (*routeReview, error) {
	p, h := evolutionGraph([]string{"route-artistic-review"}, func(ctx context.Context, _ int) (json.RawMessage, error) {
		v, e := routeReviewEvidence(ctx, s, rows, root, round, wait)
		return evolutionJSON(map[string]any{"review": v}), e
	})
	res, _, e := executeBoundProductionParallel(ctx, p, "director", productionValues{}, h, wait+time.Minute, 1)
	if e != nil {
		return nil, e
	}
	var report struct {
		Rows []struct {
			Review *routeReview `json:"review"`
		} `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &report) != nil || len(report.Rows) != 1 {
		return nil, errors.New("missing route review result")
	}
	return report.Rows[0].Review, nil
}
func runDirectorRouteEvolve(args []string) error {
	fs := flag.NewFlagSet("director-route-evolve", flag.ContinueOnError)
	spec := fs.String("spec", "", "source-bound route evolution spec")
	out := fs.String("output", "", "private run directory")
	prov := fs.String("provider", "", "trusted Python provider")
	py := fs.String("python", "", "trusted Python executable")
	rounds := fs.Int("rounds", 2, "round limit 1..3")
	parallel := fs.Int("parallel", 2, "parallel 1..2")
	wait := fs.Duration("review-wait", 3*time.Minute, "external review wait")
	minutes := fs.Int("minutes", 10, "total deadline minutes")
	resume := fs.Bool("resume", false, "replay completed work")
	externalHF := fs.Bool("external-hf-render", false, "use operator-authorized local render handoff; never upload automatically")
	compileOnly := fs.Bool("author-compile-only", false, "author and lint only; no render or approval")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if fs.NArg() != 0 || !filepath.IsAbs(*out) || !filepath.IsAbs(*prov) || !filepath.IsAbs(*py) || *rounds < 1 || *rounds > 3 || *parallel < 1 || *parallel > 2 || *wait < 0 || *wait > 5*time.Minute || *minutes < 1 || *minutes > 30 {
		return errors.New("invalid route evolution options")
	}
	raw, e := readDecision(*spec)
	if e != nil {
		return e
	}
	var s routeEvolutionSpec
	if e = decodeDecision(raw, &s); e != nil {
		return e
	}
	if e = validateRouteProbeSpec(s.Probe); e != nil {
		return e
	}
	if *externalHF && (!s.AuthorHF || *compileOnly) {
		return errors.New("external HF render requires author mode without compile-only")
	}
	if (s.AuthorHF || *compileOnly) && (s.Probe.HyperFrames == nil || !s.AuthorHF) {
		return errors.New("HF author requires opt-in and bound HyperFrames runtime")
	}
	next, e := routeInitial(s)
	if e != nil {
		return e
	}
	pd, e := directorProviderDigest(*prov)
	if e != nil {
		return e
	}
	font, e := jointFileHash(s.Probe.Font)
	if e != nil {
		return e
	}
	if !*resume {
		if e = os.Mkdir(*out, 0700); e != nil {
			return e
		}
	}
	resolved, e := filepath.EvalSymlinks(*out)
	if e != nil || resolved != *out {
		return errors.New("invalid output root")
	}
	lock, e := os.OpenFile(filepath.Join(*out, ".lock"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	fmt.Fprintln(lock, os.Getpid())
	lock.Close()
	defer os.Remove(lock.Name())
	binding := map[string]any{"spec_sha256": evolutionDigest(raw), "provider_sha256": pd, "font_sha256": font, "rounds": *rounds, "author_compile_only": *compileOnly}
	if *externalHF {
		binding["external_hf_render"] = true
	}
	bind := evolutionJSON(binding)
	if *resume {
		b, e := readDecision(filepath.Join(*out, "binding.json"))
		if e != nil || !bytes.Equal(b, bind) {
			return errors.New("resume binding changed")
		}
	} else if e = experimentWriteOrMatch(filepath.Join(*out, "binding.json"), bind); e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*minutes)*time.Minute)
	defer cancel()
	knowledge, e := routeKnowledge(ctx, s, *out, *prov, *py)
	if e != nil {
		return e
	}
	tried := map[string]bool{}
	var results []map[string]any
	audio := ""
	status := "research_budget_exhausted"
	if s.AuthorHF {
		admitted := false
		for _, c := range next {
			if c.ID == "hyperframes" {
				admitted = true
			}
		}
		if !admitted || !knowledge["cue_level_timing"] || !knowledge["motion_metric_regression"] {
			return errors.New("HF author requires admitted mechanism and timing/regression knowledge")
		}
		authored, err := hfAuthorGraph(ctx, s, *out, 1, knowledge, tried, nil, *wait)
		if err != nil {
			return err
		}
		if len(authored) == 0 {
			return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "external_hf_author_pending", "production_approved": false})
		}
		if *compileOnly {
			rows, err := hfCompileGraph(ctx, s.Probe, authored, *out, *prov, *py, *parallel)
			if err != nil {
				return err
			}
			if err = validateRouteProbeSpec(s.Probe); err != nil {
				return err
			}
			if d, err := directorProviderDigest(*prov); err != nil || d != pd {
				return errors.New("provider changed during HF compile")
			}
			if f, err := jointFileHash(s.Probe.Font); err != nil || f != font {
				return errors.New("font changed during HF compile")
			}
			if _, err = routeInitial(s); err != nil {
				return err
			}
			result := map[string]any{"status": "compiled_not_rendered", "rows": rows, "production_approved": false, "promotion_allowed": false}
			if err = experimentWriteOrMatch(filepath.Join(*out, "compile-report.json"), evolutionJSON(result)); err != nil {
				return err
			}
			return json.NewEncoder(os.Stdout).Encode(result)
		}
		// Compare authored programs to the baseline, not to a fixed HF preset.
		next = append([]routeCandidate{{ID: "baseline"}}, authored...)
	}
	for round := 1; round <= *rounds && len(next) > 0; round++ {
		dir := filepath.Join(*out, fmt.Sprintf("round-%02d", round))
		if e = os.MkdirAll(dir, 0700); e != nil {
			return e
		}
		if e = experimentWriteOrMatch(filepath.Join(dir, "programs.json"), evolutionJSON(next)); e != nil {
			return e
		}
		if *externalHF {
			ready, err := hfRenderHandoff(ctx, s.Probe, next, dir, *prov, *py, *parallel)
			if err != nil {
				return err
			}
			if !ready {
				return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "authorized_hf_render_pending", "round": round, "directory": dir, "production_approved": false, "promotion_allowed": false})
			}
		}
		rows, e := routeRenderGraph(ctx, s.Probe, next, dir, *prov, *py, *parallel, *externalHF)
		if e != nil {
			return e
		}
		for _, r := range rows {
			tried[r.Candidate.ID] = true
			if audio == "" {
				audio = r.Decode.Audio
			} else if audio != r.Decode.Audio {
				return errors.New("route audio mismatch")
			}
		}
		review, e := routeReviewGraph(ctx, s, rows, dir, round, *wait)
		if e != nil {
			return e
		}
		entry := map[string]any{"round": round, "rows": rows}
		results = append(results, entry)
		if review == nil {
			status = "external_artistic_review_pending"
			break
		}
		entry["review"] = review
		if e = experimentWriteOrMatch(filepath.Join(dir, "result.json"), evolutionJSON(entry)); e != nil {
			return e
		}
		if s.AuthorHF && round < *rounds {
			next, e = hfAuthorGraph(ctx, s, *out, round+1, knowledge, tried, results, *wait)
			if e != nil {
				return e
			}
			if len(next) == 0 {
				status = "external_hf_author_pending"
				break
			}
		} else if s.AuthorHF {
			next = nil
			break
		} else {
			next = routeNext(*review, tried, knowledge)
		}
		if len(next) == 0 {
			status = "no_supported_next_mechanism"
			break
		}
	}
	if e = validateRouteProbeSpec(s.Probe); e != nil {
		return e
	}
	if _, e = routeInitial(s); e != nil {
		return e
	}
	d, e := directorProviderDigest(*prov)
	if e != nil || d != pd {
		return errors.New("provider changed")
	}
	f, e := jointFileHash(s.Probe.Font)
	if e != nil || f != font {
		return errors.New("font changed")
	}
	result := map[string]any{"schema": "director-route-evolution/v1", "status": status, "rounds": results, "resource2skill_upstream_executed": s.WikiCheckout != "", "promotion_allowed": false, "production_approved": false, "generated_video": "not_executed_no_provider", "limitations": []string{"Task-local declarative scene programs only; no arbitrary new algorithms or admitted reusable skill.", "External review identity unattested; no independent holdout or full artistic acceptance.", "Reference is illustrative, not author's toolchain proof."}}
	if status != "external_artistic_review_pending" && status != "external_hf_author_pending" {
		if e = experimentWriteOrMatch(filepath.Join(*out, "final.json"), evolutionJSON(result)); e != nil {
			return e
		}
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}
