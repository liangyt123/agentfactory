#!/usr/bin/env bash
# Linux. Run once, then use the generated launcher in the runtime directory.
set -euo pipefail
base="$(cd "$(dirname "$0")" && pwd)"
runtime="$(realpath -m "${1:-$HOME/.local/share/agentfactory/portrait}")"
for cmd in python3 ffmpeg ffprobe npm node go; do
  command -v "$cmd" >/dev/null || { echo "Missing $cmd" >&2; exit 1; }
done
node -e 'if (+process.versions.node.split(".")[0]<22) throw Error("Use Node 22 or newer")'
font="${PORTRAIT_FONT:-/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc}"
test -r "$font" || { echo "Install fonts-noto-cjk or set PORTRAIT_FONT" >&2; exit 1; }
mkdir -p "$runtime"
(cd "$base/../.." && GOWORK=off go build -mod=readonly -o "$runtime/portrait-dag" ./cmd/portrait-dag)
worker=""
case "${AF_SKILLOPT_MODE:-auto}" in
  auto|required)
    if ! worker="$(bash "$base/setup-skillopt.sh" "$runtime")"; then
      echo "SkillOpt unavailable. Check the source artifact or AF_SKILLOPT_PYTHON." >&2
      [[ "${AF_SKILLOPT_MODE:-auto}" != required && -z "${AF_SKILLOPT_SOURCE:-}" && -z "${AF_SKILLOPT_PYTHON:-}" ]] || exit 2
      worker=""
    fi ;;
  off) worker=disabled ;;
  *) echo "AF_SKILLOPT_MODE must be auto, required or off" >&2; exit 2 ;;
esac
python3 -m venv "$runtime/venv"
"$runtime/venv/bin/python" -m pip install -r "$base/requirements-director.txt"
npm ci --prefix "$base/animation" --ignore-scripts --no-audit --no-fund
npm install --prefix "$runtime" --no-audit --no-fund --save-exact hyperframes@0.10.30
export PATH="$runtime/venv/bin:$runtime/node_modules/.bin:$PATH"
test "$(hyperframes --version)" = 0.10.30
(cd "$base/animation"; node --test *.test.cjs)
browser="${HYPERFRAMES_BROWSER_PATH:-$(command -v chromium || command -v google-chrome || true)}"
test -x "$browser" || { echo "Set HYPERFRAMES_BROWSER_PATH to Chrome or Chromium" >&2; exit 1; }
{
  echo '#!/usr/bin/env bash'
  printf 'export AF_PORTRAIT_DAG=%q\n' "$runtime/portrait-dag"
  printf 'export PATH=%q:$PATH\n' "$runtime/venv/bin:$runtime/node_modules/.bin"
  printf 'export PORTRAIT_FONT=%q HYPERFRAMES_BROWSER_PATH=%q\n' "$font" "$browser"
  printf 'export AF_SKILLOPT_PYTHON=%q\n' "${worker:-unavailable}"
  printf 'if [[ "${1:-}" = --check-skillopt ]]; then\n'
  printf '  [[ "$AF_SKILLOPT_PYTHON" = /* ]] || { echo "SkillOpt: $AF_SKILLOPT_PYTHON" >&2; exit 2; }\n'
  printf '  exec "$AF_SKILLOPT_PYTHON" -E -s %q check\nfi\n' "$base/skillopt_runtime.py"
  printf 'exec python %q "$@"\n' "$base/portrait_trial.py"
} > "$runtime/portrait"
chmod +x "$runtime/portrait"
echo "$runtime/portrait"
