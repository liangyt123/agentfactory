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

- Eight-direction sprite-sheet animation and per-cell asset bounds.
- A larger seamless map; the transcript says the first map was too small but gives no final dimensions.
- A distinct directional battle pose, separate from walking.
- Asset-specific shadow behavior: one passage asks to add/soften a character shadow, while another says a particular asset should have no shadow.
- Separate monster and NPC assets.
- Asset cleanup/cutout and outline handling.
- Per-object collision shape and anchor/pivot tuning, including objects that intentionally have no collision.

These are tracked in `game-spec.json` and `tutorial-evidence.md`. The current game does not yet pass visual/reference parity. The game CI passing below proves the current implemented slice works through the tested keyboard flow; it does not prove these reference gaps are closed.

## Acceptance status

- The earlier Playwright smoke (`48365546541`) is retained as historical evidence only. It used five `teleport` calls and therefore did **not** validate real map traversal or collision; it is no longer accepted as end-to-end gameplay evidence.
- The source transcript includes a collision-point discussion around 1453s, anchor adjustment around 1503s, a check of whether the collision works around 1518s, circular collider choice around 1526s, and an object with no collision around 1531s. These are transcript-only clues; screen geometry and exact settings still need frame confirmation.
- The previous scope statement that tutorial feature parity was not attempted is superseded. The acceptance target is now observable outcome parity with a different implementation route. The current game has not yet demonstrated that parity.
- A new layered quality pipeline is being introduced: spec/asset contract, map reachability and collision geometry, real-keyboard browser playthrough, save/state validation, and desktop/mobile layout checks.
- The first geometry CI run found a zero-radius point-probe edge case in the new collision module; the implementation was corrected. The new browser playthrough has not yet passed and acceptance remains pending.
- Earlier AgentFactory CI (`gofmt`, `go vet`, `go test -race ./...`) and StepHarbor consumer quality checks passed before this QA refactor; current-head checks must be re-run.
- Manual playtest and visual comparison remain pending. The source-fidelity and observable-outcome comparison gates are still partial/blocked because original video frames are missing. Do not mark the game accepted until these gaps are closed.
- Manual playtest and visual comparison remain pending.
- Reference fidelity is **not accepted**: only subtitle-derived clues are currently available; video-frame evidence and visual comparison are missing.

Do not mark the game fully accepted until a human can open the game and complete the loop. Do not mark autonomous AgentFactory generation as passed until the missing code-generation/execution stage is implemented and run.
