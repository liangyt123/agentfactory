# Independent editorial regression

The production hooks check whether the requested visuals were scheduled and
drawn. Do not use the producer's own list to decide whether it asked for enough
visuals in the first place.

1. From the reference evidence and the target narration, make an independent
   review case before testing a new candidate. Choose semantic windows (e.g. the
   cited claim), not the reference's absolute timestamps or a cuts-per-minute
   quota. Mark intervals where a deliberate presenter hold should pass too.
2. Keep those review criteria and any held-out case outside planner inputs. A
   case has schema `agentfactory.editorial-regression-case/v1`,
   `source_sha256`, `caption_clock_sha256` (from `clock(plan)` in this tool),
   and `expectations` entries: `id`, `kind`, `start_frame`, `end_frame`
   (exclusive), `min_frames`, `reason`. Supported kinds are
   `supporting_visual`, `eased_presenter_handoff` (the current compiler's
   presenter continuity primitive only), and `intentional_presenter_only`
   (requires zero supporting visual frames; not a face or pose verifier).
3. Run `python3 tools/video/editorial_regression.py --plan edit-plan.json --case case.json`.
   Exit 1 is an editorial mismatch, exit 2 is invalid or incompatible input.
   Inspect the failing time windows and classify the cause: missing rule,
   slot, asset, or renderer support. Fix the responsible stage rather than
   adding decorative shots or loosening the case. Repeat on the frozen case
   plus a separately held-out topic before promoting a workflow version.
4. Case files may contain private source-clock bindings and editorial notes;
   do not commit real case files or media to the repository. Keep the ordinary
   CI fixture synthetic.

This is an offline, plan-level regression, not a publish gate or a blind
transfer run. Overlapping layers count once; titles, number overlays made
of text, and hard cuts do not count as supporting imagery or eased handoffs.
A passing result still needs rendered evidence, factual relevance, and visual
review. The current tool does not judge all kinds of transitions or style.

## Planning Skill and hook regression together

The planning Skill declares its trusted hooks in its sibling
`regression-hooks.json`. Configure the case with a
`paragraph_caption_sha256` copied from the independently approved paragraph
caption clock; this is separate from the offline compiled-plan clock above.
Use the real stage outputs as inputs:

```sh
python3 tools/video/planning_skill_regression.py \
  --paragraph paragraph-visual-plan.json --plan edit-plan.json --case case.json
```

This shows whether the Skill omitted a required cue window, or whether a
declared window/tracked handoff was not realized in the compiled storyboard.
A reference for a transition does not confer renderer support; test the exact
handoff kind separately and do not replace it with an unrelated effect to pass
the case. This tool executes named checks only, not commands from a learned
template. It is intentionally independent of the live production prompt and
does not itself invoke a model, source assets or render.
