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
of suites. This one-shot in-memory run does not provide crash recovery.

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
