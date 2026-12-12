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

## Visual interpretation and candidate template metrics

Use the original ingestion report and a source-matching timeline. To cover
a long video, choose an ingestion interval that spans its duration within
the 120-frame limit. The provider call budget is explicit.

```sh
go run . video-analyze -from data/video-ref.json -timeline data/timeline-ref.json -max-frames 24 -ocr tesseract -ocr-id tesseract-local-chi_sim-eng > data/enriched-video-ref.json
```

Vision is optional and uses the trusted JPEG-in/JSON-out command contract.
For an already installed local Ollama vision model, pass
`-vision python3 -vision-args '["tools/vision/ollama_vision.py","--model","YOUR_LOCAL_VISION_MODEL"]' -vision-id YOUR_MODEL_VERSION`.
No model download or remote image upload is implicit. OCR needs installed
language data. Each result is stored as candidate inference with the
original frame's evidence as its parent. The enriched report can be used
with the existing -video-report flag to attach these evidence records to
the learning domain snapshot. The text learner does not automatically see
all of these image interpretations in its model prompt.

```sh
go run . video-template -from data/enriched-video-ref.json -topic "兔子念经视频模板" > data/template-ref.json
go run . video-template-evaluate -from data/template-ref.json -holdout data/other-template-ref.json
```

The compiler derives layout frequencies and median candidate-shot duration.
Evaluation recomputes both profiles and compares a distinct video analyzed
with the same vision provider. Thresholds are initial engineering policy
(total variation <= 0.25 and median duration ratio 0.5..2), not learned
source facts. It is a narrow structural comparison, not semantic fidelity,
a runtime certification or permission to reuse someone else's assets.

## Independent alignment anchor review

```sh
go run . video-alignment-review -timeline data/aligned-ref.json -reference data/anchors.json -tolerance-ms 100
```

The reference object has source_sha256, reviewer, method and at least three
anchors. Each anchor has zero-based segment/word indexes, text, start_ms and
end_ms. Collect timings independently from original audio, not from the ASR
output. The checker measures start/end deviations and exact word agreement,
records the reference and timeline artifacts and fails on duplicate anchors.
A pass certifies agreement with the supplied anchors only; independence,
coverage and reviewer authenticity are not established by JSON validation.
Full automatic forced alignment remains an optional future provider.
