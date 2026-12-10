# AgentFactory Game Editor

The editor lives inside AgentFactory. Its shell is reusable, but game-domain editors are contributed by each game project. The shell does not impose a universal NPC/quest/item schema.

- [EDITOR-ARCHITECTURE.md](./EDITOR-ARCHITECTURE.md) — extension boundary, ownership, data flow, runtime feedback and delivery plan.
- [content-model.mjs](./content-model.mjs) — opaque versioned document envelope and game-module validation contract.
- [tests/content-model.test.mjs](./tests/content-model.test.mjs) — contract tests proving separate RPG and RTS modules can own different schemas.

The first consumer is 山海问道. Its map/collision, NPC, enemy, quest, item and skill tools belong to its RPG-specific editor module and use the actual game runtime data. A different game registers its own domain tools and validators.

The generic shell preserves unknown payload fields and only validates envelope invariants. Game modules own payload schemas, migrations and semantic validation. Human edits and AI proposals must pass through the same module adapter.

Run contract tests from `examples/shanhai-wendao` with `npm run test:content-model`. Video ingestion is a separate knowledge-input workflow; video editing does not belong in the game editor.
