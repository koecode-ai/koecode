#!/usr/bin/env bash
# Starts and stops an emulator for the instrumented tests, so it only runs while they do (an idle emulator left
# on for days takes most of the Mac's cores):
#
#   scripts/emulator.sh start <avd>     boots it without a window, sound or snapshot saving, with
#                                       KOECODE_EMULATOR_CORES cores (4 by default) on KOECODE_EMULATOR_PORT
#                                       (5554 by default), waits until Android has booted and prints its adb serial
#   scripts/emulator.sh stop <serial>   shuts it down and waits until it is gone
#
# scripts/check.sh uses it with KOECODE_CHECK_AVD. An emulator already on that port is not touched: start fails.
set -euo pipefail

source "$(dirname "$0")/common.sh"

adb="$ANDROID_HOME/platform-tools/adb"

running() { "$adb" devices | grep -q "^$1[[:space:]]"; }

case "${1:-}" in
    start)
        avd="${2:?usage: scripts/emulator.sh start <avd>}"
        port="${KOECODE_EMULATOR_PORT:-5554}"
        serial="emulator-$port"
        if running "$serial"; then
            printf 'emulator.sh: %s is already running; stop it first or use another KOECODE_EMULATOR_PORT\n' "$serial" >&2
            exit 1
        fi
        log="$KOECODE_BUILD_DIR/emulator-$avd.log"
        nohup "$ANDROID_HOME/emulator/emulator" -avd "$avd" -port "$port" -cores "${KOECODE_EMULATOR_CORES:-4}" \
            -no-window -no-audio -no-boot-anim -no-snapshot-save > "$log" 2>&1 &
        for _ in $(seq 1 300); do
            if [[ "$("$adb" -s "$serial" shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" == 1 ]]; then
                printf '%s\n' "$serial"
                exit 0
            fi
            sleep 1
        done
        printf 'emulator.sh: %s did not boot in 300 s (%s)\n' "$avd" "$log" >&2
        "$adb" -s "$serial" emu kill > /dev/null 2>&1 || true
        exit 1
        ;;
    stop)
        serial="${2:?usage: scripts/emulator.sh stop <serial>}"
        "$adb" -s "$serial" emu kill > /dev/null 2>&1 || true
        for _ in $(seq 1 60); do
            running "$serial" || exit 0
            sleep 1
        done
        printf 'emulator.sh: %s is still running after 60 s\n' "$serial" >&2
        exit 1
        ;;
    *)
        printf 'usage: scripts/emulator.sh start <avd> | stop <serial>\n' >&2
        exit 2
        ;;
esac
