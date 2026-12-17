# Autonomous roughcut P0

The original local video producer now enables the residual retake gate by
default and disallows bypass during production. It checks both the actual
roughcut ASR and final ASR. Lexical detection includes exact word-token
repeats within one ASR segment. Recall is not evidence of editorial intent.

Autonomous semantic repair defaults to an external host, with no local model required. See [EXTERNAL-DECISIONS.md](EXTERNAL-DECISIONS.md):

    agentfactory video-produce -source /private/raw.mp4 -output /private/run -model-dir /private/asr-model -python /absolute/python -hf-executable /absolute/node -hf-entry /absolute/hyperframes-entry.mjs -cuts autonomous -max-retake-repairs 3 -execute

This mode starts with measured pause cuts, then reuses productioncycle.Run
and the registered roughcut decision/render/re-ASR capabilities. Each
development attempt renders the immutable original with its cumulative EDL
and audits all actual output ASR segments with the configured decision provider,
including segments not recalled lexically. Every recalled candidate must also
receive a grounded retain/repair/uncertain classification; unresolved recall
blocks acceptance. A separate repair call is limited
to original-source candidates overlapping observed issues. It cannot invent
timestamps or remove retained comparison tokens. The original EDL validators
remain authoritative. On success the existing same-input retained-speech
and acoustic-seam verifier runs in the final cycle phase. This is not a
held-out-source test or proof of artistic quality. Accepted roughcut
artifacts are reused by the finecut DAG. Final actual ASR is reviewed again
before publication. Uncertain audits, invalid candidates, missing or invalid host response,
exhausted budget and technical verification failure block publication.

The private output contains roughcut-cycle.json, phase journal, artifacts,
and final-retake-audit.json. A committed phase journal is not yet a complete
CLI-level resume implementation; new runs still require a new output
directory. Do not claim automatic semantic recall is exhaustive; same-token
repeats with no word timestamp, paraphrases without a source candidate,
ASR hallucinations and changed facts remain failure cases. Existing
roughcut-semantic can supply a prepared vector-augmented plan. Full
automatic finecut repair, subtitle correction and skill promotion remain
separate work. No private media is uploaded to CI.

## Original-ledger review before the first render

Before choosing cuts, independent ASR windows also include low-confidence
provider tokens with adjacent repeated text inside a single token. This can
recover a recognition artifact without deleting speech or inventing word
times. If a prior ASR review lacks newly required windows, its replay is
rejected and those windows must be measured again.

Autonomous mode now reviews the original ASR ledger in overlapping context windows before choosing cuts. The host may propose previously unrecognized original-word spans, including a contiguous series of abandoned takes with a surviving later take. The host must quote exact token text and cover every core window. The producer reconstructs candidates from the original ledger, remeasures permitted quiet-edge repairs and checks the existing EDL constraints. Prefer complete restart spans over conflicting fragments; record every rejected proposal in source-cut-blocked.json. Only accepted IDs reach rendering. The actual rendered output still undergoes independent re-ASR and semantic review. A rejected proposal is not proof of a clean result. No duration target overrides retained-word protection.

Use -reuse-asr-plan with an existing original source-bound plan reference to rebuild current candidates without rerunning original ASR. This is not a complete process resume. The original media identity and stored transcript are checked; previous EDL and approvals are not reused.

### Original-source seams before rendering

A successful projected transcript does not prove that the leftover fraction
of a syllable is silent. Autonomous production now screens the right side of
approved retake seams on the original PCM before rendering. The energy test is
only a recall hint. The decision `source-retake-seam-screen` attaches the real
source WAV for each flag: an actual-audio reviewer can clear an intact next take,
confirm an old tail, or mark the evidence uncertain. Uncertainty stops the batch.
For a heard tail, the first measured 60 ms quiet run following speech may
propose a right edge, at least another 60 ms before the protected word.
One batch goes through independent local ASR and a second WAV review, then
full projected preflight. No quiet gap, missing evidence or a disputed
word blocks rendering; the screen alone never authorizes an edit.
Read `source-retake-seam-screen.json`. The independent output audit still runs.

To propose a different edge, start a **new** autonomous output using the
same original source, `-reuse-asr-plan` and `-reuse-asr-review` for the exact
completed original-ASR review, and `-source-asr-seam-review <private.json>`.
Do not use `-resume-from` or reuse old editing evidence with the modified cut.
The manifest schema is `agentfactory.source-retake-seams/v1`, with:

- `source_sha256` and `reviewed_transcript_sha256`, from the screen or prior actual run.
- Exactly one immutable artifact reference: `projected_cut_decision` from
  the screen, or `prior_roughcut_attempt` from an accepted actual roughcut.
- `seams`: 1–16 entries in source-clock order. Each has `candidate_id`,
  `original_start_ms`, `original_end_ms`, and `proposed_end_ms`.
  Use the exact previous lexical retake's bounds and the listened, proposed
  right endpoint, never final-video timestamps.

An entry requests review, not a cut. Only the right edge of the already
approved retake may extend (up to 500 ms). It must leave at least 60 ms
before the next word in the locked source ledger. Fresh independent ASR
must support the protected next word. The `source-asr-seam-review` audio
decision receives the original WAV and distinct nearest source word and
next retained word, with audio for at least 450 ms past the retained word.
It can't approve uncertain acoustics, extend an edge into a protected word,
or change words, pauses, the left boundary or another cut. A fresh verified
roughcut and final output must still pass the ordinary audio, retake and
publication gates. A longer deletion normally shifts subsequent output
timestamps; it isn't a fixed-duration mute or a patch to a published file.

If there is source evidence that the existing ledger assigned onset to an
earlier discarded sound, one seam per batch can request a narrowly scoped
`protected_word_onset` with `word_index`, `exact_word`, `previous_start_ms`,
and `protected_start_ms`. This applies only to the immediately following
**retained** word. Its exact text, end, position, and all other words must
remain identical. A separate source ASR probe from the proposed onset and
an explicit `protected_onset_confirmed` listening verdict are required.
The revised ledger is a new private artifact, with the original retained.

The complete recognition window can sometimes merge words across a retake
or omit the start of a new take. If it disagrees, a separate short source
probe must identify the exact next retained word. Script variants and
adjacent token splits can be recognized for this comparison only, not written
in the ledger. The actual-audio reviewer then must explicitly confirm
`boundary_disagreement_resolved` and explain what was heard. If any words
remain unaccounted for, fail the seam review rather than clipping them.
