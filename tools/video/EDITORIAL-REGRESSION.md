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

## Optional SkillOpt proposal loop

Use [SkillOpt](https://github.com/microsoft/SkillOpt/tree/e4bdc5eab562a902f6b983af60682a902f3d09ee)
in a separate Python environment. Install from that pinned Git checkout for proposals. The default provider needs a
host able to answer the file handoff, not a second locally running model. The adapter calls the upstream failure analyst and
strict-improvement gate, not a replacement optimizer. Ordinary production and
CI do not install SkillOpt or call an optimizer. Do not expose this CLI as a
Studio endpoint.

1. Keep the current Skill file unchanged. Prepare a private training manifest
   with `schema: agentfactory.skillopt-editorial-train/v1`,
   `skill_sha256` (UTF-8 SHA-256 of the current Skill), and `cases` of
   `id, split: train, instruction, answer, failure`. Include **only reviewed,
   sanitized summaries of planning failures**. Do not include raw transcripts,
   media, credentials, holdout cases, source paths or deployment logs. Run the
   optimizer through the default AgentFactory host file handoff, or explicitly
   select a locally authorized server. Give the optimizer only the training
   input; store holdout artifacts separately. Output is a candidate only.
2. Independently run the **same** AgentFactory workflow with the pinned
   baseline and candidate text, with the same model, source/caption clock,
   template and decoder settings. Save the actual outputs in the grader's
   directory. The bridge does not trigger these production rollouts for you.
   Keep the grader manifest and outputs trusted and read-only to the
   optimizer; the tool does not cryptographically attest who ran a rollout.
3. For grading, prepare a separate manifest with
   `schema: agentfactory.skillopt-editorial-holdout/v1`, `split: holdout`,
   `baseline_skill_sha256`, `candidate_skill_sha256`, and `cases` with
   `expectations`, `baseline: {paragraph, plan}`, and
   `candidate: {paragraph, plan}`. All paths are relative to the manifest.
   Use distinct sources and keep whole topics out of training. Do not change
   expectations after seeing outcomes.
4. The native gate requires a better hard pass rate; AgentFactory additionally
   rejects **any** known-good check becoming bad, even if the average
   improved. Success here only admits separate real-render review. Nothing
   writes into SQLite, merges or promotes a Skill.

```sh
# Default: issue a private, typed AgentFactory decision and exit 75 if pending.
python3 tools/video/skillopt_editorial.py propose \
  --skill baseline.md --training train-failures.json \
  --decision-dir reflection-01 --output candidate.md

# The authorized host reads request.json and returns only the requested JSON
# object. Use the existing AgentFactory writer to bind it to the reviewed bytes.
agentfactory decision-submit -request reflection-01/request.json \
  -request-sha256 REVIEWED_DIGEST -reviewer HOST_LABEL < result.json

# Reissue the same propose command to consume that response, without a model call.
# To opt into the local backend instead, replace --decision-dir with:
# --provider local --endpoint http://127.0.0.1:11434/v1 --model YOUR_LOCAL_MODEL

# Run as the separate grader after both sides have actual replay outputs.
python3 tools/video/skillopt_editorial.py verify \
  --baseline baseline.md --candidate candidate.md --holdout holdout/manifest.json
```

External mode shares the existing AgentFactory decision envelope and submit
contract. It does not auto-dispatch MCP/ACP, start an independent agent job,
or infer an authenticated model identity from the reviewer label. An absent
response stays pending; a stale or wrong-shape response, or changed input in
the same directory, is refused without falling back to a model.

## New-media gate (end of the candidate loop)

For a candidate that may proceed past offline planning checks, run
`skillopt_editorial.py verify-media` on a frozen, private manifest. Or pass
`--agentfactory`, `--media-holdout`, `--media-holdout-sha256` and
`--media-output` to `propose` to run the same gate immediately after the
typed host reply produces a candidate. No workflow or renderer is recreated:
the gate calls fixed-rule `video-produce` from fresh output directories with
the candidate Skill digest, followed by `video-skill-verify`, which reuses
the Studio delivery gate. It cannot use a prepared storyboard, resume data,
or skip audio review. Lack of a verified file is a rejection, not a tie.

The manifest schema is `agentfactory.skillopt-media-holdout/v1`. Its
`tools` object names the existing local `model_dir`, `python`,
`hf_executable`, `hf_entry`, and the explicitly authorized
`decision_mcp` configuration. Its `holdout` list contains fresh cases with
`id`, `source`, `source_sha256`, `rule`, `rule_sha256`, `rules_db`, `cas`,
and `language`. Paths are absolute and controlled by the operator. The
manifest stays outside optimizer input. Each accepted movie must bind the
held-out source and exact Skill; the output is probed as media and its SHA is
rechecked. Only all-passing cases write the private `accepted-skill.md` and
`acceptance.json`. The command does not write a production template version
or publish externally. Production and grading decisions still require a live
authorized decision provider.

```sh
python3 tools/video/skillopt_editorial.py verify-media \
  --agentfactory /absolute/agentfactory \
  --candidate candidate.md --holdout /private/holdout.json \
  --holdout-sha256 FROZEN_SHA256 --private-output /private/fresh-evaluation
```

### Evidence-bound follow-up after a rejected render

A score or a failed gate name cannot trigger a Skill edit. The director
joins the exact SQLite template version, approved target speech, paragraph
treatment and sampled development-render verdict. A failed visual relevance
review over an actual presenter-only scene can be analyzed only if the
matching paragraph itself selected presenter-only and the template has
conditional visual routes. If the plan already selected a visual, its
failure belongs to sourcing, compilation, or rendering; no planning edit
is proposed here. A rhythm-only or infrastructure failure is also not
sufficient evidence.

The private authorized host receives only the conditional template
structures, the measured mismatch, and up to two matched approved captions
per window. It must abstain if those words do not support the rule or the
current Skill already covers it. No media, full transcripts, model review
prose, filenames, or blind-test answers are sent. Code 75 means a private
reply is pending; repeating the command resumes reflection without
rendering the original media again.

`--recovery-holdout` and `--recovery-holdout-sha256` freeze the independent
retest. It must use different source media and the same exact template
selector and digest. A recovered candidate is scoped to that template;
it never changes the shared or published Skill.

### Fixed-rule production failure hook

Quality rejects leave an immutable, private `skillopt-required.json` and
the exact baseline Skill in the failed run directory. The terminal hook
does not forward private transcripts or attachments. A mere interruption
without a quality verdict remains resumable; an adjudicated rejected
order cannot resume its old fine plan. Passing orders do not run SkillOpt.

For the installed application, configure `AF_SKILLOPT_ENTRY` once with an
absolute path to the trusted `tools/video/skillopt_editorial.py` and make
the already-pinned SkillOpt package available to the configured Python.
The hook invokes `recover-production`; the authorized text decision
bridge can consume one digest-bound request, otherwise the private request
waits for the existing host. Missing runtime reports `awaiting_provider`.
Non-planning failures still get a task; if the relevant stage lacks grounded
feedback, it is explicitly blocked rather than incorrectly modifying the
paragraph Skill.

The optimizer, independent regression and new-media acceptance never
replace the baseline automatically. Even when independent checks pass,
a required original failed-case replay that is not yet wired stays at
`awaiting_failed_case_recheck`. Neither a candidate nor its receipts
turn a rejected order into an accepted delivery.

## Frozen native before/after regression (no rendering)

This is an opt-in Go comparison of two actual AgentFactory source trees. It
complements the plan-inspection helpers above and does not run SkillOpt. Use
the Go version pinned in the suite file, a populated local module cache, and
local Git revisions. The M1 suite pins the earlier `35ed090` product tree
and the product tree after the M1 material handoff and decoded-pixel guard.
The YAML gives the exact trees. An offline Git replay with identical trees
is accepted, and its actual commit IDs are recorded in the report.

```sh
bash tools/video/skill-regression.sh BASELINE_REV CURRENT_REV \
  CASE_YAML FIXTURE_ROOT NEW_REPORT_JSON
```

For a non-private run use `tools/video/skill-regression/synthetic.yaml` and
`.` as the fixture root. For the real chip run use its private case YAML and
restored local input root; do not put the manifest, media, or populated CAS in
Git. The suite pins the Go version, both Git trees, the exact project/SQLite/
roughcut/coverage reference bytes, caption and coverage CAS objects, and a
digest of the sorted CAS filenames (each stored object is also verified).
Every run compiles a detached archive of each tree with the same test-only
probe and a small adapter for the two native versions. It stages verified
private data into temporary copies and invokes neither ASR, providers, nor
an encoder. Go dependencies are resolved offline.

The exit code checks whether the declared outcomes were reproduced, **not**
whether the edited video passed. The report preserves expected and actual
evidence, with `pending` for absent playback and `unsupported` for identical
decoded pixels after lossless re-encoding in the historical baseline.
The M1 product gate must reject this fixture. A compiled positive cut is only
a program check, not proof of edit quality at normal playback. Do not use this
historical suite as a holdout or to promote a Skill.
