#!/usr/bin/env bash
# Public runtime dependencies only. No private media, model or credential.
set -euo pipefail
: "${RUNNER_TEMP:?GitHub-hosted runner only}"
root="$RUNNER_TEMP/af-hf-offline"
work="$root/payload"
mkdir -p "$work/bin" "$work/hyperframes" "$work/home" "$root/archives"
export HOME="$work/home" HYPERFRAMES_NO_TELEMETRY=1 DO_NOT_TRACK=1
npm install --prefix "$work/hyperframes" --no-audit --no-fund hyperframes@0.10.30
pkg="$work/hyperframes/node_modules/hyperframes/package.json"
entry=$(node -e 'const p=require(process.argv[1]);if(p.version!=="0.10.30")process.exit(1);console.log(require("path").resolve(require("path").dirname(process.argv[1]),typeof p.bin==="string"?p.bin:p.bin.hyperframes))' "$pkg")
install -m755 "$(command -v node)" "$work/bin/node"
"$work/bin/node" "$entry" browser ensure
# Keep only the browser cache, not the temporary npm download cache.
test -d "$HOME/.cache/hyperframes"
rm -rf "$HOME/.npm"
# Verify after relocation. No downloading or installing during the smoke.
mv "$work" "$root/relocated"
work="$root/relocated"
export HOME="$work/home"
entry="$work/${entry#"$root/payload/"}"
"$work/bin/node" "$entry" --version
mkdir "$root/smoke"
python3 - "$root/smoke" <<'PY'
import sys
from pathlib import Path
p=Path(sys.argv[1])
p.joinpath("index.html").write_text("""<!doctype html><html><head><meta charset="utf-8"><style>
html,body{margin:0;width:720px;height:1280px;background:#102438;overflow:hidden}
#root{position:relative;width:720px;height:1280px;overflow:hidden}
.clip{position:absolute;box-sizing:border-box}
</style></head><body><div id="root" data-composition-id="root" data-start="0" data-duration="2" data-width="720" data-height="1280" data-fps="30" data-no-timeline="true">
<div id="back" class="clip" style="left:0;top:0;width:720px;height:1280px;background:#102438;z-index:0" data-start="0" data-duration="2" data-track-index="0"></div>
<div id="red" class="clip" style="left:100px;top:150px;width:400px;height:400px;background:#ee2222;z-index:1" data-start="0" data-duration="2" data-track-index="1" data-layout-allow-overlap="true"></div>
<div id="green" class="clip" style="left:300px;top:300px;width:250px;height:250px;background:#22ee22;z-index:2" data-start="0.5" data-duration="1" data-track-index="2" data-layout-allow-overlap="true"></div>
<div id="caption" class="clip" style="left:50px;top:950px;width:620px;height:120px;font:48px sans-serif;color:white;text-align:center;z-index:3" data-start="0" data-duration="2" data-track-index="3">多轨合成 smoke</div>
</div></body></html>""",encoding="utf-8")
PY
(
  cd "$root/smoke"
  "$work/bin/node" "$entry" lint . --json > lint.json
  "$work/bin/node" "$entry" check . --json > check.json
  python3 - <<'PY'
import json
l=json.load(open("lint.json"));c=json.load(open("check.json"))
assert l["errorCount"]==0 and c["ok"] is True and c["browserSkipped"] is False
PY
  "$work/bin/node" "$entry" render --output "$root/smoke/multitrack.mp4" --fps 30 --workers 1 --low-memory-mode --no-best-effort --quality draft
)
# Independently decode the overlap at three moments, not just check exit codes.
python3 - "$root/smoke/multitrack.mp4" "$root/smoke/pixels.json" <<'PY'
import json, subprocess, sys
def sample(t,x,y):
    # crop with even coordinates to avoid chroma rounding.
    raw=subprocess.check_output(["ffmpeg","-v","error","-ss",str(t),"-i",sys.argv[1],"-vf",f"crop=2:2:{x}:{y}","-frames:v","1","-pix_fmt","rgb24","-f","rawvideo","-"])
    assert len(raw)==12
    return list(raw[:3])
samples=[sample(t,350,350) for t in (.2,1,1.8)]
assert samples[0][0]>150 and samples[0][1]<100, samples
assert samples[1][1]>150 and samples[1][0]<100, samples
assert samples[2][0]>150 and samples[2][1]<100, samples
json.dump({"samples_rgb":samples,"timestamps":[.2,1,1.8],"status":"multitrack_overlap_observed","promotion_allowed":False},open(sys.argv[2],"w"),indent=2)
PY
# Split large downloads into independent archives. Exclude temporary caches.
tar -czf "$root/archives/node.tar.gz" -C "$work" bin
tar -czf "$root/archives/hyperframes.tar.gz" -C "$work" hyperframes
tar -czf "$root/archives/browser.tar.gz" -C "$work/home/.cache" hyperframes
printf '%s\n' "${entry#"$work/"}" > "$root/archives/entry.txt"
{
  git rev-parse HEAD
  uname -m
  cat /etc/os-release
  "$work/bin/node" --version
  "$work/bin/node" "$entry" --version
  ffmpeg -version | sed -n '1p'
  sha256sum "$work/hyperframes/package-lock.json"
  find "$HOME/.cache/hyperframes" -type f -name chrome -exec ldd {} \;
} > "$root/archives/environment.txt"
(cd "$root/archives" && sha256sum node.tar.gz hyperframes.tar.gz browser.tar.gz entry.txt environment.txt > SHA256SUMS)
