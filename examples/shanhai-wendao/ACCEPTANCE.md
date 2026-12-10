# Final acceptance standard — 山海问道

## 1. Non-negotiable interpretation

The tutorial's implementation technology is **not** the target. The tutorial's observable result is the target.

- Different language, engine, rendering pipeline, data structures and orchestration are allowed.
- The map, movement, animation, collision, assets, combat, interactions, UI and progression outcomes must match the source-specific reference evidence.
- A technically different implementation passes only when the player-visible result and measured behavior are equivalent.
- Never copy a source implementation merely to look similar internally.
- Never replace unknown or ambiguous details with plausible defaults. Unknowns remain explicit blockers until video frames, source documents or controlled experiments resolve them.
- Never merge tuning values across different assets, versions, scopes or conditions unless the evidence proves they are equivalent.

## 2. Evidence acceptance

Every source-derived requirement must have:

1. A stable requirement ID.
2. A source locator (document page/line, video time range, frame ID, or experiment ID).
3. An evidence class: `documented`, `transcript_only`, `visually_observed`, `measured`, `reproduced`, `inferred`, `unknown`, or `conflict`.
4. Exact preserved details where applicable: values, units, ranges, conditions, order, exceptions, object/asset identity and before/after outcome.
5. A linked verification method and a result artifact.

A narrator saying that something works is not proof that it works. A screenshot of a setting is not proof that runtime behavior matches it. A runtime test is not proof of visual parity.

**Blocking rule:** a visual/editor-dependent requirement supported only by subtitles remains `transcript_only` or `unknown` and cannot pass final reference acceptance.

## 3. Product-specific acceptance gates

### A. Map and world

- The playable map must reproduce the reference composition and scale once reference frames establish them.
- The shipped default world is 1440×864 (30×18 tiles) with a fixed 960×576 camera viewport, camera follow, clamped bounds and visible-tile rendering. The eastern river has two traversable stone bridges, a lake and expanded forest clearings. The editor browser regression expands this scene to 1920×1152 and verifies real keyboard travel and camera clamping. This is not chunk streaming. Reference composition and object tuning remain unverified against tutorial frames.
- All visible landmarks, entrances, paths, interactables and encounter areas must be reachable where the reference permits.
- No player, NPC, enemy, pickup or camera may escape the valid world bounds.
- The map must not contain invisible blockers, accidental holes, disconnected walkable regions or visually inconsistent tile boundaries.
- Map/item authoring tools are mentioned in the tutorial; whether they are part of the shipped product remains an explicit scope decision, not an assumed runtime requirement.

### B. Character movement and animation

- Eight-direction movement and normalized diagonal speed are implemented and browser-tested. Eight-way sprite animation is still blocked on actual character sheets and frame-order evidence.
- Diagonal speed must be normalized and movement must remain continuous at corners and obstacle edges.
- Directional walking animation must correspond to movement direction; exact sheet rows, columns, frame order and timing are taken from source frames or measured behavior, not guessed.
- A separate battle pose is required if the reference frames confirm it; walking frames must not be reused as a substitute.
- Sprite-sheet cell bounds are strict: no opaque pixel may spill into an adjacent cell. The exact grid and padding are source-specific.

### C. Per-object collision and anchors

- Every collidable object must have an explicit policy: `none`, `circle`, `rectangle`, `alpha_mask`, or a documented custom shape. For raster sprites, image-derived alpha masks are the preferred source of geometry unless object-specific evidence requires another policy.
- Each policy is per object/asset. There is no universal collider default.
- Anchor/pivot, offset, dimensions and enabled/disabled state must be recorded separately from visual sprite bounds.
- Some objects may intentionally have no collision. Adding collision to every visible object is a failure.
- Collision tests must verify both sides: the player cannot pass through solid regions, and can pass through regions intentionally configured as non-solid.
- Runtime tests must verify that changing an anchor or collider actually changes contact/overlap behavior as intended.
- Visual collider overlays must be compared with the reference editor view and in-game sprite footprint.

### D. Asset and visual pipeline

- Player, NPC and monster assets must be distinct where the reference shows distinct assets.
- Asset extraction must preserve the intended subject and remove surrounding smoke/light/dust only where the source calls for it.
- Outline treatment is asset-specific; do not add or remove outlines globally.
- Shadow presence, absence, offset, softness and opacity are asset-specific. The transcript includes both a request to adjust a character foot shadow and a separate no-shadow instruction; these must not be collapsed into one global rule.
- Every generated/processed sprite sheet must pass cell-boundary, transparency, frame-count and dimension checks against its own declared layout.
- Visual comparison must include the actual game scene, not only isolated generated assets.

### E. Combat, interaction and progression

- Combat pose, directional facing, attack timing, effect layering, hit range, damage, resource cost and cooldown must match the observed reference behavior.
- NPC interaction range and object pickup range must be tested separately from physical collision.
- Quest state must not advance when prerequisites are missing.
- Rewards must be granted once only; repeated interactions cannot duplicate rewards.
- Enemy death, player defeat, resource depletion, recovery and restart paths must have explicit state transitions.
- Save/load must reject corrupt, stale or impossible state atomically.

### F. Runtime, layout and regression

- Browser tests must use real keyboard/mouse/touch input for the primary flow.
- Test hooks may expose read-only snapshots; they must not teleport, mutate state, complete quests or bypass collision.
- Unit tests must cover map geometry, collider policies, reachability, collision tunneling, sliding, out-of-bounds movement and blocked/unblocked object policies.
- E2E tests must cover the full critical path, negative cases, pause/resume, combat, progression, save/load and restart.
- Desktop and mobile screenshots must verify that the canvas, HUD and primary controls remain visible.
- Every failure must upload a screenshot and trace with a specific failing assertion.

### G. AgentFactory production closure

The system is not accepted as an autonomous game factory until AgentFactory itself:
1. ingests the source material and preserves its provenance;
2. produces a traceable evidence ledger and explicit unknowns;
3. creates a game specification and implementation plan;
4. generates or modifies source code through its own production workflow;
5. runs the layered tests and captures screenshots/traces;
6. iterates from failures without human-written replacement code;
7. produces a playable build and a complete acceptance report.

A game written directly by ChatGPT and merely stored or tested by AgentFactory does not pass this gate.

## 4. Required evidence bundle

The final release candidate must include:

- immutable source inventory and hashes;
- source-specific evidence/fidelity ledger;
- resolved/blocked knowledge gaps with reasons;
- game specification and implementation decision record;
- per-object collision/anchor policy table;
- asset manifest and sprite-sheet validation report;
- unit-test and browser-test reports;
- desktop/mobile screenshots and Playwright trace;
- reference-vs-build visual comparisons;
- playable build artifact;
- AgentFactory execution trace showing the system generated and iterated the code;
- human sign-off for any visual comparison that cannot be judged reliably by automation.

## 5. Current status

| Gate | Current status | Why |
|---|---|---|
| Learning fidelity guards | Automated checks implemented; PR #2 CI passed | Word timings and exact source details are retained; frame ingestion is still absent. |
| Map geometry and current collision slice | Automated tests passed | Current fixed map and selected colliders are checked; reference scale and per-object anchors remain unresolved. |
| Current playable flow | Real-input browser test passed | This proves the current vertical slice, not reference parity. |
| Eight-direction sprite sheet and cell bounds | Not implemented | Current player is procedural; reference layout requires frame evidence. |
| Seamless large map | Not implemented | Reference dimensions and continuity details are not known. |
| Per-asset shadow and VFX treatment | Unknown/not implemented | Subtitle clues exist, but asset identities and frames are missing. |
| Reference visual/outcome comparison | Blocked | Original video frames/editor screenshots are not in the project. |
| Autonomous AgentFactory code generation | Not implemented | Production planner still reports `not_executable`. |

## 6. Final pass condition

Final acceptance is granted only when every mandatory gate above is either passed with evidence or explicitly approved as a documented product deviation. No unresolved visual/tuning gap may be silently converted to a pass.

A passing unit test, a passing browser smoke test, a playable ZIP, or a successful CI run alone is not final acceptance.


## Image-derived collision pipeline

For every raster sprite that participates in world collision, the asset manifest must preserve its own image hash, frame rectangle, alpha/color-key source, threshold, component filtering, anchor, offset, and world placement. The offline generator emits exact pixel masks and inspectable outer/inner contour overlays. Runtime collision queries the pixel mask, not the simplified contour, so concave gaps, holes and detached components are not filled by a convex hull. Contour simplification is visualization/export metadata only and cannot silently alter collision behavior.

The current game scene is procedural Canvas art, not a collection of imported world-object PNGs. Until those source assets exist, the manifest remains empty and the current procedural collision policies remain unverified placeholders. Do not claim image-silhouette parity or substitute guessed masks.


Implementation details and manifest coordinate conventions are documented in [`ASSET-COLLISION.md`](./ASSET-COLLISION.md).


## 7. Scene editor acceptance

The editor is a product-side authoring tool designed for this game because no source video or editor screenshots were supplied. It must not be described as a reproduction of an unseen editor.

- The editor paints the live world tile map and preserves rectangular dimensions and closed borders.
- Every existing world object exposes its own circle, rectangle or explicit no-collision profile.
- Anchor labels are descriptive metadata; numeric offsets and shape parameters affect runtime collision independently per object. Moving an object must update the rendered/gameplay entity and its collider anchor atomically. The editor cannot self-certify frame fidelity.
- The editor validates spawn safety, world bounds, objective reachability, collider coverage and object/collider position agreement.
- A valid configuration is persisted locally and the actual game runtime must load it after a page reload.
- Import/export must preserve the complete `shanhai-wendao.world/v2` configuration.
- Invalid configurations cannot be applied to the game. A passing editor test is not evidence that the values match the tutorial; reference tuning remains unverified until the original frames are available.

Automated evidence: `editor-model.test.mjs` and `tests/editor-smoke.mjs`.


## First-chapter progression slice — 2026-12-10

The game now includes an initial reusable cultivation progression model in `progression.mjs`:

- Enemy defeats, chest discovery and the first quest grant experience.
- Experience thresholds are stage-specific; overflow is carried into the next stage and multi-stage awards are supported.
- A realm breakthrough increases derived maximum HP and MP without reducing current resources.
- Recovery pills consume one inventory item and restore missing HP/MP; they are not consumed when both resources are full.
- Version 3 saves persist realm and experience. Valid version 2 saves migrate to the first-stage baseline; invalid progression values are rejected before any live state mutation.
- Unit tests cover threshold boundaries, overflow, multiple breakthroughs, maximum stage, derived stats and invalid values. Chromium regression covers potion use, the first breakthrough, save/load and v2 migration.

This is the first growth-system slice, not a complete cultivation system. Techniques, skill trees, equipment attributes, crafting/alchemy, multiple quests and chapter transitions remain unimplemented until their own gameplay and regression gates are complete.



## First-chapter linked quest and mobile-control slice — 2026-12-10

- The first quest unlocks a second quest through NPC dialogue. The second quest requires shrine investigation and spirit-spring meditation before hand-in.
- The quest model validates objective identifiers, prevents progress before acceptance, records objectives idempotently and rejects completion until every objective is satisfied.
- Quest state is persisted in save v4. Valid v3 saves preserve cultivation and initialize the new quest chain; valid v2 saves initialize both cultivation and quest state at their first-stage baselines.
- Narrow mobile viewports expose direction controls and action buttons. Movement is held while a pointer is down and cleared on pointer release/cancel or browser blur; action buttons call the same gameplay handlers as keyboard input.
- Chromium smoke now covers the linked quest flow, rewards, save/load migrations and mobile pointer interactions. These are implemented test cases, not yet a verified pass: the current GitHub Actions runs have no retrievable step logs, and this chat session cannot execute the local browser suite.



## Inventory and equipment slice — 2026-12-10

- Inventory v1 defines bounded item stacks, a 20-slot limit, consumables and weapon/armor/accessory slots. Unknown IDs, duplicate stacks, invalid counts, invalid slot references and over-capacity stacks are rejected.
- The starter bamboo sword and training robe affect physical attack and incoming damage. The first quest grants an actual jade pendant; equipping it increases maximum HP/MP. The second quest grants an iron sword; equipping it replaces the starter weapon and raises physical attack.
- Recovery pills are stored as consumables. Using one removes exactly one item only when HP or MP is missing; full resources do not consume the item.
- Save v6 persists inventory, equipment and the optional spring afterglow quest. Valid v5 saves initialize the side quest as unaccepted; v4/v3/v2 saves migrate legacy herb/pill counters and receive default starter gear.
- Unit and browser tests cover stack bounds, equip replacement, derived stats, consumable use and save migration. Do not claim browser acceptance until the local Chromium suite is actually run.


## Live movement/pathfinding collision contract — 2026-12-10

- `findPath` and `canTraverse` accept the same optional collision context as `moveCircle`.
- Runtime browser navigation supplies the current enemy-object map to the planner on every route calculation, so editor-authored enemy collider shapes follow their live positions.
- Regression coverage constructs an open test map, moves a rectangle-collider enemy away from its authored origin, proves static-only planning disagrees with runtime movement, then verifies every waypoint from live-aware planning is traversable by the runtime resolver.


## Runtime-backed scene validation — 2026-12-10

- Scene-editor validation now builds an isolated candidate world from the edited config and uses the same runtime `findPath`, collision masks, object colliders and swept movement resolver as the playable game.
- Candidate-world construction is isolated: validating or resizing a draft does not mutate the active game world.
- The editor rejects candidate scenes that the runtime cannot load or whose spawn-to-interaction paths are not reachable under runtime collision rules.
- World tests cover candidate-world isolation and live moving rectangle colliders; default-map route checks validate all eight interaction targets and every returned path edge.


## Eight-direction animation state — 2026-12-10

- Player and monsters now animate only when the runtime movement resolver reports actual displacement. Pressing into a wall no longer plays a walk cycle.
- Player idle always uses the idle frame; the two directional frames alternate only while moving. Pausing, dialogue, respawn and save loading clear movement animation state.
- Monsters use the walk cycle only while their chase movement actually advances; distant idle monsters no longer animate in place.
- Browser smoke coverage records real Canvas sprite-sheet frames and asserts stable idle frames, both up-left walking frames, and an idle reset after key release.


## Animation and self-test update — 2026-12-10

- Player and monster directional sprite cycles are now driven by actual collision-resolved movement. Idle actors use a stable idle frame; blocked input does not animate; pausing/dialogue freezes actor movement and simulation time.
- Executed the actual inventory, world and editor-model test cases in the available JavaScript runtime: 7/7 inventory, 14/14 world, 10/10 editor-model (31/31 total).
- The full Playwright gameplay and editor suites were syntax-checked but not executed; a local repository checkout and asset-serving browser runtime are still required.


- The browser navigation helper now supplies the same live collision context to route planning and to its eight-direction keyboard-step scorer; test-side movement prediction can no longer ignore moving enemy colliders.


## Inventory usability — 2026-12-10

- Added material, consumable and equipment filters plus acquisition/name/quantity sorting. The view is derived from the validated inventory state and never changes saved item stacks.
- Item descriptions now show equipment stat bonuses and consumable recovery effects; equipped items are explicitly marked.
- Added unit and Chromium regression coverage for filters, empty results, stable acquisition order, localized name sorting, quantity sorting and non-mutation.


## Inventory usability — 2026-12-10

- The game inventory now supports all/material/consumable/equipment filters, acquisition/name/quantity sorting and a live visible/total count.
- Equipment descriptions include stat bonuses; consumables show their HP/MP recovery effects; equipped items are explicitly marked.
- The inventory view is derived from the validated state and does not mutate or persist changes to item stacks.
- The inventory model suite passes 10/10 tests, including filtering, deterministic sorting and invalid view options. The combined inventory/world/editor-model suites pass 34/34. Game and editor browser smoke sources pass syntax checks; Chromium execution has not been run in this session.


## Item pickup and reward feedback — 2026-12-10

- Item pickups and quest/chest rewards now share one atomic grant path. Each granted item produces a floating pickup label; failed multi-item rewards leave both inventory and chest/quest state unchanged.
- Full-inventory herb feedback is throttled per herb while the player remains nearby, and becomes eligible again after leaving and returning. Successful pickup remains retryable after inventory space is freed.
- Added atomic multi-item reward tests and strengthened the real-input herb playthrough to verify each pickup advances the stack and confirms the item.


## Atomic item rewards and pickup feedback — 2026-12-10

- Herb collection, chest loot and both quest equipment rewards now use one atomic multi-item grant path. Each successful item grant creates a floating pickup label; failed batches leave inventory and reward state untouched.
- Full-bag herb notifications are throttled per herb while nearby and can retry automatically after capacity is freed.
- Inventory model tests pass 12/12; world 14/14; editor model 10/10 (36/36 total). Game/editor source and both Playwright smoke files pass syntax checks. Chromium execution remains unrun in this chat session.


## Enemy telegraph and dodge window — 2026-12-10

- Enemy contact attacks now have an explicit wind-up phase. A pulsing ring and the “蓄势” cue appear before impact; moving out of range during the wind-up makes the attack miss.
- Fox and Stone Ape use different wind-up durations. Successful or missed attacks enter a cooldown, preventing frame-by-frame repeated hits.
- Added a pure combat-state model with tests for telegraph start, delayed impact, dodging, cooldown and invalid state rejection. The browser smoke now attempts a real keyboard dodge during a live enemy telegraph.


## Enemy telegraph and dodge window — 2026-12-10

- Fox and Stone Ape attacks now enter a visible wind-up phase before impact. A pulsing ring and “蓄势” cue give the player time to move away; attacks miss if the player leaves range before the wind-up expires.
- Different enemy wind-up durations and a post-attack cooldown prevent immediate repeated contact damage.
- Combat-model unit tests pass 5/5; inventory 12/12; world 14/14; editor model 10/10 (41/41 total). Game/editor source and both Playwright smoke files pass syntax checks. The browser dodge scenario is authored but has not been executed in Chromium here.


## Stone Ape shockwave pattern — 2026-12-10

- The Stone Ape alternates its close strike with a wide-area ground shockwave. The shockwave has a larger telegraph ring and higher damage; the player must leave the marked radius before impact.
- The current attack pattern is part of the read-only combat snapshot. Combat-model tests verify strike/shockwave selection, alternation and a shockwave miss after a successful dodge.


## Stone Ape shockwave pattern — 2026-12-10

- Stone Ape now alternates a close strike with a wide-area ground shockwave. The warning ring expands to the actual 116 px impact radius and changes label to “震地”; the shockwave deals higher damage if the player remains inside the marked area.
- The combat model test suite passes 7/7, including pattern selection, alternation and shockwave dodging. Combined combat/inventory/world/editor-model suites pass 43/43. Game/editor and both browser smoke files pass syntax checks; Chromium execution has not been run in this session.


## Stone Ape recovery window — 2026-12-10

- A completed shockwave opens a short 0.85-second recovery window. The enemy displays a “破绽” cue, and player attacks deal 1.5× damage while the window remains open.
- The window expires through the same simulation clock and is not persisted across save/load. Combat model tests verify its duration, multiplier and expiry.


## Timed combat recovery window — 2026-12-10

- Stone Ape's shockwave now opens a visible 0.85-second recovery window. Player strikes and spells deal 1.5× damage during the opening; a “破绽” halo marks the opportunity.
- Combat tests pass 9/9; inventory 12/12; world 14/14; editor model 10/10 (45/45 total). Game/editor and both browser smoke files pass syntax checks. Actual Chromium execution remains unrun in this session.


## Optional side quest and save schema v6 — 2026-12-10

- After completing the second main quest, the player can accept “灵泉余韵”, return to the spring for another meditation, and claim the equippable 凝气法衣 plus 20 spirit stones.
- The robe replaces starter armor with defense +4 and max HP +8. It uses the same inventory/equipment stat pipeline as the other gear.
- Save schema v6 persists the optional quest and validates its prerequisite. Version 5 saves migrate with the side quest unaccepted; v4/v3/v2 migrations remain covered by the browser smoke.
- The default world has expanded to 1440×864 with an eastern forest, river, bridges and lake. World tests now include the bridge route and executable path edges.
- Current pure-model self-test checkpoint: progression 6/6, quests 5/5, inventory 12/12, combat 9/9, world 15/15, editor model 10/10; 57/57 passed. Game/editor and both browser smoke files pass syntax checks. Chromium execution remains unrun here; no CI workflow was dispatched.


## Optional side-quest acceptance — 2026-12-10

- After completing the second main quest, the NPC offers the optional 「灵泉余韵」 quest. It requires another spirit-spring meditation and grants an equippable 凝气法衣 plus 20 灵石 and 60 修为 exactly once.
- Equipping 凝气法衣 replaces the starter robe, raises defense and maximum HP, and preserves the unequipped item in the bag.
- Version 6 saves persist the optional quest; v5 saves migrate with the side quest unaccepted. Existing v4/v3/v2 migration paths remain covered by browser regression.
- Inventory now supports category filters and sorting by acquisition order, Chinese item name or stack count; view sorting does not mutate saved inventory state.


- Map resizing is now a pure editor-model operation. Expanding preserves interior terrain and clears the old outer boundary into walkable space; shrinking never teleports objects and instead reports any object left outside the new dimensions. Resize operations preserve a closed border and do not mutate the original draft.


## First-chapter finale — eastern guardian (2026-12-10)

- Added the sealed eastern guardian, unlocked only after the spring afterglow side quest is turned in. The encounter has three distinct attacks (close claw, ground shockwave, long-range spirit flare), visible radius telegraphs, a heavy-attack recovery window, and a second phase below half health.
- The boss uses the existing stone-wolf sprite sheet with a distinct scale, seal aura, phase indicator and boss health bar; it is not a new sprite-sheet asset.
- Defeating the guardian records a dedicated quest objective. Returning to the NPC grants the unique equippable 镇脉玉符, +80 spirit stones and +220 cultivation experience; the kill itself grants +30 stones and +120 experience.
- Save schema v7 preserved the guardian quest. The current schema is v8, which additionally persists cultivation techniques; v7 and older saves restore the baseline technique loadout. Existing persisted editor worlds also gain the guardian and its explicit non-blocking collision policy without discarding authored terrain.
- Executed pure logic tests: combat 12/12, inventory 13/13, world 17/17, editor model 14/14 — 56/56 total. Game/editor source and both Playwright smoke files pass syntax checks.
- The real Chromium boss fight, complete gameplay smoke and editor browser smoke are **not yet executed** in this chat runtime. No CI workflow was dispatched. Do not treat the first chapter as finished until those browser tests and a full manual playthrough pass.


## AgentFactory editor-command contract — 2026-12-10

- Added `world.resize` to the game-owned editor module so the same immutable resize operation used by the standalone editor is available through the AgentFactory command contract.
- The first module-level resize test caught a real integration bug: the command called `resizeWorld` but discarded its returned configuration. The module now applies the returned dimensions and map to its isolated candidate before validation/publication.
- Executed the seven editor-module tests, including registry/store publication, preview adapter and actual 1920×960 resize: 7/7 passed. Combined with the 62 combat, inventory, world, editor-model and quest tests, the current pure-logic total is 69/69.
- Game/editor Playwright smoke source remains syntax-checked only; browser execution is still pending.


## Final specification consistency check — 2026-12-10

- Updated README and game-spec to describe the actual first-chapter guardian finale, three attack telegraphs, phase-two pressure, unique accessory and v7 save contract. Removed the stale duplicate side-quest bullet and removed Boss combat from the unimplemented list.
- Strengthened the spec-contract tests to require the boss model, guardian quest, v7 save key and AgentFactory `world.resize` command.
- Executed the spec-contract checks in the isolated JS harness: 2/2 passed. Combined executed test cases now total 91/91: spec 2, progression 6, quest 6, inventory 13, combat 12, world 17, editor model 14, content model 6, extension API 8, game editor module 7.
- Not run: raster collider generator tests (PNGJS/filesystem dependency), sprite-sheet validator tests (PNGJS), Chromium game and editor suites. Those are not counted as passed. No CI was dispatched.


## First alchemy loop — 2026-12-10

- The inventory now exposes a basic alchemy recipe: 2 灵息草 + 1 玄铁矿 -> 1 回气散.
- Crafting is an immutable transaction: ingredients are removed from a candidate inventory, then output is granted; any invalid recipe, missing ingredient, or output-capacity failure leaves the original inventory unchanged.
- The inventory UI shows the recipe requirements, disables crafting when requirements/capacity are not met, and updates the same saved inventory state used by normal gameplay.
- Unit coverage is added in `tests/crafting.test.mjs` and included in `npm test`. The test suite has not been executed in this chat runtime; treat this as implemented but unverified until run.


## Cultivation techniques and save schema v8 — 2026-12-10

- Added a realm-gated technique catalogue: 火符术 is the starting active technique; 灵盾诀 unlocks at 炼气二层 for 20 灵石 and adds 3 defense; 周天行气 unlocks at 炼气三层 for 35 灵石 and adds 12 maximum MP; 烈焰符 unlocks at 炼气四层 for 50 灵石 and deals 1.55× fire damage at a higher MP/qi cost.
- Technique learning validates realm, inventory currency and duplicate learning; active techniques can be switched only after learning; passive bonuses are derived from learned techniques and feed the same combat/resource stat pipeline.
- Save schema v8 persists learned and active techniques. Valid v7 and older saves migrate to the baseline 火符术 loadout; malformed or realm-inconsistent technique states are rejected before mutating live state.
- Added pure model tests and browser-smoke assertions for the baseline loadout, v8 round-trip contract and v7 migration. These tests are authored but have not been executed in this chat runtime.


## Active cultivation practice and save schema v9 — 2026-12-10

- Added a separate active practice action at the spirit spring (T / touch control). It spends 8 qi and grants 10 + 2 × current realm-index cultivation experience. Existing R meditation remains the restorative action and retains quest-objective behavior.
- A successful practice starts a 25-second simulation-time cooldown. The cooldown pauses with the game and is reduced only while exploration simulation advances; insufficient qi and cooldown attempts do not consume resources or grant experience.
- Practice uses the same progression award path as quest and combat rewards, so experience overflow and realm resource growth remain consistent. Each successful session increments a persisted session count.
- Save schema v9 persists meditation cooldown and session count. v8 and older valid saves migrate to a ready practice state; malformed meditation state is rejected before live state mutation.
- Added pure model tests, test runner wiring, browser snapshot assertions and a v8-to-v9 migration case. Tests are authored but not executed in this chat runtime.


## Explicit realm breakthrough and save schema v10 — 2026-12-10

- Experience rewards now accumulate without automatically advancing the realm. Reaching the current realm threshold marks breakthrough as ready; the current realm and its derived stats remain unchanged until the ritual succeeds.
- The ritual is performed at the 山神祠. It requires 3 灵息草, 1 回气散 and 30 灵石. Success consumes all costs atomically and advances exactly one realm; insufficient experience, wrong location, missing materials or insufficient currency leaves state untouched.
- Meditation is disabled while a breakthrough is pending, preventing repeated practice from accumulating unlimited experience before the player makes the realm decision. Existing quest/combat reward paths continue to award experience through the same progression model.
- Technique unlocks and realm-derived HP/MP bonuses continue to depend on the current realm, so they only become available after the ritual.
- Save schema advanced to v10. Pending breakthrough is represented by the persisted cultivation experience threshold; v9 and older saves preserve their existing realm/experience and migrate without losing progress.
- Added progression, breakthrough and meditation regression tests; extended browser smoke checks to assert experience does not automatically advance realm and added v9 migration coverage. Tests have not been executed in this chat runtime.
