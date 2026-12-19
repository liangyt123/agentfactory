#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
pkg=io.agentfactory.mobile
cleanup() {
  adb logcat -d -t 3000 >results/logcat.txt 2>&1 || true
  if [[ $1 != 0 ]]; then
    adb exec-out screencap -p >results/failure-screen.png || true
    adb exec-out run-as "$pkg" cat files/picker-failure.xml >results/document-picker-failure.xml 2>/dev/null || true
    adb shell uiautomator dump /sdcard/p0-window.xml >/dev/null 2>&1 && adb pull /sdcard/p0-window.xml results/failure-window.xml || true
  fi
}
trap 'cleanup $?' EXIT
python3 ci/trace-comparison.py source app/src/androidTest/assets/comparison-input.mp4 results | tee results/comparison-source-clock.json
adb shell getprop ro.build.fingerprint >results/device.txt
adb shell wm dismiss-keyguard
adb install -r -t app/build/outputs/apk/debug/app-debug.apk
adb install -r -t app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb shell mkdir -p /sdcard/Download
adb push app/src/androidTest/assets/AF-P0-subtitle.srt \
  app/src/androidTest/assets/AF-P0-transcript-valid.json \
  app/src/androidTest/assets/AF-P0-transcript-mismatch.json /sdcard/Download/
for fixture in AF-P0-subtitle.srt AF-P0-transcript-valid.json AF-P0-transcript-mismatch.json; do
  original=$(sha256sum "app/src/androidTest/assets/$fixture" | cut -d ' ' -f1)
  staged=$(adb shell sha256sum "/sdcard/Download/$fixture" | tr -d '\r' | cut -d ' ' -f1)
  [[ "$original" == "$staged" ]]
  printf '%s  %s\n' "$staged" "$fixture"
done | tee results/staged-subtitles.sha256
adb push app/src/androidTest/assets/AF-test-template.sqlite /sdcard/Download/
adb shell cmd connectivity airplane-mode enable
adb shell svc wifi disable
adb shell svc data disable
adb shell settings get global airplane_mode_on | tr -d '\r' | tee results/airplane-mode.txt
grep -Fxq '1' results/airplane-mode.txt
adb logcat -c
timeout 240 adb shell am instrument -w -r -e class "$pkg.EmulatorFlowTest" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r' | tee results/instrumentation.txt
# am instrument can exit zero with failed, ignored or undiscovered tests.
grep -Exq 'OK \(4 tests\)' results/instrumentation.txt
grep -Fxq 'INSTRUMENTATION_CODE: -1' results/instrumentation.txt
adb shell am force-stop "$pkg"
timeout 120 adb shell am instrument -w -r -e class "$pkg.TemplateRelaunchTest" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r' | tee results/instrumentation-relaunch.txt
grep -Exq 'OK \(1 test\)' results/instrumentation-relaunch.txt
grep -Fxq 'INSTRUMENTATION_CODE: -1' results/instrumentation-relaunch.txt
adb exec-out run-as "$pkg" cat files/p0-receipt.json >results/device-receipt.json
adb exec-out run-as "$pkg" cat files/p0-export.mp4 >results/export.mp4
python3 ci/verify-export.py app/src/androidTest/assets/p0-source.mp4 results/export.mp4 | tee results/host-verification.json
adb exec-out run-as "$pkg" cat files/subtitle-inventory.json >results/subtitle-inventory.json
adb exec-out run-as "$pkg" cat files/subtitle-native-receipt.json >results/subtitle-native-receipt.json
python3 ci/verify-native.py results/agentfactory-debug.apk generated-native results/subtitle-native-receipt.json | tee results/native-verification.json
adb exec-out run-as "$pkg" cat files/asr-input.wav >results/asr-input.wav
adb exec-out run-as "$pkg" cat files/asr-stereo.wav >results/asr-stereo.wav
python3 ci/verify-asr-audio.py results/asr-input.wav results/asr-stereo.wav | tee results/asr-audio-verification.json
adb exec-out run-as "$pkg" cat files/template-preflight.json >results/template-preflight.json
job=$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["job"])' results/template-preflight.json)
[[ $job =~ ^job-[0-9]+$ ]]
adb exec-out run-as "$pkg" cat "files/template-preflights/$job/source-asr.wav" >results/template-source-asr.wav
python3 ci/verify-asr-audio.py --job app/src/androidTest/assets/p0-source.mp4 results/template-preflight.json results/template-source-asr.wav | tee results/template-audio-verification.json

# The renderer proof uses owned test input only; the ordinary P0 and relaunch
# tests above are unchanged. adb only retrieves the real device's output.
comparison_instrument_exit=0
timeout 180 adb shell am instrument -w -r -e class "$pkg.ComparisonRenderTest" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r' | tee results/instrumentation-comparison.txt || comparison_instrument_exit=$?
# Fetch and print the bounded trace before the original verdict, even when it failed.
if adb exec-out run-as "$pkg" cat files/comparison-render-proof/device-trace.json >results/comparison-device-trace.json.tmp; then
  mv results/comparison-device-trace.json.tmp results/comparison-device-trace.json
  python3 ci/trace-comparison.py report results/comparison-device-trace.json results/comparison-source-clock.json | tee results/comparison-stage-clock.json
else
  rm -f results/comparison-device-trace.json.tmp
  printf '%s\n' 'Comparison device trace was unavailable' >&2
fi
[[ "$comparison_instrument_exit" == 0 ]]
grep -Exq 'OK \(1 test\)' results/instrumentation-comparison.txt
grep -Fxq 'INSTRUMENTATION_CODE: -1' results/instrumentation-comparison.txt
adb exec-out run-as "$pkg" cat files/comparison-render-proof/comparison-output.mp4 >results/comparison-output.mp4
adb exec-out run-as "$pkg" cat files/comparison-render-proof/device-render.json >results/comparison-device-render.json
cp app/src/androidTest/assets/comparison-plan{,-proof}.json results/
python3 ci/verify-comparison.py app/src/androidTest/assets/comparison-input.mp4 results/comparison-output.mp4 results/comparison-plan.json results/comparison-plan-proof.json results/comparison-device-render.json | tee results/comparison-decoded-verification.json

# Exercise the real packaged Go base planner only after preserving all prior
# device regressions and the independently verified render proof.
adb shell am force-stop "$pkg"
timeout 180 adb shell am instrument -w -r \
  -e class "$pkg.TemplatePlanningTest#makesAPlanWithRealOfflineGoOnlyForBoundTimedSpeech" \
  "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r' | tee results/instrumentation-planning.txt
grep -Exq 'OK \(1 test\)' results/instrumentation-planning.txt
grep -Fxq 'INSTRUMENTATION_CODE: -1' results/instrumentation-planning.txt
adb shell am force-stop "$pkg"
timeout 120 adb shell am instrument -w -r \
  -e class "$pkg.TemplatePlanningTest#restoresTheSamePlanAfterForceStop" \
  "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r' | tee results/instrumentation-planning-relaunch.txt
grep -Exq 'OK \(1 test\)' results/instrumentation-planning-relaunch.txt
grep -Fxq 'INSTRUMENTATION_CODE: -1' results/instrumentation-planning-relaunch.txt
adb exec-out run-as "$pkg" cat files/template-preflight.json | tee results/template-plan-receipt.json
read -r plan_job plan_sha < <(python3 -c 'import json; r=json.load(open("results/template-plan-receipt.json")); print(r["job"], r["planning"]["plan_sha256"])')
[[ $plan_job =~ ^job-[0-9]+$ && $plan_sha =~ ^[0-9a-f]{64}$ ]]
adb exec-out run-as "$pkg" cat "files/template-preflights/$plan_job/cas/$plan_sha" >results/template-base-plan.json
actual_plan=$(sha256sum results/template-base-plan.json | cut -d ' ' -f1)
[[ $actual_plan == "$plan_sha" ]]
