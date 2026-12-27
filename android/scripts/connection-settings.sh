#!/usr/bin/env bash
# Focused engine-page tests on a disposable emulator. The engine and its relay are isolated.
set -eo pipefail
# shellcheck source=scripts/common.sh
source "$(dirname "$0")/common.sh"
export KOECODE_CHECK_AVD="${KOECODE_CHECK_AVD:-koecode-f1}"
serial=$(scripts/emulator.sh start "$KOECODE_CHECK_AVD")
adb="$ANDROID_HOME/platform-tools/adb"
cleanup() {
    if [[ -n "${preview_relay:-}" ]]; then "$adb" -s "$serial" reverse --remove "tcp:$preview_relay" || true; fi
    stop_preview_engine
    stop_fake_hosts
    scripts/emulator.sh stop "$serial"
}
trap cleanup EXIT
check_device() {
    local classes="$1"
    shift
    ANDROID_SERIAL="$serial" ./gradlew --console=plain -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" \
        :app:connectedDebugAndroidTest "-Pandroid.testInstrumentationRunnerArguments.class=$classes" "$@"
}
case "${1:-}" in
    --engine)
        KOECODE_SETTINGS_AVD="$serial" start_preview_engine settings
        "$adb" -s "$serial" reverse "tcp:$preview_relay" "tcp:$preview_relay"
        preview_args 10.0.2.2
        check_device ai.koecode.android.ConnectionSettingsDeviceTest "${preview_args[@]}"
        for _ in $(seq 1 50); do
            [[ -f "$preview_state/data/local-only" ]] && break
            sleep 0.2
        done
        [[ -f "$preview_state/data/local-only" ]] || { echo "Missing host readback ($preview_log)" >&2; exit 1; }
        ;;
    --capture|'')
        start_fake_hosts connection-settings 10.0.2.2 "${KOECODE_CHECK_ENGINE_PORT:-18777}" 2 --scenario demo
        capture=false
        if [[ "${1:-}" == --capture ]]; then capture=true; fi
        cases=(
            ConnectionSettingsUiTest
            'EngineListUiTest#detailsFromASecondEngineOpenItsPageWhileShowingAll[KoeWire]'
            'TabletSettingsUiTest#aPageGoesOnItsSectionAndBackGoesThroughBoth[KoeWire]'
            'TabletSettingsUiTest#aLinkFromOutsideSettingsGoesBackToWhereItWas[KoeWire]'
            'TabletSettingsUiTest#aChangeOfWidthKeepsThePageAndTheWayBack[KoeWire]'
        )
        classes=""
        for test in "${cases[@]}"; do
            classes="${classes:+$classes,}ai.koecode.android.$test"
        done
        check_device "$classes" \
            -Pandroid.testInstrumentationRunnerArguments.connectionShots="$capture" "${host_args[@]}"
        if [[ "$capture" == true ]]; then
            output="$KOECODE_BUILD_DIR/connection-settings"
            mkdir -p "$output"
            for file in connection-{detail,advanced,advanced-end,connections,connections-end,local-only}-{light,dark}.png; do
                "$adb" -s "$serial" pull "/sdcard/Download/$file" "$output/$file"
            done
        fi
        ;;
    *) echo "usage: scripts/connection-settings.sh [--capture|--engine]" >&2; exit 2 ;;
esac
