package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// decision-submit is the file handoff writer, not an approval. The host
// computes the envelope from the request it actually read. The production
// runtime still rechecks identity, attachment bytes and domain evidence.
func runDecisionSubmit(args []string, input io.Reader) error {
	fs := flag.NewFlagSet("decision-submit", flag.ContinueOnError)
	requestPath := fs.String("request", "", "path to the issued request.json")
	requestSHA := fs.String("request-sha256", "", "SHA-256 of the exact request you reviewed")
	reviewer := fs.String("reviewer", "", "host reviewer label (not a verified identity)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || filepath.Base(*requestPath) != "request.json" || !validDecisionSHA256(*requestSHA) ||
		strings.TrimSpace(*reviewer) == "" || len(*reviewer) > 128 {
		return errors.New("decision-submit requires -request, -request-sha256, and -reviewer; supply only task JSON on stdin")
	}
	raw, err := readDecision(*requestPath)
	if err != nil {
		return err
	}
	if digest(raw) != *requestSHA {
		return errors.New("decision request differs from the reviewed bytes")
	}
	var req decisionRequest
	if err := decodeDecision(raw, &req); err != nil {
		return err
	}
	if req.Schema != "agentfactory.external-decision-request/v1" || req.ID != filepath.Base(filepath.Dir(*requestPath)) || req.Purpose == "" {
		return errors.New("invalid issued decision request")
	}
	payload, err := io.ReadAll(io.LimitReader(input, decisionLimit+1))
	if err != nil {
		return err
	}
	if err := validateDecisionSubmission(req.OutputSpecification, payload); err != nil {
		return err
	}
	// Fail before publication if the request changed while reading stdin.
	current, err := readDecision(*requestPath)
	if err != nil || digest(current) != *requestSHA {
		return errors.New("decision request changed during submission")
	}
	return writeDecision(filepath.Join(filepath.Dir(*requestPath), "response.json"), decisionResponse{
		Schema: "agentfactory.external-decision-response/v1", RequestSHA256: *requestSHA,
		Reviewer: *reviewer, Result: payload,
	})
}

func validateDecisionSubmission(spec *decisionOutputSpecification, raw []byte) error {
	var value any
	if err := decodeDecision(raw, &value); err != nil {
		return fmt.Errorf("task result JSON: %w", err)
	}
	if value == nil {
		return errors.New("task result cannot be null")
	}
	if spec == nil || spec.Status != "available" || spec.Schema != "agentfactory.go-output-shape/v1" || len(spec.Shape) > 24<<10 {
		return errors.New("request has no supported result shape; cannot preflight")
	}
	var shape jsonschema.Schema
	if err := json.Unmarshal(spec.Shape, &shape); err != nil {
		return fmt.Errorf("request result shape: %w", err)
	}
	// Default Resolve permits local references only, never network access.
	schema, err := shape.Resolve(nil)
	if err != nil {
		return fmt.Errorf("request result shape: %w", err)
	}
	if err := schema.Validate(value); err != nil {
		return fmt.Errorf("task result shape: %w", err)
	}
	return nil
}
