#!/usr/bin/env bash
# Test-only; suite content is data and cannot specify an executable.
set -euo pipefail
umask 077
if [[ $# != 5 ]]; then
  echo "usage: $0 BASELINE_REV CURRENT_REV CASE_YAML FIXTURE_ROOT REPORT_JSON" >&2
  exit 2
fi
here=$(cd "$(dirname "$0")" && pwd -P)
repo=$(git -C "$here" rev-parse --show-toplevel)
case_yaml=$(realpath -e -- "$3")
fixtures=$(realpath -e -- "$4")
report=$(realpath -m -- "$5")
if [[ -e $report ]]; then
  echo "report already exists: $report" >&2
  exit 2
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export GOTOOLCHAIN=local GOWORK=off GOPROXY=off GOFLAGS=-mod=readonly
run() {
  local phase=$1 ref=$2 revision tree target
  revision=$(git -C "$repo" rev-parse --verify --end-of-options "$ref^{commit}") || return 2
  tree=$(git -C "$repo" rev-parse "$revision^{tree}") || return 2
  target=$tmp/$phase
  mkdir "$target" || return 2
  (git -C "$repo" archive "$revision" | tar -xf - -C "$target") || return 2
  python3 - "$target" "$here/skill-regression" "$phase" > "$tmp/$phase.overlay.json" <<'PY' || return 2
import json, os, sys
target, source, phase = sys.argv[1:]
files = {"common": "probe", "chip": "chip", "adapter": phase}
print(json.dumps({"Replace": {
    os.path.join(target, "zz_skill_regression_" + key + "_test.go"): os.path.join(source, name + ".go.txt")
    for key, name in files.items()
}}))
PY
  (cd "$target" &&
    AF_REGRESSION_PHASE="$phase" AF_REGRESSION_REV="$revision" AF_REGRESSION_TREE="$tree" \
    AF_REGRESSION_FIXTURES="$fixtures" AF_REGRESSION_CASE="$case_yaml" \
    AF_REGRESSION_RESULT="$tmp/$phase.result.json" \
    "${AF_GO:-go}" test -count=1 -overlay="$tmp/$phase.overlay.json" -run '^TestVideoSkillRegression$' -v .)
}
before=0; after=0
run baseline "$1" || before=$?
run current "$2" || after=$?
python3 - "$tmp" "$report" "$before" "$after" <<'PY'
import json, pathlib, sys
folder, dest = map(pathlib.Path, sys.argv[1:3])
states = dict(zip(("baseline", "current"), map(int, sys.argv[3:])))
out = {"schema": "agentfactory.skill-regression-comparison/v1", "runs": {}, "comparison": []}
for phase, status in states.items():
    path = folder / (phase + ".result.json")
    result = json.loads(path.read_bytes()) if path.is_file() else {}
    out["runs"][phase] = {"go_test_exit": status, **result}
baseline, current = (out["runs"][p] for p in ("baseline", "current"))
b, c = ({r["id"]: r for r in phase.get("cases", [])} for phase in (baseline, current))
comparable = bool(b) and b.keys() == c.keys() and len(b) == baseline.get("case_count") == current.get("case_count") and baseline.get("case_sha256") == current.get("case_sha256")
if comparable:
    for key in b:
        out["comparison"].append({"id": key, "baseline": b[key]["actual"]["outcome"], "current": c[key]["actual"]["outcome"]})
out["same_suite_and_complete"] = comparable
out["expected_outcomes_reproduced"] = comparable and not any(states.values()) and all(r["matches_expected"] for r in [*b.values(), *c.values()])
out["release_or_av_pass"] = False
with dest.open("x", encoding="utf-8") as f:
    json.dump(out, f, ensure_ascii=False, indent=2)
    f.write("\n")
print(dest)
sys.exit(0 if out["expected_outcomes_reproduced"] else 1)
PY
