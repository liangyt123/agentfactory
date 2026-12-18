---
name: agentfactory-video-planning
description: Plan the editorial structure of an AgentFactory video from approved narration and transferable reference evidence. Use before timing, sourcing and shot design to decide the audience questions and dependencies; do not assign cuts or approve assets.
metadata:
  regression-hooks: "regression-hooks.json"
---

1. State what the viewer should understand by the end and what needs to be established first. Break the approved narration into spans that answer successive audience questions. Cite the cue range behind each span; do not invent a hook, example or relation the source does not support.
2. For each span name its job (e.g. frame the question, explain a relationship, compare, show evidence, resolve), what must remain from prior spans, and what the viewer cannot yet know. Treat negation and uncertainty as part of the claim. Use the reference only for transferable editorial methods.
3. Decide the treatment of every span: `presenter` with a concrete editorial reason, `required_images` with exact cue IDs, what each picture must explain and minimum reading time, or `required_progression` with the same family across adjacent reveals. Replaceable artwork is not an optional slot. Provide a justified `cut`, `hold_presenter` or `reveal_exhibit` for every paragraph boundary. Do not require unsupported effects or reveal facts ahead of narration.
4. Before finalizing, do a **cue-by-cue visual obligation pass**, including the opening. If a visual reference uses supporting evidence for successive claims and the target introduces distinct subjects or claims that viewers need to distinguish, give each applicable cue its own required evidence slot (or supported state within a progression). Do not combine them under one presenter beat just because the narration already has readable numerical text. A title or an emphasized number does not substitute for a picture that explains what it refers to. Keep presenter-only for justified framing, a question before the answer, attribution, or a release; do not use this to bypass required sourcing. If one subject carries into the next beat, preserve its visual anchor and specify the supported handoff. If the reference needs continuity that the current handoff types cannot express, record a renderer-capability gap for regression; do not claim that a hard cut is an eased transition.
5. Pass these reviewed cue ranges and goals downstream, bound to the target source, caption clock and rule version. Give the [rhythm Skill](../agentfactory-video-rhythm/SKILL.md) the ordered spans and subject continuity; give the [assets Skill](../agentfactory-video-assets/SKILL.md) only the visual needs that matter. The [storyboard Skill](../agentfactory-video-storyboard/SKILL.md) selects actual framing and placement after both inputs are ready.

Before evidence-directed authoring the runtime loads [whole-film must-cover extraction](references/whole-film-coverage.md) independently of the director. It authors an independent YAML inventory of approved-source anchors and required realization channels. The runtime locks its original bytes by SHA-256; the director YAML can only cite that reference.

For an evidence-directed project, the runtime loads [native YAML authoring](references/author-project-yaml.md) for the local `director-project-yaml` decision. Author the YAML body there; the output JSON envelope is transport only. The renderer's typed plans are compiled, not handwritten. An existing pinned SQLite YAML project skips reauthoring without skipping validation.

For the earlier non-project route only, use the paragraph handoff described in [target preparation](../agentfactory-video-production/references/target-preparation.md). If its required relationship cannot be shown with verified words, approved material, adequate time, or supported layout, report a blocker rather than downgrade to the presenter. Reuse matching approved preparation. If the source does not support a beat or a necessary visual is unavailable, record the missing evidence rather than making up a plan. For supported opening-group tasks use the optional `template-narrative-plan` workflow in [target preparation](../agentfactory-video-production/references/target-preparation.md); it produces a bound plan, not a render or a new orchestration stage.

Use the configured [regression hooks](regression-hooks.json) against the frozen, independent review case before promoting a revision. The hook runner checks the planner handoff separately from the compiled timeline. A missing cue slot is a planning Skill failure; a slot present in the plan but absent from the timeline is a downstream handoff failure. Keep held-out expectations out of the model request. Do not mark a revision accepted from formatting, cut counts or a successful render alone.

Actual document comparisons require the [program-composed evidence route](../../../docs/DOCUMENTARY-COMPARISON.md). Keep the two earlier approved cue excerpts and original page crops bound to their exact sources. Never substitute a schematic for documentary comparison.

When a versioned evidence study is selected, use `source_evidence` slots with a typed job: forward target, reported result, operating metric, index definition, or period comparison. Keep publisher, period, exact original row, amount/scope and emphasis separate. Narrow or stop for missing source proof; never call evidence an ordinary explanation card or place a later claim on an earlier cue. Use the selected opening hold/reveal/return, not a borrowed transition.


## Director handoff before evidence-led production
For every paragraph commit to the viewer's state on entry, one new thing
they should understand, and what remains readable at the cut. Record each
moment against its exact spoken cue; independently verified source jobs
must align with their own company, period and actual-versus-target role.
Never count a fully different graphic as readable only because it was
visible. If the final spoken cue is short, keep an already readable diagram
and let the unchanged caption carry the last term rather than flash a new
panel. This needs a pinned, same-topic adjacent-cue approval. Verify the
opening, explanatory payoff, and closing in the 360-pixel composition before
a full render. These are evidence and layout checks, not a claim about
retention, audio listening, or taste.

## Evidence-project authoring handoff

For a witnessed evidence production, fill one `agentfactory.video-project/v1`
YAML document. Do not author a parallel paragraph JSON or embed executable
content. Use the existing typed paragraph fields. Add an exact
`project_proof` to each audience moment: `asset: not_applicable` for a
presenter/caption-only continuation, `illustration` for a separately approved
diagram, or `primary_source` with matching original publisher, URL, period
and unit. A comparison also pins its prior period. Register the document as an immutable SQLite YAML revision and run by its
pinned name and digest; preserve the required YAML template and evidence-study
version pins. Use the approved asset
library, word-reveal and continuity CAS references in the envelope.

Visual moments pin open frame, uninterrupted stable interval, exit frame and
exit kind (hard_cut, same_scene, end_of_clip, or a witnessed dissolve). Count
only the non-moving, fully readable interval, never entry/exit animation, and
use cue timing only when there is no word-dependent factual disclosure. If
there is not enough time, change the plan rather than invent a longer cue.
`director-brief.txt` is a view generated from YAML; it is not a production
input or evidence of viewing approval. Keep evaluation fixtures out of the
authoring prompt.
