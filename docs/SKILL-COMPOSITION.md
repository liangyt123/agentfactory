# Skill composition: common registry, pinned DAG and reusable graph

The production registry is supplied by trusted host code. The same
StepHarbor DAG binding executes algorithm capabilities, video artifact
transforms and game candidate inspection. A nominal artifact type
(`artifact-roughcut-plan`, `artifact-cut-decision`, etc.) differs from an
arbitrary JSON object. Binding checks require exact field contracts; the
domain handler validates the actual artifact schema, provenance and contents.
Artifact references alone do not establish semantic correctness.

## Registered capabilities

By default, `production-capabilities` lists lower_bound, check_lower_bound,
roughcut_decision, roughcut_subtitles, template_compile and game_inspect.
The new composition host can also register roughcut_render, roughcut_reasr,
roughcut_verify and game_verify when operator resources are configured.
The latter are non-replayable external operations. Original media paths,
output root, ASR model directory and digest-pinned browser verifier image
are trusted CLI configuration, never chosen by the planner. The render
adapter remeasures source evidence and checks current runtime approvals.
It returns an export receipt and a separate source-bound local-media
descriptor, so downstream nodes do not invent paths.

## Composition planning

Register source-backed Recipes whose steps match registered capabilities
using skill-register. Legacy skill-compose remains available for explicit
composition of pure capabilities, but its preview/execution re-resolves
active versions. Prefer the pinned path:

```sh
go run . composition-plan -goal "Prepare the approved oral presentation" -spec data/composition.json > data/composition-ref.json
go run . composition-inspect -from data/composition-ref.json
go run . composition-run -from data/composition-ref.json -inputs data/inputs.json -execute > data/composition-run-ref.json
```

The spec is the existing skills (alias, skill_id) and links (from_step,
output, to_step, input) object. Namespaced steps remain traceable to their
original recipes. The compiled artifact fixes the catalog snapshot,
Recipe references, exact capability versions and resource configuration
digest. Execution recompiles from those immutable refs, rejecting changed
contracts and cycles. It does not silently switch to a newer active Recipe.

Semantic retrieval and automatic composition are opt-in:

```sh
go run . composition-search -goal "Prepare a clean oral presentation" -embed-model YOUR_INSTALLED_MODEL:latest -max-embed-calls 9
go run . composition-auto-plan -goal "Prepare a clean oral presentation" -embed-model YOUR_INSTALLED_MODEL:latest -max-embed-calls 9 -max-calls 1 > data/composition-ref.json
```

The search scores active, fully bindable Recipes by local Ollama cosine
similarity using bounded metadata batches. The LLM (AF_ENDPOINT / AF_MODEL)
selects 2..8 distinct shortlisted skill IDs and proposes typed links; a
deterministic compiler rejects invented IDs and incompatible connections.
Only bounded skill metadata is supplied to the configured planner; choose
a trusted local LLM for private projects. A returned plan is a candidate,
not proof of goal coverage. The current planner is one-shot, without a
search/repair loop, and fails closed if no valid composition can be formed.
Retrieval rankings are logged with model identity; they are not independently
validated relevance labels.

For an effectful composition, supply identical operator resource flags
when planning, inspecting and running, e.g. -allow-effects -media-source
raw.mp4 -output-root data/outputs -asr-model /local/model. The output root
must already exist. The ASR adapter uses CPU int8; optional -python chooses
the trusted local interpreter. -game-image requires an exact digest.
Only composition-run with -execute actually invokes capabilities. An
approved EDL remains mandatory; the planner cannot authorize cuts. No
automatic human approval checkpoint is provided yet.

## Optimization, verification and reuse

Within a run, explicitly reusable deterministic handlers memoize by
capability version and exact input JSON. Every logical node remains in
the output ledger; independent verifiers and external effects are not
deduplicated. The execution receipt records actual cache hits.

```sh
go run . composition-verify -from data/composition-run-ref.json > data/composition-verification-ref.json
go run . composition-learn -from data/composition-verification-ref.json -title "Approved processing chain" > data/composite-ref.json
go run . composition-reuse -from data/composite-ref.json -inputs data/new-inputs.json -execute
```

Verification checks full ledger coverage and replays pure steps without
memoization. Matching outputs are reproducibility evidence, not semantic
goal acceptance. For effects, verification is structural only and never
silently replays them. Effectful DAGs cannot yet be admitted as learned
composite skills; their domain-specific receipts need an independent
general acceptance contract. The pure composite artifact pins the graph
and matching replay receipt and is explicitly reusable, not a new
automatically promoted catalog Recipe.

The shared productioncycle.DecideRuntimePairs implements fail-closed
paired held-out promotion/rollback policy, now used by RoughCut. Its caller
must authenticate domain evidence. Domain catalogs and runtime acceptance
suites still own version history, source isolation and actual quality
gates; they have not been fully migrated into one catalog.

Current scope: cross-domain capability binding, bounded semantic discovery,
one-shot typed planning, pure memoization/replay and pinned composite reuse.
The existing StepHarbor execution binding remains in-memory and serial.
Do not claim distributed resume, arbitrary agent execution, complete
video generation, full autonomous runtime certification, or production
quality for the rabbit video template until those are actually verified.

Optional HyperFrames capabilities and configuration: [HYPERFRAMES.md](HYPERFRAMES.md).
