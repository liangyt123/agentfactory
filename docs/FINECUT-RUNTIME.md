# Fine-cut runtime governance v3

Target AgentFactory PR #5, head `e7ebafdc791a248d4b248dddf61667e1d9a24cf9`. This cumulative patch replaces the previous fine-cut patch. Apply it to the original PR head, not on top of v1 or v2.

Use the existing Go 1.25, local FFmpeg, exact HyperFrames release, Python/faster-whisper and a downloaded local model. The original six bounded named profiles are `full`, `panel`, `explain` and their `-large-caption` variants. The latter change font size from 34 to 40 CSS pixels without changing words/timing. No arbitrary model-generated HTML/CSS or program is admitted. The seed remains `explain`. V3 adds `explain-semantic` and `explain-semantic-large-caption`.

## Candidate generation and separate holdout

Prepare independently sourced normalized 30fps rough-cut MP4s and their own source-bound word-timed ASR JSON using the same provider/model as verification. Each suite is a JSON array of 2..8 entries with `source`, `asr`, and `title`. Training and holdout must be different original recordings, not re-encodes/edited copies of the same recording. Exact SHA-256 exclusion cannot establish semantic independence.

```sh
go run . finecut-runtime-init
go run . finecut-runtime-propose -suite data/fine-train.json -model-dir /local/model -hf-executable /absolute/node -hf-entry /absolute/hyperframes.mjs -output data/fine-train-1
go run . finecut-runtime-evaluate -suite data/fine-holdout.json -candidate auto -model-dir /local/model -hf-executable /absolute/node -hf-entry /absolute/hyperframes.mjs -output data/fine-eval-1 > data/fine-eval-ref.json
go run . finecut-runtime-reconcile -auto-visual
go run . finecut-runtime-status
```

Proposal renders the baseline once and up to three neighboring profiles per training case, re-transcribes actual outputs and measures decoded frames. It picks only a strictly improving candidate with no regression, with deterministic tie-breaking. `proposal.json` and its immutable reference record trials and measurements. No improvement means no proposal; `-candidate auto` rejects that state. A manually chosen valid profile (`-candidate panel`) can be evaluated instead. There is no claim that a profile optimized for pixel gates has better aesthetics. Promotion is a separate fresh holdout execution. All training and evaluation source hashes are reserved via CAS before rendering. Interrupted runs keep the reservations; use `finecut-runtime-discard` to release the pending state, not the source hashes. Previously completed evaluations cannot be reused.

## Transcript-driven editorial cards (V3)

`-layout explain-semantic` selects source-bound verbatim caption excerpts using lexical cues for conclusions, contrasts, questions, enumerations and numbers. At most one opportunity per six-second window; cards start on the corresponding caption and receive bounded two-to-four-second reading allowances. Nearby cues that do not leave enough reading time are omitted. No unsupported facts or external media are generated. A semantic plan is reconstructed from its captions during validation. This is lexical discourse recognition, not LLM semantic understanding. Captions themselves are unchanged.

Candidate proposal now includes this new profile when the active layout is `explain` (or its large-caption variant). Comparisons between explanatory profiles share identical caption timing/text and record a separate lexical loss: missed opportunities, low-value cards and short reading allowances. Full/panel layouts are not penalized for omitting cards. The loss is a proxy, not viewer preference or independent fact checking; use the optional human review for style-sensitive promotion. The old automatic gates additionally inspect up to eight actual card midpoints for the pinned accent and bright pixels. Direct semantic-profile production and runtime-profile production both enforce those pixel gates before publishing. The exact existing ASR and source checks remain mandatory.

## Automatic visual gates

The Go `finevisual` package hashes source and output before and after decoding, selects up to 12 evenly distributed caption midpoints and four timeline positions, decodes actual frames via local FFmpeg to bounded RGB, checks for unexpected nearly black frames and missing bright neutral pixels in the expected caption region. It records frame positions, raw counts, issues and the exact hashes. Thresholds are initial engineering defaults, uncalibrated on real human footage. Bright pixels are not proof of actual glyphs: false positives and false negatives are possible. No OCR, subject tracking, semantic/visual aesthetics, local lip sync or complete frame coverage. Source texture and visual semantic checks remain future work. Decoder failure, unavailable tool or hash mismatch is incomplete, not a regression. Automatic-only reconciliation can promote a candidate only with scoped observed improvement and all gates passing; ties keep the active version. Independent speech verification remains mandatory. The same machine gates are checked before runtime-profile production publishes final.mp4.

## Optional independent human visual review

Instead of `-auto-visual`, watch both rendered videos per case and supply a JSON review with the emitted evaluation reference, source hashes and output hashes from `evaluation.json`. Explicit `[]` is a clean review; missing/null is incomplete. Allowed issues: `caption_unreadable`, `subject_occluded` (hard gates), `style_mismatch` (preference loss). Example shape (placeholders are not valid artifact references):

```json
{"evaluation":{"sha256":"<evaluation hash>","size":123,"media_type":"application/json"},"cases":[{"source_sha256":"<source hash>","baseline":{"video_sha256":"<base hash>","issues":["style_mismatch"]},"candidate":{"video_sha256":"<child hash>","issues":[]}}]}
```

Include all cases in order (at least two). `go run . finecut-runtime-reconcile -review data/fine-review.json` combines human and machine gates; it cannot override machine failures. Reconciliation checks source-bound plans, identical pair transcript/title, real output hashes and ASR. The private local store is trusted, not a signed attestation service.

## Rollback and production

```sh
go run . finecut-runtime-evaluate -rollback-test -suite data/fresh-suite.json -model-dir /local/model -hf-executable /absolute/node -hf-entry /absolute/hyperframes.mjs -output data/fine-eval-2
go run . finecut-runtime-reconcile -auto-visual
```

Only a fresh complete comparison with an approved safe parent and observed child regression can roll back. Stale or incomplete results never alter the active version. Add `-layout runtime` to existing `video-produce -execute` (optional `-finecut-catalog` for custom head). `run.json` pins catalog, layout and visual receipt; the catalog writer lock prevents publishing an outdated version. Fixed-layout mode remains unchanged. Earlier outputs are not retroactively rewritten. Re-render from original media to use a rollback. An interrupted writer can leave a lock requiring local operator inspection.

## Verification

New pure policy tests and interface-only integration type checks passed in Go 1.23.2 using a stub dependency harness; `finevisual` passed actual FFmpeg synthetic video decode/black frame/caption pixel/hash mismatch tests. No real HyperFrames/ASR evaluation, full Go 1.25 repository compilation, Windows tests or semantic quality certification was performed in this environment. The real repository could not be cloned (DNS failure). Apply to a review branch, run `gofmt` and `go test ./...` / `go test -race ./...`, then run real independent video suites before merging. V3 tests additionally exercise deterministic cue selection, verbatim timing, and FFmpeg synthetic card rendering detection. The initial automatic gates can be too strict or too permissive; do not treat an automatic pass as full video quality approval.
