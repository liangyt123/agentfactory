# Research director checklist, plan gate and execution confirmation

The opt-in same-topic Python adapter has two checkpoints. This does not alter
the formal StepHarbor graph, the default renderer, the LLM director, or SQLite:

1. `infer_replay_relation.py --research-handoff-proposal` freezes a structured
   target checklist **before** inference. It records audience goals, claims
   that must survive, the qualifying asset binding, permissible hard cuts, and
   the missing-asset policy. The exact checklist SHA is part of the inference
   receipt and is passed unchanged to the deterministic picture planner.
2. The planner explicitly consults that checklist before computing effective
   lanes. A `retain` request preserves an existing verified bridge. If the
   bridge is unavailable, the planner cannot silently replace the required fact
   with a full-screen presenter. A plain hard-cut permission does not remove
   a verified bridge. Only the separate typed boundary option
   `"direction":"end_previous_layer_before_next"`, on a compare-to-document
   hard cut with **no** retained claims, selects a release. It is checked
   against the natural boundaries of this target's live plan. No original
   frame coordinates are used.
3. Before opening decoder/encoder pipes, the gate emits
   `director-plan.json` (planned lanes only) and `director-preflight.json`
   (pass or machine-readable findings). Claim/asset pins, timing, caption safe
   geometry and deliberate cuts are checked without another model call.
   `--research-handoff-asset` names each input byte source represented in the
   declared lanes. Do not pass the original template as an input. For valid
   plan-only runs, `--research-handoff-plan-only` returns without encoding.
4. After encoding, `relation.json` is still the only execution receipt, linked
   to the checklist and plan report by SHA and matched to projected frame
   counts. It does not claim aesthetic quality; check ordinary subtitles and
   visual pacing separately. The offline `check_scene_handoffs.py` can also
   audit historical receipts and never presents them as planned decisions.

## Measured same-topic controls

The restored 58.70-second target and a hash-pinned target-side proposal were
used in all ordinary paths. Valid research rendering gave the previous
1761-frame output byte-for-byte. The old containment code, with other inputs
unchanged, was blocked before an MP4 opened: host fallback [1188,1192) and
unretained prior explanation [1188,1197). Leaving out the first document's
evidence pin also blocked before encoding. Deliberate narrator setup and
closing hard cuts were accepted. Same current planner, alternate per-target
checklists: merely permitting a cut retained the 340-frame containment lane;
explicitly directing release selected 336 frames instead. Those last two
checks were plan-only. This is a real target-specific comparison, not a
measurement of generic recall or false-positive rates.

The older Go audience and narrative structures, and the Python v6 proposal
validator, remain separate. A future Go/StepHarbor integration can reuse
the same two checkpoints, rather than adding another model or a parallel
editorial verdict.
