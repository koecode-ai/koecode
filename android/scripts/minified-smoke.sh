#!/usr/bin/env bash
# The smoke test of the minified build: the release as R8 leaves it, signed with the debug
# key (build type `minified`, never distributed: docs/release/signing.md), installed on an emulator and run
# against the fake engine: pairing by PIN, the sessions, a message in the chat, the agent's terminal, voice on
# and off, and the QR scanner's camera: MinifiedSmokeTest, in testing/minified-smoke, an APK of its own that
# drives the app from outside its process (UiAutomator).
#
#   KOECODE_CHECK_DEVICE=emulator-5554 scripts/minified-smoke.sh
#
# scripts/check.sh runs it with KOECODE_CHECK_DEVICE. It starts the fake engine (scripts/fake-hosts.sh, «demo»,
# window kept open; port KOECODE_SMOKE_ENGINE_PORT, default 8797) and runs
# `:testing:minified-smoke:connectedMinifiedAndroidTest`, which installs the minified app and the test (each
# test clears the app's data first). On an emulator the engine is at 10.0.2.2; on a device, `adb reverse` its
# ports and set KOECODE_CHECK_ENGINE_HOST=127.0.0.1.
#
# A failed run leaves the screen as UiAutomator saw it in the test's logcat (tag MinifiedSmokeTest), under
# $KOECODE_BUILD_DIR/testing-minified-smoke/outputs/androidTest-results/connected/minified/.
set -euo pipefail

source "$(dirname "$0")/common.sh"

device="${KOECODE_CHECK_DEVICE:?KOECODE_CHECK_DEVICE=<adb serial of an emulator>}"

trap stop_fake_hosts EXIT
start_fake_hosts smoke "${KOECODE_CHECK_ENGINE_HOST:-10.0.2.2}" "${KOECODE_SMOKE_ENGINE_PORT:-8797}" 1 --scenario demo
ANDROID_SERIAL="$device" ./gradlew --console=plain -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" \
    :testing:minified-smoke:connectedMinifiedAndroidTest "${host_args[@]}"

# Both tests must have run, not been skipped (no hosts, no camera), nor the run have crashed.
results="$KOECODE_BUILD_DIR/testing-minified-smoke/outputs/androidTest-results/connected/minified"
xml="$(find "$results" -name 'TEST-*.xml' -newer "$hosts_log" | head -n 1)"
[[ -n "$xml" ]] || { printf 'No test results under %s\n' "$results" >&2; exit 1; }
if grep -qE '<skipped|<failure|<error' "$xml"; then
    printf 'MinifiedSmokeTest failed or was skipped (%s)\n' "$xml" >&2
    exit 1
fi
ran="$(grep -o '<testcase ' "$xml" | wc -l | tr -d ' ')"
[[ "$ran" -eq 2 ]] || { printf 'MinifiedSmokeTest ran %s tests, not 2 (%s)\n' "$ran" "$xml" >&2; exit 1; }
printf 'Minified smoke test: %s tests passed on %s.\n' "$ran" "$device"
