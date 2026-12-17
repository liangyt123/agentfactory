# Adaptive law research: implementation design

## Purpose

This document describes how to connect template research to the existing
Evidence, Knowledge, Unknown, Recipe, and StepHarbor lifecycles. The objective
is to let the production cycle choose the next useful research action from the
current evidence and gaps, then expose only scoped, eligible knowledge to the
planner.

This is an implementation design, not a claim that the current video pipeline
already discovers or verifies reusable laws. Do not add a parallel scheduler,
agent harness, evidence database, or skill catalog. “Adaptive” means the
existing persisted evolution loop chooses among registered domain actions
after each result; it does not mean a model authors a new StepHarbor DAG at
runtime.

## Current-code contract map

### Implementation status

Implemented: Knowledge facts carry typed, versioned law and verification
scope; template profile measurements, sampled frames, and model interpretations
are registered as immutable source-bound Evidence; structured visual transfers
become candidate-only Knowledge facts; unresolved transfer, audio, motion
continuity, and holdout questions are persisted as open Unknown records; planner
input consumes promoted facts through a source-and-slot admission gate and
records per-slot decisions. Unverified observations, historical hints, and
retrieved wiki entries remain non-binding.

The visual and motion paths now require a non-empty candidate conclusion,
provide per-finding sample/modality maps to the reviewer, run bounded LLM
critique/correction rounds, and register reviewed WAV/MP4 inputs as parent
Evidence. Each external call uses the existing hash-bound decision journal and
receipt. The path remains only a partial research lifecycle: the current
template has not been rerun through it; the reviewer call may use the same
model identity as the author; and adaptive Unknown selection, independent
verification, and promotion remain unimplemented.

The target contract below requires a concrete, source-bound, template-specific
candidate conclusion for every requested finding. `uncertain` describes a
specific limit on evidence or applicability; it never substitutes for the
conclusion. An LLM reviewer checks conclusion usefulness and the stated limit.
If it finds a defect, an LLM performs the correction using the critique and
source-bound evidence. Host code validates and persists each exchange, but
never edits semantic content. A reasonable uncertainty may complete the
research action after review and correction. It leaves the candidate
candidate-only and creates or retains an open Unknown for the unresolved limit.
Neither the reviewer nor the correction call verifies the candidate law.

Pending: the adaptive Director controller loop is not yet connected to
`video-produce`; REA has not been probed as a template observation capability;
the new Evidence/Unknown adapter has not yet been exercised on the current
template run; and no candidate from the current visual reviewer is
independently promoted. Open Unknown records are created, but their follow-up
selection and guarded resolution still require the adaptive controller.
The planner receives no verified law constraints unless the operator supplies
existing promoted fact references from the same artifact store with
`-template-knowledge-facts`. Adaptive law discovery is not complete.

| Concern | Existing implementation | Gap to address |
|---|---|---|
| Immutable source evidence | `evidence.Record`, content-derived IDs, source hashes, locations, parent evidence, coverage and limitations | Template records are now registered; other research actions still need adapters and shared lifecycle links |
| Candidate and verified knowledge | `knowledge.Fact`, typed law scope, support/contradiction citations, independent verification receipt, `Promote` | Visual candidate adapter and planner gate exist; adaptive evaluation/promotion loop is not connected |
| Open questions | `unknown.Gap`, status history, evidence/fact/receipt links, guarded resolution | Template adapters now persist open gaps; adaptive follow-up selection and resolution remain pending |
| Template observations | `templateReference`, visual still findings, motion findings, HyperFrames measurement, rhythm measurements | These are separate profile fields; observation, inference, coverage and source location are not a common knowledge view |
| Prior knowledge lookup | `loadSceneWiki`, pinned Resource2Skill bridge, embedded experience manifest | Lookup is optional and returns reference-only entries; retrieved prose is not evidence from the current template |
| Study and production lifecycle | `director-mechanism-study`, `director-route-evolve`, template production and `productioncycle` repair | The standalone mechanism study and template production profile do not share a typed, resumable research-state contract |
| Planner gate | `templateScenePlanningContext`, `knowledge.AdmitForVideoPlanner`, scene validation | Scope-aware fact admission is implemented; no current production cycle independently promotes generated visual candidates |
| Run persistence | StepHarbor production storage/journal and artifact store | Research actions need stable identity, evidence bindings, budget accounting and resumable result references |

The existing `REA`-style motion discriminator is a bounded diagnostic: it
compares local tracked motion with a global affine warp. It cannot identify the
editing tool, establish semantic causality, or certify artistic quality. The
REA CLI/MCP is documented as optional and MP4 support is not established.
Treat any REA capability as unavailable until its exact input/output contract
is probed and validated. Do not make REA a mandatory path by name alone.

Resource2Skill is a candidate retrieval/organization integration. Its current
video extension uses the pinned upstream registry and BM25 but does not learn
from a template or verify a candidate. A retrieved entry is prior knowledge,
never source evidence for the current video.

## Target architecture

```text
Task acceptance criteria + budget
                 |
                 v
        Research state view
 (Evidence + Knowledge + Unknown + receipts)
                 |
                 v
   Adaptive action selection in existing
   productioncycle / StepHarbor lifecycle
                 |
                 v
 Registered capability invocation
 (local measurement, media observation,
  optional REA, retrieval, experiment, review)
                 |
                 v
 Validate bindings, persist evidence and receipt
                 |
                 +----------> update Unknown / candidate Knowledge
                 |                         |
                 +---- next action <--------+
                                           |
                                           v
                           scoped planner knowledge view
```

The controller chooses among actions based on the highest-impact unresolved
question, available evidence, eligible capabilities, previous failures, and
remaining budget. A model may propose typed actions. Host code authorizes and
executes only registered capabilities, validates outputs, and performs state
transitions. A model response cannot assert a verified status.

## Data model: reuse current records

Do not introduce a second `LawCandidate` store. Represent a candidate law as a
`knowledge.Fact` with `StatusCandidateOnly` and evidence citations. The current
`Detail` type cannot enforce structured scope, predictions, or falsifiers.
This design chooses an optional, versioned `LawMetadata` field on `Fact` so
identity, citations, revision and status remain in the existing Knowledge
record. Large experiment payloads may be referenced as artifacts, but they do
not become a second source of law identity or status. Do not put
machine-critical scope rules in free-form `Detail.Text` or create a separately
mutable law registry.

Proposed `LawMetadata` v1:

```json
{
  "schema": "agentfactory.knowledge-law/v1",
  "scope": {
    "domain": "video_editing",
    "source_sha256": "...",
    "applicability": ["presenter-led explanatory segment"],
    "excluded_conditions": ["unobserved montage sections"]
  },
  "predictions": ["..."],
  "falsifiers": ["..."],
  "supporting_evidence_ids": ["ev-..."],
  "contradicting_evidence_ids": ["ev-..."],
  "open_unknown_ids": ["unk-..."]
}
```

`Fact.Citations` remain authoritative for evidence roles; metadata IDs are
indexes which validation must prove agree with citations and Unknown links.
Source-specific claims require the exact source digest. A promoted fact is a
new immutable revision; widening its scope requires new evidence and a new
verification receipt. General prior knowledge may omit a source digest but is
never treated as evidence about the current source.

Use `evidence.Record` for each distinct observation, derivation, inference,
experiment result, and review. Bind media records to source hash and precise
frame/time locations. Preserve sampling coverage and limitations. A measurement
is not a semantic observation; a model interpretation is not a deterministic
measurement.

Use `unknown.Gap` for each decision-relevant missing fact, conflict, or
uncovered condition. Link evidence, candidate facts and receipts. Unknown
resolution must continue to use the existing guarded transition contract.

Use StepHarbor artifacts for immutable action requests, capability outputs,
review packets and run summaries. Use the existing journal/storage contract
for execution status and replay. Avoid duplicating evidence content in mutable
run state; refer to immutable artifact IDs/digests. StepHarbor's fixed DAG
execution does not itself provide a dynamic research policy. The existing
director evolution controller (or an extension of that controller) owns the
bounded choose-action/execute/update loop and commits each action as a
source-bound durable sub-run. Do not claim that a single static production DAG
can select arbitrary next nodes without this controller layer.

The director controller's durable state is the control checkpoint, not an
evidence database. It contains the frozen task/spec digest, source identities,
policy version, budget ceiling and consumed amount, current iteration, pending
action ID, completed receipt references, rejected route IDs, and stop state.
Full requests, observations, reviews and outputs live in immutable artifacts.
Each iteration uses a stable child run ID derived from the parent research run
ID and action ID. The controller persists the pending action and cost
reservation before starting the child run, then checkpoints the verified
receipt reference before choosing another action. On resume it reconciles a
pending child first; an ambiguous effect is blocked for the existing replay
and receipt policy, never silently redispatched.

## Research action contract

Add a typed research-action envelope at the AgentFactory domain boundary. It is
not a scheduler or executable command. A decision selects one registered
action at a time; StepHarbor executes that action's fixed workflow. Required
fields:

- schema and stable action ID/idempotency key;
- task and target Unknown IDs;
- action kind and registered capability ID/version;
- input evidence IDs and source binding;
- hypothesis IDs or candidate fact IDs the action can distinguish;
- predicted outcomes and explicit falsifier;
- output contract and validation policy;
- cost/budget reservation and deadline;
- persisted StepHarbor run/node reference when dispatched.

The model-facing proposal cannot supply filesystem paths, shell commands,
arbitrary URLs, capability versions, budget overrides, or terminal Knowledge
and Unknown statuses. Host code resolves evidence IDs to authorized artifacts,
binds the trusted capability/version, reserves budget and validates the action
against the closed catalog. Semantic status changes are constructed by host
code.

Initial action kinds should be a closed set:

1. `measure`: deterministic source-bound local measurement;
2. `observe_visual`: bounded image/frame evidence review;
3. `observe_motion_audio`: bounded synchronized media evidence, only when the
   provider accepts those attachment types;
4. `retrieve_prior`: Resource2Skill or other registered prior-knowledge lookup;
5. `experiment`: registered candidate-vs-baseline execution;
6. `independent_review`: review under a frozen, source-bound rubric;
7. `stop`: record a scoped stop reason such as sufficient evidence, no
   information gain, missing capability, or exhausted budget.

Capability descriptors must state accepted media/input types, output schema,
tool/version identity, side effects, privacy constraints, replay safety and
known blind spots. A missing or unsupported capability is an explicit blocked
action; the model must not invent a substitute command.

## Template conclusion and LLM correction contract

### Required semantics

- Every template finding has a definite, useful candidate conclusion. It may
  be overfit to this source; encode that honestly with narrow applicability and
  the source digest. Do not replace a missing conclusion with `uncertain`.
- `uncertain` is allowed only alongside the candidate conclusion. It names a
  concrete evidence or applicability limit, such as absent audio, sparse
  sampling, an ambiguous transition, or no held-out example.
- The candidate conclusion, observation, uncertainty reason, and review must
  reference the same finding and exact evidence subset. The reviewer must be
  able to tell which frames, intervals, audio, and source locations support
  that finding.
- A reasonable uncertainty can complete this research action. It does not
  resolve the Unknown or promote the candidate. Record both the accepted
  candidate and the still-open question.

### LLM-owned semantic correction

All semantic correction is performed by an LLM. Host code may reject malformed
or unbound data, but it must not rewrite, summarize, narrow, or complete a
candidate conclusion itself.

1. The primary LLM returns one structured candidate per required finding,
   including source observation, candidate conclusion, applicability,
   prediction, falsifier, status, uncertainty reason when applicable, and
   evidence IDs/sample locations.
2. A reviewer LLM receives the exact source-bound evidence map and the complete
   candidate response. It returns typed findings for conclusion quality,
   evidence support/binding, scope, and uncertainty reasonableness. It can
   accept, or return actionable correction requests tied to finding IDs and
   evidence IDs. It must not certify the underlying law as verified.
3. If correction is required, an LLM receives the original request, current
   response, reviewer critique, and the same bound evidence. It returns a new
   complete response; it does not patch selected JSON fields without their
   surrounding context.
4. The reviewer examines the corrected response. Repeat only within the
   persisted action and token/time budget. The current template adapter permits
   at most two semantic correction passes. Do not retry an identical request
   after a semantic rejection. Preserve every request, response, critique,
   correction, digest, reviewer identity as reported by the host, and attempt
   number as immutable artifacts.
5. The host accepts only a structurally valid response with exact finding and
   evidence coverage. Unresolved review findings after the correction budget
   are exhausted become a concrete blocker; they do not silently become
   `uncertain` or a completed result.

The reviewer is a separate LLM call, not necessarily an independent model or
reviewer. Its verdict is meta-review evidence about response quality and
uncertainty scope, not independent verification. Preserve that limitation in
the receipt schema and user-facing status.

### Evidence binding

Before asking either LLM to review a finding, the host constructs an immutable
evidence map with:

- source SHA-256 and exact frame/time ranges;
- stable sample IDs and the finding IDs that cite them;
- modality and content digest for each attached image, audio segment, or video
  clip;
- immutable Evidence record IDs for every supplied modality;
- explicit coverage and blind spots, including unsampled intervals.

The visual path binds each finding to its still IDs. The motion path binds each
finding to the contact sheet and, when actually reviewed, the synchronized
audio and continuous clip records. A model's mention of audio or motion cannot
be persisted as source-supported when that modality was not attached. The raw
media stays private; Evidence records reference the stored private artifact and
its digest rather than embedding original media in exported bundles.

### Durable state and completion criteria

Persist the correction loop in the existing StepHarbor action/run lifecycle:

```text
requested -> primary_response -> reviewer_critique
          -> correction_response -> reviewer_critique -> accepted | blocked
```

Each transition checkpoints immutable request/response artifact references and
digests before the next LLM call. Resume reconciles the pending call under the
existing effect/replay contract; it does not repeat completed calls or lose
prior critiques. Use the existing research budget and bounded retry policy; do
not add another scheduler or a hidden unbounded loop.

Research action completion requires all of the following:

- a non-empty, specific candidate conclusion for every required finding;
- complete source and modality binding for every claim;
- reviewer acceptance of the conclusion's usefulness and its evidence scope;
- if status is `uncertain`, a concrete reason judged reasonable by the reviewer;
- an immutable receipt for the accepted exchange and open Unknowns for limits
  that remain.

This is completion of template research only. Candidate Knowledge remains
candidate-only until the existing independent verification and holdout policy
issues its own durable receipt.

## Adaptive selection policy

For each iteration:

1. Load the source-bound research view, unresolved Unknowns, candidate facts,
   action receipts, rejected routes and remaining budget.
2. Rank Unknowns by task impact and evidence deficit. Keep this ranking
   explainable and persisted.
3. Enumerate only registered actions whose input contracts match the evidence
   and whose output can resolve or discriminate the selected gap.
4. Compare the eligible actions against the recorded competing hypotheses.
   Prefer actions with a discriminating predicted outcome and low cost. A model
   may explain likely information gain, quality relevance and risk; host code
   enforces hard limits and exact eligibility. Do not imply that subjective
   information-gain estimates are objectively measured scores.
5. Reject repeats unless a cited new observation, changed capability, or
   materially new hypothesis justifies them. Preserve rejected-route history
   across resume and new output directories.
6. Dispatch the best eligible action through existing StepHarbor
   production/evolution lifecycle. Record the decision rationale and budget
   reservation before execution.
7. Validate response binding, artifact digests, evidence locations, coverage,
   schema, and capability version. Store failures as receipts too.
8. Update Evidence, Knowledge candidate details and Unknown histories through
   their existing APIs; do not overwrite prior records.
9. Continue, narrow the candidate scope, mark a route rejected, or stop. Every
   terminal choice records the remaining unresolved questions and exact stop
   reason.

Persist the selection record: eligible action IDs, selected action, rationale,
target Unknown/hypothesis IDs, predicted discriminating outcomes, estimated and
reserved cost, and policy version. Cost units come from capability descriptors
and the host enforces the ceiling; uncertain estimates reserve the maximum
allowed cost. Initially dispatch at most one action per iteration. Parallel
experiments wait until the existing route-evolution path proves shared-source
isolation, budget accounting and independent evidence binding.

The controller is allowed to choose not to call REA, Resource2Skill, or a model
when that action does not address the current uncertainty. It must record why
an expected capability was unavailable or inapplicable when that materially
blocks the task.

## Evidence and verification semantics

Keep these claims separate:

1. **Source observation:** what the sampled source actually shows or measures.
2. **Candidate law:** a falsifiable, scoped interpretation of observations.
3. **Mechanism experiment:** what a registered implementation produced on a
   real representative sample.
4. **Quality review:** how the actual output compares with frozen criteria and
   baseline.
5. **Transfer evaluation:** whether the mechanism works on independent inputs.

No single status may collapse these dimensions. `knowledge.StatusExperimentallyVerified`
must retain its current meaning and require a durable independent verification
receipt. If current Knowledge verification semantics are too broad for scoped
video findings, add an explicit scope and evaluation level to the verification
contract before using `Promote`; do not reinterpret the existing status.

Independence must be operationally defined. A reviewer that generated the
candidate cannot certify it by self-review. Review packets use frozen criteria,
bind the actual render and source evidence, identify known blind spots, and,
where feasible, conceal candidate identity. If the environment cannot supply
an independent reviewer or holdout input, status remains unresolved or
candidate-only.

Numeric image/motion/audio proxies may screen or diagnose. They cannot establish
semantic causality, artistic quality, or generalization. A successful render,
synthetic test, still frame, or Resource2Skill hit is not a quality receipt.

## Planner knowledge view and admission gate

Replace raw `historical_experience` and unqualified template findings in the
planner context with a host-constructed, versioned `scoped_knowledge_view`.
Each entry includes:

- candidate/fact ID and status;
- exact applicability scope and evidence IDs;
- support and contradiction summary;
- known limitations and unresolved Unknown IDs;
- verification level and receipt reference, if any;
- whether it is usable as a constraint, a tentative suggestion, or excluded.

The gate must be deterministic and tested. It excludes unresolved, rejected,
conflicted, out-of-scope, source-unbound and candidate-only facts from
mandatory planning constraints. Candidate-only facts may be included in a
separate explicitly untrusted research-hypothesis section if they are useful;
the planner must not treat them as established behavior. Retrieved prior
knowledge is always marked as prior knowledge, never as source observation.
Initially, only `experimentally_verified` facts with an explicit compatible
scope may constrain planning. `source_supported` or `human_reviewed` Unknown
resolutions do not automatically grant planner authority. If the required
scope or evaluation level is not represented and validated, the entry is
excluded.

For the v1 video planner, source-specific facts require the exact template
digest and a typed applicability descriptor matching the current slot class.
A mismatch or unavailable slot classifier means exclusion. Generalized facts
without a source digest require a passing held-out transfer receipt under the
existing Recipe/runtime policy. Until that policy emits a scope-bearing
verification contract, no fact is admitted as a hard planning constraint.
Each admission decision records the fact revision, policy version, source
digest, scope match, decision (`constraint`, `hypothesis_only`, or `excluded`)
and reason.

Planner output and later scene evidence should record which admitted knowledge
IDs were considered. This records use, not proof that the knowledge improved
quality.

For existing promoted facts, `video-produce -template-knowledge-facts
/absolute/refs.json` accepts a JSON array of `artifact.Ref` values from the
same `-artifacts` store. Each referenced fact is loaded and checked against the
current template digest before planner admission. Candidate facts produced by
the current template study are stored automatically and remain hypotheses.
This flag does not promote facts or accept a model review as verification.

## Lifecycle integration and code change map

| Area | Planned change |
|---|---|
| `evidence/evidence.go` | Prefer no schema change initially. Add video-specific builders/adapters that create immutable source-bound records from measurements, frames, motion observations, experiments and reviews. Add fields only if a concrete provenance gap cannot be represented today. |
| `knowledge/knowledge.go` | Add the optional typed `LawMetadata` field to `Fact`; extend verification with explicit evaluation level and scope binding. Preserve immutable fact revisions and existing `Promote` gate. Add tests preventing scope widening or promotion without independent receipts. |
| `unknown/unknown.go` | Reuse current lifecycle. Add helper APIs only for typed research linkage/transition validation if current generic API cannot enforce the video contract. |
| `template_scene.go`, `template_visual_agent.go`, `template_motion_review.go` | Replace or adapt flat profile findings into evidence/fact references. Preserve the current source hash checks and explicitly label model findings as inference. |
| Template observation/review adapters | Add exact per-finding evidence maps, record every attached modality as immutable Evidence, and implement the bounded primary-response/reviewer-critique/LLM-correction lifecycle in StepHarbor state. Host code validates and persists; it does not edit semantic conclusions. |
| `template_finecycle.go` | Bind actual candidate renders, review evidence, failed dimensions and repairs into research action/receipt references. Do not treat same-input render identity as transfer evidence. |
| `director_mechanism_first.go`, `director_route_evolve.go`, related research provider files | Reuse the mechanism hypotheses, route ledger and small-experiment evidence. Add a typed import/export boundary to the same artifact graph; do not duplicate their evolution loop. |
| `scene_wiki.go`, `tools/research/video_wiki.py`, `tools/video/director_resource_space.py` | Keep pinned retrieval and candidate-only status. Attach retrieval receipt to research state; never count it as current-source support. |
| `production_execute.go`, `production_registry.go`, `director_route_evolve.go`, `director_quality_evolution.go`, `video_produce.go` | Register research actions as typed capabilities and connect them to the existing durable production lifecycle. Extend the existing director evolution controller for adaptive choice and durable checkpoints; static StepHarbor DAGs execute selected bounded actions but do not own arbitrary adaptive policy. Do not add a second scheduler. |
| `templateScenePlanningContext` and tests | Construct planner input from the scoped admission view. Test that rejected, unresolved, unbound, or out-of-scope facts cannot become instructions/constraints. |
| `AGENTS.md`, `docs/AUTONOMOUS-VIDEO.md`, `docs/RESOURCE2SKILL.md`, `docs/REA-MEDIA.md` | Align operational guidance with actual capability contracts and status semantics. Keep claims of REA/Resource2Skill execution evidence-based. |

Before code changes, produce a concrete field mapping from current profile and
mechanism-study artifacts to Evidence, Knowledge, Unknown and receipts. This is
a design prerequisite, not an end-to-end production run.

## Persistence, replay, and recovery

- Every selected action is committed to durable StepHarbor state before
  dispatch, with request digest, source digest, capability version and budget.
- A missing response after an ambiguous external effect is not permission to
  dispatch again. Reuse the existing decision replay and StepHarbor effect
  semantics.
- A completed action replays only when request, source, capability and output
  digests still match.
- Failed/rejected actions and strategy changes persist outside a per-candidate
  directory so resume or a new output directory cannot silently erase them.
- Evidence and receipts are immutable artifacts; correction creates a new
  linked record/revision.
- Persist each primary response, critique, correction response and review
  receipt before advancing. Resume the pending transition without losing or
  repeating completed semantic calls.
- Stop reasons include accepted scoped evidence, candidate falsified, no
  meaningful information gain, no eligible capability, missing independent
  review/holdout, or exhausted budget.

## Incremental implementation plan

### Phase 0 — contract mapping and risk review

- Map existing template profile, motion/visual findings, mechanism-study
  receipts, Resource2Skill receipts, Evidence/Knowledge/Unknown APIs and
  StepHarbor journal fields.
- Identify duplicated representations, provenance fields that are dropped,
  and state transitions currently controlled by model prose.
- Confirm the pinned StepHarbor consumer contract for durable state, effect
  replay and artifact references.
- Confirm serialization compatibility for `LawMetadata` and verification
  scope/evaluation fields.
- Deliver the field mapping, director-controller checkpoint schema and
  capability-to-action mapping before implementation.

**Exit:** each target field maps to an existing contract or has a justified,
versioned extension; the existing director controller explicitly owns the
adaptive loop; no parallel scheduler/catalog is proposed.

### Phase 1 — typed evidence adapters and scoped knowledge view

- Convert deterministic template measurements into `derivation` Evidence.
- Convert model visual/motion descriptions into `inference` Evidence with exact
  attached sample/frame/audio/clip references and explicit coverage
  limitations.
- Require a definite template-specific candidate conclusion for every finding;
  `uncertain` can only qualify its evidence or applicability boundary.
- Bind each finding and reviewer critique to exact sample IDs, time ranges,
  source digests and modality Evidence IDs.
- Implement LLM critique and LLM correction as immutable, bounded action
  transitions. Rejecting a draft requests semantic correction; host code never
  patches the conclusion.
- Create/update Unknowns for missing temporal coverage, unsupported audio or
  uncertain interpretations.
- Create candidate Knowledge facts only from linked Evidence; keep them
  candidate-only.
- Add planner view construction and code-level eligibility tests.

**Exit:** planner context cannot mistake a model finding or retrieved wiki entry
for verified source behavior; all values have source scope and evidence IDs;
reviewer rejection either reaches an accepted corrected response or a persisted
budget/capability blocker.

### Phase 2 — adaptive action contract in existing evolution lifecycle

- Define the closed ResearchAction envelope and capability descriptors.
- Persist action selection, rationale, budget and idempotency data in the
  existing director evolution state and StepHarbor sub-run journal.
- Add crash-safe pending-action reconciliation and stable child-run identity;
  checkpoint the completed receipt before selecting the next action.
- Register existing measurements, bounded visual/motion review, retrieval,
  mechanism probe, and independent review as capabilities only when their
  input/output contracts are executable in the current environment.
- Add deterministic action eligibility, repeat detection, failure receipts and
  stop-reason handling.

**Exit:** replay/resume does not repeat ambiguous effects, rejected routes
survive new run directories, and unregistered model-supplied actions fail
closed. The controller resumes from its persisted state and selects only the
next registered action; it does not regenerate completed work.

### Phase 3 — scoped experiment and verification receipts

- Separate source observation review, mechanism experiment, output-quality
  review and transfer evaluation in the receipt schema.
- Define independent review identity/capability and frozen rubric requirements.
- Bind real render digest, source digest, selected interval, comparison
  baseline and reviewer receipt.
- Implement the planner admission predicate and emit an immutable admission
  receipt with fact revision, scope match, policy version and decision reason.
- Extend `knowledge.Verification` only if it cannot currently express the
  necessary scope and evaluation level without changing existing semantics.

**Exit:** no candidate reaches experimentally verified or reusable status from
proxy metrics, self-review, same-input identity, or a single attractive frame.

### Phase 4 — optional provider integration and controlled rollout

- Probe exact REA version/tool capabilities locally with a bounded authorized
  fixture and a representative media input; record unsupported inputs and
  limitations. Do not upload private media.
- Keep REA optional unless evidence shows it fills a required capability gap
  better than existing local measurements.
- Test Resource2Skill retrieval with the pinned upstream checkout and private
  wiki; ensure retrieval remains prior knowledge only.
- Run the existing short-sample production policy only after the contracts and
  gates pass; then evaluate independent holdout before any reusable admission.

**Exit:** observed behavior, inferred law, actual experiment, independent
quality review and transfer result are separately inspectable and hash-bound.

## Required tests and evidence

Code changes should add focused tests for:

- evidence source/hash/location and parent binding;
- candidate facts with supporting and contradicting evidence;
- Unknown resolution and blocked transitions;
- research action schema, allowlist, budget, idempotency and malformed result
  rejection;
- capability absence and unsupported attachment behavior;
- rejection of empty/hedged template conclusions even when `uncertain` is set;
- per-finding evidence-map coverage and exact audio/video parent Evidence links;
- reviewer critique tied to finding/evidence IDs, followed by LLM correction;
- bounded correction, durable resume, no duplicate completed calls, and
  explicit stop when correction budget is exhausted;
- reasonable uncertainty completing the research action while leaving its
  Unknown open and its Knowledge candidate unverified;
- retrieval entries remaining prior/candidate-only;
- planner scope filtering and exclusion of unresolved/rejected/out-of-scope
  facts;
- preservation of failed routes across resume and new output paths;
- separate quality and transfer receipts;
- actual pinned REA/Resource2Skill capability probes where installed, with
  explicit `not_run` when dependencies are unavailable.

Tests validate code contracts. They do not certify a visual law. Real template
quality requires actual rendered media, source-bound evidence and independent
review under the production-only acceptance rules.

## Risks and decisions to resolve before implementation

1. **Knowledge verification scope:** current `experimentally_verified` requires
   an independent receipt. Scope/evaluation binding is mandatory before any
   video fact can constrain the planner; until then admission is deny-by-default.
2. **Independent reviewer availability:** document what the current external
   host can actually review. If it is the same authoring identity, keep the
   result non-independent.
3. **REA capability:** do not promise MP4 analysis until supported inputs and
   outputs are tested for the pinned version.
4. **Migration:** old profile findings and `video_experience.json` remain
   historical/unverified hints. Never silently migrate them to verified
   Knowledge.
5. **Budget policy:** define task-level limits and reserve costs before
   enabling adaptive loops; do not use proxy improvement as the sole
   continuation or acceptance criterion.
