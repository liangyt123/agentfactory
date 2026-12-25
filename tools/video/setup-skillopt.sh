#!/usr/bin/env bash
# stdout is reserved for the verified worker interpreter path.
set -euo pipefail
umask 077
base="$(cd "$(dirname "$0")" && pwd)"
runtime="$(realpath -m "${1:?usage: setup-skillopt.sh RUNTIME}")"
check="$base/skillopt_runtime.py"
pin="$(python3 -E -s "$check" pin)"
mkdir -p "$runtime"
exec 9>"$runtime/.skillopt.lock"
flock 9
validate() {
  "$1" -E -s "$check" check >&2 && "$1" -I -m pip check >&2
}
if [[ -n "${AF_SKILLOPT_PYTHON:-}" ]]; then
  [[ "$AF_SKILLOPT_PYTHON" = /* && -x "$AF_SKILLOPT_PYTHON" ]] || { echo "Expected absolute AF_SKILLOPT_PYTHON" >&2; exit 2; }
  validate "$AF_SKILLOPT_PYTHON"
  printf '%s\n' "$AF_SKILLOPT_PYTHON"
  exit
fi
venv="$runtime/skillopt-$pin"
if [[ -x "$venv/bin/python" ]] && validate "$venv/bin/python"; then
  echo "$venv/bin/python"
  exit
fi
work="$(mktemp -d "$runtime/.source-XXXXXXXX")"
trap 'rm -rf -- "$work"' EXIT
source_dir="${AF_SKILLOPT_SOURCE:-}"
if [[ -z "$source_dir" ]]; then
  command -v gh >/dev/null || { echo "Set AF_SKILLOPT_SOURCE or install GitHub CLI" >&2; exit 2; }
  source_dir="$work/artifact"
  GH_PROMPT_DISABLED=1 timeout 120 gh run download -R liangyt123/agentfactory -n "skillopt-source-$pin" -D "$source_dir" >&2
fi
python3 -E -s "$check" unpack "$source_dir" "$work/checkout"
# Build at its final location. Never overwrite a working runtime on a failed upgrade.
if [[ -e "$venv" ]]; then
  backup="$(mktemp -d "$runtime/.previous-XXXXXXXX")"
  mv -- "$venv" "$backup/venv"
fi
python3 -m venv "$venv"
"$venv/bin/python" -I -m pip install --disable-pip-version-check --no-cache-dir "$work/checkout" >&2
validate "$venv/bin/python"
echo "$venv/bin/python"
