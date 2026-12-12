# Template-conditioned production: executable P0 candidate

One entry point, experimental quality mode:

    agentfactory video-produce -source /private/original.mp4 -template /private/reference.mp4 -output /private/run -model-dir /private/asr -python /absolute/python -hf-executable /absolute/node -hf-entry /absolute/hyperframes.mjs -layout explain-semantic -cuts autonomous -max-retake-repairs 3 -max-scene-repairs 3 -execute

The default `-decision-provider external` uses the host agent (for example ChatGPT), not a local model or API key. See [EXTERNAL-DECISIONS.md](EXTERNAL-DECISIONS.md). Explicit `-decision-provider local` is optional. No private-media upload is implicit.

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
