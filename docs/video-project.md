# Evidence-directed video project

Author one YAML document using schema `agentfactory.video-project/v1`.
The document supplies explicit SQLite YAML `template_rule` and `evidence_template_rule` versions, their `template_yaml_sha256` and `evidence_template_yaml_sha256` body digests, `layout`,
`asset_library`, `asset_reveal_approval` and, when needed,
`asset_carry_approval` as existing immutable CAS references. The `paragraph`
uses the existing cue-bound director fields, including the exact source and
caption clock, resolved template digest and the witnessed layout reference.
YAML does not load paths, execute commands, or fetch source URLs.

The Planning Skill first extracts and locks a whole-film inventory from the approved caption clock.
The project paragraph pins its `film_coverage_inventory` CAS reference. Assign its IDs exactly once under matching moments via `coverage_ids`; a proof cannot replace the required channel. The renderer is unchanged: the storyboard receipt binds each ID to realized frames, scene indexes and an exact asset where required. Preview and render replay the binding and reject missing items. These checks prove the locked points were realized, not that the independent selection was exhaustive or editorially excellent.

Every audience moment has a `project_proof`. A moment introducing a new
diagram or original document includes a frame-grid plan. For example, a
primary-source comparison moment might contain:

```yaml
cue: 4
spoken_anchor: 第二季度
coverage_ids: [cover-001]
treatment: evidence
readable_text: 人民币
project_proof:
  asset: primary_source
  reading:
    open_frame: 180
    stable_from_frame: 210
    stable_until_frame: 270
    exit_frame: 270
    exit: hard_cut
    anchor_clock: word
  source_scope:
    publisher: 财务公告
    primary_url: https://example.com/official-report
    period: "2026 Q2"
    prior_period: "2026 Q1"
    unit: 人民币
```

An existing presenter or a caption-only continuation introduces no new
asset: use `project_proof: {asset: not_applicable}`. A diagram uses
`asset: illustration` and cannot carry a primary-source scope. With
`anchor_clock: cue`, the independent reveal must explicitly contain no
word-dependent claim. Stable intervals and exits are end-exclusive 30 fps
frames. Their invariant is a single uninterrupted reading interval, not the
length of the containing subtitle. Preparation verifies the actual locked
placements, exact words, source periods and units, and observed exit type.
The same content-addressed lock is revalidated on preview and render.

## Have the director Skill author it

Call the normal local pull workflow with a new revision. The initial
invocation does not need material flags:

```sh
agentfactory video-produce -execute -cuts autonomous -agent-pull \
  -template-rule-db rules.sqlite -template-rule style@timing-yaml \
  -author-evidence-rule style@evidence-yaml -author-project episode@1 \
  -layout explain-semantic \
  -source oral.mp4 -output new-run -artifacts cas \
  -model-dir installed-asr -hf-executable /path/to/node -hf-entry /path/to/hyperframes.mjs
```

Answer the initial `film-coverage-planning` from the approved speech. The
host locks it and writes `film-coverage-ref.json` and
`editorial-asset-needs.json`; these are requirements, not a director draft.
The process returns `waiting_for_editorial_assets` without running the
director, storyboard, or renderer. Resume with the same revision, source,
template and CAS, a fresh output directory, and `-resume-from <waiting-run>`.
Supply `-asset-scene-cues -asset-library <CAS-ref> -asset-reveal-approval
<local-file> -asset-reveal-sha256 <digest>` for the reviewed material, and the
independently approved carry path/digest for a diagram progression. A partial
delivery returns a wait again. Nothing in this path authorizes outbound
acquisition or makes an illustration into documentary proof. Invalid arriving
proof is a rejection, not a silent fallback. The first complete verified
selection is immutable; reopening or repeating a delivery does not replace it.

At the
`director-project-yaml` request, the local agent writes YAML directly under
`result.project_yaml` via `decision-submit` (whose stdin is the result
object). No legacy director JSON precedes this YAML. A truthful structured
blocker leaves no project row. On acceptance, the original YAML bytes are
registered in SQLite, re-read by the existing gate, and saved alongside the
row identity in `director-project.yaml` and `director-project-row.json`.
The lock stage validates the final plan against those already verified
materials before storyboard. Rendering and release still have independent
gates. Replaying a revision
uses the pinned command below without asking the Skill to rewrite it.

## Import or replay an existing authored file

Register an authored file once:

```sh
agentfactory video-project-register -db rules.sqlite -artifacts cas   -project episode@1 -project-yaml episode.project.yaml -coverage-inventory film-coverage-ref.json
```

Use the returned body digest in the usual source-bound workflow:
`video-produce -execute -cuts autonomous … -template-rule-db rules.sqlite -project episode@1 -project-sha256 <returned digest> -coverage-inventory film-coverage-ref.json`.
Do not mix an authoring file, legacy paragraph JSON or asset flags into production.
The runtime reads the YAML body from SQLite again when validating the locked project.
The existing authoring file is import/backup material, not a second production source. A historical project lacking an independent inventory must be authored as a new revision; do not rewrite its archive.

Add `-project-preview-only` to run the approvals, lock, and native scene
planner, then stage the same native HyperFrames project as export, with its
verified local media, assets, font, runtime and `index.html`, under
`<output>/project-preview/`. No movie is encoded. To play and scrub the
**private** plan in the installed HyperFrames Studio, bind only to loopback:

```sh
hyperframes preview --foreground --no-open --no-proxy "<output>/project-preview"
```

A private preview or audience review copy is not a customer deliverable.
Customer promotion and download require a passed independent, complete
normal-speed A/V review bound to the release MP4's digest. An uncertain,
missing or stale receipt cannot be upgraded by inspecting stills or scrubbing.
The typed `paragraph-visual-plan.json` and `director-brief.txt` are outputs,
not alternate authoring inputs. For direct inspection of a persisted editing
plan, specify the same `-template-rule-db`; a missing or changed row/lock
blocks the preview.

New template revisions are serialized as YAML by the template rule store.
For an explicitly reviewed historical version, `template-rule-migrate-yaml
-db rules.sqlite -artifacts cas -from style@old -to style@yaml1` creates an
independent new revision without replacing its original observation hashes.
Legacy JSON records are readable by explicit historical version but are not
accepted as either of a YAML production project's required template versions.
The project table stores its own YAML, not a copy of the referenced rules.
Assets and source evidence stay content-addressed outside SQLite.

### Reading preflight and exact recovery

An asset offer is only ready if **every** required visual fits its verified speech window. The host reports the available and required frame counts together. The source-field and competing-caption budget is shared with the actual render validator. The authored YAML must leave that much uninterrupted time after motion and before the exit. Its `readable_text` must actually occur in a single source field. Returning to a presenter who is already on screen does not invent a cut.

A revised signed asset offer names `reading_revision.previous_prepared_sha256`. The first prepared receipt is never overwritten. On failed windows a provider can condense nonessential copy or authorize a short speech-free pause before the next cue. Only independently attested source headings may move earlier, never dated/numeric claims. Optional original-row masks (`visible_page_rows`, absolute end-exclusive page y coordinates) remove adjacent facts without replacing any source pixels. Once all windows pass, a separate immutable revision receipt binds both CAS records. Reopening the original run reuses it.

If an already published director YAML contains a reproducibly unbound reading locator, resume with the **same** planning inputs and `-author-project`, plus `-author-repair-reading <original-director-project-row.json>`. Only failed `readable_text` fields may change; the corrected YAML is registered as a new version. Neither the old director row nor its finished/failed journal is deleted. A renderer capability upgrade similarly opens a distinct render journal for the already accepted storyboard.

For native fixed-rule projects, final publication verifies the original reviewed narration against the real output: one AAC track, identical payloads, packet timestamps, durations, decoder padding and decoded PCM, plus matching media hashes and video frame count. It keeps the original speech artifact and labels this **an audio identity proof, not another transcription**. A mismatch blocks publication; visual and editorial checks remain independent.

### Speech-synchronized source tables

For a fixed native director project, select `-author-source-tables` with
`-author-project` to use the spoken-source-table Skill. This selects a distinct
post-asset project revision, not a second subtitle pass. The header records
`paragraph.source_presentation: spoken_tables`. In `paragraph.spoken_tables`,
each table declares only the introductory cue and a short neutral
`title_anchor`, then one `cue` and verified `spoken_anchor` per row. This is an
executable part of the SQLite-backed director YAML, not an extra edit list.
The host reads the approved values, units, reporting scope, original source
identity and exact speech frames from the locked CAS inputs. Facts must not
be typed again into the table recipe. Unbound rows, early or late reveals,
uncovered primary sources, conflicting diagrams and unreadably short holds
block the production request.

HyperFrames renders the title and structure at the introductory cue. It
changes to the full table on the first disclosure, keeps prior rows visible
through subsequent related rows and emphasizes the newest row without fading
the value itself. A new document starts a separate table. Evidence screenshots
remain immutable verification inputs; none are placed on screen. The material
and post-render inspections compare the actual table states to source-derived
reference pixels, including the opening shell. Unrelated illustrations, spoken
captions and the original audio keep their existing production route.

When the narration names a primary publisher before the first result, the
same table carries a short, speech-bound `context` entry: `cue`,
`publisher_anchor` and, if spoken and verified, `period_anchor`. The named
source grows the panel at its word onset; the reporting period follows at
its own word onset. The publisher and date are checked against the first
locked source, and exact result rows remain hidden until their existing
approved disclosures. An omitted evidence lead is not a legitimate hold.

Before render, whole-film coverage resolves every locked material need to
the actual scene and verifies table states instead of their off-screen
proof reservations. A deliberate presenter stretch or informative hold
does not require additional motion. Decorative changes cannot supply
missing editorial information. For formal acceptance use actual
360×640 normal-speed audiovisual playback across the complete film, along
with the existing independent checks. Unavailable playback is recorded
as uncertain; a contact sheet, separate WAV, duration, or frame count
cannot certify comprehension or perceived continuity.

After an interrupted editor review, continue native production from the same
verified `-resume-from` inputs and a fresh output directory. For this table
route, add `-resume-rendered-candidate /absolute/prior-run/candidate-….json`
to keep the exact existing MP4. This checks the immutable initial plan,
bound render receipt, media hash and editorial pixels before rerunning the
normal review. It neither treats the candidate as approved nor accepts an
arbitrary MP4. A mismatched checkpoint fails rather than silently rendering
or substituting something else.
