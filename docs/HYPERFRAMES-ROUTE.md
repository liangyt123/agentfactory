# HyperFrames mechanism competition (experimental)

HyperFrames 0.10.30 is an optional renderer candidate in the existing StepHarbor `director-route-probe` and `director-route-evolve` graphs. It is NOT a generated-video model. It consumes a bounded typed scene and local assets, not arbitrary model-supplied JavaScript. The compiler emits editable HTML/CSS with a paused GSAP timeline and a source-bound presenter inset and captions. It validates the exact CLI version, lint and real browser check before rendering, and the existing independent verifier checks frame count, resolution and common decoded audio. Do not promote a task-local prototype as a general skill.

The pinned upstream source contract is commit `8ac3e97f61a3f24361cc264637dff0dc8ffb8eec` (v0.10.30). The CI source artifact contains the selected upstream `skills`, `docs`, and CLI source, the npm runtime with its lockfile, Node 22.19.0 and GSAP 3.14.2. Validate all split hashes and the joined archive hash before extraction. Browser is a separately trusted, operator-installed supported Chrome/Chromium. Do not disable administrative browser policy to render. The four executable/asset bindings are hash checked; the installed dependency tree and browser installation are trusted and must be kept immutable by the operator. This is not an OS-level sandbox.

The source-bound probe JSON optionally adds:

```json
{
  "hyperframes": {
    "node": {"path":"/absolute/node", "sha256":"<sha256>"},
    "entry": {"path":"/absolute/node_modules/hyperframes/bin/hyperframes.mjs", "sha256":"<sha256>"},
    "gsap": {"path":"/absolute/node_modules/gsap/dist/gsap.min.js", "sha256":"<sha256>"},
    "browser": {"path":"/absolute/chrome", "sha256":"<sha256>"}
  }
}
```

Use real hashes and authorized paths in the existing `probe` section of a `director-route-evolve` spec, or at the root of a `director-route-probe` spec. Omitting the optional field preserves existing behavior. The new candidate is enabled only when the mechanism study admits the layered-composite route; it does not yet autonomously invent arbitrary HyperFrames scenes or take over full production. Run on a host permitting local browser capture:

```sh
agentfactory director-route-evolve -spec /private/route-spec.json \
  -output /private/hf-experiment -provider /absolute/tools/video \
  -python /absolute/python3 -parallel 2 -rounds 2 -minutes 10
```

Do not run usage telemetry, cloud render, auth, paid `reverse start` or style-template pulls implicitly. The upstream `reverse-any-video` and `style-sampling` Pro workflows are separate from the open local renderer. Apply the public observation methodology to authorized material; do not extract or reuse a creator's identity, logo or footage in a new production. Retain actual decoded evidence and distinguish provider observations from verification. The real local template analysis can use the public `measure probe`, `cuts`, `events --map`, and `look` commands, with local authorized files. Local measurements do not prove an original editing toolchain.

A blocked browser check is a failed experiment, not success or permission to skip the gate. No final video was produced by the private-media HyperFrames route in the current policy-restricted environment. CI synthetic smoke is separate from real-media acceptance; never upload the private source to get a smoke pass.

## Agent-authored scene programs (stage 24)

Opt in with `"author_hyperframes": true` in the existing `director-route-evolve` spec. The REA study must admit the HyperFrames route, and the retrieved experience must include cue timing and motion regression. The external author is issued a private, source-bound request with reference, baseline and presenter frames, source cue draft, retrieved knowledge and (for later rounds) prior experimental results and artistic feedback. Respond to `author-01/request.json` using the existing `agentfactory.external-decision-response/v1` envelope and exact request SHA-256. Responses provide one or two `proposals` with a hypothesis and typed scene `program` (the request contains the exact schema and bounds). The compiler, not the agent, emits HTML/CSS/GSAP. It admits only local upper/lower illustrative crops, constrained geometry/timing, trusted image/card/label/arrow primitives and animations; title, original captions and presenter timing remain controlled by the source contract. Text semantics still require independent review. There is no arbitrary JavaScript, new plugin installation or autonomous asset acquisition.

The normal route loop compares authored programs to the baseline, requires real browser checks and rendering, and passes measured outcomes and external artistic feedback into later author requests. Candidate program hashes prevent exact repeats within a run. Missing responses remain pending; completed decisions and render receipts are reused. A different composition is not evidence of a new mechanism being verified. The existing route loop does not itself admit skills or replace the full video.

For local preflight only (no browser, no MP4, no quality approval):

```sh
agentfactory director-route-evolve -spec /private/route-spec.json \
  -output /private/hf-author-check -provider /absolute/tools/video \
  -python /absolute/python3 -rounds 2 -parallel 2 -minutes 5 \
  -author-compile-only -review-wait 0s
```

When the author response is available, repeat with `-resume` and the same spec, output, provider and mode. It compiles the two proposed editable projects and runs actual pinned HyperFrames lint, records program and project-file digests, and returns `compiled_not_rendered`. Keep the same provider bytes on resume. To run real competition use a new output directory without `-author-compile-only`; the same source-bound first author response may be reused only if the request bytes match. No fallback renderer may masquerade as HyperFrames. The browser policy restriction remains a blocker on the current host; never disable it. An authorized browser-capable local host can run the actual competition. The visual project itself uses a silent presenter crop; the production route remuxes the corresponding original audio slice after the provider's successful video render.

## Native subcompositions (stage 25)

Agent-authored programs now compile into a root composition, individual editable visual-layer compositions, a heading composition, one caption-track composition and the original presenter inset. Child timelines are independently registered. All project files, including every generated child composition, are included in the existing compile receipt; old compile directories must not be reused across this compiler change. Recompile in a new output directory and use source-bound responses only when the request bytes match. The public CI fixture contains the exact files emitted from a synthetic typed scene by this compiler; it validates the native subcomposition render contract, not private media or artistic acceptance. The separate private preview kit is a local inspection convenience, not a replacement for the registered StepHarbor production workflow or a skill promotion receipt.

## Authorized local render handoff (stage 26)

Use the same `director-route-evolve` command and add `-external-hf-render` (requires `author_hyperframes`, not `-author-compile-only`). The controller generates the first author request as usual, compiles candidates with the original pinned runtime, and creates an immutable `render-request.json` per candidate inside `round-XX`. It returns `authorized_hf_render_pending` without reporting a render or approval. `-resume` with the same bindings and mode continues after the authorized worker supplies its response. Do not move private media to public CI or evade browser policy; the worker is for a separately authorized normal host. If that host is available, direct native render on that host is also valid.

Copy only the requested candidate directories and worker to the authorized local host. On the worker, use locally installed Node, HyperFrames 0.10.30 and an allowed Chrome/Chromium, with FFmpeg/FFprobe on PATH. The exact project file hashes must match. No font is redistributed in an exported job kit: use the exact installed source font via `--font` (or regenerate projects with the desired font before issuing a new request). Example, within the exported kit on Linux/WSL:

```sh
python3 director_hf_render_worker.py --round compute/round-01 \
  --node "$(command -v node)" \
  --entry /absolute/node_modules/hyperframes/bin/hyperframes.mjs \
  --browser /absolute/authorized/chrome \
  --font /usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc
```

The worker rechecks project files, upstream lint and actual browser check, renders the visual track, and publishes `external-visual.mp4`, `external-lint.json`, `external-check.json` and `render-response.json` (response written last). Copy just those four files back to their original candidate directory. Then use the original controller invocation with `-resume`. The controller checks receipt/log/project digests, pins the response, verifies untrimmed frame count/resolution/rate, muxes the corresponding original source speech itself, then runs the ordinary StepHarbor independent decoder and requests artistic review. The normal author-feedback loop can issue additional render jobs in subsequent rounds. On partial failure, no successful response is written; inspect the error and retry only on an authorized host. A stale worker lock after a crash requires operator confirmation that the old process has stopped before removal.

The worker is an explicit trusted-operator handoff, not remote attestation, an arbitrary-code sandbox, a new scheduler, or automatic remote dispatch. Hashes prove byte consistency, not authorship or that the asserted rendering operation actually occurred on an untrusted host. The controller must not approve reusable skills or the final production on the basis of this receipt. Missing responses remain pending. Original source audio and full source/reference media stay on the controller. A font or provider change requires a new bound run. Public CI replay is only import/decoder/quality-request evidence, not a new private render. No external browser or paid API is required for the compile stage, and no private upload is performed by the worker.
