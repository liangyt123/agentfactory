// Package patternreplay is an authored example adapter. It learns a deliberately small ordered symbolic rule:
// event types and which steps carry one identity. Domain adapters must ground
// those event labels and identities before this package sees them.
package patternreplay

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/liangyt123/agentfactory/evidence"
	"regexp"
	"slices"
	"time"
)

const Schema = "agentfactory.example.symbolic-pattern-experiment/v1"

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var symbolPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,63}$`)

type Event struct {
	Kind     string `json:"kind"`
	Subject  string `json:"subject,omitempty"`
	Evidence string `json:"evidence_sha256,omitempty"`
}
type Trace struct {
	ID     string  `json:"id"`
	Source string  `json:"source_sha256"`
	Events []Event `json:"events"`
}
type Step struct {
	Kind         string `json:"kind"`
	SubjectGroup int    `json:"subject_group"`
}
type Candidate struct {
	SHA     string   `json:"sha256"`
	Steps   []Step   `json:"steps"`
	Support []string `json:"support_trace_sha256"`
}
type Request struct {
	Trigger  Event          `json:"trigger"`
	Bindings map[int]string `json:"bindings"`
}
type Trial struct {
	Axis     string  `json:"axis"`
	Request  Request `json:"request"`
	Observed Trace   `json:"observed"`
	Want     string  `json:"want"`
}
type Experiment struct {
	Schema        string  `json:"schema"`
	EvidenceScope string  `json:"evidence_scope"`
	Learn         []Trace `json:"learn"`
	Trials        []Trial `json:"trials"`
}
type Outcome struct {
	Case              string  `json:"case"`
	Axis              string  `json:"axis"`
	Status            string  `json:"status"`
	Reason            string  `json:"reason,omitempty"`
	Expected          string  `json:"expected"`
	Pass              bool    `json:"pass"`
	Built             []Event `json:"rebuilt,omitempty"`
	ProvenanceOverlap bool    `json:"provenance_overlap"`
}
type DiagnosticCoverage struct {
	SameTaskPositive         int `json:"same_task_positive"`
	HeldoutPositive          int `json:"heldout_positive"`
	HeldoutOrderNegative     int `json:"heldout_order_negative"`
	HeldoutIdentityNegative  int `json:"heldout_identity_negative"`
	HeldoutTriggerAbstention int `json:"heldout_trigger_abstention"`
}

func (c DiagnosticCoverage) complete() bool {
	return c.SameTaskPositive > 0 && c.HeldoutPositive > 0 && c.HeldoutOrderNegative > 0 && c.HeldoutIdentityNegative > 0 && c.HeldoutTriggerAbstention > 0
}

type Report struct {
	EvidenceScope              string             `json:"evidence_scope"`
	Rule                       Candidate          `json:"rule"`
	Outcomes                   []Outcome          `json:"outcomes"`
	AllExpected                bool               `json:"all_expected"`
	FixtureEvidence            []evidence.Record  `json:"fixture_evidence"`
	RuleEvidence               evidence.Record    `json:"rule_derivation_evidence"`
	Coverage                   DiagnosticCoverage `json:"coverage"`
	CompleteDiagnosticCoverage bool               `json:"complete_diagnostic_coverage"`
}

func hash(x any) string { b, _ := json.Marshal(x); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func validTrace(x Trace) bool {
	if !symbolPattern.MatchString(x.ID) || !digestPattern.MatchString(x.Source) || len(x.Events) < 1 || len(x.Events) > 16 {
		return false
	}
	seen := map[string]bool{}
	for _, e := range x.Events {
		if !symbolPattern.MatchString(e.Kind) || (e.Subject != "" && !symbolPattern.MatchString(e.Subject)) || !digestPattern.MatchString(e.Evidence) || seen[e.Evidence] {
			return false
		}
		seen[e.Evidence] = true
	}
	return true
}
func normalize(x Trace) []Step {
	ids := map[string]int{}
	out := make([]Step, 0, len(x.Events))
	for _, e := range x.Events {
		g := 0
		if e.Subject != "" {
			g = ids[e.Subject]
			if g == 0 {
				g = len(ids) + 1
				ids[e.Subject] = g
			}
		}
		out = append(out, Step{Kind: e.Kind, SubjectGroup: g})
	}
	return out
}

// Infer derives both the ordered step shape and identity partition; checks
// exact agreement, rather than inventing exceptions for mixed evidence.
func Infer(x []Trace) (Candidate, error) {
	if len(x) < 2 || len(x) > 8 {
		return Candidate{}, errors.New("need 2–8 independent evidence traces")
	}
	seen := map[string]bool{}
	support := []string{}
	var path []Step
	held := map[string]bool{}
	ids := map[string]bool{}
	for i, t := range x {
		if !validTrace(t) || ids[t.ID] || seen[t.Source] || len(t.Events) < 2 {
			return Candidate{}, errors.New("missing or duplicated training provenance")
		}
		ids[t.ID] = true
		seen[t.Source] = true
		for _, e := range t.Events {
			if held[e.Evidence] {
				return Candidate{}, errors.New("training evidence is reused")
			}
			held[e.Evidence] = true
		}
		a := normalize(t)
		if i == 0 {
			path = a
		} else if !slices.Equal(path, a) {
			return Candidate{}, errors.New("conflicting observed order or identity; do not infer this rule")
		}
		support = append(support, hash(t))
	}
	slices.Sort(support)
	c := Candidate{Steps: path, Support: support}
	c.SHA = hash(c)
	return c, nil
}

// Rebuild takes only the separately supplied trigger and available identity bindings.
// It cannot use the comparison observation as lookahead.
func Rebuild(c Candidate, r Request) ([]Event, string) {
	known := c.SHA
	c.SHA = ""
	if !digestPattern.MatchString(known) || known != hash(c) || len(c.Steps) < 2 {
		return nil, "candidate_digest_changed"
	}
	if c.Steps[0].Kind != r.Trigger.Kind {
		return nil, "trigger_not_observed"
	}
	first := c.Steps[0].SubjectGroup
	if (first == 0 && r.Trigger.Subject != "") || (first > 0 && !symbolPattern.MatchString(r.Trigger.Subject)) {
		return nil, "missing_trigger_identity"
	}
	by := map[int]string{}
	subjects := map[string]bool{}
	groups := map[int]bool{}
	for _, s := range c.Steps {
		if s.SubjectGroup > 0 {
			groups[s.SubjectGroup] = true
		}
	}
	if first > 0 {
		by[first] = r.Trigger.Subject
		subjects[r.Trigger.Subject] = true
	}
	for g, s := range r.Bindings {
		if g <= 0 || g == first || !groups[g] || subjects[s] || !symbolPattern.MatchString(s) {
			return nil, "contradictory_identity_binding"
		}
		by[g] = s
		subjects[s] = true
	}
	out := make([]Event, 0, len(c.Steps))
	for _, s := range c.Steps {
		if s.SubjectGroup > 0 && by[s.SubjectGroup] == "" {
			return nil, "missing_identity_binding"
		}
		out = append(out, Event{Kind: s.Kind, Subject: by[s.SubjectGroup]})
	}
	return out, ""
}
func compare(pred, observed []Event) (string, string) {
	if len(pred) != len(observed) {
		return "mismatch", "event_count"
	}
	for i, p := range pred {
		if p.Kind != observed[i].Kind {
			return "mismatch", "event_order"
		}
		if p.Subject != observed[i].Subject {
			return "mismatch", "subject_identity"
		}
	}
	return "match", ""
}
func Evaluate(x Experiment) (Report, error) {
	if x.Schema != Schema || x.EvidenceScope != "authored_fixture" || len(x.Trials) == 0 || len(x.Trials) > 32 {
		return Report{}, errors.New("invalid experiment scope or bounded trials")
	}
	rule, err := Infer(x.Learn)
	if err != nil {
		return Report{}, err
	}
	out := Report{EvidenceScope: x.EvidenceScope, Rule: rule, AllExpected: true}
	// Deliberately emit existing evidence.Record values, not another registry or
	// independently promoted Knowledge. These are synthetic source attestations.
	authoredAt := time.Unix(0, 0).UTC()
	idsForRule := []string{}
	for _, t := range x.Learn {
		e, err := evidence.NewRecord(evidence.Record{Kind: evidence.KindObservation, Subject: t.ID,
			Claim:       "Authored symbolic trace with typed event order and subject identifiers.",
			Source:      evidence.Source{Kind: evidence.SourceOther, URI: "fixture://agentfactory/symbolic-pattern/" + t.ID, SHA256: hash(t)},
			Limitations: []string{"Authored fixture; not raw measurement or production review."}, CreatedAt: authoredAt})
		if err != nil {
			return Report{}, err
		}
		out.FixtureEvidence = append(out.FixtureEvidence, e)
		idsForRule = append(idsForRule, e.ID)
	}
	slices.Sort(idsForRule)
	out.RuleEvidence, err = evidence.NewRecord(evidence.Record{Kind: evidence.KindDerivation, Subject: "example symbolic pattern",
		Claim:             "Agreement in event sequence and subject equivalence group across authored supporting traces.",
		Source:            evidence.Source{Kind: evidence.SourceTestResult, URI: "fixture://agentfactory/symbolic-pattern/derivation", SHA256: rule.SHA},
		ParentEvidenceIDs: idsForRule, Limitations: []string{"Candidate demonstration only; no semantic, causal, real-transfer or promotion claim."}, CreatedAt: authoredAt})
	if err != nil {
		return Report{}, err
	}

	sources, ids, evidence := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, t := range x.Learn {
		sources[t.Source] = true
		ids[t.ID] = true
		for _, e := range t.Events {
			evidence[e.Evidence] = true
		}
	}
	for _, tr := range x.Trials {
		o := tr.Observed
		if !validTrace(o) || ids[o.ID] || (tr.Axis != "same_task_reconstruction" && tr.Axis != "heldout_transfer") || (tr.Want != "match" && tr.Want != "mismatch" && tr.Want != "abstain") || tr.Request.Trigger != o.Events[0] {
			return Report{}, errors.New("invalid or overlapping comparison provenance, or trigger not grounded in its first observation")
		}
		overlap := sources[o.Source]
		for _, e := range o.Events {
			overlap = overlap || evidence[e.Evidence]
		}
		if overlap && tr.Axis == "heldout_transfer" {
			return Report{}, errors.New("held-out transfer reuses source or evidence")
		}
		sources[o.Source] = true
		ids[o.ID] = true
		for _, e := range o.Events {
			evidence[e.Evidence] = true
		}

		built, why := Rebuild(rule, tr.Request)
		status := "abstain"
		if why == "" {
			status, why = compare(built, o.Events)
		}
		ok := status == tr.Want
		out.AllExpected = out.AllExpected && ok
		if ok {
			if tr.Axis == "same_task_reconstruction" && status == "match" {
				out.Coverage.SameTaskPositive++
			}
			if tr.Axis == "heldout_transfer" {
				switch {
				case status == "match":
					out.Coverage.HeldoutPositive++
				case status == "mismatch" && why == "event_order":
					out.Coverage.HeldoutOrderNegative++
				case status == "mismatch" && why == "subject_identity":
					out.Coverage.HeldoutIdentityNegative++
				case status == "abstain" && why == "trigger_not_observed":
					out.Coverage.HeldoutTriggerAbstention++
				}
			}
		}

		out.Outcomes = append(out.Outcomes, Outcome{Case: o.ID, Axis: tr.Axis, Status: status, Reason: why, Expected: tr.Want, Pass: ok, Built: built, ProvenanceOverlap: overlap})
	}
	out.CompleteDiagnosticCoverage = out.AllExpected && out.Coverage.complete()
	return out, nil
}
