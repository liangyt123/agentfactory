# Prepare the target

Read this when the target input, speech or captions are not yet approved. The source of truth is the actual private original and the locally approved cues; reference observations do not supply target facts.

## Verify source and clock

1. Bind the original, accepted rough cut, approved transcript/captions and word windows to the current target identity. Check checkpoint and decision receipts first; move on if the accepted inputs match.
2. Approve rough-cut decisions and disputed wording from source audio. Preserve complete takes and deliberate emphasis, numbers, doubt and negation. Do not turn caption-only timing or acoustic uncertainty into verified word evidence.
3. Hand the director only the approved target context and actual typed request. For file handoff, `agentfactory decision-submit` binds the exact envelope and preflights JSON without a second model call. Use source audio or ask only for genuine unresolved ambiguity; do not reopen accepted wording because a visual model chose a different spelling.

## Next steps

When target cues are approved, use the [planning Skill](../../agentfactory-video-planning/SKILL.md) for audience questions and narrative order. If the missing input is visual, use the [assets Skill](../../agentfactory-video-assets/SKILL.md). Continue with the [storyboard Skill](../../agentfactory-video-storyboard/SKILL.md) when there is an exact scene request.

### Fixed-rule director experiment

The explicit `video-produce -director-skill` fixed-rule experiment sends slots formerly reserved by subject-specific packaging heuristics to the existing decision provider. It preserves the measured/ordered source branch reservations and the typed response; it is not a change to default host reservation or a release/quality pass. Reuse verified rough-cut, rule and caption checkpoints only when their identities match. Plan a fresh storyboard; never rebind a previous storyboard/response from a different provider, rule, asset set or Skill revision. The v1 and v2 request/cache identities are separate. Do not treat the flag as a permanent operator choice: promotion should bind the Skill revision to a newly verified template revision. Do not assume another batch's choices or claim a cross-batch handoff from prose. Use only a typed host-validated handoff if the active request supports it.

### Optional opening-group plan only

For `template-narrative-plan`, provide approved **target** cues and word timing (or explicitly reviewed caption-only timing), approved local asset identities and a manually reviewed role list bound to `-target-digest`. For each role cite exact cue and word IDs; for a reframe also cite the prior reported cue, without changing its subject asset. An unselected reframe can be skipped. A selected role with a missing required asset must emit a sourcing blocker rather than a presenter fallback. Never infer the audience's stake solely from the topic. Mark reference evidence used only for a plan comparison as `reference-evidence-proxy`. This command produces JSON only: no model classification, rendering or video output.

#### Automatic role proposals, offline and plan only

Use `template-narrative-plan -target <approved.json> -auto-roles` to emit a request. Give an approved classifier **only** the `prompt` object (bounded opening cue aliases/text and a fixed instruction); do not send transcript clocks, SQLite/CAS evidence, asset records or the outer binding hash. The CLI never contacts a provider. The approved local/file transport must return a single strict receipt with schema `agentfactory.narrative-classifier/v1`, copied `request_sha256`, and `result: {status, roles}`. Each role has `role`, `cue`, the exact whole-cue `quote`, and, solely for a reframe, `related_report` and optional `preparation`. Use `no_match` with `roles: []` if the locally supported opening does not fit. The model judges the meaning; connective keywords are not required or sufficient.

Re-run the same input with `-auto-response <receipt.json>` and the normal rule/CAS flags. This binds proposals to the exact target clock and approved cues. Caption-only results carry caption evidence, not acoustically verified word IDs. A reframe needs the exact earlier report and exactly one approved local asset whose lifetime covers both shots; a missing or unauthorized required asset blocks the plan and only a legitimate no-match may return a speaker-only plan. Preparation may be audited but never reveals the pivot early. Missing/malformed receipts, taint and target mismatches are errors, not a valid no-match. The reviewed `-cue-roles` path remains available. This is a JSON planner, not a render or an autonomous model endpoint.

For an opening role that genuinely spans adjacent subtitles, `evidence` may list two or three complete approved cues in order, each as `{cue, quote}`. Observe `span_break_before` and `max_span_cues` when shown; don't combine separate beats or reuse a prior role's cue. Set the usual `cue` and `quote` to the **last** evidence item, not the first fragment. For caption-clock inputs that marks the final subtitle's visible onset, not acoustic completion. If the evidence is incomplete, omit the optional role. Older receipts remain valid against their exact original request and target for single-cue evidence only.

Reference evidence collection and fused rule registration are in [Learn and register the template](template-learning.md).

### Paragraph-to-visual handoff for exact private scene staging

Evidence-directed production uses [one versioned project YAML](../../../../docs/video-project.md). After independently reviewing caption timing and staging the relevant approved CAS material, use the runtime's native YAML author decision for a new revision or select an existing pinned SQLite YAML row. Do not prewrite paragraph JSON for this route. Only the host can lock source, rule, caption and asset identities; a blocked authoring response is not a plan.

The separate non-project fixed-rule route runs paragraph planning after approval of the caption clock and before asset staging or storyboard. The planning Skill assigns a viewer goal and visual obligation to every cue. If a reviewed plan already exists, provide -paragraph-visual-plan plus -paragraph-visual-sha256 and the node validates it instead of calling the model. The accepted recipe is written to paragraph-visual-plan.json and bound to the source, captions and rule. For a required progression, prepare assets and independent word/continuity approvals with the existing exact-cue image lane; missing stages stop before storyboard. The recipe is not permission to invent assets or run generated code.

Only that non-project route uses agentfactory.paragraph-visual-plan/v2 as authored input. Bind source, approved cue clock, and immutable rule. Choose presenter with a reason, required_images with named needs and cue holds, or required_progression with adjacent cues and a same-family proof. Every paragraph boundary names a supported entrance or join and its reason. A visual template cannot be planned as all presenter. The local before-storyboard hook writes editorial-asset-needs.json; approved asset files and independent spoken-anchor receipts are still required. The after-render hook checks every frame of required private images before editorial review. Start a fresh run for older planning evidence.

The host checks required family identity, word-bound ordered states, continuity, read time and the exact closing cue before scene decisions, and rechecks the same evidence on replay. If a required progression is unsupported or missing approval, report which beat failed and return to planning/sourcing. Noncontiguous required reveals and a final read/qualification interval still need executable, independently approved carry coverage; this flag does not extend an asset or make a plain renderer capable of a new layout. Without an explicit contract, normal fixed-rule production runs the planning Skill; historical/reference-only routes do not imply coverage. Forecast remains a separate advisory check when run, not an automatic additional model call.
