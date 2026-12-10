# AgentFactory Game Editor

The editor lives inside AgentFactory. Its shell is reusable, but game-domain editors are contributed by each game project. The shell does not impose a universal NPC/quest/item schema.

- [EDITOR-ARCHITECTURE.md](./EDITOR-ARCHITECTURE.md) — extension boundary, ownership, data flow, runtime feedback and delivery plan.
- [content-model.mjs](./content-model.mjs) — opaque versioned document envelope and game-module validation contract.
- [extension-api.mjs](./extension-api.mjs) — module registry, game-owned command dispatch, revision-checked content store and runtime snapshot bridge.
- [tests/content-model.test.mjs](./tests/content-model.test.mjs) — RPG/RTS payload isolation tests.
- [tests/extension-api.test.mjs](./tests/extension-api.test.mjs) — module registration, human/AI command flow, atomic validation, stale-write rejection and runtime snapshot tests.

## Extension contract

A game module registers:
- `id`, `version`, and its supported `schemas`;
- `validate(payload)` for game-owned semantic validation;
- `applyCommand(payload, command)` for typed human/AI changes;
- `createInspector(context)` and `createPreviewAdapter(context)` for game-specific UI and preview integration.

The shell validates the document envelope and routes commands. It never inspects the domain payload. `VersionedContentStore` is an in-memory reference adapter for the contract tests, not a production persistence implementation; the production repository must provide durable atomic commits and revision conflict handling.

The first consumer is 山海问道. Its map/collision, NPC, enemy, quest, item and skill tools belong to its RPG-specific editor module and use the actual game runtime data. A different game registers its own panels, schemas and validators.

Human edits and AI proposals enter through the same module command and validation path. Video ingestion is a separate knowledge-input workflow; video editing does not belong in the game editor.

Run the contract tests from `examples/shanhai-wendao` with `npm run test:content-model`.
