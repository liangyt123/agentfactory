# Experience-driven skill optimization

A Recipe remains immutable. A production run can produce **scoped
experience**, not a new source fact or a certification.

```sh
go run . skill-experience -kind game-cycle -from data/cycle-ref.json -artifacts data/artifacts > data/experience-ref.json
```

The collector reconstructs the plan and Recipe lineage and validates every
development runtime receipt against its candidate, suite and current trusted
harness. It records development failures and successes, including observations
at failed steps. It never reads held-out cases or reports their outcomes to the
optimizer. For `-kind execution`, the current pure registered algorithm
capabilities are replayed and the actual outputs checked against the receipt.
This validates reproducibility and local artifact integrity, not cryptographic
attestation of historical execution. Keep the store under trusted control.

Create a JSON array of 1..16 experience artifact references. Each must
originate from the exact baseline Recipe version and a distinct source report.

```sh
go run . skill-optimize -baseline data/recipe-v1.json -experience data/experiences.json -max-calls 1 -artifacts data/artifacts > data/optimization.json
```

The result contains separate report and candidate artifact references.
Save the candidate reference as its own JSON file, then evaluate with
`skill-evaluate` using a fresh independent held-out planning suite. No
automatic promotion occurs. The optimizer cannot rewrite source facts,
gaps, product goal, input contract or mandatory requirements. The new
candidate has the same Recipe identity, next version, and an immutable parent.
The experience report links the candidate to the exact source records.

The collector uses explicit source references, not a global search index.
Cross-domain retrieval and independent runtime skill-version evaluation
remain separate capabilities. A passed game receipt is scoped to its
development tests; it cannot establish broad game fidelity.
