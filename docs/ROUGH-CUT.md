# RoughCut: original oral presentation to reviewed base video

This is a conservative first implementation, separate from visual packaging
and template learning. The upstream project
[auto-videocut](https://github.com/domyweb666/auto-videocut) inspired the
separation of raw timestamp evidence, content selection, cut boundaries,
source/output mapping and export checks. Our implementation is independent;
no upstream program or private footage is imported. Reference source blobs:

- detect_retakes.js: 95068cdf4005b3005998ced83edc439d95836f2a
- refine_segments.js: bbe2e890b50dac322d6364277583efd3bb2c0a40
- build_timeline_map.js: 32c2c04c5e0087f780325bd6d64354c349a91e5d
- verify_export.js: e0756b8ca60d4cf70d012675e338483ad8bbf1f3

## Workflow

Run the offline ASR adapter first (see VIDEO-TIMELINE.md). Supply the raw
unpolished transcript; correcting away repeated words before analyzing the
video destroys retake evidence. The planner validates source SHA-256 and
complete word coverage. It measures real 10ms PCM RMS windows, proposes
shortening quiet gaps with protected word margins, and finds exact or lexically similar nearby utterance retakes and standalone filler candidates. It does not invent character-level timestamps from
multi-character tokens. It rejects overlapping word timings for manual review.
The initial thresholds (-35 dBFS, 1200ms minimum quiet gap, 450/800ms pause,
80ms guard) are engineering defaults, not learned or upstream calibration.

```sh
go run . roughcut-plan -source raw.mp4 -asr data/asr/transcript.json > data/roughcut-plan.json
```

The result includes the immutable ref and candidate list. Save the ref field
as data/roughcut-ref.json. Inspect every proposed cut in the original video.
Prepare data/approval.json with the same ref and an explicit list of approved
candidate IDs: {"plan": <ref object>, "approved_candidate_ids":["cut-0001"]}.
An empty list retains all original speech. Nothing is deleted implicitly.

```sh
go run . roughcut-render -source raw.mp4 -from data/roughcut-ref.json -approval data/approval.json -output data/roughcut
```

The renderer remeasures the plan from its original transcript and media.
It rounds quiet cuts inward, rounds approved retakes outward only when no
retained token is touched, rejects conflicting retakes and caps removed time
at 25%. It supports local clips up to 30 minutes / 512 MiB with near-zero
stream starts and closely matching stream durations. It normalizes to 30fps
and 48kHz, trims both streams on a shared frame/sample grid, encodes once,
and derives subtitles directly from retained tokens. The output directory
must be new. It includes roughcut.mp4, roughcut.srt and receipt.json.
The planned frame-grid map is not a measured per-packet timestamp map.

The export is decoded and checked for frame count, audio/video durations
and residual long quiet intervals. The receipt binds hashes, EDL, and the
actual media measurements; the artifact receipt also binds the plan and
explicit approval. The output is **structural_checks_passed_not_semantically_verified**.
It does not establish that real speech is correctly transcribed or that
local lip motion is synchronized. Independent seam listening, embedding-based semantic repetition detection,
protected expressions, variable-frame-rate preservation,
visual review UI and runtime SkillOpt promotion remain follow-up work.

Tests cover measured silence, review-only retakes, protected token boundaries,
subtitle mapping, and a real FFmpeg synthetic tone/video fixture. The fixture
does not test ASR accuracy or real human speech.

## Optional model advisory review

```sh
go run . roughcut-review -from data/roughcut-ref.json -max-calls 8
```

Uses AF_ENDPOINT / AF_MODEL with explicit bounded calls, at most 16 content candidates per batch. The model sees original token IDs and surrounding context. It may recommend keep, suggest_delete, or uncertain, but cannot add candidates or grant approval. This is advisory rather than independent semantic verification. The operator still supplies the explicit approval list.

## Expanded candidates and acoustic refinement

The lexical comparison searches up to four later utterances within 15
seconds and suggests at most one comparison per earlier utterance. The
initial normalized edit similarity threshold is 0.78. Standalone filler
and repeated filler fragments are review candidates, not automatic deletions.
This is not an embedding or full semantic repetition detector.
Quiet-cut edges can move inward by up to 120ms only for a measured 6dB
RMS improvement, with word guards rechecked. Content cuts still use the
whole-token frame safety checks. Regenerate older plans because the
candidate algorithm has changed.

## Re-transcribe the actual exported video

Use the offline ASR adapter on roughcut.mp4 (not the original media). Save
the artifact reference printed by roughcut-render as data/export-ref.json.

```sh
go run . roughcut-verify -from data/export-ref.json -video data/roughcut/roughcut.mp4 -srt data/roughcut/roughcut.srt -asr data/roughcut-asr/transcript.json
```

The verifier checks the actual output SHA-256, subtitle hash, regenerated
subtitle and EDL, and source-bound output ASR. It compares normalized
retained speech with newly recognized text. A mismatch records its first
difference and local excerpts and exits nonzero. Exact normalized agreement
is scoped transcript agreement, not proof of semantic fidelity or lip sync.
The initial gate is intentionally conservative and can reject harmless ASR
differences; no threshold is relaxed automatically. Review currently uses
the same 512 MiB media bound as planning.

## Local review editor and preference feedback

```sh
go run . roughcut-editor -from data/roughcut-ref.json -source raw.mp4
```

Open the printed loopback URL. The server has a random session path and serves
only the current plan and original MP4 using HTTP Range support. It does not
write edits or execute render requests. Review candidate and comparison
clips, inspect the original word ledger, explicitly mark keep/delete for
every candidate, and download approval.json and feedback.json. This first
editor is candidate-level selection with word highlighting/seeking, not
arbitrary word editing. All cut constraints are still checked by the renderer.
Use Ctrl+C to stop the server; do not share the local URL.

```sh
go run . roughcut-feedback -feedback data/feedback.json > data/feedback-ref.json
go run . roughcut-preference-evaluate -training data/train-refs.json -holdout data/holdout-refs.json > data/preference-eval-ref.json
```

Feedback stores complete explicit human judgments, including retained
candidates, and the validated EDL. It is a human preference label, not a
runtime receipt or evidence that the original ASR is correct. The evaluator
requires at least two distinct training and two distinct held-out media
hashes. A kind is suggested only if at least five positive training labels
across two sources and no negative labels support it; every suggested kind
needs held-out coverage across two sources. A candidate must reduce missed
recommendations versus keep-all with no false deletes. This is a narrow
deterministic preference experiment, not LLM training or runtime
certification. No automatic activation, policy modification or edit approval.
Exact source hash separation does not detect near-duplicate media.

An evaluated advisory preference can be shown in the editor with
`-preferences data/preference-eval-ref.json`. The loader recomputes the
comparison, rejects non-improving reports and rejects the current source
if it was used for fitting or evaluation. Recommendations are labels only;
all candidates remain unselected until reviewed.

## Runtime policy evaluation and automatic reconciliation

A runtime policy is a versioned deterministic candidate-selection rule, not
an arbitrary model-generated program. Seed v1 keeps all candidates. Fit
from complete human feedback and evaluate against freshly reviewed source
videos. The initial fitter uses unanimous per-kind preferences (at least
five positive labels on two sources, zero negatives).

```sh
go run . roughcut-runtime-init
go run . roughcut-runtime-fit -training data/train-refs.json > data/runtime-v2.json
go run . roughcut-runtime-evaluate -candidate data/runtime-v2.json -suite data/runtime-suite.json -model-dir /local/model -output data/runtime-eval-1 -reconcile
go run . roughcut-runtime-status
```

The suite is an operator-authored array of 2..8 objects, each containing
source (private local MP4 path) and feedback (immutable feedback artifact
reference). Source hashes must be distinct from both policies' training
sets and any previous reconciled evaluation. The original plan is
remeasured. Both versions execute on each source using the same deterministic
selector used in production, actual FFmpeg rendering, the embedded
faster-whisper ASR adapter (CPU int8), regenerated SRT and exact normalized
retained-text checks. The rendered PCM is scanned around actual planned
splice positions for large acoustic discontinuities. Provider/model identity
must match across all output ASR runs. The human label ledger measures false
and missed candidate deletions; it is not a complete edit oracle.

A candidate is promoted only when all its quality gates pass, no false
deletions are found, no case regresses and at least one strictly improves.
Re-evaluate the active child on a **fresh** suite with the same command to
trigger automatic rollback when the approved parent passes all gates and
the child regresses. Invalid EDL is an observed failure; missing model or
render errors are incomplete and never trigger a version change. Immutable
catalog snapshots preserve history and evidence. A compare-and-swap local
head prevents stale evaluation commits. The reconciliation flag authorizes
catalog mutation; without it the command records evaluation only, and the
caller must not reuse that now-seen suite as an independent holdout.

By default, `roughcut-plan` includes adjacent restarts and word-order
corrections for explicit review. A candidate never authorizes deletion.
For legacy runtime selection, generate the plan with
`roughcut-plan -recall-retakes=false` and use that plan's ref below.
Existing plans retain the policy recorded when they were created.

```sh
go run . roughcut-runtime-select -from data/roughcut-ref.json -authorize > data/approval.json
go run . roughcut-render -source raw.mp4 -from data/roughcut-ref.json -approval data/approval.json -output data/roughcut
```

Selection requires explicit authorization and binds the active runtime
policy and catalog snapshot. The render command rejects stale policy
approvals and recomputes the selection. Use -runtime-catalog when using a
nondefault catalog path. A rollback does not undo an already rendered
file; rerender from the immutable original. The local trusted store is not
a signed attestation service. No remote model or video upload is implicit.
No real-speech result is certified until actual local held-out runs pass.
Audio discontinuity checks do not certify local lip sync or semantic seam
quality; independent listening and near-duplicate source detection remain
necessary. The version governance currently covers only this roughcut
policy, not general Recipe or arbitrary executable code promotion.

## Optional embedding-based retake recall

```sh
go run . roughcut-semantic -from data/roughcut-ref.json -model YOUR_LOCAL_MODEL:latest -max-calls 32 -threshold 0.88 > data/semantic-plan.json
```

Use an already installed local Ollama embedding model. This command uses
GET /api/tags to capture model digest and POST /api/embed with batches of
16 texts and truncation disabled. No implicit downloads, cloud model
selection, proxies or redirects. The operator must trust the local Ollama
service and its configuration. The initial 0.88 cosine threshold is not
a calibrated precision claim. At most 512 eligible utterances, 2048 vector
dimensions and eight later eligible utterances within 30 seconds are
considered. This bounded in-memory search needs no vector database.

The original word ledger is preserved. Lexical candidates take precedence;
additional semantic_retake candidates preserve the original token IDs,
comparison token IDs and time range. Negation, numbers, entities and
intent must be checked by the reviewer. Similarity alone never approves
a cut. Existing runtime auto-cut policies explicitly exclude this kind.
Save the returned ref field as the new plan reference and use it with
roughcut-review, roughcut-editor and roughcut-render. The renderer and
runtime evaluator remeasure the original acoustic plan and reconstruct
semantic candidates from the stored vectors, without calling Ollama again.
The vector ledger is private and binds source plan, text, model digest and
threshold. It records provider output, not independent semantic truth.

### Reviewed retakes on a shared video frame

If frame rounding would clip a retained word, review the entire original
word ledger before requesting sample-accurate audio cuts. Run the same
`roughcut-plan` command with `-source-review review.json`. Set `base` to
the first result's complete `ref`, `reviewed_tokens` to the number of
tokens reviewed, and `proposals` to a nonempty list. Each proposal needs
inclusive original token indices `first`, `last`, `compare_first` and
`compare_last`, the exact concatenated token strings `earlier` and `later`,
and a nonempty `reason`. The later take must follow the abandoned take.

Review the resulting plan and explicitly approve only the intended
nonoverlapping cuts against its **new** reference. The review does not
authorize rendering. Check the rendered speech independently.
