# Adjacent retake recall and optional residual quality gate

A single ASR segment is not necessarily a take. Explicitly opt in with
`video-produce -retake-gate` (also with `-prepare-only` to generate an
expanded review plan). The new policy flag is stored in the plan; legacy
plans keep their old recall behavior. Multi-segment recall compares up to
three adjacent segments, bounded time/text windows and a capped candidate
count. Word-order similarity provides recall, not semantic equivalence.
Use the existing roughcut-review advisory LLM command for the prepared
plan, then explicit reviewed approval. Changed numbers, entities, negation
and intentional repetition must not be automatically deleted. Experimental
recall plans are not eligible for legacy runtime approval.

Before the finecut compile step, the optional gate uses the actual roughcut
output and its source-bound re-ASR artifact. It writes retake-gate.json
and a private content-addressed report; any residual retake hypothesis
blocks the finecut step, even if it has no legal deletion boundary. A
clear result means no recalled candidates, not proof of perfect speech.
The gate is intentionally conservative and may block intentional repeats.
It does not yet automatically adjudicate the residual candidates with an
LLM or retry the render. No new network calls are introduced by the gate.

The acoustic local realignment experiment on private footage is separate
from this deterministic sequence recall. Do not claim that it is part of
the integrated Go renderer. Local sequence helper tests used unrelated
synthetic text and passed in an isolated Go harness; complete repository
integration tests are pending CI.
