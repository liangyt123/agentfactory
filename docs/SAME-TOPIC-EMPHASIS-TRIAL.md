# Same-topic emphasis preview

The normal production catalog and StepHarbor workflow stay unchanged. This is
an opt-in research handoff: a frozen hypothesis, reference replay receipt,
measured operating parameters, and an isolated SQLite snapshot. It is not a
new general-purpose law, and it cannot authorize formal production.

## Export a locally measured candidate

`tools/video/template_emphasis_trial.py export` requires the independently pinned
explanation digest, its frozen replay result and holdout plan, the matching
geometry scan, the private StepHarbor training evidence, and an existing
`learned_recipe` database. Do not give those research assets to generation.
The exporter assembles the existing typed rows unchanged into a new
`*.trial.sqlite`, then adds a scoped, checksummed `same_topic_template_trial` row.
An existing output is never updated. The export receipt pins the new snapshot.

The measured example is a buildup followed by two successive emphasis
lines on the same backing, not a universal rule for any reveal. The same idea
was said earlier using ordinary captions; no independent later positive of
this specific style was established. Timing and colors are descriptive hints
from the local training replay; colors are composites, not original layer
opacities. No source frame clocks, target dialog, or assets enter the action.

## Read only the operator and preview parameters

```sh
python3 -B tools/video/template_emphasis_trial.py read \
  --db /path/to/rabbit-debt-r1.trial.sqlite --expect-db-sha "$PINNED_DIGEST" \
  --mode same_topic_trial --template-id rabbit_debt_explainer --revision r1 \
  --topic us_debt_holder_structure --intent linked_questions
```

The source example's meaning organizes a subject then a predicate. The
`linked_questions` option is an explicitly enabled same-topic **adaptation** of
the shared two-beat presentation, not a claim that these semantics were
observed in the template. Without `--allow-linked-questions` at export, only
`subject_then_predicate` is eligible. In both cases the director gets only the
typed operator, palette and timing hints and must determine text and clocks from
the fresh narration. The selector is explicit operator intent, not a detector
or a proof that the underlying input is in scope. Callers must determine that
independently. Unknown topic, version, intent or altered snapshot causes
abstention (exit 2); it never falls back to a trial row in ordinary production.

Contract tests: `python3 -B -m unittest discover -s tools/video -p test_template_emphasis_trial.py`.
The fixture suite tests storage isolation and eligibility; it does not claim
perceptual fidelity, generation success, or successful transfer to another topic.
