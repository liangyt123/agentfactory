#!/usr/bin/env bash
# Run from an actual commit in a separate checkout. Keep caller-owned evidence private.
set -euo pipefail
umask 077
if [ "$#" != 2 ]; then
  echo "usage: $0 EMPTY_DIRECTORY RAW_CONFIG_JSON" >&2
  exit 2
fi
repo="$(git -C "$(dirname "$0")" rev-parse --show-toplevel)"
target="$(realpath -m "$1")"
input="$(realpath "$2")"
test ! -e "$target" || { echo "Use a new output directory" >&2; exit 2; }
mkdir -p "$target"
git clone --no-local --quiet "$repo" "$target/repository"
git -C "$target/repository" rev-parse HEAD > "$target/commit"
unset PYTHONPATH NODE_PATH
export PYTHONNOUSERSITE=1
python3 - "$target" "$input" <<'PY'
import sys,json
from pathlib import Path
root=Path(sys.argv[1])
cfg=json.loads(Path(sys.argv[2]).read_bytes())
allowed={"reference","narration","manuscript","screen_command","template_command","allow_public_search","audio_files","require_music","preferences","feedback_limit"}
if set(cfg)-allowed or not all(Path(cfg[k]).is_absolute() and Path(cfg[k]).is_file() for k in ("reference","narration")):
    raise SystemExit("Only fresh inputs, absolute media paths and trusted host settings are permitted")
cfg["private"]=str(root/"private")
(root/"input.json").write_text(json.dumps(cfg,ensure_ascii=False))
PY
cd "$target"
bash repository/tools/video/setup-portrait.sh "$target/runtime" >&2
"$target/runtime/portrait" input.json
python3 - <<'PY'
from pathlib import Path
import json,hashlib
receipts=list(Path("private").glob("*/run/human-review.json"))
if len(receipts)!=1:
    raise SystemExit("missing or ambiguous human review")
root=receipts[0].parent
r=json.loads(receipts[0].read_bytes())
with (root/"review.mp4").open("rb") as f:
    sha=hashlib.file_digest(f,"sha256").hexdigest()
if r["status"]!="pending_human_review" or r["release"] is not False or r["sha256"]!=sha:
    raise SystemExit("unverified preview")
if json.loads((root/"template-similarity.json").read_bytes())["sha256"]!=sha:
    raise SystemExit("comparison mismatch")
if r["ai_status"]!="pending_full_review":
    raise SystemExit("AI findings remain, see human-review.json")
PY
