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
