---
name: agentfactory-video-storyboard
description: Turn approved AgentFactory narration, rhythm and visual assets into a typed storyboard. Use when shot slots are ready or a signed-off scene needs a bounded revision; do not source assets, change the clock or perform delivery review.
---

Use the current runtime request and its reviewed_paragraph_visual_plan when present. Preserve each accepted viewer goal across slots, using actual staged assets and word evidence. A required progression must use the same approved exhibit throughout the required span; one unrelated insert or a presenter-only slot cannot replace it. [Rhythm](../agentfactory-video-rhythm/SKILL.md) supplies when to hold, advance or switch; [assets](../agentfactory-video-assets/SKILL.md) supplies what may be shown and when. Neither authorizes extra claims or changes host-owned spans.

Read only the selected director contract: [v2](references/audience-director.v2.md) for `-director-skill`, [v1](references/audience-director.v1.md) for the existing legacy fixed-rule route. Return one typed design per assigned slot. Describe the relationship visually without duplicating the full caption. Keep the speaker and caption safe areas clear. If a required exhibit lacks material, legal read time, carry or renderer support, stop before scene selection and route back to the responsible stage. Empty layers are valid only for intentionally presenter-led or optional slots.

Use `agentfactory decision-submit` for an issued file handoff, with its exact request hash. On a revision, do not reuse a response for a different rule, provider, asset set or prompt, adjust an approved word boundary, or re-plan unaffected scenes. A validated storyboard is not a rendered or editorially approved video.
