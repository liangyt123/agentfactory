# LLM caption-text editing for the isolated replay experiment

This is a preview adapter, not a replacement for the production Go
caption preflight / audio review / external decision bridge. It uses the
same principles: immutable issued context, typed results, and an independent
release gate. There is no automatic audio approval.

Use the full output of observe_dual_asr.py. Keep the two original ASR
documents; the request includes both complete chronological readings and
optional topic context, not merely the disagreements and not a written script.
The proposed answer contains final text for **every** cue, including ones
where both inputs are wrong. The verifier owns cue order, clock, completeness
and safety guards. The correction receipt retains uncertainty and never claims
the model heard audio. Both inference and rendering receive the same corrected
narration; the final gate still requires independent audio review.

## Automated private preview

Run a **trusted local** chat-completions model, e.g. a llama-server already
running at http://127.0.0.1:18349/v1/chat/completions. No audio/video bytes,
credentials, DNS, redirects or network endpoints are used by this adapter.
The model sees both full text readings, the existing segmentation and
bounded operator-supplied context.

Run learn_replay_caption_pipeline.py with --source, --voice (observed
dual-ASR voice.json), --evidence, --db, --publisher, --dataset, an existing
empty --out, the source reference --deny-sha, --local-endpoint, --model
and explicit --preview. Pass --index plus each --document-input name=path
when using verified offline document sources. A trusted pre-installed
--runtime-prefix follows run_reference_free.py's normal rules.

The wrapper issues the full request, calls the explicit local model, checks
the response, and only then mounts the corrected narration inside the
existing reference-free sandbox. A stage failure stops before encoding.

## External file handoff and historical replay

Use learn_replay_caption.py prepare --source BARE --voice DUAL --out EMPTY.
Supply request.json and prompt.txt to the reviewed text model. Return the
exact JSON response to the same issued request. The pipeline's --request
and --response path consumes that typed response. It is a file handoff;
it does not automatically invoke a remote agent. Do not send audio or video.

--frozen-response is only for applying an already recorded, pre-contract
model output with cue_ordinal, proposed_display_text and the
evidence_or_uncertainty object. It records offline_frozen_model_result and
the original file hash, rather than claiming a new live invocation. Provenance
labels do not authenticate model identity or replace audio verification.

The replay text guard treats only narrow conventional negation forms, such as
`不是`/`并非`, as equivalent. For aligned negative markers it also preserves
ordered, nearby wording supported by both readings on each side. Disputed
subjects or objects without enough shared evidence abstain rather than being
replaced silently. This is a deterministic text safeguard, not a Chinese
semantic parser or proof of what was spoken. It may abstain on a valid
paraphrase. Audio review and publication status are unchanged.
