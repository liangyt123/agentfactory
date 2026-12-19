---
name: agentfactory-video-storyboard
description: Turn approved AgentFactory narration, rhythm and visual assets into a typed storyboard. Use when shot slots are ready or a signed-off scene needs a bounded revision; do not source assets, change the clock or perform delivery review.
---

Use the current runtime request and its reviewed_paragraph_visual_plan when present. For YAML projects this is the generated, validated handoff from the stored YAML plus the locked assets; do not author or replace it here. Preserve each accepted viewer goal across slots, using actual staged assets and word evidence. A required progression must use the same approved exhibit throughout the required span; one unrelated insert or a presenter-only slot cannot replace it. [Rhythm](../agentfactory-video-rhythm/SKILL.md) supplies when to hold, advance or switch; [assets](../agentfactory-video-assets/SKILL.md) supplies what may be shown and when. Neither authorizes extra claims or changes host-owned spans.

Read only the selected director contract: [v2](references/audience-director.v2.md) for `-director-skill`, [v1](references/audience-director.v1.md) for the existing legacy fixed-rule route. Return one typed design per assigned slot. Describe the relationship visually without duplicating the full caption. Keep the speaker and caption safe areas clear. If a required exhibit lacks material, legal read time, carry or renderer support, stop before scene selection and route back to the responsible stage. Empty layers are valid only for intentionally presenter-led or optional slots.

Use `agentfactory decision-submit` for an issued file handoff, with its exact request hash. On a revision, do not reuse a response for a different rule, provider, asset set or prompt, adjust an approved word boundary, or re-plan unaffected scenes. A validated storyboard is not a rendered or editorially approved video.

For a coverage-bound project, preserve the director's anchored coverage IDs and the required channel. The program independently derives each receipt from the actual compiled subtitle or image and scene interval; a listed ID alone does not satisfy coverage.

For each YAML handoff, realize the named retained layer, trigger word or cue,
first visual change, and outgoing clear frame in the actual storyboard. In an
existing bound inset progression keep the same exhibit backdrop, subject and
presenter composition while changing only the approved foreground state.
Do not replace its composition and call it continuous. When the subject really
changes, show the new composition or deliberately return to clear presenter
without stale evidence. A slot boundary between identical compositions is not
a hard cut; neither are an entry fade or an exiting layer that remains active.

For an explicitly selected continuous foreground ledger, follow [this evidence-surface contract](references/continuous-foreground-ledger.yaml). On a factual insert, keep the same camera, visible presenter and room before, during and after the verified numeric window. Scope the scrim to the foreground copy; never cut the speaker into a top half or reserve an empty dark panel during a proof gap. Only decorative cues may animate at a word-bound reveal, not facts or their required reading time.

When an opening physical motif is required before the first native table, read
[opening-to-table acceptance](references/opening-motif-first-ledger.yaml).
Establish a sourced visible object in a coherent space, then bring in the first
table as evidence in that space. A floating image above the presenter or a
brief macro that cuts to an unrelated room does not satisfy that requirement.
Keep one presenter source clock; a visual inset cannot play its own timeline.
