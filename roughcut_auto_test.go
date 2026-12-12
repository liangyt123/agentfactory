package main

import (
	"testing"

	"github.com/liangyt123/agentfactory/videoingest"
)

func TestAutoRetakeAuditRequiresGroundedQuote(t *testing.T) {
	segments := []retakeSegment{{ID: 0, Text: "产业真相产业真相"}}
	good := retakeAudit{Status: "repair", Issues: []retakeIssue{{First: 0, Last: 0, Quote: "产业真相", Why: "restart"}}}
	if err := validateRetakeAudit(good, segments); err != nil {
		t.Fatal(err)
	}
	good.Issues[0].Quote = "不存在"
	if validateRetakeAudit(good, segments) == nil {
		t.Fatal("unbound quote accepted")
	}
	if validateRetakeAudit(retakeAudit{Status: "clean"}, segments) == nil {
		t.Fatal("missing issues array accepted")
	}
}

func TestAutoRetakeRepairRejectsUnknownID(t *testing.T) {
	plan := videoingest.RoughCutPlan{}
	approval := videoingest.CutApproval{IDs: []string{}}
	if _, err := extendAutoApproval(plan, approval, []autoCutOption{{ID: "allowed"}}, []string{"invented"}); err == nil {
		t.Fatal("model invented a cut")
	}
}

func TestLocalFineGraphReusesAcceptedMedia(t *testing.T) {
	catalog := applicationProductionCatalog(nil, productionResources{Source: "source.mp4", OutputRoot: "outputs", ASRPython: "python", ASRModel: "model", HFExecutable: "node"})
	p, err := localVideoFineGraph(catalog)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 2 || p.Steps[0].ID != "editing" || len(p.Steps[0].DependsOn) != 0 {
		t.Fatal("finecut graph would rerun roughcut")
	}
	if _, err := bindProductionHandlers(p, "video", catalog); err != nil {
		t.Fatal(err)
	}
}

func TestAutoRetakeAuditCannotIgnoreRecall(t *testing.T) {
	segments := []retakeSegment{{ID: 0, Text: "产业真相产业真相", StartMS: 0, EndMS: 1500}}
	recall := []autoCutOption{{ID: "cut-0001", Earlier: "产业真相", Later: "产业真相", StartMS: 0, EndMS: 700}}
	audit := retakeAudit{Status: "clean", Issues: []retakeIssue{}, Reviews: []retakeRecallReview{}}
	if validateRecallCoverage(audit, recall, segments) == nil {
		t.Fatal("skipped lexical recall")
	}
	audit.Reviews = []retakeRecallReview{{ID: "cut-0001", Disposition: "uncertain", Why: "unknown"}}
	if validateRecallCoverage(audit, recall, segments) == nil {
		t.Fatal("unresolved recall accepted")
	}
	audit.Reviews[0] = retakeRecallReview{ID: "cut-0001", Disposition: "retain", Why: "intentional emphasis"}
	if err := validateRecallCoverage(audit, recall, segments); err != nil {
		t.Fatal(err)
	}
}
