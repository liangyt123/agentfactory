# AgentFactory Game Editor Architecture

## Decision

The editor belongs inside AgentFactory, but it is **not one universal game-domain editor**.

The editor shell is reusable. The actual editing systems, data models, validation rules, inspectors, visualizations and runtime adapters are supplied by each game project (or its game-specific editor module). A game may define NPCs, quests and equipment; another may define units, buildings and tech trees. AgentFactory must not force both into one global schema.

The first consumer is 山海问道. Its RPG modules are allowed to be strongly coupled to its own runtime and domain. That coupling belongs in the game project boundary, not in StepHarbor and not in the generic editor shell.

## Responsibility boundaries

- **AgentFactory editor shell**: project/workspace navigation, module loading, docking/layout, selection, generic property-form rendering, asset browser host, document lifecycle, undo/redo infrastructure, version history, diff/review surfaces, command dispatch and extension lifecycle.
- **Game-specific editor module**: domain definitions, editor panels, custom inspectors, graph editors, visual tools, domain commands, schema validation, migrations, import/export mapping and preview integration.
- **Game runtime**: owns runtime semantics and consumes the game's canonical content representation. Editor code must not become a second implementation of runtime rules.
- **AgentFactory production layer**: interprets requirements/evidence, asks AI to propose game-specific changes, coordinates review and invokes validators/builds.
- **StepHarbor**: generic Go orchestration only. It schedules generation, validation, build and test tasks; it does not know what an NPC, quest, weapon or RTS unit is.

## Coupling model

Use a plugin/adapter boundary, not a universal game schema.

Each game project registers a descriptor containing:
- game/project ID and editor module ID/version;
- the domain-owned content schema IDs and versions;
- contributed navigation entries, panels, inspectors and visual editors;
- commands/actions the editor can invoke;
- validators and deterministic migrations;
- asset type handlers;
- preview/runtime bridge;
- AI authoring capabilities and structured output contracts.

The editor shell only understands the extension contract. It does not hard-code a list of game systems.

The reference implementation in `extension-api.mjs` defines the initial contract:
- `GameEditorRegistry.register/get/resolve/list` handles module lifecycle and schema routing.
- Modules provide `validate(payload)`, `applyCommand(payload, command)`, `createInspector(context)` and `createPreviewAdapter(context)`.
- `VersionedContentStore` demonstrates immutable snapshots, revision history and optimistic revision checks in memory. It is a contract/test adapter, not durable production storage.
- `applyGameEdit` sends human and AI commands through the same game-owned command and validation path.
- `createRuntimeSnapshot` returns the committed document revision for the runtime adapter.

A production implementation must replace the in-memory store with a durable repository offering atomic compare-and-swap commits. Runtime diagnostics and migration lifecycle remain part of the next adapter iteration.

A generic document envelope may carry project ID, module ID, schema ID/version, revision, payload and provenance. The payload is opaque to the shell and is interpreted by the owning game module. Do not turn the envelope into a universal NPC/enemy/quest/item schema.

## Data flow between the two sides

### Human editing

1. User selects a game project and opens one of its contributed editor modules.
2. The shell loads the project's canonical content document and passes it to the game module.
3. The module renders domain-specific controls and emits typed commands/patches.
4. The game adapter applies the command to a candidate document and runs the game's validators.
5. On success, the content repository commits a new immutable revision; on failure, the previous valid revision remains active.
6. The preview/runtime bridge loads that exact revision and reports runtime diagnostics back to the editor.

### AI generation

1. AgentFactory resolves the target game module and its schema/capability contract.
2. The model receives only the relevant game-specific context and produces structured proposed changes, not arbitrary editor UI mutations.
3. AgentFactory presents the diff/provenance for human review or applies it under the project's approval policy.
4. The same game adapter, validators, migrations and content repository used by human editing process the proposal.
5. StepHarbor orchestrates long-running generation/validation/build/test jobs and transports artifact references plus structured results. It does not own the payload semantics.
6. The editor refreshes from the committed revision and can show validation/test evidence.

### Runtime feedback

The runtime consumes the canonical game-owned content version. Runtime events, validation errors and test evidence return through a typed diagnostic channel keyed by project, revision and entity/resource IDs. Do not let the editor and runtime maintain independently editable copies.

## Contract rules

- The editor shell owns generic UX primitives; the game module owns domain semantics.
- Game modules may be strongly coupled to their own game runtime. They must not leak those types into other games or StepHarbor.
- Prefer a small stable extension API over a large universal data model.
- Stable IDs and schema versions are required inside each game's own domain.
- The shell must treat unknown payload fields as opaque and preserve them during round trips.
- Schema migration is performed by the owning game module; never silently drop unknown data.
- Human and AI changes enter through the same domain command/validation path.
- Keep visual transform, interaction range, navigation footprint, hitbox and physical collider distinct where the game needs those concepts.
- Keep evidence/provenance with AI- or source-derived values; distinguish observed, inferred, defaulted and unverified data.
- A successful save means the game's declared validators passed; it does not automatically mean gameplay correctness or source fidelity.
- Publish candidate content atomically. Failed validation cannot replace the last known-good revision.

## 山海问道 first implementation

The first RPG-specific editor module should own:
- world/map authoring and per-object collision/anchor configuration;
- NPC definitions and placed instances, dialogue and interaction;
- enemy profiles, AI state machines, combat and drops;
- quest graphs, prerequisites, triggers and rewards;
- items, equipment, skills and combat parameters;
- asset metadata, sprite/animation references and preview;
- game-specific validation and runtime tests.

These are **山海问道 RPG modules**, not mandatory global modules. Another game registers a different set.

The current map/collision editor remains the first domain tool. It should be adapted behind the game-module contract rather than rewritten into a generic map schema prematurely.

## Delivery sequence

### Phase 1 — extension contract
- Define game project descriptor, module registration and lifecycle.
- Define opaque content document envelope, command/patch contract, validation result and diagnostic format.
- Define game adapter interfaces for load, save, validate, migrate, preview and runtime diagnostics.
- Keep map/collision editing working as the first contributed module.
- Add contract tests with a fake second game module to prove the shell does not assume RPG concepts.

### Phase 2 — 山海问道 RPG tools
- Add NPC/dialogue, enemy/AI, quest, item/equipment and skill/combat modules using the RPG runtime's actual structures.
- Separate reusable definitions from placed instances only where the RPG domain requires it.
- Ensure each panel edits the exact structures consumed by the runtime.
- Add domain-specific tests and browser tests for each module.

### Phase 3 — authoring and runtime tools
- Add game-module-provided asset handlers, sprite-sheet slicing, animation timeline and anchor tools.
- Add scene hierarchy, selection, multi-select and transform tools where supported by the game.
- Add play mode, event/variable inspection and real-input E2E.
- Keep unsupported capabilities absent rather than showing generic fake controls.

### Phase 4 — AgentFactory integration
- Let each game module expose machine-readable authoring capabilities and output schemas.
- AI produces structured proposals against those contracts.
- Human review, AI generation and import all use the same game adapter and validators.
- StepHarbor runs generation/validation/test/build DAGs with cancellation, retries and resumability.
- Publish immutable revisions with source provenance and test reports.

## Explicit non-goals

- No video-editing timeline in the game editor. Tutorial video ingestion is a separate knowledge-input workflow.
- No game-domain packages or RPG assumptions in StepHarbor.
- No universal hard-coded catalog of NPC, enemy, quest, item or skill systems.
- No separate manual-editor and AI-output data formats.
- No claim that the current sample editor is already a general-purpose editor.
- No claim of source/tutorial fidelity without supporting evidence.

## Acceptance gates

- A fake non-RPG game module can register its own panels, schema, validators and runtime bridge without modifying the editor shell.
- The shell can open, preserve, version and diff opaque documents without understanding their payload.
- Human edits and AI proposals pass through the same game-owned command and validation path.
- Runtime loads the exact committed revision; diagnostics identify the revision and affected entity/resource.
- Invalid candidates cannot replace the last known-good revision.
- Contract tests cover module registration, version mismatch, unknown-field preservation, validation failure, migration and runtime diagnostics.
- 山海问道 demonstrates a complete RPG authoring-to-runtime loop.
