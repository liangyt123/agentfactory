# Template discovery: observations, hypotheses, release

`discover_template_patterns.py` is an offline observation adapter plus a
candidate miner. It needs Python with NumPy and FFmpeg. It reads an original
video (and optionally ASR rows with `start`, `end` and `text`), never edits the
video, and writes a JSON result and a separate SQLite research database.

    python tools/video/discover_template_patterns.py \
      --video template.mp4 --asr cues.json --out candidates.json --db candidates.sqlite

The adapter samples at six frames per second, measures localized RGB changes
against surrounding motion, and records changed regions, stable regions and
the relation to nearby ASR cues. Repeated patterns are learned from two or
more training blocks, looked for again in reserved blocks and paired, when
available, with nearby quiet windows in the same cue category. Reserved blocks
are evidence of recurrence in the same video, not proof of generalization.
Hashes identify analysis rasters, not exact full-size source frames.

## Separate interfaces

1. **Observe:** Domain adapters turn input into time- or state-addressed
   measurements. Record provenance, ordinals and uncertainty.
2. **Discover:** Propose repeated transitions with supporting and contrary
   examples. For this adapter the names are geometric, not semantic. A model
   can subsequently propose hypotheses from localized frames and adjacent
   cues, but only a closed evaluation can promote those hypotheses.
3. **Apply and verify:** A separate producer takes approved, typed rules and
   new input, proposes a concrete plan, then applies the planner, verifier
   and renderer. Unknown triggers are not executable rules.

SQLite contains only `discovery_run` and `discovered_pattern` records from this
tool. It does not write released template rules. It does not identify faces,
evidence roles, source authenticity, music, author intent or why a cut was
chosen. A local effect or large object movement can resemble a scene cut;
both require an independent check before creating a semantic rule. The
current adapter decodes the entire analysis raster into memory and is intended
for bounded research runs, not unbounded recordings.

### Complementary measurements

`python tools/video/measure_template_style.py --video template.mp4 --asr cues.json --out style.json`
reports distributions by 40-second window by default: sampled RGB palette and
contrast proxies, motion by height bands, ASR timing coverage, and mono-mix
20 ms RMS. No original frames, transcripts or PCM are placed in the report.
A nonempty audio window says nothing about music versus speech; aggregate
colors do not bind the grade of a specific visual layer. Use these observations
to locate sections for semantic/audio review, not as production parameters.

`template_coverage_inventory.py` combines source-bound discovery, style, and
optional scoped visual/audio reports into a six-axis inventory. It reports
measured sub-signals, partial evidence, or unknowns together with the missing
evidence. A chapter that has numerical samples is not thereby labeled by
editorial purpose, usable assets, subtitle design, or music strategy.
