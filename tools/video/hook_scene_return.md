# Opening illustration → live host over same scene (research candidate)

This is a **research-only plan and isolated preview renderer**, not a released
template or SQLite rule. One source example motivated the shape. The cue guards
and minimum dwell are authored, narrow hypotheses rather than learned estimates
or transfer claims.

The planner reads a bare source to bind its hash, a reviewed/timed narration
receipt whose source hash matches, and an independently reviewed illustration
manifest. Do not mount the original cut, its frame observations, or its cue
times. An illustration is never a witness for a factual claim. A valid
manifest entry binds its bytes to an independent attribution URL or local
procedural source digest, rights receipt, compatible topic and approved
non-evidentiary role. The CLI checks the binding and image header, not the
correctness of legal claims. Local art is labeled as illustration, uses no
external assets or figures, and its exact recipe is independently mountable.

For the supported opening only, the sequence is:

1. Full host asks about a substantial public-debt claim and financial risk.
2. Where the next whole cue frames the audience's interpretation, show the
   approved illustration. No invented intra-sentence time.
3. When a following cue explicitly reframes the issue as who holds the debt,
   reuse the exact same illustration and introduce a circular crop sampled from
   the same current source frame. An unrelated image or frozen headshot cannot
   substitute.
4. Restore host at an independently identified next step. Single questions,
   later repetitions, oral lists, missing pivots/assets and ambiguous asset
   manifests remain host (invalid metadata is rejected instead).

The initial schema is 30 fps and uses a 9:16 round-mask geometry. Callers
supply the previously measured source duration and an independently approved
timed receipt. Example CLI invocation:

    python3 -B tools/video/hook_scene_return.py \
      --source bare.mp4 --duration-frames 1761 --narration voice.json \
      --assets approved-illustrations.json --asset-dir assets \
      --deny-sha EXISTING_TEMPLATE_SHA256 --out hook-research-plan.json

An empty `agentfactory.reviewed-hook-illustrations/v1` manifest with
`"illustrations": []` intentionally returns `keep_host`, rather than inventing
a scene. The test assets are synthetic fixtures, not cleared release assets.

Run the positive plan and real-scene-language controls (round-trip fixture
format, full host later on the same amount and presenter-only oral list):

    python3 -B -m unittest discover -s tools/video -p test_hook_scene_return.py

For the isolated render, mount `hook_scene_return.py` and
`render_hook_scene_return.py` as code in `run_reference_free.py`. Pass the bare
MP4 and narration receipt as `source.mp4` and `voice.json`. Pass the reviewed
manifest as `assets.json` and its image under the referenced flat filename. For
the original procedural asset, generate it with `make_hook_illustration.py`
and separately mount the same generator's source bytes as `illustration-origin.py`
(it is only hashed, never run inside the renderer). Do not mount the original
template or any timeline, and supply its digest to the runner's deny list:

    --main render_hook_scene_return.py --deny-sha EXISTING_TEMPLATE_SHA256 \
      --out fresh-output-dir -- --source /in/source.mp4 --narration /in/voice.json \
      --assets /in/assets.json --asset-dir /in --out-dir /out --to-frame 420

The renderer decides against the whole source; the output interval is only
an optional evaluation crop. If there is no reviewed asset, use the same
renderer and a manifest with zero entries; both A/V and subtitles are still
rendered. It carries the input speech as audio (AAC transcode), adds provided
caption text in a separate bottom band, and does not use the art as evidence.

The same-topic 14s preview and loss-of-asset no-cut path have real isolated
outputs. Before promotion: a genuinely held-out positive, independently
approved assets and broader topic/ASR/edit checks. This run does not prove
those or the entire original edit.

## Same-topic full research playback

The existing isolated chart/documents entry point accepts
`--research-opening-assets` and `--research-opening-dir` under `--full`.
Add `replay_hook_research.py`, `hook_scene_return.py`, and
`render_hook_scene_return.py` to the explicit code mounts, and pass the same
artwork/origin files and manifest as above. The original stays excluded; the
published SQLite rules and the default playback path do not change. The
opening ends before either evidence lane, and all pictures are encoded once
with the input audio. Active opening frames are counted separately.

The optional `--research-target-words` accepts the bare input's existing
word-timing ASR receipt only if its bytes match the transcript receipt's
linked hash. In a very narrow same-topic closing example we can split one
ordinary caption verbatim at its two spoken questions, using one shared
emphasis bar at the normal caption position. No text is added, reworded,
duplicated or brought across from the template. Wrong, weak or absent input
timing uses normal subtitles. This approximate analogue in research is two
questions, not proof of the template's subject-then-judgment semantics or
general-purpose promotion.

The shared bar is **not** a default just because target speech matches.
Pass `--research-emphasis-db /in/style.trial.sqlite`,
`--research-emphasis-db-sha` with its independently pinned digest, and
`--research-emphasis-scope same_topic_trial:TEMPLATE:REVISION:TOPIC`.
Mount the DB read-only plus `template_emphasis_trial.py` and
`assemble_learned_profiles.py` as allowlisted code. The renderer calls
`read_director` with intent derived from the target's two linked questions.
It renders measured rail rectangles/fill, glyph hue and baseline. Cadence
hints and design opacity are recorded, not used to move or shorten target
speech. The cues supply all timings. If no compatible row is admitted, the
entire line keeps its ordinary subtitle and its timing, while the opening,
chart and document imagery render as before. This optional trial never
makes a publishable artifact.
