#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p results
pkg=io.agentfactory.mobile
cleanup() {
  adb logcat -d -t 3000 >results/logcat.txt 2>&1 || true
  if [[ $1 != 0 ]]; then
    adb exec-out screencap -p >results/failure-screen.png || true
    adb shell uiautomator dump /sdcard/p0-window.xml >/dev/null 2>&1 && adb pull /sdcard/p0-window.xml results/failure-window.xml || true
  fi
}
trap 'cleanup $?' EXIT
adb shell getprop ro.build.fingerprint >results/device.txt
adb shell wm dismiss-keyguard
adb install -r -t app/build/outputs/apk/debug/app-debug.apk
adb install -r -t app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb shell cmd connectivity airplane-mode enable
adb shell svc wifi disable
adb shell svc data disable
adb shell settings get global airplane_mode_on | tr -d '\r' | tee results/airplane-mode.txt
grep -Fxq '1' results/airplane-mode.txt
adb logcat -c
timeout 240 adb shell am instrument -w -r -e class "$pkg.EmulatorFlowTest" "$pkg.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r' | tee results/instrumentation.txt
# am instrument can exit zero with failed, ignored or undiscovered tests.
grep -Exq 'OK \(2 tests\)' results/instrumentation.txt
grep -Fxq 'INSTRUMENTATION_CODE: -1' results/instrumentation.txt
adb exec-out run-as "$pkg" cat files/p0-receipt.json >results/device-receipt.json
adb exec-out run-as "$pkg" cat files/p0-export.mp4 >results/export.mp4
python3 ci/verify-export.py app/src/androidTest/assets/p0-source.mp4 results/export.mp4 | tee results/host-verification.json
adb exec-out run-as "$pkg" cat files/subtitle-inventory.json >results/subtitle-inventory.json
adb exec-out run-as "$pkg" cat files/subtitle-native-receipt.json >results/subtitle-native-receipt.json
python3 ci/verify-native.py results/agentfactory-debug.apk generated-native results/subtitle-native-receipt.json | tee results/native-verification.json
