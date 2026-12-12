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

Autonomous mode now reviews the original ASR ledger in overlapping context windows before choosing cuts. The host may propose previously unrecognized original-word spans, including a contiguous series of abandoned takes with a surviving later take. The host must quote exact token text and cover every core window. The producer reconstructs candidates from the original ledger, remeasures permitted quiet-edge repairs and checks the existing EDL constraints. Prefer complete restart spans over conflicting fragments; record every rejected proposal in source-cut-blocked.json. Only accepted IDs reach rendering. The actual rendered output still undergoes independent re-ASR and semantic review. A rejected proposal is not proof of a clean result. No duration target overrides retained-word protection.

Use -reuse-asr-plan with an existing original source-bound plan reference to rebuild current candidates without rerunning original ASR. This is not a complete process resume. The original media identity and stored transcript are checked; previous EDL and approvals are not reused.
