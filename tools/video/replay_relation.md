# Isolated relation renderer (research only)

This is a bounded adapter for the reference-free experiment, not an alternate
scheduler or an admitted production skill. It operates on one two-part
partition in a 576×1024 CFR30 synthetic recording. No finished picture,
template frame, previous plan, external model, cue index or target timestamp
is a generation input. It does not provide ASR, evidence sourcing, semantic
label translation, discovery, publication, or independent grading.

## Inputs

* A synthetic source MP4 and its approved source-hash-bound utterances in
  sample units (`agentfactory.approved-synthetic-narration/v1`).
* A structured evidence object with `data` and per-column `meta.dataTypes`,
  and a `relation-facts/v1` binding. The binding carries source, narration and
  evidence hashes, a publisher, dataset, date field and value, display scale
  and unit, and one total plus two part field/label pairs. These are semantic
  inputs, not layout or timing choices. See `typed()` in the test for a
  synthetic example. Calling this low-level entry directly with an authored
  fact binding does **not** establish autonomous selection of the relation.
* A read-only standalone SQLite snapshot and a unique `compare_full` candidate
  identifier. The adapter verifies the payload digest and a finite action
  vocabulary. It has no default recipe and no voice-only fallback.

The selector checks source hashes and exact addition in a single dated row.
Amounts match the most precise unambiguous rounded speech, including the
bounded Chinese decimal subset in the test. The three adjacent utterances
determine the chronology; the adapter uses the available introduction and
return handles. Source audio runs continuously. A single source-bound caption
track occupies a protected bottom band. The panel uses the learned color,
three extents, entry, reveal, zoom and reference duration with pacing adapted
to the source. The shared baseline, stacked strip, typography and bar chart
are domain encoding choices, **not** independently learned chart semantics.

## Running

Run `python3 -B tools/video/replay_relation_test.py` with Pillow installed,
Noto Sans CJK and DejaVu fonts in their standard Debian paths. Tests create a
temporary synthetic SQLite fixture with its origin set explicitly. No test
fixture is accepted as independent style evidence.

For a real isolated probe, use `run_reference_free.py` with code mounts
`replay_relation.py` (main) and `replay_relation_contract.py`, the chosen
runtime (Pillow; ffprobe and ffmpeg on PATH), the five explicit read-only
inputs and the reference digest denylist. Append the following arguments
after the sandbox's `--` separator:

    --source /in/source.mp4 --narration /in/voice.json --facts /in/facts.json
    --evidence /in/evidence.json --db /in/recipe.db --id compare_full --out /out

Use `--pilot` first to inspect the second reveal (about four seconds). Run the
contextual probe only into a fresh directory after screening. The resulting
`relation.json` includes source and recipe digests, unrounded ratios, output
span, label timing, color and panel decisions and media hashes. Verify it with
the parent sandbox receipt and actual decoded pixels/audio. Neither receipt
is a verdict on editorial fidelity, full-length replay, or transfer.

## Automatic entry and evaluation scopes

For the automatic narrow check use `infer_replay_relation.py` as main,
mounting that file as code as well. Replace `--facts` and `--id` with the
evidence publisher and dataset metadata (`--publisher`, `--dataset`). These
strings identify the source only; they do not select cue positions. The
adapter tests exact source equations, units, unique rounded utterances and
explicit part/whole semantics before consulting a compatible candidate.

`--full` preserves the complete narration including leading/trailing handles.
`--review-frames START:STOP` produces an evaluator-only, end-exclusive source
crop after computing the same source decisions; neither flag supplies edit
points. They cannot be combined with each other or with `--pilot`. The
receipt distinguishes an applicable rule, visible frames, and individual
host-only utterances. A well-grounded single currency observation with no
relational language is an explicit abstention. Its host and single caption
track can be rendered only with a valid matching candidate database present.
An ambiguous or unsupported relation is not this negative control and fails
instead. A full-length file is not proof of complete style coverage.

## Second operator: stable document collection, changing evidence slot

Optional `--index /in/index.json --documents /in` attaches the digest-addressed
raw documents, not an authored timeline. Include `select_document_evidence.py`
and `replay_relation_documents.py` as code mounts and a SQLite snapshot with
both candidates. HTML is parsed as inert text. PDF excerpts use the same
verified catalog page through Poppler. The learner's fixed-context geometry,
color, cadence and slot bounds are separate from this domain adapter's
composition decisions. The opaque mode does not copy, infer or assert a
presenter inset. A list of source names alone, a negated lookup, unlinked
mentions or a single qualifying document cannot trigger a sequence. All
matching source bytes and both learned rows must still exist and verify.

The optional bilingual metadata pair `fact_summary`, `scope_note` allows a
more legible rendering of a sourced observation. An amount uses an exact
reporting month, not the first column by accident. Date pairs need a declared
date convention, two witnessed headers, the same baseline and a span covering
the reporting day. A date table supplies dates only, not a financing cost.
Scope notes limit claims; the adapter does not independently verify the
semantics of supplied translations. Detailed receipts distinguish chart,
document and host frames. Cropped and full runs remain experimental.

### Measured narrator variant

The optional `narrator_inset` branch requires independently measured
co-preservation evidence in the SQLite row. An opaque-context row cannot
turn this on merely by changing the mode flag. The upper aperture is filled
from the **current** frame of the bare source, including during each lower
asset replacement. No still proxy, template crop or guessed host coordinates
are used. A real source excerpt and readable observation share the evidence
area. The learned normalized boxes and the applied pixel bounds are in
`documents.action`, `documents.context_px` and `documents.slot_px`; the slot
ends before the protected subtitle track even where the learned backdrop
continues lower. An indexed collection is not cumulative evidence: prior
values are not retained by this operator.
