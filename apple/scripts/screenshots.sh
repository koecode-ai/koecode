#!/bin/bash
# Marketing screenshots of the iPhone and the Apple Watch, in Spanish or in
# English, with made-up projects and sessions (iOS/Services/ScreenshotDemo.swift,
# Shared/Models/DemoContent.swift, which speaks the app's language): no Mac is
# involved and no real project, path or client can show up.
#
# Builds Debug for the simulators into its own DerivedData, boots KoeCode's
# iPhone («KoeCode iPhone», scripts/simulators.sh) and a Watch simulator, and
# saves one PNG per screen at native resolution. What it boots it shuts down
# at the end. It never touches a running KoeCode or a real device.
#
# Usage: scripts/screenshots.sh [--lang es|en] [output-dir] [derived-data-dir]
#   --lang            the app's language and the files' names: es (default) or en
#   output-dir        default: ../screenshots/<yyyy-mm> (es), ../screenshots/<yyyy-mm>-en (en)
#   derived-data-dir  default: $KOECODE_BUILD_DIR (else $TMPDIR)/koecode-screenshots
# Env: WATCH (default "Apple Watch Series 11 (46mm)", one of Xcode's),
#      SKIP_BUILD=1 to reuse the last build.
set -euo pipefail

cd "$(dirname "$0")/.."
LANG_CODE=es
if [ "${1:-}" = --lang ]; then
    LANG_CODE="${2:-}"
    shift 2 || shift
fi
# The app's language and the file of each screen, in the order they are taken.
case "$LANG_CODE" in
    es) LANGUAGE_ARGS=(-AppleLanguages "(es)" -AppleLocale es_ES)
        FILES=(1-sesion-voz.png 2-lista-sesiones.png 3-escucha.png 5-emparejamiento.png 6-watch.png)
        SUFFIX="" ;;
    en) LANGUAGE_ARGS=(-AppleLanguages "(en)" -AppleLocale en_US)
        FILES=(1-voice-session.png 2-session-list.png 3-listening.png 5-pairing.png 6-watch.png)
        SUFFIX="-en" ;;
    *) echo "usage: scripts/screenshots.sh [--lang es|en] [output-dir] [derived-data-dir]" >&2; exit 2 ;;
esac
OUT="${1:-../screenshots/$(date +%Y-%m)$SUFFIX}"
DERIVED="${2:-${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}/koecode-screenshots}}"
WATCH="${WATCH:-Apple Watch Series 11 (46mm)}"
# Bundle id prefix: Config/Local.xcconfig's, or the neutral one of Config/Base.xcconfig.
BUNDLE_PREFIX=$( (sed -n 's/^KOECODE_BUNDLE_ID_PREFIX *= *//p' Config/Local.xcconfig Config/Base.xcconfig 2>/dev/null || true) | head -1)
IOS_BUNDLE=$BUNDLE_PREFIX.ios
WATCH_BUNDLE=$BUNDLE_PREFIX.ios.watchkitapp

mkdir -p "$OUT"
OUT="$(cd "$OUT" && pwd)"

# shellcheck source=simulators.sh
source scripts/simulators.sh
trap koe_sim_release EXIT

device_id() {
    xcrun simctl list devices available | grep -F "    $1 (" | head -1 | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/'
}

boot() {
    local id="$1"
    koe_sim_acquire "$id"
    # watchOS is always dark and refuses the setting.
    xcrun simctl ui "$id" appearance dark 2>/dev/null || true
}

# Launches the app on one scene and saves the screen after it settles.
shoot() {
    local id="$1" bundle="$2" scene="$3" file="$4" wait="${5:-4}"
    xcrun simctl terminate "$id" "$bundle" 2>/dev/null || true
    xcrun simctl launch "$id" "$bundle" -KoeScreenshot "$scene" "${LANGUAGE_ARGS[@]}" >/dev/null
    sleep "$wait"
    xcrun simctl io "$id" screenshot --type=png "$OUT/$file" >/dev/null
    echo "  $OUT/$file"
}

IPHONE_ID=$(koe_sim_udid iphone)
WATCH_ID=$(device_id "$WATCH")
[ -n "$WATCH_ID" ] || { echo "No simulator named '$WATCH'" >&2; exit 1; }

if [ "${SKIP_BUILD:-0}" != 1 ]; then
    echo "Building iOS and watchOS (Debug, simulator)…"
    for scheme in iOS watchOS; do
        if [ "$scheme" = iOS ]; then dest="platform=iOS Simulator,id=$IPHONE_ID"; else dest="platform=watchOS Simulator,id=$WATCH_ID"; fi
        xcodebuild build -project KoeCode.xcodeproj -scheme "$scheme" -configuration Debug \
            -destination "$dest" -derivedDataPath "$DERIVED" \
            -skipPackagePluginValidation -skipMacroValidation -quiet
    done
fi
IOS_APP=$(ls -d "$DERIVED"/Build/Products/Debug-iphonesimulator/*.app | grep -v -i widget | head -1)
WATCH_APP=$(ls -d "$DERIVED"/Build/Products/Debug-watchsimulator/*.app | grep -v -i widget | head -1)

echo "iPhone: $KOE_SIM_IPHONE_NAME"
boot "$IPHONE_ID"
xcrun simctl status_bar "$IPHONE_ID" override --time 9:41 --dataNetwork wifi --wifiMode active --wifiBars 3 \
    --cellularMode active --cellularBars 4 --batteryState charged --batteryLevel 100
xcrun simctl install "$IPHONE_ID" "$IOS_APP"
# Without this the first launch asks for notifications or the microphone.
xcrun simctl privacy "$IPHONE_ID" grant microphone "$IOS_BUNDLE" 2>/dev/null || true
shoot "$IPHONE_ID" "$IOS_BUNDLE" session   "${FILES[0]}"
shoot "$IPHONE_ID" "$IOS_BUNDLE" list      "${FILES[1]}"
shoot "$IPHONE_ID" "$IOS_BUNDLE" listening "${FILES[2]}"
shoot "$IPHONE_ID" "$IOS_BUNDLE" pairing   "${FILES[3]}"
xcrun simctl terminate "$IPHONE_ID" "$IOS_BUNDLE" 2>/dev/null || true

echo "Watch: $WATCH"
boot "$WATCH_ID"
xcrun simctl status_bar "$WATCH_ID" override --time 9:41 2>/dev/null || true
xcrun simctl install "$WATCH_ID" "$WATCH_APP"
shoot "$WATCH_ID" "$WATCH_BUNDLE" session "${FILES[4]}" 5
xcrun simctl terminate "$WATCH_ID" "$WATCH_BUNDLE" 2>/dev/null || true

echo "Done: $OUT"
