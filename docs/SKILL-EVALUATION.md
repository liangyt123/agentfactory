# Recipe skill comparison

A Recipe is the existing immutable skill description. Compile a child with
`-recipe-previous`; no parallel skill schema is introduced.

Create a private held-out suite independently of the optimizer:
```json
{"cases":[
  {"id":"valley","request":"Create a valley scene with movement.","required_recipe_requirements":["movement"]},
  {"id":"forest","request":"Create a forest scene with movement.","required_recipe_requirements":["movement"]}
]}
```
Replace the illustrative requirement IDs with real baseline Recipe IDs. Keep
the evaluation requests separate from the training inputs.

```sh
go run . skill-evaluate -baseline data/recipe-v1.json -candidate data/recipe-v2.json -suite data/holdout.json -max-calls 4 -artifacts data/artifacts
```

The command runs the same production planner for each version on every case
using an explicit model call budget. The expected IDs are not included in the
planner prompt. Reports and plans are immutable artifacts. A candidate must
preserve the evidence/gap ledger, input contract and mandatory requirements.
A regression, tie or incomplete evaluation never favors the candidate.
A strict improvement without regression yields
`candidate_preferred_for_planning`, not production acceptance.

This is a deterministic structural coverage check on model-generated plans,
not a semantic or runtime verifier. It does not automatically promote any
Recipe, resolve Unknowns, execute code, or certify gameplay. A trusted
held-out runtime evaluator and a promotion policy remain necessary.
