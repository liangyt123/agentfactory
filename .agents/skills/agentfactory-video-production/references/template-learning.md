# Learn and register a reusable template

Read this only when a fixed reference rule is missing or needs a new version. If the requested rule already exists, resolve its immutable version and verify its artifacts instead of reanalyzing. Exploratory mechanism research belongs to [agentfactory-research](../../agentfactory-research/SKILL.md).

## Reference-to-rule handoff

- Keep raw reference media in authorized storage, separate from target production. Measure cadence, framing and observed editorial functions; describe what the evidence shows, not supposed author intent or implementation.
- Before persisting a mechanism, record the observable trigger, intended narrative function, visible sequence/continuity, counterexample or scope limit, and missing/unobserved dimensions. Do not infer motion or audio from isolated stills. A single supporting example does not establish transfer across topics.
- Analyze separately, register a new explicit `name@version` in the private template-rule SQLite, then use `video-produce -template-rule name@version` with that database and CAS. Do not also pass `-template`. Use the exact resolve workflow in [the production runbook](../../../../docs/AUTONOMOUS-VIDEO.md).

### Optional executable template style

After the reference evidence is reviewed, `template-rule-register --style-package` can register a **new** explicit name/version with executable style. Quote neither the reference topic nor its clock in the target. Use the resolved style and exact digest on both planning and replay. Registration fails if no narrow, reviewed style mechanism can be projected; do not change an old selector's bytes.

- **Asset:** Require the target's approved words in their verified order and timing. The initial host-owned route draws a labeled schematic from approved named stages; it does not claim real footage or automatically fetch a lookalike. If the narration negates a relation or never supports it, leave that unselected relation out. If editorial planning has already selected a required visual, missing material, reveal, or layout support blocks the beat; do not silently choose a presenter fallback.
- **Colors:** Report roles (background, primary form, body text, accent), not sampled skin/pixel colors. Use the deterministic readable fallback if intended foreground roles do not all meet 4.5:1 over the actual opaque background of the diagram.
- **Continuity:** Retain the observed cut by default when the reference evidence describes a cut. If explicitly requested, `--ease-presenter-handoff` stores a separate editorial override in the new version. It is not evidence that the reference eased. The timed compiler uses one continuous source video and safe contained framing, not guessed face crops or crossfaded duplicates. A change of topic may cut. Do not claim a same-source reproduction without the original reference sources/layers.

### Opening-group registration

Register a new immutable version with `template-rule-register -narrative-evidence`. The `agentfactory.reference-opening/v1` manifest binds the exact reference digest and four ordered, reviewed image CAS refs: claim, reported claim, reframe, viewer stakes. Optional `-narrative-images` imports files named by their bare SHA. Keep the reference transcript, timestamps and asset names out of the transferable rule. Other mirror groups and empirical motion timing remain unrecorded.

#### Opening visual evidence only

Use `template-opening-evidence -template <local-reference> -artifacts <private-CAS>` for the first 25 seconds. The fixed-rate luminance scan proposes cut, layout and motion candidates, excluding the bottom caption band from scoring only. Ordered evidence images retain the whole picture and record exact normalized 30 FPS frame ordinals. Give an approved visual reviewer only `.prompt` and the referenced JPEGs in their specified order. No visual observation proves unsampled motion, author intent, source words or a narrative role; use explicit unknowns.

Replay with the same local reference and CAS plus `-request <saved-request> -response <offline-receipt>`. The host remeasures and checks the source, image hashes and fixed prompt. A raw digest is not a signature from a reviewer. This command creates neither a render nor a SQLite registration and does not replace the existing production reference profile.

#### Fusing a verified opening

Use `template-opening-fuse` with the exact local reference, private CAS, reviewed C1 request/receipt, current B2 receipt, and an editor-approved clock record (`agentfactory.approved-template-opening-clock/v1`, exact reference and normalized target SHA, approval `editor_approved`, approved target). Caption-clock input is an editorial observation, not acoustic alignment. The host independently checks the visual evidence, role binding and ordered presentation; absent or insufficient roles remain unknown. Save the returned `registration_ref` separately and pass it to `template-rule-register -narrative-fused` on a new explicit version. This doesn't modify earlier versions or certify unseen motion. The production director receives only transferable opening roles; an opening model must use target facts/timing and exact approved target assets, never reference materials.

## Export the learned template's workflow Skill

After registration, use the actual pinned SQLite selection and local CAS:

```sh
agentfactory template-workflow-skill -template-rule-db /private/rules.sqlite \
  -template-rule name@version -artifacts /private/rule-cas > /private/workflow-skill.json
```

This exports the exact verified version's ordered general Skill steps, role/visual routes, required checks and remaining unknowns. A presenter-only route does not need sourcing; if the target semantically selects a graphic route and a necessary visual is missing, route the gap to asset preparation instead of silently falling back. Do not invent a new route to match the reference or use the reference media, captions or cutpoints in the target workflow. Keep the projection schema and rule digest together. The opt-in director reads the same projection in its existing decision packet; the manifest is not executable code or a new permission to run workflows.
