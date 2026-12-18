# Template-conditioned production: executable P0 candidate

One entry point, experimental quality mode:

    agentfactory video-produce -source /private/original.mp4 -template /private/reference.mp4 -output /private/run -model-dir /private/asr -python /absolute/python -hf-executable /absolute/node -hf-entry /absolute/hyperframes.mjs -layout explain-semantic -cuts autonomous -max-retake-repairs 3 -max-scene-repairs 3 -execute

The default `-decision-provider external` uses the host agent (for example ChatGPT), not a local model or API key. See [EXTERNAL-DECISIONS.md](EXTERNAL-DECISIONS.md). Explicit `-decision-provider local` is optional. No private-media upload is implicit.

Local ASR defaults to CPU `int8`. Set `AF_ASR_DEVICE=cuda` to use a locally
available CUDA device; the default CUDA compute type is `float16`. An explicit
`AF_ASR_COMPUTE_TYPE` can select a supported CTranslate2 type. Both full-file
and focused-window recognition use the same setting and pinned local model.

The original source and independent template are bound by hashes. The template
uses original HyperFrames cut measurements (including detected flashes) and
an independent full-duration decoded luminance-change screen. These are
limited observations supplemented by external-agent research over actual
reference JPEG triplets; the findings are bound to the reference hash. Sustained shot cadence shapes caption-aligned slots; the model
authors declarative task-local scene programs. Each scene can combine a
reframed continuous presenter, text excerpts, and independent animated
geometry. New combinations need not exist as catalog skills. No model code
executes; the trusted compiler produces GSAP/HyperFrames HTML and stages the
pinned provider's local GSAP. Before planning, the external host reviews the actual speech audio and original
ASR cues. Corrections preserve cue timing and numeric tokens; uncertain
corrections block production. The original ASR remains immutable, and
rendering replays the caption, asset and scene evidence in order.

For fixed-rule director production, the measured reference rhythm and the
candidate's source-bound rhythm observations are required evidence, and the
reference-band comparison is reported as a diagnostic. The number alone
neither rejects the candidate nor approves it. Composition, legibility,
editorial motion/continuity, required visual pixels, and independently checked
speech still decide delivery; inadequate review evidence blocks it.

The existing StepHarbor productioncycle drives actual roughcut re-ASR and
repairs, then a second scene screening/repair cycle. Decode-based and per-scene editorial still review failures
identify scene intervals; the model can revise affected scene data but the
host preserves all other scenes. The base source, captions, assets and
template evidence cannot be revised by a scene repair. An immutable candidate
is rendered and rechecked; the generic regression and budget rules apply.
The second cycle currently re-renders the complete candidate, not just the
changed scenes. The final separate ASR/retake checks remain mandatory.

No template-quality final.mp4 is published by this experimental route yet.
Sampled semantic/visual review is wired into both development and alternate
sample holdout checks, but comprehensive motion/audio/quality acceptance
and real end-to-end validation are not established. Existing scoped
non-template production remains unchanged. Rhythm and pixel observations
are not aesthetic certification. A same-input render identity check is not
a held-out-source skill test. No new skill is promoted from this run.

Remaining P0: deeper reference object/transition and motion research via REA,
actual host audio-review capability validation, richer asset layers and sound,
reusable skill discovery
and candidate import through the original Resource2Skill registry, persistent
whole-job resume and selective segment rendering, real private media
acceptance. Resource2Skill is discovery and evidence, not a replacement
scheduler. Keep promotion separate from current-video acceptance.

## Historical mechanism migration

SceneProgram supports independent object lifetimes/depth, multi-pose 3D
transforms, generic schematic plates and documents, local staged asset
references, a muted same-source blurred backdrop and brief flash wipes.
The existing ASR/speech and fixed asset checks remain mandatory. The
compiler is not a proof of template fidelity. No private media or previous
one-off timing is embedded. The shared historical experience manifest
contains observations and negative constraints; none are promoted skills.
All scene planning requests include that manifest. If a trusted pinned
Resource2Skill checkout and private wiki are configured via
-resource2skill-checkout and -resource2skill-wiki (or corresponding
AF_RESOURCE2SKILL_CHECKOUT and AF_RESOURCE2SKILL_WIKI), the actual original
WikiRegistry and BM25 retrieve reference entries in the production path.
The binary embeds its trusted bridge; no wiki-supplied executable code runs.
The reference artifact binds the discovery receipt and scene evidence records
mechanism use derived from the compiled program. Without a configured
checkout, only embedded reference hints are used; no claim of Resource2Skill
retrieval is made. Neither path promotes skills from same-input renders.
Continuous audio/visual verification, source-bound new asset production,
selective rendering, and automatic cross-source admission remain unresolved.

Review sends bounded reference and per-scene evidence through the external host. When the configured bridge supports video, it may inspect continuous A/V clips. Otherwise, template motion and scene review use source-bound ordered JPEG contact sheets plus synchronized WAV clips, never MP4 attachments. This fallback does not establish behavior between sampled frames; the reviewer must mark unsupported motion or continuity claims uncertain. Motion, sound and continuity must pass along with composition, relevance, legibility and style. Missing audio review or insufficient visual evidence blocks acceptance. The publication gate consumes both independent review receipts and the matching actual render; it never accepts merely because a renderer completed. This is not a held-out-source skill test. The scene program cannot yet repair sound defects, so they block the cycle explicitly. No native provider segment-resume claim is made for changed scene plans.

Development-cycle failures are now indexed by exact reference video hash in the same private artifact root, automatically recalled by subsequent template production runs. Only bounded failure-case IDs, actual plan mechanism categories and failed editorial dimensions enter prompts; no prior speech, stills or held-out labels are reused for optimization. This is a negative-experience hint, not a claim of causality or skill admission. Reusing the same artifact store enables recall.


## Reuse a reviewed reference study

Use `-template-reviewer-revision` only when the authorized reviewer/model
revision is stable and known. Reusing the same reference content and private
artifact store can skip reference measurement and visual/motion review for a
subsequent order. The key also binds the application, renderer, media tool
executables and decision route; a hit rechecks the private evidence bytes
and current reviewed modalities. A missing entry is a normal fresh study;
a conflicting or corrupt entry is never admitted. Do not reuse an order's
speech, decisions, compiled storyboard, independent holdout or final video.


### Resume a completed edit without repeating transcription

The external file handoff writes immutable ASR, accepted roughcut, reference
and editing-plan checkpoints, just like automatic orchestration. Use
`video-produce -resume-from <stopped-run> -output <fresh-run> ...` with the
same source, template, layout/title and artifact store. File handoff does not
auto-replay prior responses. If a completed editing checkpoint is available,
the application revalidates its exact roughcut, ASR, audio-reviewed captions,
template and prior scene program. It refreshes only independently generated
classification scenes and leaves other scenes intact. It always renders
and evaluates the resulting candidate anew; a candidate checkpoint is not
evidence of final approval. For an archived editing reference from an
older version, explicitly provide `-reuse-editing-checkpoint <ref.json>`
with a stopped parent that contains the matching roughcut and template.

## Register and use a measured reference without reprocessing it for each film

Reference analysis and target production are separate operations. In a private
workspace, with the project's existing local HyperFrames and decision transport:

```sh
agentfactory template-rule-analyze -template /private/reference.mp4 \
  -output /private/new-template-analysis -artifacts /private/cas \
  -hf-executable /absolute/node -hf-entry /absolute/hyperframes/index.mjs

agentfactory template-rule-register -analysis /private/new-template-analysis/template-profile-ref.json \
  -template-rule-db /private/template-rules.sqlite -template-rule my-reference@1 \
  -artifacts /private/cas
```

Add `-template-rule my-reference@1 -template-rule-db /private/template-rules.sqlite`
to the normal autonomous `video-produce` invocation **instead of** `-template`.
Use the same accessible CAS. Unknown names or versions, a version collision,
and missing or altered evidence are errors; there is no `latest` alias. Repeating
registration of identical content is safe. Use a new explicit version to
register a new analysis. Do not use the StepHarbor state database as this
catalog. Neither the SQLite catalog nor its CAS is intended for Git.

The catalog stores a closed narrative/structural rule, bounded sustained shot
duration quantiles, evidence-indexed qualitative composition details when the
extractor can identify them, explicit unknown fields, and the digest of the
private reviewed reference profile. Original shots, raw narration, captions,
target storyboards and perceptual judgments are not copied into the SQLite
catalog. The finecut gate continues to consume actual reference stills and
synchronized evidence from the verified CAS. Production resolves the pinned rule
before the expensive target steps and binds the result to the persisted plan.

The director uses the rule as guidance and the target's approved cues and word
clock as its only factual and timing authority. Adjacent cues can form a single
point with one continuous explanatory layout. Evidence-backed details are
guidance, not an obligation to use the same position or palette in every scene.
Unknown timing cannot justify an animated transition. Unknown audio style
does not authorize music or alter the speech track. A presenter-only shot is
preferred to an unexplained label or invented illustration.

For a host-compiled process diagram with no trusted presenter face track,
the audience director uses distinct presenter and graphic regions. The
presenter retains the full portrait picture in its own viewport, and the
card ends before the subtitle exclusion zone. If those regions cannot fit,
use a clean presenter shot. The graphic does not enter before its sourced
word cue and retains the same anchor between process stages. Previous
versioned scene programs remain replayable for historical candidates.

If exact source-side media and audio-reviewed captions are independently
reverified via the existing editing checkpoint, fixed-rule production can
reuse those inputs; it still builds a fresh storyboard. This never reuses a
render, source-specific storyboard or new film's independent holdout.
