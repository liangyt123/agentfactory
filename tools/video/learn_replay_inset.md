# Source-only learning of evidence-slot swaps

These are **research candidates**, not installed recipes. Numeric measurements
are learned from the supplied video. Executable operator names, evidence
safety, and the allowed application relations are explicit adapter contracts.

## Run on a private work computer

Use Python 3.11+, NumPy, Pillow (presenter profile only) and FFmpeg. The input
video must remain authorized and private. Use a new output directory for each
experiment. These programs do not require an LLM, network access or a target
edit plan.

```sh
python -B tools/video/learn_replay_inset.py \
  --video /private/reference.mp4 \
  --db /private/run/inset.sqlite --report /private/run/inset.audit.json
python -B tools/video/learn_replay_inset_material.py \
  --video /private/reference.mp4 \
  --db /private/run/material.sqlite --report /private/run/material.audit.json
python -B tools/video/learn_replay_inset_presenter.py \
  --video /private/reference.mp4 \
  --db /private/run/presenter.sqlite --report /private/run/presenter.audit.json
```

The work products are deliberately separate:

| Profile | What it measures | What it does not establish |
| --- | --- | --- |
| Inset | Existing images change in a wide lower slot twice or more per episode while the surrounding matte remains; geometry, cadence and color | Contents, attribution, narrator identity, all other region geometries |
| Material | Corroborated visible extent in the flanks, paper-like high-frequency energy and recurring approximate slot boundaries | Exact paper material, details under a caption, which boundary variation to use on a novel script |
| Presenter | A scaled copy of the dominant source footage remains visible in a measured rectangular inset while a separate evidence slot changes | Face identity, that every similar face is a narrator, what the narrator says, or proof of cross-topic transfer |

The reports include disjoint contiguous block IDs, event frame digests, rejected
hypotheses, and limitations. The supervised adaptation guards are not learned:
a valid evidence sequence has independently grounded items in a coherent
surface or story object, must never fabricate a fact and cannot invoke an
unknown executable from SQLite.

## Train, verify, then render

- Delay annotating held-out targets until candidate choices are frozen. The
  same cuts may contain several changes; annotate independently whether there
  is a replacement in this mechanism's scope, a separate additive overlay, or
  footage motion. Grading only predicted examples estimates precision, not
  recall. Compare preselected negatives and independently chosen positives.
- The visual raster, matching crop, source-location report and any extracted
  frames are **not generator inputs**. The generator can receive an approved
  bare narration, independently sourced creative assets, and the candidate
  SQLite. The exact SQLite row or full database is hash-bound.
- Caption positioning, audio, assets, recognizable prior evidence, and editorial
  quality are assessed on the rendered artifact, not by this learner.
- The lower and upper orientations jointly corroborate the persistent
  foreground mechanism. A selected orientation can have less support than
  the whole mechanism; it must pass its own holdout and render tests.
- Successful observation, synthetic tests, or candidate hash replay do not
  admit a recipe into normal production. Use independent artistic acceptance.
