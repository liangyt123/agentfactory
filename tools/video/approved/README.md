# Approved project export

Run from a built AgentFactory CLI. Use only a trusted, locally reviewed JSON
project and its separately recorded SHA-256. A digest binds bytes, it does
not authenticate a reviewer. Keep all media and timelines private.

```sh
agent video-produce approved-project -project project.json -sha256 "$PIN" \
  -source original.mp4 -output sample -preview-start 1200
agent video-produce approved-project -project project.json -sha256 "$PIN" \
  -source original.mp4 -output export
```

The embedded worker needs Python 3.11+, Pillow, NumPy, OpenCV, FFmpeg with
libx264, and Noto Sans/Serif CJK TTCs under /usr/share/fonts/opentype/noto.
Rebuild Go after editing render.py. Use a new directory per run.

Version 1 targets constant 30 fps 544×960 portrait sources with one primary
audio track. Required fields are version (1), source (SHA-256), images
(ordered sibling filename and SHA-256 pairs), credits (nonempty text),
style (target_entry_frames, left_plate, right_plate, ink_outline), and
frames. Each frame is [commands, output_buffer]. Each command is
[operation, positional_arguments, keyword_arguments]. Buffers start with
the source, grid background, then images. clone, cover, shade and mix
append a buffer. Draw operations modify only derived buffers. See draw()
for the closed command set. No script is loaded from a project.

StepHarbor runs validation, encoding, and technical verification in order.
Validation rejects known draft phrases in authored text. Use the caption
operation only for aligned source speech. Its arguments match text. It cannot detect burned-in text in input pixels. Credits are
written to credits.txt and MP4 comment metadata. Retain them on distribution.
For mono narration, provide effects as [frame, kind, peak_dBFS, pitch_ratio]
tuples, with kind sweep, tick, hit or chime. Effects are synthesized at 48 kHz.
The mixer downmixes to mono and checks encoded length, peak, waveform error
and effect presence. Do not use this mix path for material requiring stereo.
Set audio_mode to voice_only and omit effects only for an intentional
original-audio export. In that case the four-second preview is silent and
the full export verifies a packet copy. Missing audio intent fails validation.
Discard incomplete directories after failure.

This mode replays an approved edit. It does not infer a new timeline, mark
rules eligible, change normal production or grant publication approval.

For action-driven audio set `audio_mode` to `auto` and omit `effects`.
The worker derives cues from header, strip, slide, thin plate and text
entrances at 30 fps. Captions do not trigger cues. The stronger cue wins
within eight frames. The worker plans the full timeline before slicing
a sample and records the resulting list in effects.json. No recognized
entrances means validation fails. Review repeated or dense actions on new
material. This heuristic has no understanding of narrative importance.

## Per-user approved projects

The operator supplies an authenticated account key. Never take the key
from a submitted timeline. Use a private SQLite file and run this before
pinning, with output beside the project's assets.

```sh
python3 tools/video/approved/preferences.py preferences.sqlite "$ACCOUNT" base.json first.json --create red pulse 280
python3 tools/video/approved/preferences.py preferences.sqlite "$ACCOUNT" next.json resolved.json
```

The first invocation inserts a new user. Omit --create for later jobs.
The printed SHA-256 binds the resolved settings and the timeline. Keep the
database private. For a preference change update only that user_id and
increment revision in the same transaction. Earlier projects retain their
snapshot. Unknown users fail. Defaults are original theme, music off and
no trimming. The red palette targets generated card, grid, badge and strip
fills. It preserves original media pixels beneath the graphics.

Pulse generates an original 104 BPM instrumental inside the approved
worker, with voice-dependent attenuation and a separate music.f32 mono
48 kHz float stem. It does not import third-party recordings. The standard
video-produce WAV approval route is unchanged. A nonzero contrast_pause_ms
is a target in milliseconds. With auto effects the worker removes only
interior whole frames of long quiet runs close to a paired strip/zoom
entrance. It retimes video, captions, speech and cues before scoring.
The bounds in verification.json are source frame indices [start,end).
This detector is not a general speech editor. Inspect motion at cuts.

## One command for a private technical candidate

Build the Go CLI. Use Python 3.11+, numpy, Pillow, opencv-python-headless
4.12.0.88 with Haar cascades, faster-whisper, jieba and
opencc-python-reimplemented. The model directory is local and must include
the tokenizer. FFmpeg must have libx264, ALAC, AAC, ebur128 and alimiter.
Use the Noto fonts described above. Run from the checkout root.

Set AF_ASR_MODEL, AF_VIDEO_USER, AF_VIDEO_PREFERENCES, AF_VIDEO_RULES,
AF_VIDEO_RELEASE and AF_VIDEO_TEMPLATE on the operator host. The bundled
example is examples/templates/rabbit-editorial-recovery/Rabbit-Editorial-Recovery.sqlite,
release 4ed343dfcc0342352747238e7f734359e4687f1c41fb1ca57088c6499e017d81,
selector tmpl_48295600ce094182d91a1d1c9ce499cb@evidence-study1-yaml-editorial-recovery-v1.
Set up the preferences row once with the schema in preferences.py.
When registering another reference, measure the authorized original once:

```sh
python3 tools/video/approved/calibrate.py "$AF_VIDEO_PREFERENCES" "$AF_VIDEO_RULES" "$AF_VIDEO_RELEASE" "$AF_VIDEO_TEMPLATE" reference.mp4
agent video-produce auto -source input.mp4 -output fresh-directory
```

The local opt-in route requires a portrait clip of at least 4 seconds with Chinese speech
and a single visible presenter for numeric cutaways. It validates the
frozen rule library before starting StepHarbor. It normalizes the source,
transcribes once, checks uncovered active intervals, extracts short phrases
and quantities, stabilizes face crops within scenes, registers a private
JSON-compatible YAML timeline in run.sqlite, samples four seconds, renders
and verifies the full mix. Final measured loudness must be within 1 LU of
the selected full-mix reference. Separate BGM loudness cannot be inferred
from that value. review.mp4 is the output, candidate.mp4 precedes mastering.

A failed node stops the job. Start another fresh directory after resolving
the reported cause. Keep input.json, asr.json, director.yaml, project.json,
effects.json, run.sqlite, verification.json and result.json private.
Check uncertain_words and proper nouns before publication. Quiet trimming
does not remove all repeated takes or solve ambiguous ASR. This adapter
uses procedural graphics, no external asset retrieval. It does not claim
a registered native director release, independent approval or aesthetic
equivalence. The ordinary video-produce workflow keeps its existing gates.

## Curated terminology and illustration library

Point AF_VIDEO_CATALOG at an operator-controlled, read-only snapshot of
a SQLite catalog per production domain. Keep the credited PNG/JPEG files
beside it. Leave the variable unset to run without a catalog. The private
snapshot and footage are never committed.

```sql
CREATE TABLE corrections(alias TEXT PRIMARY KEY, term TEXT NOT NULL, context TEXT NOT NULL);
CREATE TABLE highlights(term TEXT PRIMARY KEY);
CREATE TABLE illustrations(file TEXT PRIMARY KEY, sha TEXT NOT NULL, terms TEXT NOT NULL, credit TEXT NOT NULL);
```

Use only unambiguous, same-length alphabetic substitutions in corrections.
Do not enter quantities, units or numeric words. The context field contains
literal alternatives separated by |. Matching requires a context hit within
100 characters and some ASR confidence below 0.65 in the alias. The change
list uses character offsets in the normalized transcript. Original ASR is
preserved. A low score permits a suggestion and does not certify correctness.
Populate highlights with complete terms for ordinary emphasis. For each
illustration supply a basename, SHA-256, pipe-separated literal terms and
full attribution including modifications. Selected files must match their
hash. Only generic licensed illustrations are suitable. The project binds
selected files, and director.yaml logs the catalog digest and corrections.

When rerendering the identical narration, AF_MATCHED_ASR may point to a
trusted earlier job containing normalized.mp4 and asr.json. Independently
supply AF_MATCHED_ASR_SHA256. A mismatch in the ASR pin, previous media
binding, model weights or decoded 16 kHz mono speech aborts the run.
Ordinary jobs do not require an ASR cache. Updating a catalog after
observing a clip makes that clip a regression fixture, not a holdout.

## Local semantic editing and review

For auto jobs set AF_SEMANTIC_MODEL to the directory with tokenizer.json
and model_quantized.onnx from Xenova/bge-small-zh-v1.5 (revision
75c43b069aac4d136ba6bc1122f995fedcfd2781, model under onnx/).
Install onnxruntime and tokenizers. The worker verifies both hashes.
Extend the local AF_VIDEO_CATALOG database with

```sql
CREATE TABLE contextual_terms(alias TEXT PRIMARY KEY, term TEXT,
  context TEXT, confidence REAL);
```

Use equal-length Chinese aliases with pipe-separated anchors and an ASR
confidence threshold in (0,1]. Keep quantity tokens unchanged. Store
attribution with each licensed image and supply the files beside the DB.
Semantic scoring ranks the supplied catalog only. Use AF_TRIM_FRAGMENT=1
only for excerpts where removing a trailing incomplete clause is intended.
Keep original audio and the cuts receipt. Review the actual saved cuts.

Inspect compares subtitle size and repeated titles before rendering.
One bounded repair pass is followed by a blocking recheck. The decoded
check examines blank frames and stalls, then samples subtitle contrast
and theme every fifth frame. It blocks on failure. These checks do not
establish editorial quality, factual accuracy or permission to publish.
Run python -m unittest discover from this directory.

## Host visual decision in auto

The default auto process waits for the current host agent after mastering.
Use the live decision-next and decision-submit loop in
[External decisions](../../../docs/EXTERNAL-DECISIONS.md) with the output
directory as -run. Each auto-visual-review has up to 16 chronological JPEG
sheets sampled at two-second intervals and three positions per directed
scene. Frame numbers are on the source clock. Inspect every attachment.
Return status, summary and notes. Status accept or block requires an empty
notes array. For revise, provide one note per affected zero-based scene,
with scene, observation and one action allowed in the prompt. Supported
edits adjust strip contrast, face position or title and number entry speed.
Only these scene instructions change. A full encode, technical checks,
mastering and new visual decision follow. One revision is allowed.

An authorized existing image-capable bridge can instead be configured
with -decision-bridge or AF_VIDEO_DECISION_BRIDGE. This sends private
evidence to that configured provider. No bridge is selected implicitly.
No second model is installed. Leave the process alive during host pull.
Timeout (10 minutes per decision), block or unresolved revision prevents
review.mp4. Start a fresh run after failure. See pending-review.mp4,
pass-0/, decisions/, run.sqlite visual_reviews and editorial.json for the
audit trail. Only run.json status completed plus editorial.json with
matching media digest indicates sampled acceptance. No public release.

Auto also scans adjacent normalized presenter frames for large upper-frame
changes (mean absolute difference at least 12 on a 136 x 150 preview).
This heuristic may miss small cuts or flag movement. Source jumps and
internal silence edits are mapped to retained frames. The host receives
every frame from 15 frames before to 15 after each detected join, including
joins inside removed spans. Inspect the labelled joins in visual.json.
Reviews use batches of 16 sheets with one overlapping sheet. Every batch must pass. Conflicting edits or missing evidence block delivery. Question and indicator cues near a jump can trigger a themed
transition, logged under bridges. Timing excludes the removed samples.

For a host with function calling, see [host integration](../FUNCTION-CALLING.md).
It drives this same auto entry point using live local pull.

With auto, pass -script manuscript.txt to require a host LLM manuscript
decision before directing. The original asr.json stays immutable. Inspect
alignment.json, script-review.json, checked-asr.json and manuscript_review
in run.sqlite. Without a script, auto keeps the normal catalog path.
The default selector comes from AF_VIDEO_TEMPLATE or the Rabbit example.
Override it with -template-rule and supply matching -template-rule-db and
-frozen-template-sha256. An explicit unregistered template fails closed.

## Automatic narration production

The auto path uses a 30 fps analysis proxy and by default a separate
1080x1920 master sourced from the original. AF_VIDEO_RESOLUTION=proxy
is for low-cost tests. Existing manual project formats are separate.
Auto rejects pre-authored edit plans and jump caches. Private ASR reuse
also requires AF_PRIOR_INPUT_SHA for the prior input.json. Configure
the template, catalog, user profile and host as described above.

The optional per-user table can be added to the settings database:

```sql
CREATE TABLE video_brand(user_id TEXT PRIMARY KEY,channel TEXT NOT NULL) STRICT;
```

A missing row omits the header. If present, set a short channel name
(up to eight Chinese or ASCII letters, digits or spaces). A dominant
term from the opening may be appended. A topic alone never warrants
a closing claim. AF_TRIM_FRAGMENT=1 disables the conclusion card.

The embedded narrative.yaml supplies retake, spacing, face and asset
limits. Rebuild after edits. The worker stores rules and decisions in
run.sqlite and binds the audio and visual reports to the candidate.
Each active second is compared to the cut-projected original. This detects
lost or displaced speech, without certifying pronunciation or music taste.
A model must examine the overlapping visual batches. Use produce_auto.py
with an authorized host callback as documented in ../FUNCTION-CALLING.md.

Optional offline diagnostic: python ../compare_layout.py RUN REFERENCE.npz OUT
uses private RGB frames (N,256,144,3) and matching ids from a reference
archive. It pairs each scene midpoint with a similar luminance and edge
layout. Use the resulting sheets for inspection only. Distance is neither
a semantic match nor an acceptance score.

## Reusing encoded video for a local correction

For a trusted same-renderer technical candidate, set AF_RENDER_CACHE to
its private run directory and AF_RENDER_PIN to the independently retained
SHA-256 of result.json. This opt-in path requires PyAV 19.1.0, a closed-GOP
H.264 master from this renderer, the same time base, codec parameters,
assets, source, preferences and cuts. Do not use a cache across font or
renderer changes that alter unchanged drawing commands. Clear both variables
for a normal job. Never expose these settings to model arguments.

The current plan is built independently. Rendering compares kept drawing
commands, encodes the affected GOPs from original footage and stream-copies
the other packets. It regenerates the mix and records render-delta.json.
The existing technical and visual gates still apply to changed content.
When only making a format or resolution derivative from an approved master,
keep its receipt scoped to that master. Verify stream integrity, duration,
pixel geometry and audio sync on the derivative. Do not promote an upscale
as native detail or issue a new visual verdict without evidence.

## Editorial policy version 2

The host identifies text-grounded relations in the current narration. The planner maps each quote to caption clocks, reserves cuts and chapter boundaries, and makes separate choices for focus, comparison, and animated mechanisms. New policy defaults cap push-ins at 20 percent of planned scenes on long jobs. At least 72 percent of submitted focus and contrast quotes per class must survive, and all submitted mechanisms must be represented. These are configurable editorial defaults, not measured properties of a reference. Screen illustrations by digest, credit, short side, grayscale variance and thumbnail similarity. A filename change does not justify reuse. Motion review checks for at least 12 distinct command states. The visual reviewer must judge their relevance and readability.

Use release_verified.export_verified on the same host after production. Keep the decisions directory and the reference receipts in the private job. A media block stops the job and requires another production run. This version does not acquire third-party footage or prove that generated illustrations depict actual facilities.
