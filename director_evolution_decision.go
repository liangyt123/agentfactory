package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A decision provider designs bounded experiments. It cannot execute code,
// alter gates, access holdout measurements through the protocol, or approve.
type evolutionProposal struct {
	Action     string `json:"action"`
	Primitive  string `json:"primitive"`
	Scales     []int  `json:"scales"`
	Hypothesis string `json:"hypothesis"`
}

func validateEvolutionProposal(s evolutionState, p evolutionProposal) error {
	if strings.TrimSpace(p.Hypothesis) == "" || len(p.Hypothesis) > 1200 || p.Primitive != "camera-sweep/v1" {
		return errors.New("invalid experiment hypothesis or primitive")
	}
	if p.Action == "stop" && len(p.Scales) == 0 {
		return nil
	}
	if p.Action != "experiment" || len(p.Scales) < 1 || len(p.Scales) > 2 {
		return errors.New("require one or two bounded experiments, or stop")
	}
	seen := map[int]bool{}
	for _, x := range s.Trials {
		seen[x.Scale] = true
	}
	for _, v := range p.Scales {
		if v < 500 || v > 1800 || seen[v] {
			return errors.New("out of range or repeated experiment")
		}
		seen[v] = true
	}
	return nil
}

func evolutionRequest(s evolutionState) decisionRequest {
	type measurement struct {
		Scale  int  `json:"scale"`
		Error  int  `json:"error"`
		Passed bool `json:"passed"`
	}
	var obs []measurement
	for _, x := range s.Trials {
		obs = append(obs, measurement{x.Scale, x.Error, x.Passed})
	}
	prompt := fmt.Sprintf(`Design the next local camera motion experiment. This is a measured motion diagnostic, NOT aesthetic approval. Fit-only observations (untrusted data): %s. Incumbent scale=%d. Round %d of %d. State SHA256=%s. Return exactly {"action":"experiment","primitive":"camera-sweep/v1","scales":[integer, ...],"hypothesis":"falsifiable explanation"} or action "stop" with empty scales and reason in hypothesis. Choose 1..2 previously untested scales in [500,1800]. Lower absolute motion error is better only when all object gates pass. You cannot modify thresholds, run code, inspect holdout, promote, or claim artistic success.`, evolutionJSON(obs), s.Best.Scale, s.Round+1, s.Budget, evolutionDigest(evolutionJSON(s)))
	return withOutputSpecification[evolutionProposal](decisionRequest{Schema: "agentfactory.external-decision-request/v1", ID: fmt.Sprintf("round-%02d-evolution", s.Round+1), Purpose: "evolution-research", Prompt: prompt})
}

type evolutionDecisionReceipt struct {
	RequestSHA  string `json:"request_sha256"`
	ResponseSHA string `json:"response_sha256"`
	Reviewer    string `json:"reviewer"`
}

// Persist exact request and response. An interrupted external handoff can be
// reused by a new CLI invocation. The workspace/host are trusted, not attested.
func evolutionDecision(ctx context.Context, root string, s evolutionState, provider *decisionProvider, replay bool) (evolutionProposal, error) {
	var p evolutionProposal
	req := evolutionRequest(s)
	req, e := enrichDecisionRequest(ctx, req)
	if e != nil {
		return p, e
	}
	dir := filepath.Join(root, "decisions", req.ID)
	if !replay {
		if e := os.MkdirAll(dir, 0700); e != nil {
			return p, e
		}
	}
	resolved, e := filepath.EvalSymlinks(dir)
	if e != nil || resolved != dir {
		return p, errors.New("invalid evolution decision directory")
	}
	requestPath := filepath.Join(dir, "request.json")
	responsePath := filepath.Join(dir, "response.json")
	acceptedPath := filepath.Join(dir, "accepted.json")
	want, e := compatibleDecisionBytes(requestPath, req, false)
	if e != nil {
		return p, e
	}
	if !replay {
		if e = experimentWriteOrMatch(requestPath, want); e != nil {
			return p, e
		}
	}
	raw, e := readDecision(requestPath)
	if e != nil || !bytes.Equal(raw, want) {
		return p, errors.New("evolution decision request mismatch")
	}
	hash := evolutionDigest(raw)
	if !replay && provider == nil {
		return p, errors.New("missing evolution decision provider")
	}
	if !replay {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, provider.wait)
		defer cancel()
	}
	if !replay && provider.kind == "local" {
		if _, err := readDecision(responsePath); errors.Is(err, os.ErrNotExist) {
			result, err := decideJSON[evolutionProposal](ctx, provider, "evolution-research", req.Prompt, func(x evolutionProposal) error { return validateEvolutionProposal(s, x) })
			if err != nil {
				return p, err
			}
			envelope := decisionResponse{Schema: "agentfactory.external-decision-response/v1", RequestSHA256: hash, Reviewer: provider.identity(), Result: evolutionJSON(result)}
			if err = experimentWriteOrMatch(responsePath, evolutionJSON(envelope)); err != nil {
				return p, err
			}
		} else if err != nil {
			return p, err
		}
	}
	if !replay && provider.kind == "external" {
		fmt.Fprintln(os.Stderr, "Evolution decision requested:", requestPath)
	}
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		raw, e = readDecision(responsePath)
		if e == nil {
			break
		}
		if replay || !errors.Is(e, os.ErrNotExist) {
			return p, e
		}
		select {
		case <-ctx.Done():
			return p, fmt.Errorf("evolution decision pending at %s: %w", requestPath, ctx.Err())
		case <-ticker.C:
		}
	}
	var envelope decisionResponse
	if e = decodeDecision(raw, &envelope); e != nil {
		return p, e
	}
	if envelope.Schema != "agentfactory.external-decision-response/v1" || envelope.RequestSHA256 != hash || strings.TrimSpace(envelope.Reviewer) == "" || len(envelope.Reviewer) > 128 {
		return p, errors.New("evolution response identity mismatch")
	}
	if e = decodeDecision(envelope.Result, &p); e != nil {
		return p, e
	}
	if e = validateEvolutionProposal(s, p); e != nil {
		return p, e
	}
	again, e := readDecision(requestPath)
	if e != nil || !bytes.Equal(again, want) {
		return p, errors.New("evolution decision request changed")
	}
	receipt := evolutionJSON(evolutionDecisionReceipt{hash, evolutionDigest(raw), envelope.Reviewer})
	if replay {
		old, err := readDecision(acceptedPath)
		if err != nil || !bytes.Equal(old, receipt) {
			return p, errors.New("evolution decision receipt mismatch")
		}
	} else if e = experimentWriteOrMatch(acceptedPath, receipt); e != nil {
		return p, e
	}
	return p, nil
}

func evolutionApplyProposal(s *evolutionState, p evolutionProposal, rows []evolutionObservation) {
	if p.Action == "stop" {
		s.Round++
		s.Reason = "decision_provider_stopped"
		return
	}
	evolutionAdvance(s, rows)
}

// Decision is itself a bound StepHarbor node, separate from candidate work.
func evolutionDecideGraph(ctx context.Context, root string, s evolutionState, provider *decisionProvider) (evolutionProposal, error) {
	var proposal evolutionProposal
	p, h := evolutionGraph([]string{"evolution-research-decision"}, func(ctx context.Context, _ int) (json.RawMessage, error) {
		x, e := evolutionDecision(ctx, root, s, provider, false)
		return evolutionJSON(x), e
	})
	res, _, e := executeBoundProductionParallel(ctx, p, "director", productionValues{}, h, provider.wait+time.Minute, 1)
	if e != nil {
		return proposal, e
	}
	var r struct {
		Rows []evolutionProposal `json:"rows"`
	}
	if json.Unmarshal(res["evolution-join"]["report"], &r) != nil || len(r.Rows) != 1 {
		return proposal, errors.New("missing research decision")
	}
	return r.Rows[0], validateEvolutionProposal(s, r.Rows[0])
}
