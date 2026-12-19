# Selected-template aesthetic comparison

A render, a storyboard, a test pass, and a releasable MP4 are different things. Production checks the delivered MP4 after its final audio mix. Only a full continuous 1× phone playback, role-matched comparison with that run's selected template, and two bound verdicts can open the CLI/Studio release gate. Reports are machine evidence, not a guarantee that every viewer will like the cut.

Studio enrolls the private reference during its template learning job and selects that owner's private witness library automatically on generation. The equivalent standalone CLI setup is a one-time template enrollment, never a customer approval step:

1. With the original kept outside public repositories, run `agentfactory template-review-enroll -db production.sqlite -pin <frozen manifest SHA> -rule name@version -source /private/reference.mp4 -library /private/review-witnesses`. The source hash must match the selected rule. The command stores limited actual MP4 clips, source clock, hashes and selector under the private library. Optional `-windows 0:450,450:900,...` uses disjoint reference *frames*, never candidate times. Sparse sampling does not certify missing roles.
2. Mount that library read-only for the private comparator and configure `AF_PRIVATE_TEMPLATE_REVIEW_LIBRARY` in the production process (not a field in a user project). The generator reads the frozen rule; only the editorial comparison operation opens these source witnesses. Protect the directory and the local process workspace; do not publish them in CI, Studio, Git or HTTP.
3. The existing **automatic** stdio MCP review worker must explicitly be trusted and local (`PrivateTemplateReview: true`, `SupportsVideo: true`, absolute command, no ACP/text fallback). Run it in a separate Linux network namespace with only loopback and no host proxies, outbound gateways, host IPC or inherited external sockets. A wrapper that forwards inference to a third party is not an authorized private reviewer. The preflight checks local interfaces and namespace separation; it cannot attest what an arbitrary executable does. No worker/model is bundled by this change.
4. The reviewer sees candidate clip(s) continuously plus distinctly labeled reference witnesses. Every beat must identify a comparable role and an observed frame in the right reference clip. Every required dimension (focal composition/space, type hierarchy and readable dwell, color/light/depth, material integration, motion/timing, narrative handoffs) needs a separately traceable reference/candidate observation. Different subjects are expected. Intentional improvement requires preservation of the visual language and an audience rationale; no global similarity score. Missing reference coverage, missing playback capability or uncertain result is not a consumer deliverable.

No manual final review, reference upload each job, or re-ASR is required. Unknown style dimensions in the frozen profile are not measurements; eligible reference clips can supply real evidence for those dimensions, unlike a guessed font or copy of the product's own render.

## Experimental local Qwen route

The official [Qwen3-VL-2B-Instruct](https://huggingface.co/Qwen/Qwen3-VL-2B-Instruct/tree/89644892e4d85e24eaac8bacfd4f463576704203) checkpoint is Apache-2.0. Revision `89644892e4d85e24eaac8bacfd4f463576704203`, official 4,255,140,312-byte model.safetensors with SHA-256 `7de1838c87a5349b016c26a1c3f7d2bc400a3d485f95ef39a7059ffd734977a0` only; no weights are shipped by CI. Provision CPU PyTorch and Transformers 4.57.x separately. Set `AF_LOCAL_AESTHETIC_PYTHON` and `AF_LOCAL_AESTHETIC_MODEL` to absolute paths, enter the same isolated offline namespace as above, and leave the usual autonomous planning provider configured. The reviewer does not replace it.

Define a private YAML trial manifest **before** model inference with cases for composition, typography/readability, and movement. Each case has `dimension`, `reference`, `preferred`, and `rejected`. Each clip has an absolute `path`, zero-based `start_frame` and `end_exclusive` on a 30-fps clock, 16–120 frames. Reference must be the exact frozen source bytes. The two candidates should be different content from the reference and each other, realistic competing edits, with a predetermined answer and no visible answer labels. Never meet independence by recoding or cropping a copy of the reference. The trial asks twice with A/B reversed, independently of the preferred answer. A single blind pair is good for diagnosis only; production requires the three dimensions to pass.

```sh
agentfactory video-aesthetic-trial -db /private/release.sqlite -pin <release-sha> -rule <selector> -suite /private/trial.yaml -suite-sha256 <predeclared-yaml-sha> -out /private/trial-result.json
```

Save the actual positive qualification result and separately pin it using `AF_LOCAL_AESTHETIC_QUALIFICATION` and `AF_LOCAL_AESTHETIC_QUALIFICATION_SHA256`. A missing result, invalid observation, or dependency failure cannot unlock final. No human approval is used in a customer's normal job. Requalify a new model/worker/template version pre-production.

The FFmpeg host measures the continuous 30 fps phone raster and 48 kHz decoded audio clock on the exact mixed MP4 and every selected reference clip. The independently pinned local model receives ordered 360 × 640 **sampled pixels**, not audio. Each compared beat is cited in candidate and reference frames; construction shifts samples at holdout and calls out scope separately from a continuous multimodal verdict. The model does not hear audio, infer words or certify what happens between samples. If an edit or dimension cannot be established, no film is released. The recognized output is a bounded engineering verdict, not a replacement for human taste research.

## Private candidates without an aesthetic qualification

Choose the same production inputs, add `-private-candidate`, run inside the verified private Linux namespace. This keeps the source-caption, clean roughcut, primary-source/licensed material, reading and director locks. It runs the same registered HyperFrames and optional approved BGM capabilities, but does not run the consumer release cycle. The only exported private media name is `candidate-not-for-delivery.mp4`; Studio neither exposes it nor accepts its record for release. Do not publish files found inside working directories.

If resuming from a previously verified roughcut, pass the same original source, CAS, immutable template pin, `-resume-from <prior-run>`, and exact script/evidence options. Use an autonomous local stdio decision provider if the source, project or a scene still needs a decision. Users can instead supply an existing pinned SQLite YAML project and exact independent coverage inventory with the verified roughcut. Fully deterministic existing slots are allowed; any remaining decision fails by purpose instead of opening a manual inbox. An arbitrary roughcut/video, legacy unbound caption file, or partial storyboard cannot stand in for that project.

```sh
agentfactory video-produce -execute -cuts autonomous -private-candidate -private-candidate-plan-only \
  -source <exact-original-from-the-roughcut-receipt> -resume-from <verified-prior> \
  -model-dir <asr-model> -python <asr-python> -template-rule-db <frozen-sqlite> \
  -template-rule <selector> -frozen-template-sha256 <pin> \
  -project <existing-project-version> -project-sha256 <body-pin> -project-db <target-sqlite> \
  -coverage-inventory <exact-ref> -artifacts <private-cas> -output <new-planning-dir> \
  -hf-executable <absolute-node> -hf-entry <absolute-hyperframes-entry>
```

For a new authored project, instead use `-decision-mcp <authorized offline automatic bridge>` and the existing project author flags. Omit `-private-candidate-plan-only` to render immediately. Preserve the planning directory with its complete approved ISO/CAS/media ancestry, authoritative SQLite files and the reported `checkpoint_sha256` in an authorized private persistent location to survive executor recovery. Never put private inputs on public CI.

```sh
agentfactory video-private-candidate-resume -prior <planning-dir> \
  -checkpoint-sha256 <plan-pin> -template-rule-db <frozen-sqlite> -project-db <target-sqlite> \
  -artifacts <private-cas> -output <new-render-dir> \
  -hf-executable <absolute-node> -hf-entry <absolute-hyperframes-entry>
```

The resume command checks the selected template, original caption review, roughcut audio receipt, registered YAML (when used), exact material and scene locks; it does not rerun ASR or solicit a decision. Keep approval flags for any recorded BGM. If a render already completed, pass its original `-render-run` and `-render-checkpoint-sha256` to recover those exact verified bytes without re-encoding. Optional private comparison uses the exact plan pin and emitted `private_render_checkpoint_sha256`, the selected template's private enrolled witnesses, and the isolated local Qwen worker:

```sh
agentfactory video-private-candidate-review -prior <planning-dir> -checkpoint-sha256 <plan-pin> \
  -candidate-run <render-dir> -render-checkpoint-sha256 <render-pin> \
  -template-rule-db <frozen-sqlite> -project-db <target-sqlite> \
  -artifacts <private-cas> -out <new-private-review.json>
```

This yields a distinct **diagnostic-only** schema even if the model reports a match. It is not an aesthetic qualification or a release receipt; no command promotes it. The final-delivery graph retains its earlier qualification and independent evaluation gates.


### Private source-bound local direction

`video-produce -private-candidate -private-local-director` takes an already
accepted original-word roughcut, an independently pinned film-coverage YAML
reference, the exact licensed source/diagram reveals and any carry approval.
Use `-reuse-roughcut-attempt` and `-reuse-roughcut-root` together (or the
same verified private resume); provide the identical original caption script
whenever its receipt requires it. No recognition model or decision endpoint
is used. Flags `-author-project`, `-author-evidence-rule` and a separate
`-project-db` produce a new immutable YAML row rather than importing a
previous completed edit. With the existing asset and HyperFrames flags,
`-private-candidate-plan-only` stops after validating the exact storyboard.
Insufficient stable hold reports its specific cue and frame budget; an
independently approved maximum hold may end early, but never extends past a
locked topic. No required slot, subtitle, or documentary qualification can
be exchanged for a presenter-only fallback. The old release route does not
accept locally authored private project rows as formal inputs.


### Revision with native phone ledgers

Add `-author-source-tables` to the verified `-private-local-director`
invocation for a new, separate private authored project. The selection shows
the exact native value, unit/metric, scope, qualification, and attribution
without the original report bitmap. A neutral lead has no future values.
Photo and illustrated comparisons retain their same-scene shutter/anchor
contract while framing real material in the selected visual language. This
requires a new plan pin and does not release or accept a prior candidate.
