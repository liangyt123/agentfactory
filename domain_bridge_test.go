package main

import (
	"context"
	"testing"

	"github.com/liangyt123/stepharbor/plugins/artifact"

	evidencepkg "github.com/liangyt123/agentfactory/evidence"
	knowledgepkg "github.com/liangyt123/agentfactory/knowledge"
	unknownpkg "github.com/liangyt123/agentfactory/unknown"
)

func TestLearningDomainSnapshotLinksEvidenceKnowledgeAndUnknowns(t *testing.T) {
	ctx := context.Background()
	store, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventory(nil, nil, []byte("# Movement\nPlayer collision radius is 16.\n"))
	if err != nil {
		t.Fatal(err)
	}
	inventoryRef, err := saveJSON(ctx, store, inv)
	if err != nil {
		t.Fatal(err)
	}
	object := inv.Objects[1]
	receipt := reconciliationReceipt{
		Status: "candidate_only",
		Output: &reconciliationOutput{
			Candidate: Candidate{
				Claims: []Claim{{
					ID: "claim-movement", Statement: "The player collision radius is 16.",
					Origin: "source", Evidence: []Evidence{{ObjectID: object.ID, Quote: object.Text}},
				}, {
					ID: "claim-inferred", Statement: "The movement system likely uses a fixed collision radius.",
					Origin: "inferred", Evidence: []Evidence{{ObjectID: object.ID, Quote: object.Text}},
				}},
			},
			Gaps: []knowledgeGap{{
				Kind: "verification", Question: "Does the runtime collision radius match the tutorial?",
				Objects: []string{object.ID},
			}},
		},
	}
	receiptRef, err := saveJSON(ctx, store, receipt)
	if err != nil {
		t.Fatal(err)
	}
	domainRef, err := persistLearningDomain(ctx, store, inv, inventoryRef, []artifact.Ref{receiptRef}, "fixture-model")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := loadDomainSnapshot(ctx, store, domainRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Evidence) != len(inv.Objects)+1 || len(snapshot.Knowledge) != 2 || len(snapshot.Unknowns) != 1 {
		t.Fatalf("unexpected domain snapshot counts: evidence=%d knowledge=%d unknown=%d", len(snapshot.Evidence), len(snapshot.Knowledge), len(snapshot.Unknowns))
	}

	evidenceByID := map[string]bool{}
	sourceEvidenceID := ""
	inferenceEvidenceID := ""
	for _, ref := range snapshot.Evidence {
		record, err := evidencepkg.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		evidenceByID[record.ID] = true
		if record.Kind == evidencepkg.KindSourceExcerpt && record.Source.Location.Locator == object.Locator {
			sourceEvidenceID = record.ID
		}
		if record.Kind == evidencepkg.KindInference {
			inferenceEvidenceID = record.ID
			if len(record.ParentEvidenceIDs) != 1 || record.ParentEvidenceIDs[0] != sourceEvidenceID && sourceEvidenceID != "" {
				t.Fatalf("inference evidence has invalid parents: %+v", record)
			}
		}
	}
	var sourceFact, inferredFact knowledgepkg.Fact
	for _, ref := range snapshot.Knowledge {
		fact, err := knowledgepkg.Load(ctx, store, ref)
		if err != nil {
			t.Fatal(err)
		}
		switch fact.Origin {
		case knowledgepkg.OriginSourceCandidate:
			sourceFact = fact
		case knowledgepkg.OriginInferredCandidate:
			inferredFact = fact
		}
	}
	if sourceFact.Status != knowledgepkg.StatusCandidateOnly || len(sourceFact.Citations) != 1 ||
		sourceFact.Citations[0].EvidenceID != sourceEvidenceID || !evidenceByID[sourceFact.Citations[0].EvidenceID] {
		t.Fatalf("source knowledge fact is not linked to immutable source evidence: %+v", sourceFact)
	}
	if inferredFact.Status != knowledgepkg.StatusCandidateOnly || inferenceEvidenceID == "" {
		t.Fatalf("inferred knowledge fact is missing inference provenance: %+v", inferredFact)
	}
	inferenceLinked := false
	for _, citation := range inferredFact.Citations {
		if citation.EvidenceID == inferenceEvidenceID && citation.Role == "context" {
			inferenceLinked = true
		}
	}
	if !inferenceLinked {
		t.Fatalf("inference fact does not cite its inference evidence: %+v", inferredFact)
	}
	bundle, err := evidencepkg.ExportBundle(ctx, store, snapshot.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	target, err := artifact.NewFilesystem(t.TempDir(), maxArtifact)
	if err != nil {
		t.Fatal(err)
	}
	if imported, err := evidencepkg.ImportBundle(ctx, target, bundle); err != nil || len(imported) != len(snapshot.Evidence) {
		t.Fatalf("evidence bundle did not preserve the full lineage: %v", err)
	}
	recipeFacts, recipeGaps, recipeReceipts, err := collectDomainRecipeKnowledge(ctx, store, domainRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(recipeFacts) != 2 || len(recipeGaps) != 1 || len(recipeReceipts) != 1 ||
		len(recipeFacts[0].Evidence) == 0 || len(recipeFacts[1].Evidence) == 0 {
		t.Fatalf("recipe compiler did not consume the domain knowledge: facts=%+v gaps=%+v receipts=%+v", recipeFacts, recipeGaps, recipeReceipts)
	}
	gap, err := unknownpkg.Load(ctx, store, snapshot.Unknowns[0])
	if err != nil {
		t.Fatal(err)
	}
	if gap.Status != unknownpkg.StatusOpen || len(gap.EvidenceIDs) != 1 ||
		len(gap.SourceObjectIDs) != 1 || gap.SourceObjectIDs[0] != object.ID {
		t.Fatalf("unknown gap lost source lineage: %+v", gap)
	}

	report := learningReport{
		Status: "candidate_only", Inventory: inventoryRef,
		Reconciliations: []artifact.Ref{receiptRef}, Domain: &domainRef,
	}
	reportRef, err := saveJSON(ctx, store, report)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := collectResearchPlan(ctx, store, reportRef)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Items) != 1 || plan.Items[0].ID != gap.ID ||
		plan.Items[0].Gap.Question != gap.Question || plan.Items[0].Gap.Objects[0] != object.ID {
		t.Fatalf("research planner did not consume the Unknown ledger: %+v", plan)
	}
}
