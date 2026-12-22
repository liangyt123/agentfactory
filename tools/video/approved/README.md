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
