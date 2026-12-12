# Video speech and shot timeline

The source is always private local media. This is a domain-independent
preprocessing pipeline for video learning, not a video-generation template.

## Offline ASR

Use a Python environment that already has faster-whisper and its runtime
dependencies installed. Select a local CTranslate2 model directory containing
model.bin; no automatic download is performed.

```sh
python tools/asr/faster_whisper_asr.py --source input.mp4 --model-dir /path/to/local-model --language zh --device cpu --compute-type int8 --output data/asr
```

For a CUDA-compatible environment, explicitly choose `--device cuda` and
`--compute-type float16` or `int8_float16`. Model identity is recorded from
the model.bin SHA-256. The adapter processes the whole audio stream with VAD,
preserves segment and word estimates and word probabilities, and emits matching
JSON/SRT. It rejects malformed overlapping timestamps instead of silently
adjusting them. The provider is intentionally out of process: additional ASR
providers may emit the same validated source-bound JSON/SRT contract.

## Full-video scene scan and temporal join

```sh
go run . video-timeline -source input.mp4 -scene-threshold 0.30 -artifacts data/artifacts > data/timeline-ref.json
go run . video-timeline -source input.mp4 -asr data/asr/transcript.json -srt data/asr/transcript.srt -artifacts data/artifacts > data/aligned-ref.json
```

The Go command validates source hashes, duration, monotonic segment/word
timestamps and exact SRT/JSON correspondence. FFmpeg decodes all video frames
at low resolution and detects candidate cuts using scene scores. Real selected
frame PTS are used instead of index times or assumed CFR. Both streams use
the normalized container clock; the audio adapter pads/resamples to that origin.
Each shot carries every positive speech-segment overlap. The complete transcript
and timeline are separate immutable artifacts. Existing text learning accepts
the emitted subtitle pair using -srt/-json.

These are candidate cut boundaries and timestamp joins, not semantic or
independently verified alignment. Gradual transitions may be missed, overlays
may trigger cuts, and ASR may be wrong or omit speech. The current command does
not independently check ASR accuracy, perform forced alignment, OCR, vision
interpretation or classify non-speech audio. It does not yet attach timeline
artifacts to the domain snapshot automatically. Long ASR jobs do not resume
mid-transcription; the entire transcript must complete before publication.
