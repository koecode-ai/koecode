#!/bin/bash
# release.sh <piece> <version> <build> <out> rehearse | build
# release.sh mac <version> <build> <out> notarize <zip of build's app>
#
# 'build' archives and exports, signed. That is all of the iPhone app. The Mac's still has to be notarized: 'notarize' does it
# with nothing that Xcode builds around, and leaves what scripts/release publishes later but for the Sparkle feed, whose
# key is not here. 'rehearse' does all of it at once with an ad hoc signature and without Apple.
set -euo pipefail
piece=$1 version=$2 build=$3 out=$4 mode=$5 from=${6:-}
# Before the trap: with one, macOS's bash ends such an error as a success.
case $mode in
    rehearse) ;;
    build) : "${KOE_TEAM:?}" "${KOE_EXPORT_OPTIONS:?}" ;;
    notarize)
        : "${KOE_TEAM:?}" "${KOECODE_SIGN_IDENTITY:?}"
        [[ $piece == mac && -f $from ]] || exit 2
        engine/packaging/notarize.sh --check
        ;;
    *) exit 2 ;;
esac
work=$(mktemp -d "$PWD/.apple-release.XXXXXX")
trap 'rm -rf "$work"' EXIT

check_version() {
    local plist=$1/Info.plist
    if [[ $piece == mac ]]; then
        plist="$1/Contents/Info.plist"
        "$1/Contents/Helpers/koecode" version --json | python3 -c '
import json, sys
report = json.load(sys.stdin)
sys.exit(report["version"] != sys.argv[1] or report.get("build") != int(sys.argv[2]))
' "v$version" "$build" || return 1
    fi
    [[ $(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$plist") == "$version" ]] || return 1
    [[ $(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$plist") == "$build" ]] || return 1
}

# mac_files <app>: the archive of the updates and the disk image.
mac_files() {
    ditto -c -k --keepParent "$1" "$out/KoeCode-$version.zip"
    apple/scripts/make-dmg.sh "$1" "$out/KoeCode-$version.dmg"
}

if [[ $mode == notarize ]]; then
    notarize() {
        engine/packaging/notarize.sh "$1"
        xcrun stapler staple "$2"
        xcrun stapler validate "$2"
    }
    ditto -x -k "$from" "$work/app"
    app="$work/app/KoeCode.app"
    codesign --verify --deep --strict "-R=anchor apple generic and certificate leaf[subject.OU] = \"$KOE_TEAM\"" "$app"
    check_version "$app"
    notarize "$from" "$app"
    mac_files "$app"
    dmg="$out/KoeCode-$version.dmg"
    codesign --timestamp --sign "$KOECODE_SIGN_IDENTITY" "$dmg"
    notarize "$dmg" "$dmg"
    hdiutil verify "$dmg"
    exit
fi

# The packages of others and the build phases run from here on. What can notarize and upload in the team's name is not
# for them.
unset KOECODE_NOTARY_KEY KOECODE_NOTARY_KEY_ID KOECODE_NOTARY_ISSUER_ID KOECODE_NOTARY_KEY_FILE KOECODE_NOTARY_PROFILE
scheme=iOS
destination='generic/platform=iOS'
if [[ $piece == mac ]]; then
    scheme=macOS
    destination='generic/platform=macOS'
fi
args=()
if [[ $mode == rehearse ]]; then
    args+=(CODE_SIGNING_ALLOWED=NO CODE_SIGN_IDENTITY= CODE_SIGNING_REQUIRED=NO)
else
    args+=("DEVELOPMENT_TEAM=$KOE_TEAM")
    option() { /usr/libexec/PlistBuddy -c "Print :$1" "$KOE_EXPORT_OPTIONS" 2>/dev/null || true; }
    [[ $(option destination) != upload ]] || exit 2
    # Without an Apple account to manage the signing (publisher-config.py), the archive is signed like the export.
    if [[ $(option signingStyle) == manual ]]; then
        args+=(CODE_SIGN_STYLE=Manual "CODE_SIGN_IDENTITY=$(option signingCertificate)")
    fi
    # An official build sends telemetry: its app id, as the archive will resolve it, and never printed.
    setting=KOECODE_TELEMETRYDECK_APP_ID_IOS
    [[ $piece != mac ]] || setting=KOECODE_TELEMETRYDECK_APP_ID_MACOS
    settings=$(xcodebuild -showBuildSettings -project apple/KoeCode.xcodeproj -scheme "$scheme" -configuration Release)
    if ! grep -qE "^ *$setting = *[^ ]" <<<"$settings"; then
        echo "release.sh: no TelemetryDeck app id: set $setting in apple/Config/Local.xcconfig" >&2
        exit 1
    fi
fi
xcodebuild archive -project apple/KoeCode.xcodeproj -scheme "$scheme" -configuration Release \
    -destination "$destination" -derivedDataPath "$work/derived" -archivePath "$work/KoeCode.xcarchive" \
    -skipPackagePluginValidation -skipMacroValidation -quiet ENABLE_HARDENED_RUNTIME=YES "KOE_VERSION=v$version" "KOE_BUILD_NUMBER=$build" "${args[@]}"
apps="$work/KoeCode.xcarchive/Products/Applications"
if [[ $mode == build ]]; then
    xcodebuild -exportArchive -archivePath "$work/KoeCode.xcarchive" -exportPath "$work/export" \
        -exportOptionsPlist "$KOE_EXPORT_OPTIONS" -quiet
    apps="$work/export"
    if [[ $piece == ios ]]; then
        ipa=("$apps"/*.ipa)
        [[ ${#ipa[@]} == 1 ]]
        ditto -x -k "${ipa[0]}" "$work/unpacked"
        apps="$work/unpacked/Payload"
    fi
fi
matches=("$apps"/*.app)
[[ ${#matches[@]} == 1 ]]
app=${matches[0]}
check_version "$app"
if [[ $mode == rehearse ]]; then
    codesign --force --deep --sign - "$app"
fi
codesign --verify --deep --strict "$app"
# The archive goes when this ends, and only its symbols turn a crash report into lines of code.
# They stay apart from what is published. The engine needs no dSYM: Go keeps its line table in the binary.
symbols="$work/KoeCode-$piece-$version-$build-symbols"
mkdir -p "$symbols" "$out/symbols"
ditto "$work/KoeCode.xcarchive/dSYMs" "$symbols/dSYMs"
python3 apple/scripts/check-symbols.py "$app" "$symbols/dSYMs"
if [[ $piece == mac ]]; then
    ditto "$app/Contents/Helpers/koecode" "$symbols/koecode"
fi
ditto -c -k --keepParent "$symbols" "$out/symbols/$(basename "$symbols").zip"
case $piece-$mode in
    ios-build)
        python3 apple/scripts/check-ios-app.py --store "$app"
        cp "${ipa[0]}" "$out/KoeCode-$version.ipa"
        ;;
    ios-rehearse)
        python3 apple/scripts/check-ios-app.py "$app"
        ditto -c -k --keepParent "$app" "$out/KoeCode-$version.test.zip"
        ;;
    mac-build) ditto -c -k --keepParent "$app" "$out/KoeCode-$version.app.zip" ;;
    mac-rehearse)
        mac_files "$app"
        hdiutil verify "$out/KoeCode-$version.dmg"
        ;;
    *) exit 2 ;;
esac
