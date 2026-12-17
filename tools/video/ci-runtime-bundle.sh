#!/usr/bin/env bash
# Public dependencies only. Do not package private video or credentials.
set -euo pipefail
: "${RUNNER_TEMP:?GitHub-hosted runner only}"
root="$RUNNER_TEMP/af-runtime-bundle"
work="$RUNNER_TEMP/af-runtime-build"
mkdir -p "$root" "$work/bin" "$work/wheels"
python -m venv "$work/venv"
py="$work/venv/bin/python"
"$py" -m pip download --only-binary=:all: --dest "$work/wheels" -r tools/video/requirements-runtime.txt
"$py" -m pip install --no-index --find-links "$work/wheels" -r tools/video/requirements-runtime.txt
"$py" - "$work/model" "$root/model-revision.txt" <<'PY'
import sys
from pathlib import Path
from huggingface_hub import HfApi, snapshot_download
repo = "Systran/faster-whisper-tiny"
revision = HfApi().model_info(repo).sha
assert len(revision) == 40
snapshot_download(repo_id=repo, revision=revision, local_dir=sys.argv[1])
Path(sys.argv[2]).write_text(repo + " " + revision + "\n")
PY
# Verify actual offline loading and audio decoding, not only importing libraries.
HF_HUB_OFFLINE=1 TRANSFORMERS_OFFLINE=1 "$py" - "$work/model" "$work/smoke.wav" <<'PY'
import sys, wave, struct, math
from faster_whisper import WhisperModel
from faster_whisper.audio import decode_audio
with wave.open(sys.argv[2], "wb") as w:
    w.setparams((1,2,16000,0,"NONE","not compressed"))
    w.writeframes(b"".join(struct.pack("<h", int(3000*math.sin(i*2*math.pi*440/16000))) for i in range(16000)))
audio = decode_audio(sys.argv[2])
assert len(audio) == 16000
m = WhisperModel(sys.argv[1], device="cpu", compute_type="int8", local_files_only=True)
assert m.model.is_multilingual
print("Multilingual model and actual offline audio decoding passed")
PY
npm install --prefix "$work/hyperframes" hyperframes@0.10.30
pkg="$work/hyperframes/node_modules/hyperframes/package.json"
entry=$(node -e 'const p=require(process.argv[1]); if(p.version!=="0.10.30")process.exit(1); console.log(require("path").resolve(require("path").dirname(process.argv[1]),typeof p.bin==="string"?p.bin:p.bin.hyperframes))' "$pkg")
node "$entry" browser ensure
go build -trimpath -o "$work/bin/agentfactory" .
# Ship the exact Node executable required by HyperFrames, not a version bypass.
install -m 0755 "$(command -v node)" "$work/bin/node"
test "$("$work/bin/node" --version)" = "v22.19.0"
"$work/bin/node" "$entry" --version
"$work/bin/agentfactory" video-produce -help
{
  git rev-parse HEAD
  go version
  node --version
  "$py" --version
  cat "$root/model-revision.txt"
  sha256sum "$work/model/model.bin"
  "$py" -m pip freeze
} > "$root/environment.txt"
# Archive each component separately to allow downloading only missing components.
tar -czf "$root/bin.tar.gz" -C "$work" bin
tar -czf "$root/wheels.tar.gz" -C "$work" wheels
tar --exclude='model/.cache' -czf "$root/asr.tar.gz" -C "$work" model
tar -czf "$root/hyperframes.tar.gz" -C "$work" hyperframes
tar -czf "$root/browser.tar.gz" -C "$HOME/.cache" hyperframes
(cd "$root" && sha256sum bin.tar.gz wheels.tar.gz asr.tar.gz hyperframes.tar.gz browser.tar.gz > SHA256SUMS)
