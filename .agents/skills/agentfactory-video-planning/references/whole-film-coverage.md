# Find the must-cover points before directing

Read the **entire approved narration** before any shot, candidate asset, or director plan. Identify the opening's question, each material change of explanation, its necessary evidence and qualifications, and the actual payoff. A number alone is not a point: preserve whose metric, what period and whether it is a target or observed result. Preserve comparison boundaries, uncertainty, and negation. For each point ask what a viewer would misunderstand if it were omitted.

Author a **single YAML document**, not a JSON object, a Markdown code block, or output intended for later conversion. Copy the supplied `exact_yaml_header` fields without changes, then append the `must_cover` sequence in cue order. The machine response carries exactly one field, `inventory_yaml`, whose string value is the YAML document you authored. The host validates and hashes those original YAML bytes. Do not assign IDs or compute hashes.

In YAML, a list item looks like this (format example only; use the actual input):

```yaml
must_cover:
  - cue: 0
    spoken_anchor: "an exact excerpt"
    need: "What the viewer needs to understand here"
    channel: caption
```

 Each has a zero-indexed `cue`, an exact unique `spoken_anchor` excerpt (maximum 24 characters), a concrete `need` (5–140 characters), and the minimum `channel`: `caption` if the approved spoken caption conveys the point without a new picture, `evidence` if the viewer must be able to read a genuine source, `diagram` if a supported visual relationship must be shown, or `licensed_photo` if the audience needs an actual object example. A photo is never a source for figures, causation, commercial relations or supplier claims. A photo may replace an adjacent licensed photo of the same locked topic with the same geometry exactly at the reviewed spoken edge. Never switch between a photo and source evidence as an internal layer replacement. Include independent evidence or the closing payoff even if no suitable asset has been prepared. Do not name a shot, supply a time, choose a renderer, repeat identical anchors, or invent a point the speech does not support.

The host assigns the IDs and locks this inventory before directing. A useful incorrect claim in the source can be identified only as a claim; this inventory is not a fact-check or permission to make a new graphic.


When a template editorial rule is supplied (native production), add **cue_intents**: one ordered record for every approved cue, starting at zero. Each record has cue, spoken_anchor (exact unique phrase), kind, and subject (the current audience question/visual idea). Same-subject continuation keeps the exact subject and requests no new asset. Use continue for a meaningful hold even if the speaker says “but” or “and”; do not classify from trigger words. Use replace_layer only when the current exhibit's foreground no longer explains the narration and the next visible state on the same backdrop (with only explicit same-subject continuation cues in between) is required. Name the outgoing concept in the prior subject context and the specific new picture in must_cover.need. Use new_scene when a different composition is necessary, including an intentional return to presenter. An action requesting a visual must also provide material_channel: diagram or evidence with a matching must_cover record and anchor; do not promise a non-existent asset or bury a changed affirmative claim in a caption-only tail. The planner decides what to substantiate, not layouts, fixed seconds, files, or asset bytes.
