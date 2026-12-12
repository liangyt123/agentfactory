# Game test platform example

This example uses the pinned StepHarbor workflow DAG to run three scoped game checks, followed by dependent experience and player-journey assessment nodes; it writes `report.json`, per-check logs, and screenshots into a new output directory. The first adapter targets `examples/shanhai-wendao`. The workflow uses process-local memory and one worker. It does not resume runs after process exit.

From the repository root, install the game's dependencies and Chromium, then run:

```sh
cd examples/shanhai-wendao
npm install --no-audit --no-fund --no-package-lock
npx playwright install chromium
cd ../..
go run ./examples/game-test-platform -prepare -output /tmp/game-test-run
```

The initial command prepares code review and does not yet execute the game checks. Complete the MCP review and resume the run as described below. Choose a new output path for each run. If using an existing compatible Chromium, set `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH` to its executable. `-game` selects the game directory, which must contain the same test adapter and test files. Each check has a bounded execution time. The execution command returns nonzero when a check fails, has no result, or visual review is pending; inspect both logs and the JSON report. `visual-review.md` provides criteria for a human or vision-capable agent to examine the images.

The model check runs only the main-flow state, quest, story, combat and world Node tests. The interface adapter opens desktop and mobile title, character, spirit-root and initial HUD screens. It checks viewport overflow and browser exceptions and captures screenshots. For compact mobile portrait and landscape sizes it also estimates the union of visible HUD rectangles as a share of the viewport, checks that touch controls remain in bounds, and exercises the map/quest panel and journal. The sampled results are saved in `viewport-coverage.json` and exposed through MCP `get_viewport_coverage`, while all three viewport screenshots are available for visual review. This coarse geometric budget is a regression check, not a judgment of map composition or actual device usability. Screenshots require visual review, including clipping, overlap, missing art and visual quality. A successful automated result does not establish that the screenshots are visually correct. The example has no approved visual baselines, image-difference assertions, inventory screenshots, independent visual model, distributed workers or durable recovery.

A vision-capable agent can inspect the generated images in the current session and attach its review to the same run:

```sh
go run ./examples/game-test-platform -output /tmp/game-test-run -review /path/to/review.json
```

The JSON object contains `reviewer` and `screens`. Each screen entry contains the exact screenshot filename, its lowercase SHA-256 digest, `verdict` (`pass`, `fail`, or `uncertain`), and a nonempty `observation`. All listed screenshots must appear once. The command verifies the images against the digests and updates `report.json` and `visual-review.json`. Failed or uncertain visual judgments cause a nonzero exit. The review is an agent's assessment of the captured images, and the command does not independently verify the review's authorship or content. Each new run requires a fresh review.

## MCP visual review

After a run has produced its report and screenshots, start a stdio MCP server bound to that run:

```sh
go run ./examples/game-test-platform -mcp -output /tmp/game-test-run
```

Configure the MCP client to launch this command from the repository root. `list_screens` returns the filenames, SHA-256 digests and visual review instructions. `get_screen` returns one PNG as MCP image content and its digest. A vision-capable agent can inspect all listed images, then call `submit_review` with `reviewer` and a `screens` array using the review fields described above. A successful submission can return `overall: failed` when the review identifies defects. The server checks each digest against the current PNG before saving the review and updating the report. The MCP server has access to this local run directory, so use it with a trusted local client.

A client must connect the server before its tools can be discovered. Starting the server does not automatically add it to an already-running agent session or guarantee that the agent will perform a review.

Reviewers can include `product_findings` in the visual review. Each finding includes `dimension`, `observation`, `evidence` (one or more reviewed screenshot filenames), `player_impact`, `recommendation`, and `uncertainty`. Suggestions are advisory and are preserved with the visual review. The reviewer should describe what is actually visible and identify conclusions that need gameplay or user evidence; the eight starting screenshots alone do not establish the full map's density or gameplay depth. Existing reviews without product findings remain supported.


## Combat and incremental review

The example also runs the game's existing real-input menu and combat flow, capturing the encounter plus spell frames at approximately 100, 220 and 400 milliseconds after key input. These frames support review of artwork, pose and effects, but cannot establish smoothness or precise timing. The combat check also captures a mobile encounter and an attack frame after pressing the on-screen battle button; it checks that action buttons remain within the viewport and the attack deals damage. Two additional movement frames in the connected region are captured while holding a direction; they support pose review but do not prove continuous smoothness. Full animation video and touch-device hardware remain outside this example.

For a new run, start the MCP server with `-previous-review /path/to/visual-review.json`. `list_screens` marks `reused: true` only when a previous explicitly passed screenshot has an identical SHA-256 under the same review policy. Submit fresh assessments for all other screens; `submit_review` includes reused assessments automatically and records their previous reviewer. Failed, uncertain, missing, changed, and older-policy screenshots require a new review. Related prior product findings are retained only when all their evidence was reused. Identical images are a conservative exact-match criterion and can cause unnecessary re-review when an animation or rendering changes between captures. This is evidence reuse, not a persistent issue tracker or proof that a defect has been fixed.


## CI evidence capture

On the game branch, the game quality workflow runs the scoped scripted preflight and then this main-flow example. It uses `-capture-only` so the capture job succeeds only when its automated checks pass. The JSON report records `visual_review: pending` and `code_review: pending`; `overall` remains incomplete or failed until the required assessments are complete, and currently fails on known gameplay gaps. The uploaded artifact must be reviewed through the MCP workflow before visual quality can be assessed. The CI job does not automatically call a vision agent or mark visual review as passed.


## Code review before execution

For a committed revision, prepare the review first from the repository root:

```sh
go run ./examples/game-test-platform -prepare -code-base HEAD^ -output /tmp/game-review-run
go run ./examples/game-test-platform -mcp -output /tmp/game-review-run
```

The MCP client calls `get_code_diff` to read the captured commit diff, exact base and head and SHA-256. The reviewer inspects the changes and relevant surrounding code, tests, failure handling and affected user flows. The client calls `submit_code_review` with `reviewer`, `diff_sha256`, `verdict` (`pass`, `fail`, `uncertain`), `summary` and `findings`. Each finding has `file`, `line`, `severity` (`high`, `medium`, or `low`), `problem`, `evidence` and `impact`. Evidence must be the exact source line (ignoring surrounding whitespace) at that line number in the captured target commit. Set `side` to `base` to cite a line from the base commit, for example when reviewing deleted code; `target` is the default. The file must be within the selected scope, and the corresponding Git commit and source object must be available locally. A failed review requires at least one finding. Evidence validation verifies the citation, not whether the reported problem is real. After a passing review, run:

```sh
go run ./examples/game-test-platform -resume -output /tmp/game-review-run
```

Resume requires the same HEAD, no tracked changes and a passing review. It then runs the StepHarbor checks and leaves the visual review pending. The snapshot covers committed differences within `shanhai-main-flow-v1` only, as listed in `mainFlowPaths` in `code_review.go`; `dirty_tracked` identifies a checkout with tracked modifications, and `untracked_sources` records untracked files in the selected main-flow paths. Generated `node_modules` and `artifacts` directories are excluded. Uncommitted changes or untracked sources require a new committed revision before resuming. Diff size is limited to 4 MiB and code review requires a real reviewer. No model is invoked automatically. A passing code review is an assessment, and absence of findings cannot establish the absence of bugs.

The overall result passes only when all four scripted checks, the gameplay experience assessment, and the player-journey review pass, code review is passing or not required, visual review is passing, and the captured source is clean. Missing checks, uncertain reviews, or incomplete evidence leave it incomplete; a failed check or review fails it. Older reports are revalidated before a code review can make them pass.

The existing GitHub Actions capture job uses `-capture-only` and does not wait for an agent. It records both reviews as pending while exercising the automated tests. It is therefore an evidence capture stage and does not enforce the code-review-before-test sequence. To use that sequence, prepare, review, then resume as shown above.

## Scripted checks and review cost

`-prepare` runs Go formatting and `go vet` only for the test platform package, and syntax checks only for the tracked main-flow game files and their test adapter. A failure stops before browser tests and saves `static.log`. When the committed diff is empty and tracked files are clean, the code review status becomes `not_required` for that empty change; this does not assess the whole codebase. Otherwise the captured diff requires an agent or human review. The browser and model-rule checks are scripts and never invoke a model. Screenshot review reuses explicitly passed, byte-identical evidence under the same review policy.

In GitHub Actions, the first game job performs these scripted checks and uploads the code diff with `code_review: pending`. The main-flow automated checks start after that scripted job passes. CI does not yet connect an agent to review that diff, so the agent review is not currently a blocking CI gate. The local prepare/review/resume path enforces the agent or human code review before the game checks.


## Scope

The default scope is `shanhai-main-flow-v1`: game startup, player movement, quest/story, combat and their direct dependencies and test-platform adapter. It does not run the editor, asset processing, other game modules, or repository-wide Go tests. Static checks, the code diff and model tests use that scope. Tests for other modules should be run only when that module is selected. On this game branch, repository-wide Go and StepHarbor consumer workflows are skipped to avoid implicit full runs. The game workflow runs broader existing gates only when manually dispatched with `scope=full`; other branches retain their existing workflows.

## Main-flow gameplay assessment

The browser playthrough now talks to the first quest giver, follows the existing route to a resident and an encounter, waits without attacking, and tries movement during combat. It writes `experience.json` and before/after screenshots. The evidence includes default-map terrain counts, idle health changes and the visible combat hero position. `get_gameplay_assessment` exposes the report through MCP. The map-connection finding uses the browser adapter’s actual transition evidence; a successful visit remains uncertain until product review judges whether the area is meaningful. Terrain counts are factual inventory, not a measure of player interest.

The experience gate deliberately reports confirmed product gaps as failed and unresolved judgments as incomplete. Once the evidence adapter produces all required journey evidence and no scripted finding remains failed, a human or vision-capable reviewer can resolve uncertain experience judgments with an evidence-bound journey review. The current adapter does not yet produce the reward or continuation screenshot and accompanying JSON evidence files, so the current main flow cannot pass that review. Those files must be captured by future real-input adapters; manually supplying a screenshot alone cannot establish that a transition or reward occurred. `-capture-only` fails when the experience gate fails or is incomplete; it does not turn missing gameplay evidence into a CI pass. No full playthrough, second-map traversal, complete chapter, gameplay depth, animation smoothness or real-device outcome is claimed by the present probe.

## Player journey assessment and review

The StepHarbor DAG runs `experience` after `combat`, then `journey` after `interface`, `combat` and `experience`. The journey node writes `journey.json` for onboarding, first quest, exploration and map transition, combat, reward, and continuation. Each stage lists fixed required evidence and a status: `needs_review`, `incomplete`, or `failed`. Missing files and failed checks cannot be promoted to passing by an assessment. This is a main-flow contract, not coverage of the editor or whole game.

In the run-bound MCP server, `get_journey` returns the journey and its SHA-256, and `get_journey_evidence` takes `screenshot` as a listed filename and returns the hash-bound PNG or text. `submit_journey_review` accepts `reviewer`, `journey_sha256`, and `stages`: each stage has `id`, `verdict` (`pass`, `fail`, `uncertain`), `observation`, `player_impact`, `recommendation`, and `evidence` entries with `file` and `sha256`. Submit only reviewed stages; missing stages stay uncertain. Passing needs every listed required file, an unchanged hash and a `needs_review` scripted state. Failed verdicts require evidence, and scripted failures cannot be overridden. Review identifies observations and recommendations; a human or connected agent must actually make the judgment.

A submission reuses prior passes from the same run when the complete journey hash is unchanged. To reuse a previous run, start MCP with `-previous-journey-review /path/to/journey-review.json`; reuse requires an identical complete journey hash and revalidated evidence. Failed, uncertain, changed or missing evidence is not reused. This strict whole-journey match can trigger extra review; it is not a persistent issue tracker. Captured visual reviews retain their separate screenshot-level reuse. `-capture-only` reports failed or incomplete journey assessments as nonzero while still writing artifacts. CI does not automatically invoke or authenticate a reviewer.
