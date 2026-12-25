#!/usr/bin/env bash
# Provision a private MCP config and print an OpenCode V2 fragment. Never edit a user's config.
set -euo pipefail
umask 077
base="$(cd "$(dirname "$0")" && pwd)"
runtime="$(realpath -m "${AF_PORTRAIT_RUNTIME:-$HOME/.local/share/agentfactory/portrait}")"
private="$(realpath -m "${AF_PORTRAIT_HOME:-$HOME/.local/share/agentfactory/video-mcp}")"
[[ $# -ge 2 && $# -le 4 ]] || { echo "usage: bash setup-portrait-mcp.sh narration.mp4 reference.mp4 [profile.json] [script.txt]" >&2; exit 2; }
if [[ ! -x "$runtime/portrait" || ! -x "$runtime/venv/bin/python" ]]; then
  bash "$base/setup-portrait.sh" "$runtime" >&2
fi
(cd "$base/../.." && GOWORK=off go build -mod=readonly -o "$runtime/portrait-dag" ./cmd/portrait-dag)
mkdir -p "$private"
python3 -m venv "$private/mcp-env"
"$private/mcp-env/bin/python" -m pip install -r "$base/requirements-mcp.txt" >&2
"$private/mcp-env/bin/python" - "$base" "$runtime" "$private" "$@" <<'PY'
import json,sys,hashlib,secrets
from pathlib import Path
base,runtime,private,source,reference,*optional=map(Path,sys.argv[1:])
if private.stat().st_mode & 0o077:
    raise SystemExit("Choose a private AF_PORTRAIT_HOME with mode 0700")
with reference.open("rb") as f:
    pin=hashlib.file_digest(f,"sha256").hexdigest()
template=dict(reference=str(reference.resolve(strict=True)),reference_sha256=pin)
if optional:
    template["profile"]=str(optional[0].resolve(strict=True))
root=private/secrets.token_hex(8)
root.mkdir(mode=0o700)
config=dict(workflow="portrait",root=str(private/"workspace"),uploads=dict(clip=str(source.resolve(strict=True))),
            templates=dict(rabbit=template),default_template="rabbit",portrait=dict(allow_draft_preview=True),
            worker_python=str(runtime/"venv/bin/python"))
if len(optional)==2:
    config.update(scripts=dict(original=str(optional[1].resolve(strict=True))),paired_scripts=dict(clip="original"))
path=root/"host.json"
path.write_text(json.dumps(config,ensure_ascii=False),encoding="utf8")
cmd=[sys.executable,str(base/"video_mcp.py"),"--config",str(path)]
server=dict(type="local",command=cmd,codemode=False,cwd=str(base.parent.parent),
            environment=dict(AF_PORTRAIT_DAG=str(runtime/"portrait-dag"),AF_PORTRAIT_RUNTIME=str(runtime)))
print(json.dumps({"mcp":{"servers":{"agentfactory-video":server}}},ensure_ascii=False,indent=2))
PY
