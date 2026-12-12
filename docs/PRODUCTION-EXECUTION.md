# Registered production execution

Discover trusted capabilities without calling a model:

```sh
go run . production-capabilities -domain algorithm
```

The current trusted algorithm capabilities are `lower_bound` and
`check_lower_bound`. Each descriptor has a domain, version, exact input
and output field contracts. A Recipe or ProductionPlan can propose those
capability IDs but cannot register new code, grant permission or change
a handler. Only application-owned registrations are executable.

Given a validated immutable ProductionPlan with matching plugin steps:

```sh
go run . production-execute -domain algorithm -from data/production-ref.json -inputs data/inputs.json -execute
```

An example input object is `{"values":[1,2,2,4],"target":2}`.
StepHarbor runs the declared dependencies. The executor resolves request
and direct-parent bindings and validates actual inputs and outputs. All
steps must bind exactly to the selected domain; uncovered mandatory
requirements, unknown tools, human approval steps and AI-only steps
fail closed. A plan's plugin-registration blockers are not silently
removed; trusted binding is an additional execution authorization.
The execution receipt records the plan, operator input, exact capability
versions and step output artifact refs. Successful execution is explicitly
not final product or fidelity certification.

Use `-domain auto` to authorize deterministic selection of the unique registered domain whose capabilities match every step. Ambiguous or unmatched plans fail closed; there is no model-controlled authorization. Only pure built-in
algorithm handlers are registered in this CLI; the game candidate and
acceptance commands remain separate adapters. No arbitrary generated code,
shell commands, model-driven permissions or remote plugins are executed.
