# Domain-independent production lifecycle

AgentFactory owns learning, candidate validation, repair policy and acceptance.
StepHarbor owns DAG execution. The `productioncycle` package has no dependency
on games, browsers, models, or a product-specific project schema.

A trusted domain adapter supplies immutable candidate and suite references,
candidate/revision validation, a verifier that returns all expected case IDs
and a domain evidence receipt, and an optional repair callback. The engine
enforces the repair budget, immutable attempts, no regression and a final
separate holdout. The repair callback receives only development evidence.
The adapter is responsible for evidence integrity and semantic independence
of suites. The optional local phase journal recovers committed phase results while failing closed on ambiguous external effects. StepHarbor still owns execution scheduling.

- Browser games retain their existing CLI and report schema; the game adapter
  handles GameProject, source files, PNGs, Docker and Playwright.
- The algorithm example runs actual binary search against an independently
  implemented linear oracle. The first candidate has an equality bug;
  a deterministic repair changes the candidate configuration, then the
  engine repeats development checks and runs separate boundary cases.

```sh
go run ./examples/algorithm-cycle -artifacts data/algorithm-artifacts
go test ./productioncycle ./examples/algorithm-cycle
```

The algorithm example is an executable cross-domain contract test, not an
LLM-generated algorithm benchmark. Arbitrary model-generated programs must
use a separately authorized isolated execution adapter. Do not add
game-specific fields to the common lifecycle or implement another scheduler.

## Local phase recovery

Use `game-cycle -journal data/cycle-journal` with otherwise identical arguments.
The journal binds the initial candidate, suites, image, harness and repair
configuration. Committed phases are reused without issuing new model calls.
A start fence without a matching result stops as incomplete; never replay
an ambiguous external effect automatically. After a crash verify that no
writer remains before removing the stale writer lock. Partial or corrupt
files fail closed. The journal is local trusted state, not a distributed
queue or full StepHarbor durable-storage recovery. Keep artifacts and the
journal together. Do not delete ambiguous phase markers to force a retry.
