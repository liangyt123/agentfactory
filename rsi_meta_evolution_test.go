package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateRSIMetaProposal(t *testing.T) {
	requestSHA := strings.Repeat("a", 64)
	valid := rsiMetaProposal{
		Schema:        "agentfactory.rsi-meta-agent-proposal/v1",
		RequestSHA256: requestSHA,
		Method: rsiMetaMethod{
			Operators: []string{"local_mutation", "frontier_expansion"},
			Selection: "beam", Radius: 3, BeamWidth: 2, FailureWeight: 25,
		},
		Hypothesis: "A small beam preserves diverse promising branches when the local incumbent stagnates.",
	}
	if err := validateRSIMetaProposal(requestSHA, valid); err != nil {
		t.Fatal(err)
	}
	noOp := valid
	noOp.Method = rsiMetaMethod{Operators: []string{"local_mutation"}, Selection: "greedy", Radius: 1, BeamWidth: 1}
	if err := validateRSIMetaProposal(requestSHA, noOp); err != nil {
		t.Fatalf("no-op baseline proposal rejected: %v", err)
	}
	cases := []struct {
		name string
		edit func(*rsiMetaProposal)
	}{
		{"wrong request", func(p *rsiMetaProposal) { p.RequestSHA256 = strings.Repeat("b", 64) }},
		{"unknown operator", func(p *rsiMetaProposal) { p.Method.Operators = []string{"shell"} }},
		{"duplicate operator", func(p *rsiMetaProposal) { p.Method.Operators = []string{"local_mutation", "local_mutation"} }},
		{"empty operators", func(p *rsiMetaProposal) { p.Method.Operators = nil }},
		{"out of range radius", func(p *rsiMetaProposal) { p.Method.Radius = 9 }},
		{"invalid selection", func(p *rsiMetaProposal) { p.Method.Selection = "oracle" }},
		{"greedy width", func(p *rsiMetaProposal) { p.Method.Selection = "greedy"; p.Method.BeamWidth = 2 }},
		{"invalid weight", func(p *rsiMetaProposal) { p.Method.FailureWeight = 51 }},
		{"missing hypothesis", func(p *rsiMetaProposal) { p.Hypothesis = " " }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := valid
			got.Method.Operators = append([]string(nil), valid.Method.Operators...)
			tc.edit(&got)
			if err := validateRSIMetaProposal(requestSHA, got); err == nil {
				t.Fatal("invalid proposal accepted")
			}
		})
	}
}

func TestRSIMetaRequestStrictDecode(t *testing.T) {
	raw := []byte(`{"schema":"agentfactory.rsi-meta-agent-request/v2","generation":2,"protocol":{},"protocol_sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","history_sha256":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","source_evidence":[],"source_summary":{},"prior_source_reports":[],"allowed_method_schema":{},"instruction":"source only"}`)
	var request rsiMetaRequest
	if err := decodeDecision(raw, &request); err != nil {
		t.Fatal(err)
	}
	if request.Schema != "agentfactory.rsi-meta-agent-request/v2" || request.Generation != 2 ||
		len(request.Protocol) == 0 || len(request.PriorSourceReports) == 0 {
		t.Fatalf("request not decoded: %+v", request)
	}
	withUnknown := []byte(strings.TrimSuffix(string(raw), "}") + `,"hidden_transfer":true}`)
	if err := decodeDecision(withUnknown, &request); err == nil {
		t.Fatal("unknown transfer field accepted")
	}
}

func TestParseRSIMetaStage(t *testing.T) {
	cases := []struct {
		stage      string
		kind       string
		generation int
		ok         bool
	}{
		{"rsi-meta-prepare-001", "prepare", 1, true},
		{"rsi-meta-decide-003", "decide", 3, true},
		{"rsi-meta-source-evaluate-005", "source-evaluate", 5, true},
		{"rsi-meta-final-evaluate", "final-evaluate", 0, true},
		{"rsi-meta-decide-000", "", 0, false},
		{"rsi-meta-prepare-006", "", 0, false},
		{"rsi-meta-decide-x", "", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.stage, func(t *testing.T) {
			kind, generation, err := parseRSIMetaStage(tc.stage)
			if (err == nil) != tc.ok || kind != tc.kind || generation != tc.generation {
				t.Fatalf("got %q %d %v", kind, generation, err)
			}
		})
	}
}

func TestSameRSIMetaMethod(t *testing.T) {
	a := rsiMetaMethod{Operators: []string{"local_mutation", "frontier_expansion"}, Selection: "beam", Radius: 2, BeamWidth: 3}
	b := a
	if !sameRSIMetaMethod(a, b) {
		t.Fatal("identical methods differ")
	}
	b.Operators = []string{"frontier_expansion", "local_mutation"}
	if sameRSIMetaMethod(a, b) {
		t.Fatal("operator order change was not represented")
	}
}
