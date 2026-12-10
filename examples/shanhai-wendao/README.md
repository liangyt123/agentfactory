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


场景环境素材：古松、苔石、山神祠、灵泉、旧木匣（含开启状态）和灵息草均已使用原创素材接入运行时；编辑器支持按对象预览素材，视觉锚点与碰撞策略分离。

### Object appearance and collision

The scene editor previews the same sprites and ground shadows as the game. Display anchors are normalized to the displayed sprite. Collision uses the object origin plus its local collision anchor and its collision offset. An object can override its ground shadow independently, including its visibility, offset, size, opacity and blur.

Save and apply before reloading the game on the same origin. The editor exports these optional overrides in the existing world/v3 object records. Earlier world files inherit defaults from the asset manifest. The reusable Studio contract uses the same display and shadow fields on its entity records.
