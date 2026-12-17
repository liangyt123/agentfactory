# Versioned template observations

A registered template rule may include five reusable editorial patterns in an
optional `rule.observed_patterns` projection. This is part of the immutable
`template_rules` row and digest, not a second store, a per-run scope receipt,
or an automatic Knowledge promotion. Existing versions without observations
retain identical payload bytes. No schema migration or new table is required.

```sh
agentfactory template-rule-add-observations \
  -template-rule-db ./private.sqlite \
  -base-rule editorial@previous -template-rule editorial@observed1 \
  -observed-manifest ./reviewed-observations.json -artifacts ./cas
agentfactory template-rule-inspect \
  -template-rule-db ./private.sqlite -template-rule editorial@observed1 \
  -artifacts ./cas
```

Use the source inference/research workflow or an independently reviewed
private evidence summary to populate the manifest. It has schema
`agentfactory.template-observed-patterns/v1`, the original `template_sha256`,
and `patterns: [{id, supports: [{level, evidence}]}]`. The `evidence` is a
hash/size/media CAS JSON reference for a receipt with schema
`agentfactory.template-pattern-evidence-receipt/v1`, the same source SHA,
`kind`, explicit `pattern_ids`, and an `observation` CAS JSON ref. Receipt
levels are `reference_observation`, `manual_experiment`, and
`production_compiler_fixture`. The reference-observation layer is mandatory;
the other two are independent and optional. A hand-built short or synthetic
compiler test cannot stand in for the original observation. Resolve/inspect
check bytes, provenance fields, and the derived candidate projection; they do
not independently judge the historical visual claim in the private summary.

The row stores only canonical transferable principles and support levels.
The content-bound manifest cites private observations, where reference
frames, media digests, and experiment specifics remain. It never uses those
times, graphics or example facts as the new script's data. The catalog is
candidate-only, with real-production and held-out-transfer status unverified.
The runtime director does not receive this section. A per-input independently
approved mechanism and an actual render acceptance step remain separate.

### Candidate-only continuity A/B

Use `template-continuity-trial-register` to replay an accepted first-pass
visual study and its independent, attachment-bound review. The typed
conversion is a separate learner output, not text matching: each edge names
adjacent still IDs and classifies the backdrop, captions and emphasis as
`same`, `changed` or `unknown`. No facts are filled from the reviewer's
comments. The trial compiler requires an accepted same-backdrop triple that
shows two different events: the captions change while emphasis stays, then
emphasis changes while captions stay. It does not infer speech, the exact
transition frame, continuous motion, or that every scene needs this design.

Both trial versions inherit the same verified base template. Registration
checks the reference still bytes against the base template's decoded first
minute; SQLite stores the new version and the content-addressed derivation.
A trial row is explicitly rejected as a fixed template for ordinary
`video-produce`.

Use `template-continuity-trial-render` with the exact **same** previously
verified, target-only editing plan, approved target audio, captions, images,
renderer, and an explicit pinned trial-version digest. It verifies the
applicability evidence again, then either ends each image at its own caption
or keeps it until the already-approved next image from the same family. It
does not create a frame-by-frame moving selection box. The renderer receives
no reference video; no trial output implies independent acceptance or
publication. An unrelated cue, new topic, or unverified assets must not
inherit the effect.

`template-continuity-trial-fuse` combines two registered arm proofs from the
same sampled reference. It deduplicates equal observations, fills unknown
layer states only from the other arm's accepted evidence for the same sample
edge, and withholds the candidate when either arm asserts a conflicting
known state. If combined and single-arm executable rules are identical,
report that they are identical; do not infer a new visual improvement
merely because the evidence provenance has changed.

### Paragraph director, within the existing storyboard Skill

For an isolated render trial, `template-continuity-trial-render` can also
take `-chapter-decisions` pointing to a new private decision directory. The
existing director Skill makes one paragraph-level choice from the already
approved asset family and target cues. No reference video is provided. A
separate decision checks the proposed carry against the actual staged
images and the approved cues; its rejection stops the trial before render.

The host preserves the existing reveal boundaries, compiles the fixed
exhibit-primary layout, and extends only the final approved image through
adjacent cues that explain how to read that same exhibit. The host refuses
to replace an existing scene with evidence, swallow another authorized
family, or use a small-card fallback. Unrelated shots, captions, assets
and the original audio are unchanged. Existing fixed-photo layouts and
ordinary production invocations keep their behavior. Both decisions and
their exact receipt hashes are recorded in the candidate render receipt.

For a layout-faithful trial, pass `-chapter-reference-layout` with an explicitly
reviewed `agentfactory.chapter-reference-layout/v1` contract, reference digest,
pinned resolved rule digest, and the exhibit/presenter geometry in per-mille
canvas units. Specify presenter visibility explicitly. The host checks the
requested layout against the available paragraph renderer **before any
planning request or render**. Different placement or presence is not “close
enough” simply because both images are primary. This option presently
accepts the supported large exhibit above a visible presenter, or the
known centered presenter-free document stage when all approved variants
are supplied with `-chapter-document-assets`. Each derivative pins the
original approved image and its own digest, preserves the original exact
reveal window, and is checked against the original state in the existing
independent review. Missing variants, unproved mappings, unsuitable aspect
ratio, or different reference geometry fail without fallback. Without this
option, any chapter output is a free adaptation, not an exact layout
reproduction. A contract is reviewed operator input, not an automatically
extracted geometry record.
