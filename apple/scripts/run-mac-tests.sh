#!/bin/bash
# Runs the macOS unit tests without touching a KoeCode that is already running
# (typically the user's, launched from Xcode).
#
# - The test host is built with its own bundle id (`….testhost`) and ad-hoc
#   signing: LaunchServices never confuses it with the running app, and it
#   gets its own defaults domain. Its prefix is always ai.koecode, whatever the
#   publisher's (Config/Local.xcconfig, or the example one when there is
#   none): an engine built with the koecode_testapp tag takes only
#   ai.koecode.mac.testhost for the Mac app (the engine's
#   internal/platform/codesign_testapp.go), and gives any other test host the
#   cli role, which may not call the Mac app's methods.
# - The app skips all services when XCTest hosts it (TestHost in macOS.swift).
# - Only macOSTests: the UI tests launch the real app. An -only-testing among
#   the extra arguments replaces that default filter (scripts/engine-scenarios.sh
#   runs just the scenario suites this way).
# - Serial: parallel clones of one host fail to launch through LaunchServices.
# - One run at a time per user and machine: the `….testhost` app is the same
#   for every checkout and worktree, and two runs launching it at once fail
#   with LaunchServices error 20. A second run waits for the first one's lock
#   (a pid file taken with shlock(1), which also takes over the lock of a
#   process that no longer exists). KOECODE_MAC_TESTS_LOCK moves the lock file.
#   The lock only covers runs of a script that has it: a checkout whose copy
#   predates it still launches the host at once and makes both runs fail.
# - The host stays out of the way: no Dock icon (LSUIElement), no window and
#   no activation (TestHost.stayOutOfTheWay in macOS.swift).
#
# - KOECODE_MAC_TESTS_BUILD_ONLY=1 builds the tests and runs none
#   (scripts/check.sh --quick, for a change that reaches no suite), and prints
#   the .xctestrun to run them with.
# - KOECODE_MAC_TESTS_LANGUAGE=en (or es) launches the test host in that language and
#   region: scripts/capture-views.sh's English captures. xcodebuild's -testLanguage does not
#   reach a run from an .xctestrun, so the host's launch arguments go in a copy of it.
#
# Usage: scripts/run-mac-tests.sh [derived-data-dir] [extra xcodebuild args…]
set -euo pipefail

cd "$(dirname "$0")/.."
DERIVED="${1:-${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}/koecode-mac-tests}}"
shift || true

LOCK="${KOECODE_MAC_TESTS_LOCK:-$HOME/Library/Caches/KoeCode/run-mac-tests.lock}"
mkdir -p "$(dirname "$LOCK")"

release_lock() {
    # Only our own lock: a run that was still waiting must not remove the holder's.
    if [ "$(cat "$LOCK" 2>/dev/null)" = "$$" ]; then
        rm -f "$LOCK"
    fi
}
# The EXIT trap covers success, failure and `set -e`; the signals exit through it.
trap release_lock EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

waiting=0
until shlock -f "$LOCK" -p $$; do
    holder=$(cat "$LOCK" 2>/dev/null || true)
    if [ -z "$holder" ] || ! kill -0 "$holder" 2>/dev/null; then
        # Free, or left by a process that no longer exists (shlock has just
        # removed it): take it right away instead of waiting a turn.
        sleep 0.1
        continue
    fi
    if [ "$waiting" -eq 0 ]; then
        echo "run-mac-tests: waiting for the Mac tests lock, held by process $holder ($LOCK)…" >&2
        waiting=1
    fi
    sleep 2
done
if [ "$waiting" -eq 1 ]; then
    echo "run-mac-tests: got the Mac tests lock, running." >&2
fi

xcodebuild build-for-testing \
    -project KoeCode.xcodeproj -scheme macOS -configuration Debug \
    -derivedDataPath "$DERIVED" \
    -skipPackagePluginValidation -skipMacroValidation \
    KOECODE_BUNDLE_ID_PREFIX=ai.koecode \
    'PRODUCT_BUNDLE_IDENTIFIER=$(inherited).testhost' \
    INFOPLIST_KEY_LSUIElement=YES \
    CODE_SIGN_IDENTITY=- CODE_SIGN_STYLE=Manual DEVELOPMENT_TEAM= \
    PROVISIONING_PROFILE_SPECIFIER= CODE_SIGN_ENTITLEMENTS= ENABLE_HARDENED_RUNTIME=NO \
    -quiet

# The DerivedData may also hold other schemes' runs (an iOS simulator test
# run leaves its own, which may sort first):
# take the newest of this build's scheme and platform.
XCTESTRUN=$(ls -t "$DERIVED"/Build/Products/macOS_*macosx*.xctestrun | head -1)

# The copy sits beside the original, which its __TESTROOT__ paths are relative to, under a
# name the line above never picks.
if [ -n "${KOECODE_MAC_TESTS_LANGUAGE:-}" ]; then
    case "$KOECODE_MAC_TESTS_LANGUAGE" in
        en) LOCALE=en_US ;;
        es) LOCALE=es_ES ;;
        *) echo "run-mac-tests: KOECODE_MAC_TESTS_LANGUAGE must be en or es" >&2; exit 2 ;;
    esac
    LANGUAGE_RUN="$(dirname "$XCTESTRUN")/language-$KOECODE_MAC_TESTS_LANGUAGE.xctestrun"
    cp "$XCTESTRUN" "$LANGUAGE_RUN"
    config=0
    while plutil -extract "TestConfigurations.$config" raw "$LANGUAGE_RUN" >/dev/null 2>&1; do
        target=0
        while plutil -extract "TestConfigurations.$config.TestTargets.$target" raw "$LANGUAGE_RUN" >/dev/null 2>&1; do
            arguments="TestConfigurations.$config.TestTargets.$target.CommandLineArguments"
            plutil -extract "$arguments" raw "$LANGUAGE_RUN" >/dev/null 2>&1 \
                || plutil -insert "$arguments" -array "$LANGUAGE_RUN"
            for argument in -AppleLanguages "($KOECODE_MAC_TESTS_LANGUAGE)" -AppleLocale "$LOCALE"; do
                plutil -insert "$arguments" -string "$argument" -append "$LANGUAGE_RUN"
            done
            target=$((target + 1))
        done
        config=$((config + 1))
    done
    XCTESTRUN="$LANGUAGE_RUN"
fi

# Built only: the .xctestrun (in its language's copy) is ready to run elsewhere
# (scripts/capture-mac-window-vm.sh runs it in a virtual machine).
if [ "${KOECODE_MAC_TESTS_BUILD_ONLY:-}" = 1 ]; then
    echo "run-mac-tests: built the tests, running none (KOECODE_MAC_TESTS_BUILD_ONLY): $XCTESTRUN"
    exit 0
fi

# Captures are opt-in. The capture scripts select their suite explicitly.
ONLY_TESTING=(-only-testing:macOSTests -skip-testing:macOSTests/ViewCaptureTests)
for arg in "$@"; do
    case "$arg" in
        -only-testing|-only-testing:*) ONLY_TESTING=() ;;
    esac
done

# XCTest launches the host with its own PATH. Pass the same Go executable
# used by the build phases to the local service fixtures.
source scripts/find-go.sh
if go_bin=$(find_go); then
    export TEST_RUNNER_KOE_GO="$go_bin"
fi

# With an .xctestrun xcodebuild knows no project to take the build's folder from, and
# writes the run's logs and result bundle to a new folder of the default DerivedData
# unless it is told where: the same folder as the build.
xcodebuild test-without-building \
    -xctestrun "$XCTESTRUN" \
    -derivedDataPath "$DERIVED" \
    -destination 'platform=macOS,arch=arm64' \
    ${ONLY_TESTING[@]+"${ONLY_TESTING[@]}"} \
    -parallel-testing-enabled NO \
    -test-timeouts-enabled YES \
    -default-test-execution-time-allowance 60 \
    -maximum-test-execution-time-allowance 120 \
    "$@"
