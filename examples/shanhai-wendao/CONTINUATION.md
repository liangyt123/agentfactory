# Continuation checkpoint — 山海问道：青岚谷

Last updated: 2026-12-10

## Product direction

Finish the first chapter as a coherent, polished single-player cultivation RPG before expanding AgentFactory's autonomous production architecture. Keep the game project as the first real production case. Record reusable boundaries and evidence while solving game-specific problems; promote only proven reusable capabilities back into AgentFactory.

The second-chapter acceptance experiment is **山海问道：白云峰**: AgentFactory should eventually create a new chapter that reuses the first chapter's runtime, player progression, quests, inventory, combat, asset pipeline and validation without copying the first chapter's implementation.

## Repository and workflow

- Repository: https://github.com/liangyt123/agentfactory
- Game PR: https://github.com/liangyt123/agentfactory/pull/3
- Game branch: `feat/shanhai-wendao-first-playable`
- Base branch: `feat/knowledge-learning-dag`
- Game directory: `examples/shanhai-wendao/`
- PR #3 remains Draft. Do not merge until game acceptance gates pass and a human confirms the build.

## Confirmed implemented game systems

- Expanded tile world, fixed camera viewport, clamped camera and visible-tile rendering.
- Eight-direction keyboard movement and normalized diagonal speed.
- Original player sprite sheet, separate sword attack pose and original combat VFX.
- Original directional NPC and monster sprites, plus original environment object art.
- Scene editor with map painting/resizing, object placement, per-object collision shape/anchor/offset, appearance/shadow settings, draft recovery and import/export.
- Runtime loads applied editor configuration; Chromium tests cover editor-to-game reload.
- First quest, herb collection, sword/fire combat, enemy pursuit, spirit spring, chest reward, local save/load.
- Collision overlay distinguishes player movement radius, object colliders and blocking terrain.
- Narrow mobile viewports expose pointer-based movement and action controls; pointer release/cancel clears held movement and actions share the keyboard handlers.

## Current vertical slice added in this continuation

- Data-driven cultivation progression in `progression.mjs`.
- Experience from enemy defeats, chest discovery and first-quest completion.
- Realm breakthroughs carry overflow experience forward and derive higher maximum HP/MP.
- Recovery pills are consumable with a clear no-waste rule when both resources are full.
- Version 3 saves persist cultivation state; valid version 2 saves migrate to the first-stage baseline.
- Unit tests cover threshold boundaries, overflow, multiple breakthroughs, caps, stat growth and invalid data.
- Chromium regression covers pill use, first breakthrough, save/load and v2 migration.

## Validation truth

The initial progression commit `1e8af77` triggered overlapping push and pull-request workflow runs. The workflow used one concurrency group for both events, allowing one event's run to cancel the other. The group now includes `github.event_name` so push and PR validation can run independently. Do not claim the progression slice passed until a complete non-cancelled Game quality gates run finishes.

## Next game-first priorities

1. Finish the first-chapter gameplay loop: multiple connected quests, meaningful rewards, consumables and enemy variety.
2. Add a real inventory/equipment interface and make items affect combat and character stats.
3. Add more world regions and an explicit chapter/area transition model without duplicating the game runtime.
4. Add elite enemies and a boss encounter with tested telegraphs, damage windows and rewards.
5. Complete audio, settings and multiple save slots; run touch testing on real mobile devices in addition to Chromium pointer regression.
6. Run complete real-input browser/editor regression and human visual playtest.

## Boundaries for later AgentFactory convergence

- Game-only: Qinglan Valley story, named NPCs, quests, item balance, enemy behavior and chapter content.
- Candidate reusable capabilities: scene/content schema, asset manifest and validators, deterministic build pipeline, browser input/visual evidence, test diagnosis, bounded repair and iteration ledger.
- Do not build a generic framework abstraction until a second real use case demonstrates the shared contract.
