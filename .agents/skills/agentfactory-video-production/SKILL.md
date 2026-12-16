---
name: agentfactory-video-production
description: Produce and independently review a video from a private original and a reference; not for mechanism research.
---

Use the [production runbook](../../../docs/AUTONOMOUS-VIDEO.md). Keep source material and intermediate artifacts in authorized local storage. Do not silently switch decision providers or start a second production task.

1. Use the reference to learn cadence and editorial functions, not to copy footage or infer facts. Approve the rough cut and disputed terms from the original audio.
2. Read the supplied approved script context and exact local cues, then direct only the assigned scenes. Keep every ID, exact coverage, verified spelling, and source qualifiers. Use the geometry and local evidence in the actual request. Do not use a later cue to justify an early label, invent a chart, or skip an awkward slot.
3. Return one design per assigned `slot_id` in the result array; never write scene wrapper keys or repeat the shot frame boundaries. Check timing, evidence, geometry and subtitle clearance using the assignment. For file handoff use `agentfactory decision-submit` to bind the envelope and preflight JSON without another model call. Use the complete presenter-only example if no useful layer fits. Ask only about genuine ambiguity in the source.
4. Keep mechanical preflight and independent review separate. Verify the actual render, including both sides of critical cuts. A candidate, partial sample, or replay without fresh acceptance is not delivery.


## Fixed reference rule production

If a reusable reference is requested, analyze the reference separately,
register a new explicit `name@version` in the private application template
rule SQLite, then use `video-produce -template-rule name@version` with that
database and CAS; do not also pass `-template`. Follow the exact resolve and
evidence workflow in [AUTONOMOUS-VIDEO.md](../../../docs/AUTONOMOUS-VIDEO.md).

For the target, decide what each paragraph helps the viewer understand.
Keep one evolving visual structure across neighboring cues for the same
point. Reveal sourced facts in order on the approved word clock. Keep
unsupported details unknown, including timing or style missing from the rule.
If an image would merely repeat a single noun or requires invented evidence,
keep the presenter. Do not transfer the reference's narration, entities,
numbers, duration, or source scene list. A fresh render and independent
acceptance are mandatory even with reverified source-side inputs.

### Before the first director response

For each paragraph, confirm these inputs in order:

1. Pinned rule version and hash, with observed structural hints and explicit
   unknowns. Template topic, people, statistics and footage are not target facts.
2. Approved cues with before/after context and exact allowed word windows.
   Keep negation and whether a quantity is observed, hypothetical or a target.
3. One question the audience can answer after this beat; use an existing
   anchor for the same topic across adjacent cues. Check presenter, captions,
   layout bounds and any authorized assets before proposing a visual.
4. Submit only the existing typed slot designs; never construct the transport
   wrapper, change source clocks or invent facts. If the visual only repeats a
   noun or lacks evidence, return a clean presenter slot without decorations.

Positive: when speech contrasts two named packaging arrangements, keep one
base visual, reveal each configuration at its own spoken term, and retire the
diagram on the topic change. Negative: drawing a growth trend because the
reference used a chart, or revealing a second named category before the cue.
Those are not template transfers; use the presenter when evidence is absent.

### Optional executable template style

After the reference evidence is reviewed, `template-rule-register --style-package` can register a **new** explicit name/version with executable style. Quote neither the reference topic nor its clock in the target. Use the resolved style and exact digest on both planning and replay. Registration fails if no narrow, reviewed style mechanism can be projected; do not change an old selector's bytes.

- **Asset:** Require the target's approved words in their verified order and timing. The initial host-owned route draws a labeled schematic from approved named stages; it does not claim real footage or automatically fetch a lookalike. Leave a missing or negated style claim out and keep the presenter or the existing independently evidenced scene.
- **Colors:** Report roles (background, primary form, body text, accent), not sampled skin/pixel colors. Use the deterministic readable fallback if intended foreground roles do not all meet 4.5:1 over the actual opaque background of the diagram.
- **Continuity:** Retain the observed cut by default when the reference evidence describes a cut. If explicitly requested, `--ease-presenter-handoff` stores a separate editorial override in the new version. It is not evidence that the reference eased. The timed compiler uses one continuous source video and safe contained framing, not guessed face crops or crossfaded duplicates. A change of topic may cut. Do not claim a same-source reproduction without the original reference sources/layers.

### Opening-group plan only

Register a new immutable version with `template-rule-register -narrative-evidence`. The `agentfactory.reference-opening/v1` manifest binds the exact reference digest and four ordered, reviewed image CAS refs: claim, reported claim, reframe, viewer stakes. Optional `-narrative-images` imports files named by their bare SHA. Keep the reference transcript, timestamps and asset names out of the transferable rule. Other mirror groups and empirical motion timing remain unrecorded.

For `template-narrative-plan`, provide approved **target** cues and word timing (or explicitly reviewed caption-only timing), approved local asset identities and a manually reviewed role list bound to `-target-digest`. For each role cite exact cue and word IDs; for a reframe also cite the prior reported cue, without changing its subject asset. With no verified source asset or reframe, skip it. Never infer the audience's stake solely from the topic. Mark reference evidence used only for a plan comparison as `reference-evidence-proxy`. This command produces JSON only: no model classification, rendering or video output.

#### Automatic role proposals, offline and plan only

Use `template-narrative-plan -target <approved.json> -auto-roles` to emit a request. Give an approved classifier **only** the `prompt` object (bounded opening cue aliases/text and a fixed instruction); do not send transcript clocks, SQLite/CAS evidence, asset records or the outer binding hash. The CLI never contacts a provider. The approved local/file transport must return a single strict receipt with schema `agentfactory.narrative-classifier/v1`, copied `request_sha256`, and `result: {status, roles}`. Each role has `role`, `cue`, the exact whole-cue `quote`, and, solely for a reframe, `related_report` and optional `preparation`. Use `no_match` with `roles: []` if the locally supported opening does not fit. The model judges the meaning; connective keywords are not required or sufficient.

Re-run the same input with `-auto-response <receipt.json>` and the normal rule/CAS flags. This binds proposals to the exact target clock and approved cues. Caption-only results carry caption evidence, not acoustically verified word IDs. A reframe needs the exact earlier report and exactly one approved local asset whose lifetime covers both shots; no authorized asset means direct speaker fallback. Preparation may be audited but never reveals the pivot early. Missing/malformed receipts, taint and target mismatches are errors, not a valid no-match. The reviewed `-cue-roles` path remains available. This is a JSON planner, not a render or an autonomous model endpoint.

For an opening role that genuinely spans adjacent subtitles, `evidence` may list two or three complete approved cues in order, each as `{cue, quote}`. Observe `span_break_before` and `max_span_cues` when shown; don't combine separate beats or reuse a prior role's cue. Set the usual `cue` and `quote` to the **last** evidence item, not the first fragment. For caption-clock inputs that marks the final subtitle's visible onset, not acoustic completion. If the evidence is incomplete, omit the optional role. Older receipts remain valid against their exact original request and target for single-cue evidence only.

#### Opening visual evidence only

Use `template-opening-evidence -template <local-reference> -artifacts <private-CAS>` for the first 25 seconds. The fixed-rate luminance scan proposes cut, layout and motion candidates, excluding the bottom caption band from scoring only. Ordered evidence images retain the whole picture and record exact normalized 30 FPS frame ordinals. Give an approved visual reviewer only `.prompt` and the referenced JPEGs in their specified order. No visual observation proves unsampled motion, author intent, source words or a narrative role; use explicit unknowns.

Replay with the same local reference and CAS plus `-request <saved-request> -response <offline-receipt>`. The host remeasures and checks the source, image hashes and fixed prompt. A raw digest is not a signature from a reviewer. This command creates neither a render nor a SQLite registration and does not replace the existing production reference profile.

#### Fusing a verified opening

Use `template-opening-fuse` with the exact local reference, private CAS, reviewed C1 request/receipt, current B2 receipt, and an editor-approved clock record (`agentfactory.approved-template-opening-clock/v1`, exact reference and normalized target SHA, approval `editor_approved`, approved target). Caption-clock input is an editorial observation, not acoustic alignment. The host independently checks the visual evidence, role binding and ordered presentation; absent or insufficient roles remain unknown. Save the returned `registration_ref` separately and pass it to `template-rule-register -narrative-fused` on a new explicit version. This doesn't modify earlier versions or certify unseen motion. The production director receives only transferable opening roles; an opening model must use target facts/timing and exact approved target assets, never reference materials.
