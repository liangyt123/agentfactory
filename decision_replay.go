package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxReplayRequests = 4096

type priorDecision struct {
	dir       string
	hash      string
	duplicate bool
}

// One prior response can satisfy at most one request in the replacement run.
// Matching is content-based rather than sequence-based because parallel DAG
// branches need not allocate their numbered request IDs in the same order.
type decisionReplay struct {
	mu      sync.Mutex
	entries map[string]priorDecision
	used    map[string]bool
}

func replayKey(req decisionRequest) (string, error) {
	req.ID = ""
	if req.Context != nil {
		c := *req.Context
		c.Execution = nil
		req.Context = &c
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}

func openDecisionReplay(root string) (*decisionReplay, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("prior decision run must be an absolute path")
	}
	dir := filepath.Join(root, "decisions")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("prior decision directory missing or not a real directory")
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	entries, err := f.ReadDir(maxReplayRequests + 1)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	if len(entries) > maxReplayRequests {
		return nil, errors.New("prior decision journal exceeds entry limit")
	}
	r := &decisionReplay{entries: make(map[string]priorDecision), used: make(map[string]bool)}
	for _, entry := range entries {
		if !entry.IsDir() {
			return nil, errors.New("unexpected prior decision journal entry")
		}
		path := filepath.Join(dir, entry.Name())
		raw, err := readDecision(filepath.Join(path, "request.json"))
		if errors.Is(err, os.ErrNotExist) {
			// A crash before publication is harmless only if no response or
			// dispatch marker exists. Do not index an incomplete request.
			for _, name := range []string{"response.json", "dispatch.json", "accepted.json", "replay.json"} {
				if _, e := os.Lstat(filepath.Join(path, name)); !errors.Is(e, os.ErrNotExist) {
					return nil, errors.New("prior decision evidence without request")
				}
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		var req decisionRequest
		if err := decodeDecision(raw, &req); err != nil {
			return nil, err
		}
		if req.Schema != "agentfactory.external-decision-request/v1" || req.ID != entry.Name() || !recipeIdentifier.MatchString(req.Purpose) || len(req.Prompt) == 0 || len(req.Prompt) > 256<<10 || len(req.Attachments) > 32 {
			return nil, errors.New("invalid prior decision request")
		}
		key, err := replayKey(req)
		if err != nil {
			return nil, err
		}
		if prev, exists := r.entries[key]; exists {
			prev.duplicate = true
			r.entries[key] = prev
			continue
		}
		r.entries[key] = priorDecision{dir: path, hash: digest(raw)}
	}
	return r, nil
}

// Replay an exact request and evidence, or a legacy request that differs
// only by lacking the current inferred output type guidance. The replay
// receipt records the legacy case and the caller revalidates the result.
// A missing response is an ambiguous effect, never a reason to redispatch.
func (r *decisionReplay) restore(ctx context.Context, dir, hash string, req decisionRequest) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	key, err := replayKey(req)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	old, found := r.entries[key]
	legacyContext, legacySpec := false, false
	if !found && req.Context != nil {
		legacy := req
		legacy.Context = nil
		legacyKey, keyErr := replayKey(legacy)
		if keyErr != nil {
			r.mu.Unlock()
			return false, keyErr
		}
		if previous, ok := r.entries[legacyKey]; ok {
			key, old, found, legacyContext = legacyKey, previous, true, true
		}
	}
	if !found && req.OutputSpecification != nil {
		legacy := req
		legacy.Context = nil
		legacy.OutputSpecification = nil
		legacyKey, keyErr := replayKey(legacy)
		if keyErr != nil {
			r.mu.Unlock()
			return false, keyErr
		}
		if previous, ok := r.entries[legacyKey]; ok {
			key, old, found, legacyContext, legacySpec = legacyKey, previous, true, req.Context != nil, true
		}
	}
	if !found {
		r.mu.Unlock()
		return false, nil
	}
	if old.duplicate || r.used[key] {
		r.mu.Unlock()
		return false, errors.New("ambiguous or already replayed prior decision")
	}
	r.used[key] = true
	r.mu.Unlock()
	raw, err := readDecision(filepath.Join(old.dir, "request.json"))
	if err != nil || digest(raw) != old.hash {
		return false, errors.New("prior decision request changed")
	}
	// The key includes the ordered attachment manifest. Use only the current
	// producer-generated names when opening the prior directory.
	if err := checkDecisionMedia(old.dir, req.Attachments); err != nil {
		return false, err
	}
	response, err := readDecision(filepath.Join(old.dir, "response.json"))
	recoveredCorrection := false
	correctionEvidenceHash := ""
	if errors.Is(err, os.ErrNotExist) {
		// A prior provider response with a mismatched outer identity is evidence
		// of a completed but unusable call. Preserve it and issue a fresh,
		// request-bound decision; never relabel that answer as belonging to this
		// request.
		rejectedRaw, rejectedErr := readDecision(filepath.Join(old.dir, "acp-envelope-rejected.json"))
		var rejected struct {
			RequestSHA256 string          `json:"request_sha256"`
			Raw           string          `json:"raw"`
			Error         string          `json:"error"`
			Checks        map[string]bool `json:"checks,omitempty"`
		}
		if rejectedErr == nil && decodeDecision(rejectedRaw, &rejected) == nil && rejected.RequestSHA256 == old.hash && rejected.Error == "ACP decision response identity mismatch" && json.Valid([]byte(rejected.Raw)) {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			return false, writeDecision(filepath.Join(dir, "replay-rejected-prior.json"), map[string]any{
				"schema": "agentfactory.external-decision-rejected-prior/v1", "prior_directory": old.dir,
				"prior_request_sha256": old.hash, "prior_rejected_evidence_sha256": digest(rejectedRaw),
				"request_sha256": hash, "action": "redispatch_exact_request",
			})
		}
		// An ACP correction may have returned a complete but delimiter-damaged
		// envelope before the adapter could publish response.json. Recover only
		// that exact request-bound evidence, then let the caller's typed and
		// domain validators accept or reject it as usual.
		correctionRaw, correctionErr := readDecision(filepath.Join(old.dir, "acp-json-correction.json"))
		var correction struct {
			RequestSHA256 string `json:"request_sha256"`
			Raw           string `json:"raw"`
		}
		if correctionErr != nil || decodeDecision(correctionRaw, &correction) != nil || correction.RequestSHA256 != old.hash {
			return false, fmt.Errorf("prior decision %s has no complete response; refusing ambiguous redispatch", filepath.Base(old.dir))
		}
		response = extractACPEnvelope([]byte(correction.Raw), old.hash)
		if response == nil {
			return false, fmt.Errorf("prior decision %s ACP correction is not structurally recoverable", filepath.Base(old.dir))
		}
		recoveredCorrection = true
		correctionEvidenceHash = digest(correctionRaw)
		err = nil
	}
	if err != nil {
		return false, err
	}
	var envelope decisionResponse
	if err := decodeDecision(response, &envelope); err != nil {
		return false, err
	}
	if envelope.Schema != "agentfactory.external-decision-response/v1" || envelope.RequestSHA256 != old.hash || strings.TrimSpace(envelope.Reviewer) == "" || len(envelope.Reviewer) > 128 || len(envelope.Result) == 0 {
		return false, errors.New("prior decision response identity mismatch")
	}
	responseHash := digest(response)
	accepted := false
	receiptRaw, err := readDecision(filepath.Join(old.dir, "accepted.json"))
	if err == nil {
		var receipt struct {
			RequestSHA256  string `json:"request_sha256"`
			ResponseSHA256 string `json:"response_sha256"`
			Reviewer       string `json:"reviewer"`
			Scope          string `json:"scope"`
		}
		if err := decodeDecision(receiptRaw, &receipt); err != nil {
			return false, err
		}
		if receipt.RequestSHA256 != old.hash || receipt.ResponseSHA256 != responseHash || receipt.Reviewer != envelope.Reviewer || receipt.Scope == "" {
			return false, errors.New("prior decision acceptance receipt mismatch")
		}
		accepted = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	// Preserve both original byte digests; the new envelope must refer to the
	// current request hash, and its typed result is revalidated by the caller.
	if err := writeDecision(filepath.Join(dir, "replay.json"), map[string]any{
		"schema":          "agentfactory.external-decision-replay/v1",
		"prior_directory": old.dir, "prior_request_sha256": old.hash,
		"prior_response_sha256": responseHash, "prior_accepted": accepted,
		"prior_response_recovered_from_acp_correction": recoveredCorrection,
		"prior_acp_correction_evidence_sha256":         correctionEvidenceHash,
		"request_sha256":                               hash, "prior_missing_decision_context": legacyContext, "prior_missing_output_specification": legacySpec,
	}); err != nil {
		return false, err
	}
	envelope.RequestSHA256 = hash
	if err := writeDecision(filepath.Join(dir, "response.json"), envelope); err != nil {
		return false, err
	}
	return true, nil
}
