#!/usr/bin/env bash
# Synthetic-only cloud acceptance. Never send a private source to this job.
set -euo pipefail
: "${AF_CI_ROOT:?absolute new working directory}"
: "${AF_ASR_MODEL:?installed pinned model snapshot}"
: "${AF_PYTHON:?absolute python executable}"
: "${AF_HF_NODE:?absolute node executable}"
: "${AF_HF_ENTRY:?absolute installed HyperFrames entry}"
# Fail at setup if the runner's FFmpeg package cannot encode the required H.264.
source tools/video/activate-ffmpeg.sh
mkdir -p "$AF_CI_ROOT"
espeak-ng -v en-us -s 135 -w "$AF_CI_ROOT/voice.wav" \
  'A rabbit lives in a garden. The rabbit eats green grass.'
frames=$("$AF_PYTHON" - "$AF_CI_ROOT/voice.wav" <<'PY'
import sys, wave, math
with wave.open(sys.argv[1]) as w:
    print(math.ceil(w.getnframes()*30/w.getframerate())+12)
PY
)
duration=$("$AF_PYTHON" -c 'import sys; print(f"{int(sys.argv[1])/30:.9f}")' "$frames")
ffmpeg -v error -f lavfi -i color=c=0x476a88:s=640x360:r=30 \
  -i "$AF_CI_ROOT/voice.wav" -map 0:v:0 -map 1:a:0 \
  -vf 'drawbox=x=200:y=60:w=240:h=240:color=0x88b4c8:t=fill' \
  -af apad -t "$duration" -c:v libx264 -pix_fmt yuv420p \
  -c:a aac -ar 48000 -ac 1 -movflags +faststart "$AF_CI_ROOT/source.mp4"
"${AF_EXECUTABLE:?compiled executable}" video-produce -source "$AF_CI_ROOT/source.mp4" \
  -output "$AF_CI_ROOT/production" -artifacts "$AF_CI_ROOT/artifacts" \
  -model-dir "$AF_ASR_MODEL" -python "$AF_PYTHON" -language en \
  -hf-executable "$AF_HF_NODE" -hf-entry "$AF_HF_ENTRY" \
  -title "Rabbit garden" -layout explain-semantic -cuts keep \
  -auto-assets -asset-motion -execute 2>&1 | tee "$AF_CI_ROOT/production.log"
"$AF_PYTHON" - "$AF_CI_ROOT/production" <<'PY'
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
r = json.loads((p / "run.json").read_text())
if r.get("status") != "scoped_checks_passed" or r.get("stage") != "complete" or not (p / "final.mp4").is_file():
    raise SystemExit("No verified final MP4")
PY
