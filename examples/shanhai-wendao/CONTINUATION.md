# Continuation checkpoint — 山海问道：青岚谷

Last updated: 2026-12-10

## Product direction

Finish the first chapter as a coherent, polished single-player cultivation RPG before expanding AgentFactory's autonomous production architecture. Keep the game project as the first real production case. Record reusable boundaries and evidence while solving game-specific problems; promote only proven reusable capabilities back into AgentFactory.

The second-chapter acceptance experiment is **山海问道：白云峰**: AgentFactory should eventually create a new chapter that reuses the first chapter's runtime, player progression, quest state, inventory, combat, asset pipeline and validation without copying the first chapter's implementation.

## Repository and workflow

- Repository: https://github.com/liangyt123/agentfactory
- Game PR: https://github.com/liangyt123/agentfactory/pull/3
- Game branch: `feat/shanhai-wendao-first-playable`
- Base branch: `feat/knowledge-learning-dag`
- Game directory: `examples/shanhai-wendao/`
- PR #3 remains Draft. Do not merge until game acceptance gates pass and a human confirms the build.

## Implemented game slices

- Expanded tile world, fixed camera viewport, clamped camera and visible-tile rendering.
- Eight-direction keyboard movement, normalized diagonal speed, original player sprite, attack pose and combat VFX.
- Original directional NPC/monster sprites and original environment object art.
- Scene editor with map painting/resizing, object placement, per-object collision shape/anchor/offset, appearance/shadow settings, draft recovery and import/export.
- Runtime loads applied editor configuration; Chromium tests cover editor-to-game reload.
- First quest: herb collection, enemy defeat, NPC hand-in and one-time reward.
- Second linked quest: accept from the same NPC, inspect the mountain shrine, meditate at the spirit spring, then return for one-time completion reward.
- Reusable data-driven quest state model with idempotent objective recording and strict completion validation.
- Basic sword/fire combat, enemy pursuit, spirit spring, chest rewards, recovery pills and local save/load.
- Cultivation progression: enemy/chest/quest experience, overflow-preserving realm breakthroughs and derived HP/MP growth.
- Version 4 save stores cultivation and both quest states; valid v3 and v2 saves migrate with explicit defaults.
- Narrow mobile viewports expose pointer-based movement and action controls; pointer release/cancel clears held movement and actions share keyboard handlers.
- Collision overlay distinguishes player movement radius, object colliders and blocking terrain.

## Validation truth

The latest branch commits are `1e8af77` (cultivation), `c88b66e` (CI concurrency and docs), `68436bd` (touch controls), and `46a329d` (linked quest). The GitHub Actions connector reports Game quality gates and other workflows as failed, but job summaries contain no step records and the job-log endpoint returns 404. Therefore the root cause is unresolved: do not describe these commits as CI-passing or assume a code failure without the missing logs. Local Chromium execution is not available in this chat session. The next available validation must inspect actual Actions logs or run the documented commands in a local/Work environment.

## Next game-first priorities

1. Build a real inventory/equipment system and make gear, consumables and materials affect combat and character stats.
2. Add more connected quests, side quests, dialogue choices and meaningful NPC/world reactions.
3. Add another explorable region and a secret area/instance with explicit transitions.
4. Add elite enemies and a boss encounter with tested telegraphs, damage windows and rewards.
5. Complete audio, settings, multiple save slots, backup/restore and real-device touch testing.
6. Run complete real-input browser/editor regression and human visual playtest.

## Boundaries for later AgentFactory convergence

- Game-only: Qinglan Valley story, named NPCs, quests, item balance, enemy behavior and chapter content.
- Candidate reusable capabilities: scene/content schema, multi-objective quest state, asset manifest and validators, deterministic build pipeline, browser input/visual evidence, test diagnosis, bounded repair and iteration ledger.
- Do not build a generic framework abstraction until a second real use case demonstrates the shared contract.
