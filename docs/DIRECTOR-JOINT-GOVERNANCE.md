# Experimental joint wipe/caption governance

The existing StepHarbor `director-skill-cycle` and `director-skill-monitor`
accept a separate experimental catalog scope `synthetic-wipe-caption-joint/v1`.
Use a **new private catalog**, a trusted absolute CJK font (same bytes during
qualification and production), and a suite with `"joint":true` and no `context`.
Do not mix this scope with existing global or contextual wipe catalogs. Only
post-transition caption composition is admissible; the pre-overlay arm from
`director-joint-cycle` remains a negative control, not a production option.

Qualification renders and decodes baseline/candidate pairs using the existing
joint probe and verifies coverage geometry, minimum new-caption visibility,
and old-caption ghosting. The existing Go `DecideRuntimePairs` checks each
held-out pair; improvements cannot compensate for individual regressions.
Reconciliation re-decodes the actual files before the catalog's atomic head
update. The provider and font are bound to runtime identity. A changed runtime
requires requalification in a new catalog; do not migrate old evidence by hand.

Example suite (choose unused seeds; basis SHA must refer to actual research):

```json
{"joint":true,"development":[{"seed":20101,"pace":"linear"},{"seed":20102,"pace":"linear"}],"holdout":[{"seed":20103,"pace":"linear"},{"seed":20104,"pace":"linear"}],"proposal":{"schema":"agentfactory.transition-proposal/v1","baseline":"smooth-v1","hypothesis":"compensate diagonal coverage with captions above transition","basis_sha256":"REPLACE_WITH_ACTUAL_64_HEX_SHA256","control_points":[320,500,680]}}
```

```sh
agentfactory director-skill-cycle -catalog /private/joint-catalog \
  -suite /private/suite.json -output /private/run-1 \
  -provider /absolute/tools/video -python /absolute/python -font /absolute/font.ttc
```

For rollback use `-rollback-test` with fresh holdout seeds, empty development,
and no proposal. For a monitor job use `{"mode":"qualify","suite":{...}}` or
`{"mode":"regression","suite":{...}}` in the trusted inbox and pass the same
`-font` to `director-skill-monitor`; monitor binding includes the font hash.
The existing checkpoint/resume protocol applies. Keep all receipts private.

To consume the experimental combination, set `technical_skill_catalog` in the
normal initial director state and use the same font. Do not manually set
`technical_skill_pin` for a new run. The compose stage binds the immutable
catalog snapshot, qualification evidence, wipe profile and caption order.
The renderer's existing post-overlay order remains fixed. Resuming from a
completed compose checkpoint uses its old snapshot even after catalog rollback.
Cache keys bind the entire pin. All outputs remain candidates.

Scope: this qualifies one **technical** combination on synthetic encoded
fixtures; the pre-overlay arm cannot be promoted. The slow-ease regression
suite challenges the global experimental combination, not an automatically
learned scene route. It does not qualify editorial quality, automatic scene
classification, all heterogeneous skill interactions, real-media generalization,
or true template reconstruction. Production may use it only by explicit opt-in.
