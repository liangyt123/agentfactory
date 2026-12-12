# Skill composition

Search the local catalog for relevant skills, then select 2..8 active skills
with explicit aliases and typed links. Each fragment must bind completely to
a unique trusted domain. The compiler namespaces inputs/steps and resolves
cross-skill links using declared output types, rejects unknown outputs,
duplicate bindings, capability mismatches and dependency cycles. It retains
each original Recipe reference; it does not merge source facts.

```json
{"skills":[{"alias":"a","skill_id":"recipe-..."},{"alias":"b","skill_id":"recipe-..."}],"links":[{"from_step":"a-find","output":"index","to_step":"b-check","input":"index"}]}
```

```sh
go run . skill-compose -spec data/composition.json
go run . skill-compose -spec data/composition.json -inputs data/composition-inputs.json -execute
```

The preview records the bound step graph and required namespaced inputs.
Execution re-resolves the active catalog versions and runs only registered
pure capabilities via the existing StepHarbor binding. A composition is
not a new certified skill. The current CLI catalog contains only algorithm
handlers; the compiler can bind multiple registered domains without
adding a scheduler. Retrieval is lexical and selection/links are explicit,
not autonomous semantic composition. Pin the catalog head during review.
