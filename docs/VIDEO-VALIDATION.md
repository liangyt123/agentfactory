# Short video architecture validation

This document defines the end-to-end acceptance run for the short edited video
that will be supplied as a real test input. Bounded metadata probing, periodic
frame extraction and attachment of video Evidence to a text-learning domain
snapshot are implemented. An offline ASR adapter and normalized-PTS scene/speech timeline are available in [VIDEO-TIMELINE.md](VIDEO-TIMELINE.md). Visual semantics and independent alignment verification remain separate capabilities. Candidate game generation and scoped browser verification/repair now have initial implementations; the real clip end-to-end run remains unverified.

## Input contract

When the clip is supplied, preserve the original bytes privately and record:

- SHA-256, byte size, duration, frame rate, dimensions and audio presence;
- an immutable source identifier, without exposing a local absolute path;
- transcript/subtitle segments with start/end timecodes, if speech is present;
- selected frame samples with exact timecodes and frame hashes;
- extraction tool/model versions and known limitations.

Do not overwrite or re-encode the original clip as the source of truth. Derived
transcripts, frames, thumbnails and summaries are separate artifacts.

The implemented ingestion command is:

    go run . -ingest-video tutorial.mp4 -video-interval-ms 2500 -video-max-frames 120 -artifacts data/artifacts > data/video-ref.json

It requires `ffmpeg` and `ffprobe` on `PATH` (or explicit `-ffmpeg` / `-ffprobe`
paths). It hashes the source before and after decoding, records tool versions and
container metadata, stores bounded JPEG frame samples, and creates immutable
Evidence records with exact sample timecodes. Audio streams and a truncated
unsampled tail become open Unknown records. The original media is not embedded
in the portable Evidence Bundle. This command does not run speech recognition
or interpret image content. Attach its report during a text-learning run with
`-video-report data/video-ref.json`; the metadata/frame Evidence and pending
Unknowns then become part of the learning domain snapshot. If subtitle and
word-level transcript sources are also supplied, the audio-transcription gap
moves to `partially_resolved` with exact cue Evidence links; it is not resolved
until audio-to-transcript alignment is independently checked. The text LLM still
receives text sources only.

## Evidence extraction

Create separate Evidence records for different modalities:

- subtitle/transcript excerpts: `source_excerpt`, with source hash and time range;
- sampled visual frames: `observation`, with frame artifact and exact timecode;
- deterministic measurements: `derivation`, with input evidence IDs and method;
- model interpretations: `inference`, linked to the frames/transcript that
  prompted them;
- unresolved visual or behavioral questions: Unknown records.

A transcript can establish what the instructor said. A frame can establish
what was visible at that sampled time. Neither alone proves the complete game
runtime behavior, hidden editor state, or an unobserved sequence between
frames. Record coverage and sampling limitations explicitly.

## End-to-end acceptance

1. **Ingest** — implemented for local video hashing, ffprobe metadata and
   bounded frame extraction; verify the source digest is unchanged and the
   recorded duration/stream metadata is valid.
2. **Extract** — timestamped JPEG frame artifacts and domain-snapshot
   attachment are implemented. Produce a transcript with a separate
   speech-to-text stage or a supplied subtitle pair; verify transcript time
   ranges independently and never infer audio content. Temporal alignment
   between transcript cues and visual frames is still pending.
3. **Trace** — every extracted claim links to one or more Evidence IDs and
   exact source locations. Every unsupported claim remains inference or
   Unknown; no claim is silently promoted.
4. **Research** — StepHarbor executes a bounded research DAG from open Unknowns.
   MCP results are stored as unverified evidence until independently reviewed.
    Audio-transcription and unsampled-tail gaps stay in `local_unknowns` and are
    not dispatched as external MCP search queries.
5. **Create Skill** — Resource2Skill proposes a Skill whose requirements and
   important parameters link back to Knowledge facts and Evidence IDs.
6. **Optimize Skill** — SkillOpt may propose revisions, but only a separate
   held-out evaluation can establish an improvement. Keep baseline and
   candidate versions immutable; report task success, regressions, cost and
   unresolved cases.
7. **Produce** — use the [candidate generation](GAME-GENERATION.md) implementation to turn a validated production plan into a game project. A candidate Recipe is not an accepted Skill.
   Keep the project schema, asset hashes, collision configuration and source
   provenance.
8. **Verify** — use [independent runtime verification and bounded repair](RUNTIME-VERIFICATION.md) to run real browser/gameplay scenarios using visible input and observable state. Verify save/reload behavior, movement, collision,
   animation and any behavior claimed from the clip. Do not use test-only
   teleportation or hidden state mutation to manufacture success.
9. **Bundle** — export the relevant Evidence Bundle, import it into a fresh
   artifact store and confirm all record IDs, artifact digests and lineage
   references remain valid.
10. **Report** — publish a result matrix separating source-supported facts,
    runtime-verified behavior, model inferences, failures and remaining
    Unknowns.

## Pass criteria

- 100% of promoted Knowledge facts have valid Evidence links and an eligible
  independent verification receipt.
- 100% of Skill requirements that depend on the clip retain source timecodes
  or frame references.
- Every unresolved or contradictory claim remains visible as an Unknown.
- No SkillOpt candidate is accepted solely because the optimizing model says
  it is better; held-out tests must show the improvement and disclose
  regressions.
- The generated game passes real runtime acceptance; schema validity alone
  is insufficient.
- Evidence Bundle export/import preserves digests and IDs.

The first clip should be short enough to inspect manually and should contain at
least one visible operation, one stated parameter or rule, and one behavior
that can be checked in the generated game. If it does not contain all three,
record the missing modality as an explicit limitation rather than inventing it.

## Render screening and risk samples

For template production, the development verification screens the actual
render before the separate editorial review. A content-addressed
agentfactory.video-screen/v1 artifact records its render SHA-256, silence
windows, near-full-scale PCM samples, abrupt adjacent one-second RMS changes,
sampled visual issues, caption review corrections and scene boundaries.
Silence uses -40 dB for 0.8 seconds, PCM clipping uses at least 16 samples
at or above magnitude 32760 in a one-second stereo window, and an RMS change
uses 18 dB between adjacent non-silent windows. These are diagnostic
thresholds, not certified limits. Downmixing, resampling and one-second
windows may hide or introduce signals. No loudness normalization or
synchronization certification is implied.

The screen selects up to four higher-priority intervals and stores three JPEG
frames plus one bounded MP4 proxy with audio per interval. It records frame
numbers, clip bounds, artifact hashes and the count of omitted risk intervals.
The bound is per render. The ACP image reviewer receives only the JPEG frames
and overlapping captions. Its typed verdict references the screen and frame
hashes and only records observations or uncertainty. It cannot establish audio,
continuous motion or sync. Missing or invalid review is saved as uncertain.
The existing independent editorial acceptance remains required.

On 2026-12-14 a local test screened a five-second private source sample and
extracted three frames and one short proxy around a test-selected interval.
One real Luna ACP call returned a hash-bound still-frame observation. This was
an integration test on source media with a test caption and selected interval.
It did not produce a candidate video, establish semantic accuracy, verify
quality, or test automatic full-video acceptance.

## Candidate without audio caption review

The optional `video-produce -skip-caption-audio-review` switch runs LLM text correction and focused ASR resolution, then skips audio caption review. It is
only valid for autonomous template execution. It cannot be combined with
caption-only modes. Existing source-bound preflight and resolution evidence can be reused.

If a candidate reaches the end of rendering, the run reports
`candidate_caption_audio_review_skipped`, retains its candidate path and does not
publish or certify a final video. The run report records
`caption_audio_review_skipped: true` even if an earlier stage fails. Template motion
study and existing editorial checks are unchanged and may still require an
audio/video-capable reviewer. LLM-reviewed text and timecodes remain unverified against audio.
