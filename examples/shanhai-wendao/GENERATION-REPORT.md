# Generation record — 山海问道：青岚谷

## Scope

First target only: reproduce the tutorial's observable game outcomes in a playable cultivation-game adaptation. The technical implementation may differ; externally visible behavior and quality must match. Do not generalize beyond this one target.

## Model

- Reasoning and creative authoring: ChatGPT (OpenAI) in the current session.
- Doubao: not used.
- Ollama or any other LLM provider: not used.

## System execution status

The current AgentFactory PR #2 contains source inventory, candidate learning, Recipe compilation and production planning. Its production plan is explicitly marked `execution_status: not_executable`; the documented production planner does not generate source code, execute tools, or run a project. It also expects an OpenAI-compatible endpoint and API credential, which would call a separate API service rather than the active ChatGPT conversation.

Therefore this repository snapshot must not be represented as proof that AgentFactory autonomously generated the game. ChatGPT authored the initial structured request/spec and playable implementation while using the AgentFactory repository as the project workspace. The missing AgentFactory code-generation/execution adapter remains an explicit blocker for a true end-to-end system run.

## Implemented output

- Browser-playable vertical slice under this directory.
- Original procedural Canvas 2D environment, characters, creatures, pickups and combat effects.
- Original SVG seal mark.
- Quest loop, combat, cultivation resource loop, inventory and local save/load.
- Playwright smoke test and GitHub Actions workflow.

## Reference fidelity gaps

The tutorial transcript reveals additional requirements that the current procedural game does not yet satisfy or cannot yet verify:

- Original eight-direction player sprite sheet integrated: 8 directions × idle/walk frame pairs, with per-cell metadata and independent shadow settings. This is original substitute art, not source footage extraction.
- A larger seamless map; the transcript says the first map was too small but gives no final dimensions.
- A distinct directional battle pose, separate from walking.
- Asset-specific shadow behavior: one passage asks to add/soften a character shadow, while another says a particular asset should have no shadow.
- Separate monster and NPC assets remain the next art integration pass; current versions remain procedural.
- Asset cleanup/cutout and outline handling.
- Per-object collision shape and anchor/pivot tuning, including objects that intentionally have no collision.

These are tracked in `game-spec.json`, `tutorial-evidence.md`, and the final pass/fail standard in `ACCEPTANCE.md`. The current game does not yet pass visual/reference parity. The game CI passing below proves the current implemented slice works through the tested keyboard flow; it does not prove these reference gaps are closed.

## Acceptance status

- The earlier Playwright smoke (`48365546541`) is historical only. It used five `teleport` calls and is not accepted as gameplay evidence.
- Current game branch head `98179f163446bccb752ea030ae57424f9d7afbe7` passed:
  - spec and required-asset contract;
  - map geometry, boundary, static collision and objective reachability;
  - real-keyboard browser playthrough;
  - save/load, invalid-save rejection and duplicate-reward checks;
  - desktop/mobile layout assertions;
  - AgentFactory Go formatting, `go vet`, and `go test -race ./...`;
  - StepHarbor consumer quality.
- The browser playthrough uses real keyboard input and read-only state snapshots. It covers pause/resume, tree/water collision approaches, NPC quest acceptance, herb collection, spell resource costs, beast combat, spirit-spring recovery, one-time quest reward, valid/corrupt save behavior and mobile layout.
- Two test-harness defects were found and fixed without relaxing collision assertions: the path follower ignored small-axis corrections near a collider boundary, and the read-only test observer omitted live enemy coordinates needed to navigate to a moving target.
- This passing run validates the current implemented vertical slice. It does **not** prove tutorial visual parity or complete reference fidelity.
- The source-fidelity ledger remains partial. The source transcript includes a collision-point discussion around 1453s, anchor adjustment around 1503s, an effectiveness check around 1518s, a circular collider around 1526s, and an object with no collision around 1531s. It also mentions a seamless large map, eight-direction sprite sheets, per-cell asset bounds, map enlargement, a distinct battle pose, asset-specific shadows, monster/NPC assets, and VFX cutout/outline handling.
- Original video frames and editor screenshots are not yet available in the project. Exact map dimensions, sprite-sheet layout, shadow values, asset identity, anchor/pivot coordinates, collider dimensions and per-object collision policies remain unknown or unverified. See `tutorial-evidence.md` and `game-spec.json`.
- Manual playtest and visual comparison remain pending. PR #3 remains Draft and must not be merged until the reference gaps are addressed and a human confirms the build.
- AgentFactory's autonomous source-code generation/execution stage is still not implemented; ChatGPT authored the current game. This is not proof of autonomous AgentFactory game generation.



## Image-silhouette collision work

- Added `scripts/build-colliders.mjs`: deterministic offline PNG processing with explicit per-asset alpha or color-key mask source, threshold, component-area filtering, contour simplification, anchor, offset and collision mode.
- The generated runtime representation is the exact packed pixel mask. This preserves concave regions, holes and disconnected components; simplified contour rings are only debug/export geometry and do not alter collision results.
- Added per-asset source SHA-256, generated collision data, visual overlay output, and tests for transparent margins, concavity, holes, disconnected islands, noise filtering, sprite-sheet frame bounds, color-key tolerance, anchor/offset placement and no-collision policy.
- Integrated mask-vs-player-circle checks into `world.js` and loaded generated collision data before the world runtime.
- **Not yet applied to the live world objects:** this game currently draws its world objects procedurally in Canvas 2D and has no raster world-object sprite PNGs. The manifest is intentionally empty. Existing procedural collision policies remain unverified placeholders; no masks or tuning values were fabricated from the decorative seal SVG.
- GitHub Actions now runs the image-collider tests and verifies generated collision data is reproducible. Image-silhouette parity remains blocked until actual source/reference sprites are added, per-asset settings are reviewed, and the generated debug overlays are inspected.


## Scene editor

- Added a local-first scene editor for the actual Qinglan Valley game rather than fabricating a UI from missing editor footage.
- The editor paints map tiles, tunes per-object collision shapes/anchors/offsets, validates reachability, and exports/imports a versioned world config.
- The game runtime consumes the saved configuration on reload; map resizing also resizes the game canvas.
- Model and Chromium integration tests are included. This verifies editor/runtime wiring, not tutorial visual fidelity or the correctness of unknown source tuning values.


## Expanded world and camera

- The world is now authored at 1440×864 in the browser integration test while the rendered canvas remains a fixed 960×576 viewport.
- The camera follows the player, clamps to world bounds, and draws only visible ground tiles. World coordinates remain independent from viewport coordinates.
- Browser integration drives the player with actual keyboard input to a far-world target and asserts camera movement and boundary clamping.
- Eight-way directional facing and normalized diagonal movement are implemented. The current character artwork remains procedural; a real directional sprite sheet and frame timing are still missing. The static environment asset sheet found in project materials is not a character animation sheet and is not misclassified as one.
- This is a single expanded tile map with camera scrolling, **not** chunk streaming or an effectively unbounded world. Large-world streaming and performance limits remain unimplemented.


## Original replacement player art

- Created an original cel-shaded wuxia player sprite sheet at `assets/sprites/player-8way.svg`; 4×4 cells, 64×64 per cell, eight directions with separate idle and walk frames.
- Integrated the sheet into the real Canvas renderer. The player now draws from the sprite sheet, selects the direction from live keyboard movement and switches frames while walking. The character shadow is separately tuned from the sprite silhouette.
- Registered cell indices, clip direction maps, anchor and per-asset shadow settings in `assets/sprite-sheet-manifest.json`. Added SVG cell-grid validation and a browser assertion that the sprite is loaded before gameplay.
- This is original replacement artwork in the project's xianxia visual direction. It is not presented as extracted tutorial source art. Original NPC, monster, VFX and environment sprite passes remain in progress.


## Original NPC and monster sprite integration

- Added an original eight-direction Xuanqing Daoist sprite sheet and rendered it in the real game scene. The NPC now faces the player using an eight-sector direction resolver and uses its own shadow settings.
- Added original Mist Fox and Stone Wolf sprite sheets. Live enemy rendering selects the direction toward the player and switches between idle and walk frames while pursuing.
- Registered all three sprite sheets in the asset manifest with 4×4 frame grids, direction clips, anchors, scales and independent shadow policies.
- Browser smoke now waits for and asserts that the player, NPC and both monster sprite assets have loaded before gameplay checks.
- These are original replacement assets, not copied or claimed to be extracted from tutorial footage. Skill effects and environment-object art remain the next replacement pass.


## Original combat VFX integration

- Added original transparent vector art for the sword crescent and fire talisman burst.
- Wired both assets into the live combat particle renderer. Slash orientation follows the current player facing; fire and burst particles use the talisman effect and retain their live particle lifetime/alpha behavior.
- Registered VFX asset paths, anchors, scale and rotation source in the sprite manifest.
- Browser smoke waits for both VFX assets to load before running the real keyboard playthrough.
- Environment props and terrain art remain the next original replacement-art pass.


## Original environment object art integration

- Added original transparent vector art for ancient pine trees, mossy rocks, the mountain shrine, the spirit spring, the old wooden chest (closed and opened states), and spirit herbs.
- Replaced the live scene's procedural environment rendering with the new object images while retaining deterministic fallback drawing until each image has loaded.
- Kept object positions, collision policies, interaction radii and collectible behavior independent from visual artwork.
- Registered display dimensions, semantic anchors, shadow policy and collision-policy references in the sprite manifest.
- Extended the editor's selected-object preview to tree trunks, rocks, shrine, spring, chest and herbs. The existing NPC and monster previews remain intact.
- Browser smoke now waits for all seven environment image states (including both chest states) before keyboard gameplay checks; editor smoke asserts rock, shrine and herb preview switching.
- All artwork is original AgentFactory-created replacement art and is not claimed to be extracted from tutorial footage.


## First-chapter progression update — 2026-12-10

A data-driven cultivation progression module now defines stage thresholds, overflow experience, breakthrough results and derived HP/MP ceilings. Enemy defeats, chest discovery and the first quest award experience; recovery pills are now consumable. Version 3 saves persist cultivation state and valid version 2 saves migrate to the initial stage. The change is covered by a dedicated progression unit suite and the real-input Chromium playthrough. This is a foundational first slice, not a claim that the full cultivation, equipment, crafting or multi-chapter systems are complete.


## Linked quest and mobile interaction update — 2026-12-10

Added a reusable multi-objective quest state model and a second Qinglan Valley quest that follows the initial herb/combat trial. The new quest requires shrine investigation and spirit-spring meditation, has a one-time hand-in reward, and is persisted in save v4 with v3/v2 migration. Narrow mobile viewports now expose touch controls that share the keyboard gameplay handlers. The smoke suite contains real movement/interaction steps and pointer regression. These changes are not claimed as CI-passing while GitHub job logs remain unavailable.


## Inventory and equipment update — 2026-12-10

Added a data-driven inventory model with bounded stacks, a 20-slot limit, consumables, equipment slots and derived combat/resource stats. The starter sword and robe affect attack and defense; the first quest now awards an equippable jade pendant, and the second quest awards an iron sword. Save schema advanced to v5 with v4/v3/v2 migrations. Added unit and browser regression coverage for stack bounds, equip replacement, stat changes, consumable use and persistence. The inventory model's isolated Node suite passed 6/6 tests in the temporary runtime; the complete game/browser suite still requires the actual repository checkout and assets.


## Runtime collision and editor-validation update — 2026-12-10

The pathfinding/runtime collision mismatch was reproduced with an enemy rectangle moved away from its authored origin. The planner previously used the authored collider while the real movement resolver used the live object position. The world API now accepts a shared collision context for `findPath` and `canTraverse`; the browser navigation helper supplies live enemy positions on every route calculation. The scene editor no longer maintains a separate point-only reachability implementation: it builds an isolated candidate world and validates routes through the same runtime collision engine. Self-tests confirmed all 188 edges across the eight default interaction routes and all 59 edges in the dynamic-collider detour fixture are traversable. Full browser E2E is still pending a mounted repository checkout.


## Eight-way animation and test update — 2026-12-10

Player and monster sprite cycles now depend on actual movement, not merely held input or distance from the player. Idle poses remain stable, collision-blocked movement does not animate, and pause/dialogue freezes the simulation clock and actor movement. The browser smoke observer now records real canvas sprite-sheet frames and asserts idle/walk frame transitions. The available JS self-test harness executed the actual inventory, world and editor-model test cases: 31/31 passed (7 + 14 + 10). Browser Playwright execution remains pending a mounted checkout; CI was not used.


## Inventory UX and model verification — 2026-12-10

Added pure inventory view selection with validated category filters and deterministic acquisition/name/quantity sorting. The in-game inventory now exposes filter buttons, sorting, a visible/total count, equipped labels and explicit equipment/consumable effects. The view does not mutate saved inventory. Executed inventory 10/10, world 14/14 and editor model 10/10 tests (34/34 total); game/editor and both browser smoke sources passed syntax checks. Actual Chromium execution remains pending a local checkout.


## Atomic item reward flow — 2026-12-10

Added immutable multi-item inventory grants and centralized herb, chest and quest reward acquisition through one path. Successful grants create floating item feedback; failed reward batches do not partially commit, and full-bag herb notices are throttled while the player remains nearby. Self-test totals: inventory 12/12, world 14/14, editor model 10/10 (36/36). Game/editor and browser smoke sources pass syntax checks; actual Chromium execution remains pending a local checkout.


## Telegraph-based combat update — 2026-12-10

Added a pure enemy attack timing model. Enemies telegraph with a pulsing ring and “蓄势” cue before striking; leaving the attack radius during the wind-up makes the attack miss, followed by a cooldown. Fox and Stone Ape have different telegraph durations. Five combat-model tests were added to the default test chain, and the browser smoke includes a real keyboard dodge scenario. Executed self-tests: combat 5/5, inventory 12/12, world 14/14, editor model 10/10 (41/41 total). Browser smoke sources passed syntax checks only; Chromium execution remains pending a mounted checkout.


## Stone Ape attack-pattern update — 2026-12-10

Stone Ape now alternates a close strike and a wide ground shockwave. Each pattern has its own damage and range, and the telegraph ring matches the impact radius. The shockwave uses a 116 px marked area and can be dodged before impact. Combat tests verify pattern selection, alternation and misses. Current self-test totals: combat 7/7, inventory 12/12, world 14/14, editor model 10/10 (43/43 total). Browser smoke sources passed syntax checks only; Chromium execution remains pending a mounted checkout.


## Combat vulnerability window — 2026-12-10

Stone Ape's shockwave now opens a 0.85-second recovery window after resolution. The enemy displays a “破绽” halo, and player attacks receive 1.5× damage during the opening. The window expires on the simulation clock and is not persisted. Combat tests cover multiplier and expiry. Self-test totals: combat 9/9, inventory 12/12, world 14/14, editor model 10/10 (45/45 total). Browser smoke sources passed syntax checks only; Chromium execution remains pending a mounted checkout.


## Expanded world map — 2026-12-10

The default map is now 1440×864 (30×18 tiles), with a 960×576 fixed camera viewport. The original western quest area is retained; an eastern river, two bridges, a lakeside clearing and additional forest/rock objects create a connected exploration region. The editor E2E scenario now resizes to 1920×1152 and attempts real keyboard travel to (1800, 1000), validating camera follow and bounds. World unit tests validate the bridge route and each movement edge.


## Expanded world and optional quest — 2026-12-10

The default Qinglan Valley world now spans 1440×864, adding an eastern river, two traversable bridges, a lake and a forest clearing; the editor regression also checks a 1920×1152 draft and real keyboard traversal to the far region. The game now includes an optional “灵泉余韵” quest after the second main quest, rewarding an equippable cultivation robe. Save schema v6 persists the side quest and migrates v5/v4/v3/v2. Current pure-model tests: progression 6/6, quests 5/5, inventory 12/12, combat 9/9, world 15/15, editor model 10/10 (57/57). Browser smoke sources passed syntax checks only; Chromium execution remains pending a mounted checkout.


## Chapter-finale generation note — 2026-12-10

The first chapter now has an eastern final-trial encounter gated by completion of the spring afterglow quest. The guardian's three attack profiles, phase-two damage increase, heavy-attack recovery windows, quest progression, and unique accessory are implemented and covered by pure-model tests. Browser smoke coverage was extended to use real movement and combat input rather than test-only state mutation. This browser coverage has not yet been executed; current evidence is 56 passing pure logic tests plus source syntax checks, not a completed Chromium playthrough.


## Editor command validation — 2026-12-10

The game-owned AgentFactory editor module now exposes `world.resize`. A failing module-level test exposed that the immutable resize helper's return value had been discarded; the command now applies that result to the isolated candidate before validation. The editor module suite passes 7/7, including a real 1920×960 resize and publication through the shared content store. Combined pure-logic tests pass 69/69. Browser execution remains pending and is not included in the pass count.


## Spec and test inventory — 2026-12-10

The game spec and README were aligned with the final guardian encounter, v7 save migration and AgentFactory map-resize command. Spec tests now guard these contracts and pass 2/2. Total executed test cases in the isolated JS harness: 91/91 (spec 2, progression 6, quests 6, inventory 13, combat 12, world 17, editor model 14, content model 6, extension API 8, game editor module 7). PNG-based asset tests and Chromium Playwright game/editor tests remain unexecuted and are not represented as passing.
