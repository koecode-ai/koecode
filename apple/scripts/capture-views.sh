#!/bin/bash
# Captures of the screens a view refactor touches, to compare its before and
# after by eye: the session list, a session, the pairing screens, the
# connection screen, the debug panel and, on the Mac, the Plan tab.
#
# - iPhone and iPad: a Debug build on two simulators, one PNG per demo scene
#   of iOS/Services/ScreenshotDemo.swift (made-up projects and sessions, no
#   Mac involved).
# - Mac: macOSTests/ViewCaptureTests.swift through scripts/run-mac-tests.sh,
#   so it runs on the isolated test host and never touches the user's
#   KoeCode, defaults, keychain or engine.
#
# Usage: scripts/capture-views.sh <output-dir> [derived-data-dir]
#   derived-data-dir  default: ${KOECODE_BUILD_DIR:-$TMPDIR/koecode-captures}
# The iOS scenes run on KoeCode's own simulators, «KoeCode iPhone» and «KoeCode iPad» (scripts/simulators.sh:
# created the first time, waited for while another run holds them).
# Env: KOECODE_CAPTURE_ONLY=ios|mac to take one side only,
#      KOECODE_CAPTURE_SKIP_BUILD=1 to reuse the last iOS build,
#      KOECODE_CAPTURE_SCENES="list listInbox" to take only those iOS scenes
#        (e.g. "filePreview fileDownload": a PDF in its viewer and a large file's download),
#      KOECODE_CAPTURE_THEME=light to take the iOS scenes in light mode (files end in -light),
#      KOECODE_CAPTURE_LANGUAGE=en to take everything in English (the demo content speaks the app's
#        language; es by default),
#      KOECODE_CAPTURE_MAC_TESTS="sidebar sidebarIndicators" to take only those Mac captures (ViewCaptureTests' tests).
# The scenes keep the simulator's orientation (Device › Rotate Left for the iPad in landscape:
# iPadOS ignores an app's request) and the images are saved upright: the app writes down the
# orientation it is shown in (ScreenshotDemo.shownOrientationFile) and the script turns the
# screenshot, which simctl always takes as the device's portrait. The simulators the script boots are shut down
# at the end; one already running is left as it was.
set -euo pipefail

cd "$(dirname "$0")/.."
[ $# -ge 1 ] || { echo "usage: $0 <output-dir> [derived-data-dir]" >&2; exit 2; }
mkdir -p "$1"
OUT="$(cd "$1" && pwd)"
DERIVED="${2:-${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}/koecode-captures}}"
ONLY="${KOECODE_CAPTURE_ONLY:-}"
THEME="${KOECODE_CAPTURE_THEME:-dark}"
case "${KOECODE_CAPTURE_LANGUAGE:-es}" in
    es) LANGUAGE_ARGS=(-AppleLanguages "(es)" -AppleLocale es_ES); MAC_LANGUAGE=es ;;
    en) LANGUAGE_ARGS=(-AppleLanguages "(en)" -AppleLocale en_US); MAC_LANGUAGE=en ;;
    *) echo "KOECODE_CAPTURE_LANGUAGE must be es or en" >&2; exit 2 ;;
esac
MAC_TESTS=(-only-testing:macOSTests/ViewCaptureTests)
if [ -n "${KOECODE_CAPTURE_MAC_TESTS:-}" ]; then
    MAC_TESTS=()
    for test in $KOECODE_CAPTURE_MAC_TESTS; do MAC_TESTS+=("-only-testing:macOSTests/ViewCaptureTests/$test()"); done
fi
# Bundle id prefix: Config/Local.xcconfig's, or the neutral one of Config/Base.xcconfig.
# A worktree without Config/Local.xcconfig takes Base's (sed exits non-zero on the missing file).
BUNDLE_PREFIX=$( (sed -n 's/^KOECODE_BUNDLE_ID_PREFIX *= *//p' Config/Local.xcconfig Config/Base.xcconfig 2>/dev/null || true) | head -1)
IOS_BUNDLE=$BUNDLE_PREFIX.ios
read -r -a SCENES <<< "${KOECODE_CAPTURE_SCENES:-list listActive listInbox listProject session listening discovery pairing addMac disconnected debug}"

# shellcheck source=simulators.sh
source scripts/simulators.sh

prepare() {
    local id="$1" cellular=()
    # A freshly booted iPhone shows its bars as "searching" unless they are fixed too;
    # the iPad has no cellular indicator.
    [ "$2" = iphone ] && cellular=(--cellularMode active --cellularBars 4)
    koe_sim_acquire "$id"
    xcrun simctl ui "$id" appearance "$THEME"
    xcrun simctl status_bar "$id" clear
    xcrun simctl status_bar "$id" override --time 9:41 --dataNetwork wifi --wifiMode active --wifiBars 3 \
        ${cellular[@]+"${cellular[@]}"} --batteryState charged --batteryLevel 100
    xcrun simctl install "$id" "$IOS_APP"
    # Without this the first launch asks for the microphone.
    xcrun simctl privacy "$id" grant microphone "$IOS_BUNDLE" 2>/dev/null || true
}

shoot() {
    local id="$1" prefix="$2" scene="$3" suffix="" file shown
    [ "$THEME" = dark ] || suffix="-$THEME"
    file="$OUT/$prefix-$scene$suffix.png"
    xcrun simctl terminate "$id" "$IOS_BUNDLE" 2>/dev/null || true
    xcrun simctl launch "$id" "$IOS_BUNDLE" -KoeScreenshot "$scene" -KoeScreenshotTheme "$THEME" \
        "${LANGUAGE_ARGS[@]}" >/dev/null
    sleep 5
    # A scene that still brings something up (a tab's menu) holds its pending file until it is on screen.
    pending="$(xcrun simctl get_app_container "$id" "$IOS_BUNDLE" data)/tmp/koe-screenshot-pending"
    for _ in $(seq 1 30); do [ -e "$pending" ] || break; sleep 0.5; done
    xcrun simctl io "$id" screenshot --type=png "$file" >/dev/null 2>&1
    shown=$(cat "$(xcrun simctl get_app_container "$id" "$IOS_BUNDLE" data)/tmp/koe-screenshot-orientation" 2>/dev/null || true)
    case "$shown" in
        landscapeLeft) sips -r 90 "$file" >/dev/null ;;
        landscapeRight) sips -r 270 "$file" >/dev/null ;;
        portraitUpsideDown) sips -r 180 "$file" >/dev/null ;;
    esac
    echo "  $file${shown:+ ($shown)}"
}

trap koe_sim_release EXIT

if [ "$ONLY" != mac ]; then
    IPHONE_ID=$(koe_sim_udid iphone)
    IPAD_ID=$(koe_sim_udid ipad)
    if [ "${KOECODE_CAPTURE_SKIP_BUILD:-0}" != 1 ]; then
        echo "Building iOS (Debug, simulator)…"
        xcodebuild build -project KoeCode.xcodeproj -scheme iOS -configuration Debug \
            -destination "generic/platform=iOS Simulator" -derivedDataPath "$DERIVED" \
            -skipPackagePluginValidation -skipMacroValidation COMPILER_INDEX_STORE_ENABLE=NO -quiet
    fi
    IOS_APP=""
    for app in "$DERIVED"/Build/Products/Debug-iphonesimulator/*.app; do
        if [ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Info.plist" 2>/dev/null)" = "$IOS_BUNDLE" ]; then
            IOS_APP="$app"
        fi
    done
    [ -n "$IOS_APP" ] || { echo "No $IOS_BUNDLE app in $DERIVED" >&2; exit 1; }
    for device in iphone ipad; do
        if [ "$device" = iphone ]; then id="$IPHONE_ID"; else id="$IPAD_ID"; fi
        koe_sim_name "$device"
        prepare "$id" "$device"
        for scene in "${SCENES[@]}"; do
            shoot "$id" "$device" "$scene"
        done
        xcrun simctl terminate "$id" "$IOS_BUNDLE" 2>/dev/null || true
        # Done with it: shut down if this run booted it, and free it for the next run.
        koe_sim_release
    done
fi

if [ "$ONLY" != ios ]; then
    echo "Mac"
    mkdir -p "$DERIVED"
    LOG="$DERIVED/capture-views-mac.log"
    if ! TEST_RUNNER_KOECODE_CAPTURE_DIR="$OUT" KOECODE_MAC_TESTS_LANGUAGE="$MAC_LANGUAGE" scripts/run-mac-tests.sh "$DERIVED" \
            "${MAC_TESTS[@]}" COMPILER_INDEX_STORE_ENABLE=NO >"$LOG" 2>&1; then
        tail -40 "$LOG" >&2
        echo "Mac captures failed; full log: $LOG" >&2
        exit 1
    fi
    ls "$OUT"/mac-*.png | sed 's/^/  /'
fi

echo "Done: $OUT"
