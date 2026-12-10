# AgentFactory Game Editor Architecture

## Product decision

The game editor belongs in AgentFactory. It is a first-class authoring surface for games produced by AgentFactory, not a separate repository and not a video editor.

The editor must be reusable across game projects. Qinglan Valley is its first integration fixture, not the editor's domain boundary.

## Responsibility boundaries

- **AgentFactory** owns the game-production product: source knowledge ingestion, requirement/evidence records, planning, generation, editor UI, validation orchestration, iteration and build packaging.
- **StepHarbor** remains a generic Go workflow/orchestration dependency. It owns execution primitives such as DAG scheduling, workers, retries, cancellation, persistence and plugins. It must not import game/editor domain packages.
- **Game editor** owns authoring interactions and visual inspection. It edits versioned game-content documents through shared domain schemas and validators; it does not own a second copy of game rules.
- **Game runtime** consumes the same versioned content documents and runtime contracts that the editor validates.
- **Game-specific sample** supplies assets, scene defaults and runtime adapters. It must not hard-code the editor's global system catalog.

## Core invariant

Human edits and AI-generated changes use the same content schema, validation pipeline, preview/runtime adapters and version history. There must not be a separate "manual editor format" and "AI output format".

A successful editor save means only that the document passed structural/domain validation. It does not claim tutorial fidelity or runtime correctness until the corresponding evidence-backed and runtime tests pass.

## Editor information architecture

1. **Project** — game identity, target platform, build settings, content version and dependencies.
2. **World** — scenes, maps, tiles, regions, spawn points, portals, navigation and per-object transforms/colliders.
3. **Entities** — reusable NPC, enemy, player and interactive-object definitions; instance placement is separate from reusable definitions.
4. **NPC** — appearance/animation references, attributes, dialogue graph, interaction range, schedules and behavior/state machine.
5. **Enemies** — attributes, perception, movement/AI state machine, attacks, skills, hitboxes, drops and encounter placement.
6. **Quests** — objectives, prerequisites, branches, triggers, completion conditions, rewards and failure/repeat policy.
7. **Items & equipment** — item definitions, stack rules, attributes, equipment slots, use effects, recipes and drop tables.
8. **Skills & combat** — costs, cooldowns, targeting, range, damage/effects, status effects, animation/VFX events and combat rules.
9. **Dialogue & narrative** — dialogue graphs, choices, conditions, localization and speaker references.
10. **UI & progression** — HUD, inventory, quest tracker, levels/attributes, unlocks and save compatibility.
11. **Assets** — asset catalog, import/metadata, sprite-sheet slicing, animation clips, audio and asset-specific anchors/shadows.
12. **Validation & preview** — reference checks, schema/domain validation, scene preview, play mode, real-input E2E and build report.

## Data model principles

- Separate reusable definitions from scene instances. An NPC definition is not its map placement.
- Give every definition and instance a stable ID; references use IDs, never display names or array indexes.
- Use explicit schema versions and deterministic migrations. Never silently discard unknown fields.
- Store behavior as typed state machines/graphs or registered behavior identifiers with validated parameters; do not evaluate arbitrary code from content files.
- Keep visual transform, interaction range, navigation footprint, hitbox and physical collider as separate concepts.
- Keep evidence/provenance alongside generated or tutorial-derived values: source locator, evidence class, confidence/review state and verification artifact.
- Preserve unknown values as unknown. Defaults must be explicit product defaults, not fabricated claims about a source tutorial.
- Use transactional save/apply: validate a complete candidate document, then publish one immutable content revision to preview/runtime.
- Support undo/redo and compare/revert at the document or entity level.

## Production workflow

`requirement/knowledge -> typed content plan -> generated content/code -> shared validation -> preview/runtime tests -> repair failed nodes -> immutable content revision -> build`

StepHarbor orchestrates the long-running and dependency-aware execution. AgentFactory decides what to produce and interprets evidence/results. The editor is the human review and direct authoring surface over the same artifacts.

## Delivery sequence

### Phase 1 — editor foundation
- Introduce a project/content manifest separate from the current map-only world configuration.
- Define stable IDs, schemas, validation contracts and a content registry.
- Keep current map painting and per-object collision tuning working through an adapter.
- Add entity/instance separation, inspector framework, selection, undo/redo, dirty state and atomic apply.
- Add import/export and content diff for the versioned manifest.

### Phase 2 — game systems
- NPC definitions, dialogue graphs and behavior state machines.
- Enemy profiles, AI states, attacks, skills and drop tables.
- Quest graph with prerequisites, branches, triggers and rewards.
- Item/equipment/inventory and skill/combat editors.
- Runtime adapters must consume the same definitions; add focused unit and browser tests per system.

### Phase 3 — authoring and runtime tooling
- Asset browser, sprite-sheet slicing, animation timeline, audio references and per-asset anchors.
- Scene hierarchy, multi-select, transform gizmos and reusable prefabs.
- Play mode, event/variable inspector, collision visualization and real-input test runner.
- Desktop/mobile layout and accessible keyboard workflows.

### Phase 4 — AgentFactory integration
- AI proposes structured edits against the same content schemas.
- Human review can accept/reject individual changes and inspect provenance.
- StepHarbor executes generation/validation/test DAGs with cancellation, retries and resumability.
- Failed validation produces structured diagnostics that can be routed back to the responsible generation step.
- Publish only immutable, validated content revisions with test/evidence reports.

## Explicit non-goals

- Do not add a video-editing timeline or media-cutting feature to the game editor.
- Do not put game-specific editor packages into StepHarbor.
- Do not build separate data formats for human editing and AI generation.
- Do not claim the current sample editor is a general-purpose game editor until the shared schemas, system modules and runtime integration are implemented.
- Do not claim source/tutorial fidelity from subtitles alone.

## Acceptance gates

- A definition can be created, edited, duplicated, referenced and deleted without breaking unrelated content.
- Every reference is validated; missing, cyclic or incompatible references are reported with actionable paths.
- Human and AI edits produce byte-stable normalized documents and the same validation results.
- Preview/runtime loads the exact saved revision, not stale in-memory data.
- Invalid candidate content cannot replace the last valid revision.
- Undo/redo, import/export, migration and recovery are covered by tests.
- Each game system has model tests and browser interaction tests.
- Runtime behavior is verified through real player input; test-only mutation cannot manufacture a pass.
- The first game sample demonstrates the full loop, while the editor catalog remains independent of that sample.
