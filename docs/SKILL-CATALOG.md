# Local skill catalog, search and promotion

The catalog is a private local head pointing to immutable Artifact snapshots.
It indexes the current planning revision of each registered Recipe, preserving
all previous revisions and catalog snapshots. An explicit operator seed is
not a certified runtime skill. Search uses deterministic lexical matching
over titles, goals, requirements, facts and capability descriptions; it is
not vector search or a semantic relevance guarantee.

```sh
go run . skill-register -from data/recipe-v1.json
go run . skill-search -query "browser"
go run . skill-promote -from data/comparison-ref.json
go run . skill-rollback -id recipe-<id> -from data/recipe-v1.json
```

Promotion automatically recomputes every held-out case from its immutable
ProductionPlan, validates both Recipe lineages and requires a strict
improvement with no regressions against the current active version. With
`-optimization data/optimization-ref.json` it also rejects exact overlap
between the evaluated requests and the candidate's recorded training
experience. Use that option for experience-driven revisions. Suite design
and semantic independence remain the operator's responsibility. Runtime
certification is deliberately not inferred from planning scores.

Rollback accepts only a previously admitted ancestor of the current skill.
History is retained; the old promotion receipt cannot be replayed to
re-activate a rejected revision. The atomic local head update uses an
exclusive writer lock. If a process crashes, confirm that no writer remains
before removing a stale lock. This is a trusted single-machine catalog,
not a distributed consensus service. Back up the catalog head and artifact
store together.

## Automatic planning admission and rollback

```sh
go run . skill-reconcile -from data/comparison-ref.json
go run . skill-evaluate -baseline data/recipe-v1.json -candidate data/recipe-v2.json -suite data/holdout.json -max-calls 4 -reconcile-catalog data/skill-catalog.json
```

The operator authorizes a local policy decision, not an arbitrary activation.
With an active baseline, strict improvement admits its direct child. With
an active child, a fully revalidated comparison showing a regression against
its approved parent rolls back. Ties or incomplete evidence do not activate
a new revision. The comparison reference and action are preserved in the
immutable catalog snapshot. This is planning-level automatic admission and
rollback, not production deployment or runtime certification. A separate
runtime skill-version evaluation gate is required for the latter.
