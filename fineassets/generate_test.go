package fineassets

import (
	"context"
	"testing"
)

func TestOfflineConceptGeneration(t *testing.T) {
	q := []Query{{0, 90, "美联储和利率"}}
	l, log, err := GenerateConcepts(context.Background(), q, Library{}, nil)
	if err != nil || len(l.Assets) != 1 || len(log) != 1 || !l.Assets[0].Synthetic {
		t.Fatal(len(l.Assets), log, err)
	}
	other, _, err := GenerateConcepts(context.Background(), q, Library{}, nil)
	if err != nil || other.Assets[0].SHA != l.Assets[0].SHA {
		t.Fatal("nondeterministic drawing", err)
	}
	p, err := Match(l, q, Ledger{Schema: Schema, Method: "lexical", Queries: q})
	if err != nil || len(p) != 1 || !p[0].Synthetic {
		t.Fatal("synthetic status not preserved", len(p), err)
	}
}
