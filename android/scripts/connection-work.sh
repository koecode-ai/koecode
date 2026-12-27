#!/usr/bin/env bash
# Focused Compose checks with two disposable demo hosts. Add --capture to save Spanish screenshots in both themes.
set -eo pipefail
# shellcheck source=scripts/common.sh
source "$(dirname "$0")/common.sh"

capture=false
case "${1:-}" in
    --capture) capture=true ;;
    '') ;;
    *) echo "usage: scripts/connection-work.sh [--capture]" >&2; exit 2 ;;
esac
export KOECODE_CHECK_AVD="${KOECODE_CHECK_AVD:-koecode-f1}"
serial=$(scripts/emulator.sh start "$KOECODE_CHECK_AVD")
cleanup() {
    stop_fake_hosts
    scripts/emulator.sh stop "$serial"
}
trap cleanup EXIT
start_fake_hosts connection-work 10.0.2.2 "${KOECODE_CHECK_ENGINE_PORT:-18777}" 2 --scenario demo

cases=(
    EngineListUiTest
    'SessionsAndChatUiTest#bothEnginesDownKeepTheListAndChatAndQueueUntilRecovery[KoeWire]'
    'SessionsAndChatUiTest#anEngineThatFallsOnlyChangesItsOwnSessions[KoeWire]'
    'SessionsAndChatUiTest#pullingTheListDownReconnectsAnEngineAndLoadsItAgain[KoeWire]'
    'AgentTerminalUiTest#terminalBufferSurvivesBothEnginesGoingAway[KoeWire]'
    NewSessionDialogUiTest
    'FirstRunUiTest#anEngineThatCannotBeReachedSaysItsConnectionState'
    'FirstRunUiTest#anEngineThatCannotBeReachedSaysWhyAndRetriesNow'
    'FirstRunUiTest#anEngineThatNoLongerKnowsThePhoneOffersToPairAgain'
    ConnectionWorkUiTest
)
classes=""
for test in "${cases[@]}"; do
    classes="${classes:+$classes,}ai.koecode.android.$test"
done
ANDROID_SERIAL="$serial" ./gradlew --console=plain -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" \
    :app:connectedDebugAndroidTest "${host_args[@]}" \
    -Pandroid.testInstrumentationRunnerArguments.connectionShots="$capture" \
    -Pandroid.testInstrumentationRunnerArguments.class="$classes"

if [[ "$capture" == true ]]; then
    output="$KOECODE_BUILD_DIR/connection-work"
    mkdir -p "$output"
    for file in connection-{session,koe,list}-{initial,initial-open,failure,failure-closed,back,returning,returning-open}-{light,dark}.png; do
        "$ANDROID_HOME/platform-tools/adb" -s "$serial" pull "/sdcard/Download/$file" "$output/$file"
    done
    echo "$output"
fi
