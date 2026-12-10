# Continuation checkpoint — 山海问道：青岚谷

Last updated: 2026-12-10

## Acceptance target

Reproduce the tutorial's observable game outcomes for the requested cultivation-game target. The implementation route may differ; the result must not. Do not copy the tutorial's source code, engine, framework or internal architecture.

Preserve source-specific tuned details. Do not generalize incomplete evidence, average parameter values, replace unknowns with defaults, or assume every object has the same collision policy.

## Active project

- Repository: https://github.com/liangyt123/agentfactory
- Game PR: https://github.com/liangyt123/agentfactory/pull/3
- Game branch: `feat/shanhai-wendao-first-playable`
- Base branch: `feat/knowledge-learning-dag`
- Learning PR: https://github.com/liangyt123/agentfactory/pull/2
- Game directory: `examples/shanhai-wendao/`

## Source evidence recovered

- Prior tutorial transcript artifacts: `output.srt` and `output.json`; the JSON includes word-level timestamps.
- The current source inventory had been dropping word-level timings. PR #2 now carries them into immutable source objects.
- The transcript contains collision/anchor tuning clues:
  - 1453.10s: collision point is discussed.
  - 1502.91s: anchor adjustment is discussed.
  - 1518.06s: the narrator checks whether the change works.
  - 1520.52s: ASR wording for a shape is ambiguous; do not reinterpret it without frames.
  - 1526.01s: a circular shape is mentioned.
  - 1531.11s: an object with no collision is mentioned.
- These are transcript-only clues. The transcript also mentions a seamless large map, eight-direction sprite sheets, cell-boundary constraints, map enlargement, separate battle poses, asset-specific shadows, monster/NPC assets and VFX cutout/outline handling. Original video frames, editor inspector screenshots, asset identity, exact anchor values, collider dimensions and before/after visual proof are still missing.
- See `tutorial-evidence.md` and `ACCEPTANCE.md`. The fidelity ledger is intentionally incomplete.

## Learning pipeline changes in PR #2

- Preserve transcript word-level timestamps rather than silently dropping them.
- Add exact, separately cited `preserved_details` for parameters, conditions, sequences, exceptions, assets, interactions and observed-result descriptions.
- Reject a tuning-sensitive source object being classified as irrelevant or extracted without an exact preserved detail.
- Keep differing values/scopes separate during reconciliation; do not normalize or average them.
- Carry transcript-only visual limitations into the Recipe gap ledger as `missing_visual_evidence`.
- PR #2 head `627b4b91f56c925b214eaed140f569f292735dfc` passed Go formatting, `go vet ./...`, `go test -race ./...` and StepHarbor consumer quality. It now protects additional map, sprite-sheet, shadow, pose, VFX and asset-specific tuning signals.

## Game QA status

- Old smoke test is historical only; it used teleport and is not accepted as gameplay evidence.
- New QA stages: spec contract, map reachability/collision geometry, real keyboard browser playthrough, save/state boundaries, desktop/mobile layout, source fidelity ledger and observable outcome comparison.
- Earlier real-input runs exposed two test harness defects (small-axis steering ignored near a collider boundary and enemy coordinates missing from the read-only observer); both were fixed. The current run passes. Do not treat this as visual reference parity.
- On game branch head `81af1a51db3e22103d189bef764924bf2374755d`, spec/asset, geometry, real-input browser playthrough, AgentFactory CI and StepHarbor consumer quality all passed. The browser test uses keyboard input; test hooks are read-only snapshots.
- Manual playtest and visual comparison are pending.
- PR #3 remains Draft and must not be merged until the actual game and evidence gaps are addressed.

## Important system boundary

AgentFactory's current production planner still reports `execution_status: not_executable`; it does not autonomously generate source code or execute the project. ChatGPT authored the current game implementation; no Doubao or Ollama provider was used. This is not proof of autonomous AgentFactory generation.

## Scene editor implementation

- Added `editor.html`, `editor.css`, and `editor.js`: local-first map painting, per-object collision inspector, synchronized object placement, draft recovery, JSON import/export, map resizing, and validation feedback.
- Added `editor-model.mjs` with map boundary, collider coverage, object/collider alignment and objective reachability checks.
- The game runtime reads the applied `shanhai-wendao.world/v1` local configuration; the browser integration test edits a tile and collider offset, reloads the game, and verifies both changes are live.
- This editor is an intentional design decision because the source editor video/frames are absent. Its controls are not claimed to match the tutorial UI; source-specific tuning values remain unverified.

## Next steps

1. Get the PR #2 learning changes through Go formatting, vet, race tests and StepHarbor consumer checks.
2. Inspect the actual tutorial frames around 24:10–25:40 and resolve the collision/anchor clues per object.
3. Inspect the actual tutorial frames and resolve the remaining map, sprite-sheet, battle-pose, shadow, asset-cleanup and per-object collision gaps.
4. Build a per-object fidelity ledger: collider shape, anchor/pivot, offset, dimensions, enabled/disabled state, asset identity, source locator, and test evidence. Keep unknown values unknown.
5. Compare the game's map, assets, UI, animations and interaction outcomes against the reference. Different implementation technology is allowed; different observable results are not.
6. Keep PR #3 Draft until every mandatory gate passes and a human confirms the build.

## 2026-12-10 continuation update

- Added `scene-assets.mjs`, a shared manifest-backed registry. The browser game and scene editor now load the same `sprite-sheet-manifest.json`; environment drawing uses per-asset anchor/scale metadata, and painter depth is derived from each manifest ground anchor rather than duplicated hardcoded offsets.
- The game boot waits for all manifest-declared environment images (including the opened chest state) to decode before exposing gameplay. The editor previews object art from the same registry.
- Updated browser test steering to use distance-bounded keyboard taps. The prior fixed 85 ms tap oscillated across a nearby target; the next browser run must prove this correction against actual keyboard input.
- Latest verified state before this update: manifest/schema, syntax, asset/collider generation and static map geometry gates passed; browser playthrough is running and has not yet passed on this head. Go CI and StepHarbor consumer checks are also being re-run.
- **Autonomous production is still not implemented.** `-produce` currently emits a structurally validated plan with `execution_status: not_executable`; it explicitly forbids code generation and execution. Do not describe the current game as autonomously generated. Remaining work is a bounded code-generation/apply/test/diagnose/repair runner with an auditable iteration ledger, isolated workspace, path allowlist, invocation budget, and final human acceptance gate.
