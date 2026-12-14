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

## Long-lived hot-reload runtime

For a process that must accept multiple Skill runs without restarting, use the
long-lived JSONL runtime:

```sh
go run . skill-runtime -catalog data/skill-catalog.json -artifacts data/artifacts -poll-interval 500ms
```

Send one JSON object per input line:

```json
{"operation":"status"}
{"operation":"plan","goal":"Run the approved pure workflow","spec":{"skills":[{"alias":"first","skill_id":"recipe-one"},{"alias":"second","skill_id":"recipe-two"}],"links":[]}}
{"operation":"run","plan_ref":{"sha256":"<plan-sha256>","size":123,"media_type":"application/json"},"inputs":{"first-values":[1,2,2,4],"first-target":2,"second-values":[1,2,2,4],"second-target":3}}
```

The runtime polls the local catalog head (default 500ms) and also refreshes
synchronously before every new plan. A changed head is loaded and every active
Recipe lineage is validated before one atomic snapshot swap. Invalid or
incomplete updates are rejected; the last known-good snapshot remains
available for status and already-pinned runs, while new planning fails closed
until the catalog is repaired.

A plan captures the exact immutable catalog snapshot, Recipe refs, DAG steps
and capability versions. A run always executes that pinned plan, even if the
catalog is promoted or rolled back while the run is in progress. New plans use
the latest successfully loaded active versions. Thus promotion is hot for
Skill/Recipe/DAG data and never mutates an in-flight task.

The JSONL runtime intentionally executes only pure registered capabilities;
it does not authorize external effects. Use the existing
`composition-run` path with explicit operator resource configuration and
effect authorization for effectful workflows.

This is data-plane hot reload, not Go code hot reload. Changing a Recipe,
Prompt carried as Skill data, or DAG binding does not require rebuilding the
binary. Adding or changing a Go capability handler, the StepHarbor runtime,
or the compiled execution engine requires a new binary and a controlled
restart. Files under `.agents/skills/` are host-agent instructions rather
than this Artifact-backed Recipe catalog; the host agent must load changed
instruction files on its next invocation.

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
