# Generation record — 山海问道：青岚谷

## Scope

First target only: produce one new playable cultivation game. No attempt is made here to generalize game generation across genres.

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

## Acceptance status

- Playwright Chromium smoke: **passed** on GitHub Actions run `48363875199` (commit `f7d0fb6cf75b4b0001fa751486a17f63e55f007b`). The run exercised startup, keyboard movement, NPC quest acceptance, all three herb pickups, fire talisman resource cost, sword combat, spirit-spring recovery, quest turn-in, and save/load.
- AgentFactory CI (`gofmt`, `go vet`, `go test -race ./...`): passed on the same head commit.
- StepHarbor consumer quality check: passed on the same head commit.
- Screenshot artifact: `shanhai-wendao-browser-smoke` attached to Actions run `48363875199`.
- Manual playtest and visual comparison remain pending.

Do not mark the game fully accepted until a human can open the game and complete the loop. Do not mark autonomous AgentFactory generation as passed until the missing code-generation/execution stage is implemented and run.
