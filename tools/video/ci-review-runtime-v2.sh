#!/usr/bin/env bash
set -euo pipefail
: "${RUNNER_TEMP:?CI runner only}"
root="$RUNNER_TEMP/af-review-offline"
mkdir -p "$root/archives" "$root/runtime"
# CPU-only build; never fetch model or run commands specified by private input.
git clone --depth 1 --branch b9354 https://github.com/ggml-org/llama.cpp.git "$root/llama"
cmake -S "$root/llama" -B "$root/build" -DCMAKE_BUILD_TYPE=Release -DGGML_NATIVE=OFF -DGGML_CUDA=OFF -DGGML_VULKAN=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_SERVER=ON -DBUILD_SHARED_LIBS=OFF
cmake --build "$root/build" --target llama-server -j 2
install -m755 "$root/build/bin/llama-server" "$root/runtime/llama-server"
cp "$root/llama/LICENSE" "$root/runtime/llama-LICENSE"
python -m pip install huggingface-hub
python - "$root/model" "$root/archives/model-revision.txt" <<'PY'
import sys
from pathlib import Path
from huggingface_hub import HfApi, snapshot_download
repo="Qwen/Qwen2.5-1.5B-Instruct-GGUF"
revision=HfApi().model_info(repo).sha
assert len(revision)==40
snapshot_download(repo_id=repo, revision=revision, local_dir=sys.argv[1],
                  allow_patterns=["qwen2.5-1.5b-instruct-q4_k_m.gguf", "LICENSE", "README.md"])
Path(sys.argv[2]).write_text(repo+" "+revision+"\n")
PY
model="$root/model/qwen2.5-1.5b-instruct-q4_k_m.gguf"
"$root/runtime/llama-server" -m "$model" --host 127.0.0.1 --port 18080 -c 8192 -t 2 --alias qwen-local --reasoning-format none --chat-template chatml >"$root/server.log" 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
for i in $(seq 1 90); do
  if curl -fsS http://127.0.0.1:18080/health >/dev/null; then break; fi
  kill -0 "$pid"
  sleep 2
done
curl -fsS --max-time 240 http://127.0.0.1:18080/v1/chat/completions -H 'Content-Type: application/json' -d '{"model":"qwen-local","stream":false,"messages":[{"role":"system","content":"You are a JSON API. Return a JSON object only."},{"role":"user","content":"Return {\"status\":\"ready\"}."}],"response_format":{"type":"json_object"},"temperature":0,"max_tokens":512}' > "$root/response.json"
cat "$root/response.json"
python - "$root/response.json" "$root/archives/review-smoke.json" <<'PY'
import json,sys
r=json.load(open(sys.argv[1]))
content=json.loads(r["choices"][0]["message"]["content"])
assert content == {"status":"ready"},content
json.dump({"response":content,"scope":"actual local JSON chat; not semantic editing accuracy"},open(sys.argv[2],"w"))
PY
tar -czf "$root/archives/review-runtime.tar.gz" -C "$root" runtime
tar --exclude='model/.cache' -cf "$root/model.tar" -C "$root" model
split -b 96M -d -a 2 "$root/model.tar" "$root/archives/review.part-"
{
  git -C "$root/llama" rev-parse HEAD
  uname -m
  ldd "$root/runtime/llama-server"
  cat "$root/archives/model-revision.txt"
  sha256sum "$model"
} > "$root/archives/environment.txt"
(cd "$root/archives" && sha256sum review-runtime.tar.gz review.part-* model-revision.txt environment.txt review-smoke.json > SHA256SUMS)
