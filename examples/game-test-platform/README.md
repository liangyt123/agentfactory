# Game test platform example

This example uses the pinned StepHarbor workflow DAG to run three independent game checks, then writes `report.json`, per-check logs, and screenshots into a new output directory. The first adapter targets `examples/shanhai-wendao`. The workflow uses process-local memory and one worker. It does not resume runs after process exit.

From the repository root, install the game's dependencies and Chromium, then run:

```sh
cd examples/shanhai-wendao
npm install --no-audit --no-fund
npx playwright install chromium
cd ../..
go run ./examples/game-test-platform -output /tmp/game-test-run
```

Choose a new output path for each run. If using an existing compatible Chromium, set `PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH` to its executable. `-game` selects the game directory, which must contain the same test adapter and test files. Each check has a bounded execution time. The command returns nonzero when a check fails, has no result, or visual review is pending; inspect both logs and the JSON report. `visual-review.md` provides criteria for a human or vision-capable agent to examine the images.

The model check runs selected existing Node tests. The interface adapter opens desktop and mobile title, character, spirit-root and initial HUD screens. It checks viewport overflow and browser exceptions and captures screenshots. Screenshots require visual review, including clipping, overlap, missing art and visual quality. A successful automated result does not establish that the screenshots are visually correct. The example has no approved visual baselines, image-difference assertions, inventory screenshots, independent visual model, distributed workers or durable recovery.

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

The example also runs the game's existing real-input menu and combat flow, capturing the encounter plus spell frames at approximately 100, 220 and 400 milliseconds after key input. These frames support review of artwork, pose and effects, but cannot establish smoothness or precise timing. The existing keyboard flow remains the source of the combat check. Mobile combat and full animation video remain outside this example.

For a new run, start the MCP server with `-previous-review /path/to/visual-review.json`. `list_screens` marks `reused: true` only when a previous explicitly passed screenshot has an identical SHA-256 under the same review policy. Submit fresh assessments for all other screens; `submit_review` includes reused assessments automatically and records their previous reviewer. Failed, uncertain, missing, changed, and older-policy screenshots require a new review. Related prior product findings are retained only when all their evidence was reused. Identical images are a conservative exact-match criterion and can cause unnecessary re-review when an animation or rendering changes between captures. This is evidence reuse, not a persistent issue tracker or proof that a defect has been fixed.


## CI evidence capture

The game quality workflow runs this example after the existing game gates. It uses `-capture-only` so the capture job succeeds only when its automated checks pass. The JSON report still says `overall: incomplete` and `visual_review: pending`. The uploaded artifact must be reviewed through the MCP workflow before visual quality can be assessed. The CI job does not automatically call a vision agent or mark visual review as passed.
