# Continuation checkpoint — 山海问道：青岚谷

Last updated: 2026-12-10

## Product direction

Finish the first chapter as a coherent, polished single-player cultivation RPG before expanding AgentFactory's autonomous production architecture. Keep the game project as the first real production case. Record reusable boundaries and evidence while solving game-specific problems; promote only proven reusable capabilities back into AgentFactory.

The second-chapter acceptance experiment is **山海问道：白云峰**: AgentFactory should eventually create a new chapter that reuses the first chapter's runtime, player progression, quest state, inventory, equipment, combat, asset pipeline and validation without copying the first chapter's implementation.

## Repository and workflow

- Repository: https://github.com/liangyt123/agentfactory
- Game PR: https://github.com/liangyt123/agentfactory/pull/3
- Game branch: `feat/shanhai-wendao-first-playable`
- Base branch: `feat/knowledge-learning-dag`
- Game directory: `examples/shanhai-wendao/`
- PR #3 remains Draft. Do not merge until game acceptance gates pass and a human confirms the build.
- The user requested local self-testing instead of relying on GitHub Actions. Do not manually dispatch or rerun Actions as a validation step.

## Implemented game slices

- Expanded tile world, fixed camera viewport, clamped camera and visible-tile rendering.
- Eight-direction keyboard movement, normalized diagonal speed, original player sprite, attack pose and combat VFX.
- Original directional NPC/monster sprites and original environment object art.
- Scene editor with map painting/resizing, object placement, per-object collision shape/anchor/offset, appearance/shadow settings, draft recovery and import/export.
- Runtime loads applied editor configuration; Chromium tests cover editor-to-game reload.
- First quest: herb collection, enemy defeat, NPC hand-in and one-time reward.
- Second linked quest: accept from the same NPC, inspect the mountain shrine, meditate at the spirit spring, then return for one-time completion reward.
- Reusable data-driven multi-objective quest state model.
- Inventory v1: bounded stacks, 20 slots, material items, consumable pills, weapon/armor/accessory equipment, validated equip/unequip and data-driven derived stats.
- Starter bamboo sword and training robe affect combat. First quest grants a jade pendant that increases HP/MP when equipped; second quest grants an iron sword that replaces the starter weapon and increases physical attack.
- Recovery pills are consumed only when they restore a missing resource; full HP/MP does not waste an item.
- Cultivation progression: enemy/chest/quest experience, overflow-preserving realm breakthroughs and derived HP/MP growth.
- Version 5 save stores cultivation, inventory, equipment and both quest states; valid v4/v3/v2 saves migrate legacy herb/pill counts and initialize default gear.
- Narrow mobile viewports expose pointer-based movement and action controls; pointer release/cancel clears held movement and actions share keyboard handlers.
- Collision overlay distinguishes player movement radius, object colliders and blocking terrain.

## Local validation truth

The inventory module's isolated Node suite was executed in the temporary runtime and passed 6/6 tests. The private GitHub repository is not mounted in this chat container and outbound GitHub DNS is unavailable, so full game Chromium and editor E2E have not been executed against the real source/assets. Do not claim those browser suites passed. Continue using local Node unit tests for pure modules and static integration checks; run full browser acceptance when the actual repository checkout can be mounted.

## Next game-first priorities

1. Run the full game and editor regression locally against the actual repository checkout; repair any failures found.
2. Add item pickup feedback, inventory sorting/filters and more useful item descriptions.
3. Add equipment durability/affixes only if the core stat/equip loop remains clear and testable.
4. Add more connected quests, side quests, dialogue choices and meaningful NPC/world reactions.
5. Add another explorable region and a secret area/instance with explicit transitions.
6. Add elite enemies and a boss encounter with tested telegraphs, damage windows and rewards.
7. Complete audio, settings, multiple save slots, backup/restore and real-device touch testing.

## Boundaries for later AgentFactory convergence

- Game-only: Qinglan Valley story, named NPCs, quests, item balance, enemy behavior and chapter content.
- Candidate reusable capabilities: scene/content schema, multi-objective quest state, inventory/equipment data model, asset manifest and validators, deterministic build pipeline, browser input/visual evidence, test diagnosis, bounded repair and iteration ledger.
- Do not build a generic framework abstraction until a second real use case demonstrates the shared contract.


## Movement/pathfinding consistency — 2026-12-10

- Found a real mismatch: player movement passed the live enemy-object map to `moveCircle`, while `findPath` and `canTraverse` used authored/static object positions.
- Updated the world API to accept an optional live collision context and threaded it through start validation, path seeds, every path edge and swept movement checks.
- Updated the real Playwright navigation helper to rebuild the live enemy-object map from read-only game snapshots on every path calculation.
- Added a regression fixture with a moving rectangle-collider enemy. It proves a static-only route is not executable at the live position, then checks every live-aware route edge against the exact runtime movement resolver.


## Runtime-backed scene validation — 2026-12-10

- Added `world.createWorld(config)` to build an isolated runtime collision/pathfinding world from an editor draft without changing the active game world.
- Removed the editor model's duplicate point-only reachability BFS. Editor validation now uses the candidate world's actual runtime `validateMap` and `findPath` implementation, including generated asset masks and per-object collision geometry.
- Runtime navigation now passes live enemy positions to `findPath`; every route is recalculated from the latest read-only snapshot and checked with the same collision context used by keyboard movement.
- Self-tests executed in the available JS runtime: default map validation, eight default interaction routes and 188 route edges, dynamic moving-rectangle mismatch reproduction, 59 live-aware route edges, candidate world isolation at 1440px width, editor rejection of unreachable maps, object/collider synchronization, and syntax checks for game/world/editor/browser test sources.
- Full Playwright game/editor browser suites remain unexecuted because the repository checkout and local asset server are not mounted in this session. No CI workflow was dispatched.


## Eight-direction animation correction — 2026-12-10

- Found that the player renderer selected the two directional frames using the last walk phase even after movement stopped, so the character could remain in a walking pose while idle.
- Added an explicit movement flag derived from actual collision-resolved displacement. Blocked movement no longer advances the walk cycle; idle always renders the idle frame.
- Applied the same movement-driven rule to both monsters. They no longer animate while standing still merely because the player is far away.
- Extended the browser smoke observer to capture real Canvas sprite-sheet frames and assert idle stability, both up-left walking frames, and return to idle after key release. Full browser execution remains pending a local checkout.


## Self-test checkpoint — 2026-12-10

- Executed the actual pure-JavaScript test cases through an isolated JavaScript harness: inventory 7/7, world 14/14, editor model 10/10; 31/31 passed.
- Game source, world tests, editor-model tests and Playwright smoke source passed syntax checks. The browser smoke includes real input, movement, collision, quest, combat, inventory, save migration, mobile controls and sprite-frame assertions, but has not been run in Chromium here.
- No GitHub Actions workflow was manually dispatched or used as an acceptance signal.


- Follow-up self-test harness correction: the Playwright navigator's eight-direction movement scorer now receives the same current enemy collision map as `findPath`, matching the game runtime's movement resolver on both sides of the test.


## Inventory usability — 2026-12-10

- Added pure `listInventoryItems` view selection to the inventory model, with validated category filters and deterministic acquisition/name/quantity sorting.
- Added UI controls for all/material/consumable/equipment filters, three sort modes, live visible/total count, category/equipped labels and stat/effect detail strings.
- Added actual model tests and Playwright assertions verifying the UI changes without mutating persisted inventory state.
- Next: add meaningful side-quest rewards and a reusable item-pickup feedback path, then build a second explorable region and a tested elite/boss encounter.


## Inventory usability — 2026-12-10

- Added `listInventoryItems` to the inventory model with validated category filters and deterministic acquisition/name/quantity sorting.
- Added all/material/consumable/equipment filters, three sort modes, live visible/total count, category/equipped labels and stat/effect details in the game UI.
- Added model tests and Playwright smoke assertions for filtered empty states, stable acquisition order, localized name sorting and the guarantee that view controls do not mutate inventory.
- Self-test checkpoint after this change: inventory 10/10, world 14/14, editor model 10/10; 34/34 passed. Game/editor and both browser smoke files pass syntax checks. Chromium tests remain unexecuted here; no CI was dispatched.
- Next: unify item pickup/reward feedback and stop repeated full-bag notifications, then continue with meaningful side quests, a second explorable region and a tested elite/boss encounter.


## Item pickup and reward feedback — 2026-12-10

- Added immutable `addItems` to apply a batch of rewards all-or-nothing; invalid or capacity-exceeding batches cannot partially mutate inventory.
- Centralized game rewards in `grantItems`, including floating item labels for herbs, chest loot and quest equipment rewards.
- Full-bag herb warnings are now throttled per nearby herb instead of resetting the toast every frame; the player can still collect after freeing a slot without needing to leave and re-enter the area.
- Strengthened the keyboard-only Chromium smoke path to assert that each herb collection actually increments the stack and shows pickup feedback.
- Next: build meaningful side-quest choices/rewards and expand the first chapter into a second explorable area with an elite/boss encounter.


## Atomic item rewards and pickup feedback — 2026-12-10

- Added `addItems` for all-or-nothing multi-item rewards. If any item in a batch cannot be added, no earlier item in that batch is committed.
- Centralized herb, chest and quest-item rewards through `grantItems`, with floating item labels. The existing reward messages remain, but the actual item acquisition now follows one path.
- Full-bag herb warnings are throttled per nearby herb; moving away resets the notice, and freeing a slot while remaining nearby allows collection on the next simulation update.
- Strengthened the keyboard-only Playwright scenario so every herb must increment the stack from its previous count and show the pickup toast. The Playwright file is syntax-checked only here, not executed in Chromium.
- Self-tests: inventory 12/12, world 14/14, editor model 10/10; 36/36 passed. Game/editor and both browser smoke files pass syntax checks. No CI workflow was dispatched.
- Next: side-quest choices and rewards, then a second explorable area and an elite/boss encounter with tested telegraphs and damage windows.


## Enemy telegraph and dodge window — 2026-12-10

- Added `combat-model.mjs` to separate enemy attack timing from movement and damage application. Enemies telegraph before impact, whiff when the player exits range, and respect a post-attack cooldown.
- Added a pulsing ring and “蓄势” label above attacking enemies. Fox and Stone Ape have distinct wind-up durations; save loading resets transient attack state.
- Added combat-model unit coverage and a Chromium smoke sequence that waits for the live telegraph, moves the player away with real keyboard input, and asserts no damage is taken.
- Next: use this attack contract to add an elite encounter with a second telegraph pattern and a damage window, then extend the playable region and optional quests.


## Enemy telegraph and dodge window — 2026-12-10

- Added `combat-model.mjs` to model enemy attack timing independently of pathing and damage. An enemy starts a wind-up on contact, only hits if the player remains in range at impact, and then enters cooldown whether it hits or misses.
- Added a pulsing ring and “蓄势” cue. Fox and Stone Ape have distinct wind-up durations; transient telegraph state resets on save loading and is exposed only through the read-only test snapshot.
- Added five combat-model tests and included `test:combat` in the default game test chain. The Playwright smoke now waits for the real enemy telegraph, moves the player away with keyboard input and asserts the attack misses.
- Self-tests: combat 5/5, inventory 12/12, world 14/14, editor model 10/10; 41/41 passed. Game/editor and both browser smoke files pass syntax checks. Chromium execution remains pending a mounted checkout; no CI workflow was dispatched.
- Next: use this combat contract for an elite encounter with a distinct second attack pattern and tested damage window, then add a second explorable area and optional quests.


## Stone Ape second attack pattern — 2026-12-10

- Extended the combat model with explicit attack profiles. Fox retains a close strike; Stone Ape alternates close strike and wide-radius shockwave. The profile defines telegraph label, radius and damage, so the warning geometry matches the impact range.
- The next pattern is transient and resets to strike on save load. Read-only test snapshots expose the current pattern for browser assertions.
- Added tests for profile selection, pattern alternation and dodging the shockwave radius. Next: use this pattern system to design an elite/boss phase with a distinct recovery window and then expand the region.


## Stone Ape shockwave pattern — 2026-12-10

- Added explicit enemy attack profiles: Fox uses a 34 px close strike; Stone Ape alternates the same strike with a 116 px ground shockwave that deals higher damage.
- Telegraph geometry is now tied to the selected attack profile. The ring marks the real strike/shockwave radius, and the cue changes from “蓄势” to “震地”.
- Combat pattern state alternates after a hit or a miss and resets safely to the first strike after save loading. It remains transient and is exposed only through the read-only test snapshot.
- Self-tests: combat 7/7, inventory 12/12, world 14/14, editor model 10/10; 43/43 passed. Game/editor and both browser smoke files pass syntax checks. Chromium remains unexecuted; no CI workflow was dispatched.
- Next: add a genuine elite/boss phase with a recovery window that rewards correctly timed player attacks, then expand the region and optional quests.


## Timed damage window — 2026-12-10

- Stone Ape's shockwave now creates a 0.85-second recovery window after impact or a successful dodge. A visible “破绽” cue marks the opportunity; correctly timed player attacks deal 1.5× damage.
- Recovery state is transient, ticks on the simulation clock, and resets on save loading. Damage scaling is a pure combat-model function with unit coverage.


## Timed combat recovery window — 2026-12-10

- Completing Stone Ape's shockwave opens a 0.85-second recovery window, whether the attack hits or misses. A visible “破绽” halo marks the window; player physical and spell attacks receive a 1.5× multiplier while it is active.
- Added pure `resolvePlayerDamage` logic and tests for the multiplier, countdown, expiry and ordinary-strike behavior. Recovery is transient and resets on save loading.
- Self-tests: combat 9/9, inventory 12/12, world 14/14, editor model 10/10; 45/45 passed. Game/editor and both browser smoke files pass syntax checks. Chromium remains unexecuted; no CI workflow was dispatched.
- Next: complete a full elite/boss encounter around this telegraph/dodge/recovery loop, then expand the region and optional quests.


## Expanded default world — 2026-12-10

- The shipped Qinglan Valley map now measures 1440×864 (30×18 tiles), larger than the fixed 960×576 camera viewport so horizontal and vertical camera follow are meaningful in normal gameplay.
- Preserved the original western quest area, added an eastern river with two stone bridges, a lakeside clearing, and additional forest/rock scenery. The scene remains connected through both bridges.
- The editor browser scenario now expands the world again to 1920×1152 and navigates to the far eastern/southern region using real keyboard input, checking camera clamping.
- Unit coverage validates the eastern bridge route and every movement edge. Browser execution remains pending a local checkout.


## Optional side quest and save v6 — 2026-12-10

- Added “灵泉余韵” after the second main quest. It requires another real meditation at the spring and rewards 凝气法衣 (defense +4, max HP +8) and 20 spirit stones.
- Save schema v6 persists the side quest, validates that it cannot be accepted before the second main quest is complete, and migrates v5 saves to an unaccepted side quest. v4/v3/v2 migration paths remain.
- Expanded default Qinglan Valley to 1440×864 with a connected eastern forest, river, two bridges and lake. The world regression verifies the bridge route and every route edge.
- Self-tests: progression 6/6, quests 5/5, inventory 12/12, combat 9/9, world 15/15, editor model 10/10; 57/57 passed. Browser smoke files were syntax-checked only, not run in Chromium.
- Next: execute the full Chromium gameplay/editor regression in a mounted local checkout, then complete a dedicated elite/boss encounter and a second independent area before considering the first chapter complete.


## Pure map resize model — 2026-12-10

- Moved map resizing out of the editor DOM handler into `editor-model.mjs` as an immutable, validated operation.
- Expanding preserves interior dense-forest tiles while removing only the old outer border; new interior cells are grass and the new map boundary is closed.
- Shrinking does not silently move scene objects or their colliders. Any object outside the smaller map remains in place and is reported by the normal scene validator.
- Added model tests for 1920×1152 expansion, interior terrain preservation, source immutability, object-position invariants and invalid dimensions.


## Next continuation — 2026-12-10

- Added the first-chapter finale at the eastern forest: the sealed 镇脉妖王 is unlocked only after the spring afterglow side quest. It has claw, ground-wave and spirit-flare telegraphs; heavy attacks expose a damage window; half health triggers phase two.
- Added the dedicated guardian quest, v7 save schema, v6-and-older save migration, a unique equippable 镇脉玉符 reward, and migration for older persisted world-editor drafts that predate the guardian.
- Scene editor now lists the guardian and previews the reused stone-wolf sprite with boss-specific metadata.
- Self-test checkpoint: actual pure model test cases executed in the available JS runtime: combat 12/12, inventory 13/13, world 17/17, editor model 14/14 (56/56). Game/editor source and Playwright smoke source syntax checks pass.
- The Playwright smoke now attempts the real keyboard-driven boss fight, all three attack patterns, the second phase, reward/equipment and v7/v6 save migration. It has only been syntax-checked, not run in Chromium. Do not claim browser gameplay is verified.
- Next P0: run the full game and editor Playwright regressions against a mounted local checkout and asset server; fix every real interaction failure. Only after that, do a full first-chapter playthrough. Then build the second independent area as data-driven content and converge the proven workflow into AgentFactory. Keep PR #3 Draft until those gates pass.


## AgentFactory editor command follow-through — 2026-12-10

- The RPG editor module now exposes map resizing as the `world.resize` command, matching the standalone editor's model API.
- A module-level test initially failed because the command ignored the immutable resize function's return value. Fixed by applying the returned candidate config before validation. Module suite now passes 7/7, including the 1920×960 resize and shared-store publication path.
- Combined pure-logic tests: 69/69 (combat 12, inventory 13, world 17, editor model 14, quest 6, editor module 7). Browser smoke files pass syntax checks only; no Chromium run and no CI dispatch.
- Next: run both real browser suites against the local game and editor; inspect the full boss fight, v7 save round-trip and v6 migration in Chromium. Do not mark the game complete or merge PR #3 until those checks pass.


## Final spec alignment — 2026-12-10

- README and game-spec now reflect the implemented final guardian encounter and v7 save/migration behavior; stale duplicate side-quest wording and the claim that Boss combat is unimplemented were corrected.
- Spec-contract tests now check the guardian model, quest/save integration and AgentFactory map-resize command. The spec suite passes 2/2.
- Combined executed tests: 91/91 across spec, progression, quest, inventory, combat, world, editor-model, game-editor content model, extension API and RPG editor module.
- Remaining unexecuted gates: PNG-based collider/sprite asset suites and both real Chromium Playwright suites. No CI used. Keep PR #3 Draft; do not call the game complete until real browser playthrough and editor/game round-trip pass.


## Editor browser navigation oracle correction — 2026-12-10

- Audited the far-region editor/game browser scenario and found its test-side path query omitted live enemy positions, unlike the actual runtime movement resolver and the main gameplay smoke.
- Updated the browser scenario to rebuild the live enemy collision map from the read-only snapshot on each route calculation and pass it to `findPath`. The test still moves only through real keyboard input; no teleport or live-state mutation was added.
- This is a source-level correction only. The Chromium editor/game suite has not been executed in this session; do not count it as a passing browser test until run locally.


## First playable alchemy loop — 2026-12-10

- Added a recipe-driven crafting model and first recipe: 2 灵息草 + 1 玄铁矿 -> 1 回气散.
- Crafting uses immutable inventory operations and only publishes the candidate inventory after all ingredient removals and output insertion succeed. The UI disables the action when materials or output capacity are insufficient.
- Connected the recipe to the live inventory panel; crafted pills use the existing consumable, equipment-independent inventory and save pipeline.
- Added four focused unit tests and wired them into `npm test`. Tests have not been executed in this session because there is no local checkout/runtime; do not report them as passed.
- Next: add meaningful cultivation techniques and a second independent exploration region, then exercise the complete production flow in a real browser runtime.


## Cultivation technique loop — 2026-12-10

- Added four realm-gated techniques and connected their effects to combat: 灵盾诀 grants +3 defense, 周天行气 grants +12 max MP, and 烈焰符 replaces the basic fire spell with 1.55× damage at higher resource cost.
- Learning consumes 灵石 once, validates realm requirements, and is immutable on failure. Active spells are switchable; learned passive bonuses are included in derived combat stats.
- Save schema advanced to v8. v7 and older saves migrate to the basic 火符术 loadout; invalid learned/active technique references are rejected.
- Added `tests/techniques.test.mjs`, wired `test:techniques` into `npm test`, and extended browser smoke coverage for the initial technique state and v7 migration. None of these new tests have been executed in this chat runtime; they remain unverified.
- Next: build cultivation manual/meditation advancement as a gameplay choice and add a second region with a distinct resource and enemy ecology. Then execute the full local browser suite before calling chapter one complete.


## Active cultivation practice loop — 2026-12-10

- Added a dedicated meditation model. At the spirit spring, T (or the touch button) spends 8 qi and awards 10 + 2 × current realm-index experience; it has a 25-second game-simulation cooldown. R remains restorative spirit-spring breathing and continues to satisfy existing quest objectives.
- Cooldown only advances while exploration simulation is running, so pausing cannot be used to bypass or burn the timer. Practice state (cooldown and successful session count) is persisted.
- Save schema advanced to v9. v8 and older saves migrate to a ready practice state. Validation rejects malformed cooldown/session data before mutating live state.
- Added `meditation.mjs`, `tests/meditation.test.mjs`, npm test wiring, game-spec acceptance requirements and browser smoke coverage for the v8 migration and initial state. No tests were executed in this chat runtime.
- Next: separate breakthrough into an explicit ritual/decision rather than automatically advancing realm when experience thresholds are crossed, then add a second-region progression gate so Qinglan Valley's cultivation systems lead naturally into 白云峰.


## Explicit realm breakthrough loop — 2026-12-10

- Removed automatic realm advancement from experience rewards. awardExperience now only accumulates experience and reports whether the threshold is ready; breakthroughProgression advances one realm only when explicitly invoked.
- Added breakthrough.mjs: the ritual requires the player to be at 山神祠, have the current realm's experience threshold, 3 灵息草, 1 回气散 and 30 灵石. Resource consumption is atomic and deterministic; failed attempts do not consume items or currency.
- Connected E interaction and a dedicated breakthrough button. If the player has reached the threshold but lacks materials, normal shrine quest interaction remains available. Realm stats and technique unlocks update only after a successful ritual.
- Meditation is blocked while breakthrough is pending. Save schema advanced to v10; v9 and older saves migrate while preserving cultivation experience.
- Added tests/breakthrough.test.mjs, updated progression/meditation tests, wired the new suite into npm test, and extended browser smoke coverage for no-auto-breakthrough and v9 migration. No tests were executed in this session.
- Next: verify this full loop in a real browser, then design the next realm's actual breakthrough requirements and white-cloud peak access instead of adding more disconnected progression UI.
