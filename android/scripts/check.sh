#!/usr/bin/env bash
# Checks the Android project, step by step, and stops at the first step that fails (exit code 1). Each step has
# a name, for --only and --skip:
#   1. text          no visible text written in Kotlin: Text("…") with a literal (lint does not see Compose);
#   1b. no-purchase  nothing of buying in the app's Kotlin (src/main and src/debug of app and core): no
#                    `checkout`, `portal` or `stripe`, and no Stripe subscription status (the app's Pro comes only
#                    from the service's proof); the texts are NoPurchaseTextsTest's. It
#                    first plants a price, a trial word and a checkout link and sees the scan catch each;
#   2. headers       every Kotlin and Gradle Kotlin file of the project (not the copy of Termux in third_party/,
#                    which keeps its own) starts with the SPDX license line and the copyright;
#   3. references    no internal references in android/: plan, task or story numbers, requirement and scenario ids
#                    (FR-…, SC-…, an H or US, digits, a dash and a digit), the development phases' ids (an F and a
#                    digit), macOS home folders nor the owner's login (the patterns are in the step);
#   3a. quick-selection  what the quick check selects for a change (scripts/quick-selection-test.sh);
#   3b. guide        the guide's generator (../assets/guide) passes its tests, which first check that each rule
#                    catches a break, and `guide check -target android` passes: the source follows every rule of the
#                    guide (no amount, web address nor purchase where Android ships it), android/ has
#                    no guide page of its own, and the what's-new notes link to pages Android's guide has. Go is
#                    $KOE_GO, or else `go` on the PATH, as for the build (app/build.gradle.kts, generate<Variant>Guide);
#   3c. texts        the common catalog of texts (../assets/texts) passes its tests, which first check that each rule
#                    catches a break, and `texts check -target android` passes: among its rules, every code of
#                    ../protocol/schema/koewire/texts.yaml has its Spanish in source/engine.es.arb, and no key of the catalog
#                    is unused (the rule is the catalog's, for every app: ../assets/texts/README.md, «Unused keys»;
#                    lint's UnusedResources does not look at the generated tables). Then EngineTextsCatalogTest
#                    reads the engine's texts the build generates from it (generateDebugEngineTexts): a template for
#                    every code the app knows, in English and Spanish, each argument in its place, and SpokenTextTest
#                    and SpokenAnswersTest read the voice's table :core:voice generates (generateSpokenTable): the
#                    catalog's phrases and words in every language of the voice (the full check runs them all in
#                    `test`). Go is found as for the guide;
#   4. release-docs  the documents of the Play release (scripts/check-release-docs.sh): all there, the store
#                    listings within Play's limits (title ≤ 30, short description ≤ 80, full description ≤ 4000),
#                    no personal data, and the Play screenshots (docs/screenshots/play) as Play takes them;
#   4b. agent-icons  the agents' icons (res/drawable{,-night}/agent_icon_*.xml and AgentIconResources.kt) are what
#                    the common source generates (../assets/agents, its README): the generator runs in check mode for
#                    android and names each id whose drawable is missing, extra or stale (needs Go);
#   5. build         assembleDebug, and the APK of the instrumented tests (so the smoke test always compiles);
#   6. lint          lint (HardcodedText, MissingTranslation, ExtraTranslation and UnusedResources are errors);
#   7. test          the JVM tests of every module, and of what their build files share (buildSrc);
#   7b. fuzz         only by explicit request (scripts/check.sh --only fuzz), before every release and whenever
#                    third_party/tailcat-kotlin changes. The Tailcat client campaign covers the address
#                    (CBOR), DERP, disco and WireGuard parsers, KOECODE_CHECK_FUZZ_SECONDS a target (default 300) on a
#                    256 MB heap; a crashing input is saved under $KOECODE_BUILD_DIR/tailcat-kotlin/fuzz-findings. The
#                    regression corpus (src/jvmTest/resources/fuzz) already runs in `test`;
#   8. koewire       koewire's own tests (the engine's client in ../protocol/clients/kotlin), with its KoeWire fixtures;
#   9. voice-debug   verifyReleaseWithoutVoiceDebug: the voice debug commands over adb (src/debug) are not in the
#                    release's manifest nor in its classes;
#  10. release       the release builds: bundleRelease and assembleRelease with R8, unsigned without the upload key,
#                    and no keystore nor upload password tracked in the repository (docs/release/signing.md);
#  11. device        only with KOECODE_CHECK_DEVICE=<adb serial>: the instrumented tests on that emulator or device
#                    (the smoke test, FakeEngineTest, the UI tests of the sessions and the chat, Permitir from a
#                    notification (NotificationActionTest) and the connections in the background
#                    (ConnectionLifecycleDeviceTest), against two fake engines this script starts on this computer
#                    with the «demo» scenarios; and the voice pipeline with WAVs: VoiceCaptureDeviceTest and
#                    VoicePipelineDeviceTest, whose recognizer tests are skipped without the es-ES language pack or
#                    Parakeet's model); then the preview through the real engine (PreviewThroughEngineDeviceTest),
#                    built from ../engine and started here with its development server and test relay
#                    (scripts/preview-engine.sh, needs Go), once by the engine's address and once by Tailcat;
#  12. minified      only with KOECODE_CHECK_DEVICE too: the smoke test of the minified build, the release as R8
#                    leaves it, against a fake engine (scripts/minified-smoke.sh: pairing, sessions, a message, the
#                    agent's terminal, voice on and off, the QR scanner's camera).
#
#   scripts/check.sh
#   scripts/check.sh --only text,headers                  # only these steps (names separated by commas)
#   scripts/check.sh --skip release,lint                  # every step but these
#   KOECODE_CHECK_FUZZ_SECONDS=30 scripts/check.sh --only fuzz   # a short fuzzing run
#   KOECODE_CHECK_DEVICE=emulator-5554 scripts/check.sh   # 11 and 12 on an emulator or device already running
#   KOECODE_CHECK_AVD=koecode scripts/check.sh            # 11 and 12 on that AVD, started for them (4 cores,
#                                                         # scripts/emulator.sh) and shut down when the check ends
#   scripts/check.sh --quick [--base <ref>]               # the quick check: only what the change reaches (below)
#
# The quick check is the level for a contained change.
# It reads the change from the repository's scripts/changed-files.sh (what this branch committed since it left
# origin/main, or <ref>, with what is staged, modified and new) and runs:
#   - text, no-purchase, headers, references and quick-selection, always (seconds);
#   - the other steps, and the Gradle modules, that the change reaches (scripts/quick-selection.sh): the modules it
#     touches, those that read a shared file it changes (../assets, ../protocol…) and every module that depends on
#     one of them. The JVM tests of each, lintDebug of the Android ones, the instrumented tests' APK when a file
#     under src/androidTest changed, and koewireTest when koewire is reached.
# The release builds, the device steps and the other modules' tests are the full check's.
#
# Build outputs go to $KOECODE_BUILD_DIR (default: <repo>/../build/android-check, outside android/).
# ANDROID_HOME and JAVA_HOME (17) are taken from the environment, or found in their usual places.
# .github/workflows/android.yml runs this same script.
set -euo pipefail

source "$(dirname "$0")/common.sh"

# --only and --skip: the names of the steps above, separated by commas.
steps="text no-purchase headers references quick-selection guide texts release-docs agent-icons build lint test fuzz koewire voice-debug release device minified"
only=""
skip=""
quick=0
base_args=()
usage() {
    printf 'usage: scripts/check.sh [--only <step,…>] [--skip <step,…>] | --quick [--base <ref>]\nsteps: %s\n' "$steps" >&2
    exit 2
}
check_names() {
    local name
    for name in ${1//,/ }; do
        [[ " $steps " == *" $name "* ]] || { printf 'check: unknown step «%s»\n' "$name" >&2; usage; }
    done
}
while (( $# > 0 )); do
    case "$1" in
        --only) (( $# > 1 )) || usage; check_names "$2"; only="${only},$2"; shift 2 ;;
        --only=*) check_names "${1#*=}"; only="${only},${1#*=}"; shift ;;
        --skip) (( $# > 1 )) || usage; check_names "$2"; skip="${skip},$2"; shift 2 ;;
        --skip=*) check_names "${1#*=}"; skip="${skip},${1#*=}"; shift ;;
        --quick) quick=1; shift ;;
        --base) (( $# > 1 )) || usage; base_args=(--base "$2"); shift 2 ;;
        --base=*) base_args=(--base "${1#*=}"); shift ;;
        -h|--help) usage ;;
        *) printf 'check: unknown argument «%s»\n' "$1" >&2; usage ;;
    esac
done
if (( quick )) && [[ -n "$only$skip" ]]; then
    printf 'check: --quick chooses its own steps; it takes no --only nor --skip\n' >&2
    usage
fi
(( quick )) || (( ${#base_args[@]} == 0 )) || { printf 'check: --base goes with --quick\n' >&2; usage; }
# wanted <step>: whether the step runs, after --only and --skip.
wanted() {
    [[ -z "$only" || "$only," == *",$1,"* ]] && [[ "$skip," != *",$1,"* ]]
}

# The quick check chooses the steps and the modules from the change (see the top of this file).
quick_tasks=()
quick_modules=""
if (( quick )); then
    changed="$("$root/../scripts/changed-files.sh" ${base_args[@]+"${base_args[@]}"})"
    selection="$(scripts/quick-selection.sh <<< "$changed")"
    selected() { sed -n "s/^$1 *//p" <<< "$selection"; }
    only=",text,no-purchase,headers,references,quick-selection,$(selected steps | tr ' ' ',')"
    quick_modules="$(selected modules)"
    read -r -a quick_tasks <<< "$(selected tasks)" || true
    printf 'quick check against %s: %s files of android/ changed; steps: %s; modules: %s\n' \
        "$("$root/../scripts/changed-files.sh" ${base_args[@]+"${base_args[@]}"} --print-base | cut -c1-9)" \
        "$(grep -c '^android/' <<< "$changed" || true)" \
        "$(tr ',' '\n' <<< "$only" | awk 'NF && !seen[$0]++' | paste -sd ' ' -)" "${quick_modules:-none}"
fi

passed=()
current=""
started=$SECONDS

step() {
    current="$1"
    printf '\n==> %s\n' "$current"
}
ok() {
    passed+=("$current")
}
summary() {
    local s
    for s in "${passed[@]+"${passed[@]}"}"; do printf '  ok      %s\n' "$s"; done
}
# What is left running when the check ends, also when it fails: the fake hosts and the preview engine of step 11 (and
# its relay's adb reverse) and the emulator started for 11 and 12.
hosts_pid=""
started_device=""
reversed_relay=""
cleanup() {
    stop_fake_hosts
    stop_preview_engine
    [[ -n "$reversed_relay" ]] && "$ANDROID_HOME/platform-tools/adb" -s "$KOECODE_CHECK_DEVICE" reverse --remove "tcp:$reversed_relay" > /dev/null 2>&1
    [[ -n "$started_device" ]] && scripts/emulator.sh stop "$started_device"
    return 0
}
trap cleanup EXIT

fail() {
    printf '\n' >&2
    summary >&2
    printf '  FAILED  %s\n\ncheck: FAILED: %s\n' "$current" "$*" >&2
    exit 1
}

# Both the project and its included build (koewire) build outside the repository.
gradle() {
    ./gradlew --console=plain -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" "$@"
}

# --- 1 -------------------------------------------------------------------------------------------------
if wanted text; then
    step "Visible text: no Text(\"…\") literals in Kotlin"
    # Every Kotlin source the app ships (src/main, src/debug…), not tests: Text("…") or Text(text = "…"),
    # even across lines. Visible text comes from strings.xml (stringResource), never from code.
    sources=()
    while IFS= read -r -d '' f; do sources+=("$f"); done < <(
        find app core -type f -name '*.kt' -path '*/src/*' \
            -not -path '*/src/test/*' -not -path '*/src/androidTest/*' -not -path '*/build/*' -print0
    )
    literals=""
    if (( ${#sources[@]} > 0 )); then
        literals="$(perl -0777 -ne '
            while (/\bText\s*\(\s*(?:text\s*=\s*)?"/g) {
                my $line = 1 + (substr($_, 0, $-[0]) =~ tr/\n//);
                print "  $ARGV:$line\n";
            }' "${sources[@]}")"
    fi
    if [[ -n "$literals" ]]; then
        printf 'Visible text written in code (use stringResource(R.string.…)):\n%s\n' "$literals" >&2
        fail "Text(\"…\") with a literal in Kotlin"
    fi
    printf '%d Kotlin files, no literals.\n' "${#sources[@]}"
    ok
fi

# --- 1b ------------------------------------------------------------------------------------------------
if wanted no-purchase; then
    step "Nothing of buying in the app's Kotlin (checkout, portal, Stripe, subscription statuses)"
    # The app can display the account service’s trialing state. Payment operations remain desktop-only.
    purchase_pattern='checkout|\bportal\b|stripe|\b(past_due|incomplete_expired|unpaid)\b|\bprices?\b|[0-9][.,][0-9]{2} ?(€|eur)|free trial'
    scan_purchase() { grep -rniE "$purchase_pattern" "$@" 2>/dev/null || true; }
    # The scan must catch what it is for: a price, a trial word and a checkout link, planted in a scratch file.
    planted="$(mktemp -d)"
    for line in 'val price = "3,99 €"' 'val label = "Start your free trial"' 'val url = "https://checkout.stripe.com/c/pay"'; do
        printf '%s\n' "$line" > "$planted/Planted.kt"
        [[ -n "$(scan_purchase "$planted")" ]] || { rm -rf "$planted"; fail "the no-purchase scan misses «$line»"; }
    done
    rm -rf "$planted"
    found=""
    while IFS= read -r -d '' dir; do
        found+="$(scan_purchase --include='*.kt' "$dir")"
    done < <(find app core -type d \( -path '*/src/main' -o -path '*/src/debug' \) -not -path '*/build/*' -print0)
    if [[ -n "$found" ]]; then
        printf "Buying in the app's Kotlin (no mobile app buys; the account only reads the proof):\n%s\n" "$found" >&2
        fail "checkout, portal, Stripe or a subscription status in the app's Kotlin"
    fi
    printf 'No buying in the app'"'"'s Kotlin; the scan caught the three planted lines.\n'
    ok
fi

# --- 2 -------------------------------------------------------------------------------------------------
# Every Kotlin and Gradle Kotlin file of the project, tracked or new (not ignored), starts with these two lines:
#   // SPDX-License-Identifier: GPL-3.0-or-later
#   // Copyright © <year> <holder>
# The copy of Termux in third_party/ keeps its own headers (Apache-2.0, third_party/termux-terminal/README.md).
if wanted headers; then
    step "License headers: SPDX line and copyright on every Kotlin and Gradle Kotlin file"
    spdx="// SPDX-License-Identifier: GPL-3.0-or-later"
    headerless=""
    files=0
    while IFS= read -r -d '' f; do
        [[ -f "$f" ]] || continue   # deleted, not yet staged
        files=$(( files + 1 ))
        first=""
        second=""
        { IFS= read -r first; IFS= read -r second; } < "$f" || true
        [[ "$first" == "$spdx" && "$second" == "// Copyright "* ]] || headerless+="  $f"$'\n'
    done < <(git -C "$root" ls-files -z --cached --others --exclude-standard -- '*.kt' '*.kts' ':!third_party')
    if [[ -n "$headerless" ]]; then
        printf 'Kotlin files without the license header (its two lines first, then a blank line):\n  %s\n  // Copyright © 2026 Think Big Labs S.L.\n\n%s' \
            "$spdx" "$headerless" >&2
        fail "Kotlin files without the SPDX license header"
    fi
    printf '%d Kotlin files, all with the license header.\n' "$files"
    ok
fi

# --- 3 -------------------------------------------------------------------------------------------------
# The project is public: comments say why in words, never which internal plan, task or requirement asked for
# something, and no file carries a path of the developer's machine. Every text file of android/,
# tracked or new (not ignored). Each pattern is written so that this file does not match itself.
if wanted references; then
    step "Internal references: no plan, task or story numbers, requirement or phase ids, home folders"
    references="$(git -C "$root" grep --untracked -nIiE \
        -e 'plan[[:space:]]+[0-9]' -e 'task[[:space:]]+[0-9]' -e 'FR-[0-9]' -e '/User[s]/' \
        -e '(^|[^a-z])(story|stories)[[:space:]]+[0-9]' \
        -- . || true)"
    # The development phases' ids, an uppercase F and a digit from 0 to 3, alone or inside an identifier
    # (takesThe…Screenshots), but not in hex colours (0xFF0A84FF) nor in the Termux copy, where they are function
    # keys; and the ids of success criteria (SC, a dash, a digit) and of acceptance scenarios (an H or US, digits,
    # a dash, a digit). Case-sensitive, so this grep is apart.
    phases="$(git -C "$root" grep --untracked -nIE \
        -e '(^|[^0-9A-Za-z#])F[0-3]([^0-9A-Za-z]|$)' -e '[a-z]F[0-3][A-Z]' \
        -e '(^|[^0-9A-Za-z])SC-[0-9]' -e '(^|[^0-9A-Za-z])H[0-9]+-[0-9]' -e '(^|[^0-9A-Za-z])US[0-9]+-[0-9]' \
        -- . ':!third_party' || true)"
    references="${references}${references:+${phases:+$'\n'}}${phases}"
    if [[ -n "$references" ]]; then
        printf 'Internal references (say the reason in words, or use a neutral path such as /home/dev):\n%s\n' \
            "$references" >&2
        fail "internal references in android/"
    fi
    printf 'No internal references.\n'
    ok
fi

# --- 3a ------------------------------------------------------------------------------------------------
if wanted quick-selection; then
    step "The quick check's selection (scripts/quick-selection-test.sh)"
    scripts/quick-selection-test.sh || fail "the quick check's selection"
    ok
fi

# --- 3b ------------------------------------------------------------------------------------------------
# The guide has one source for every app (../assets/guide/source); each build generates Android's pages from it.
if wanted guide; then
    step "The guide and the what's-new notes (../assets/guide)"
    go_bin="${KOE_GO:-$(command -v go || true)}"
    [[ -n "$go_bin" && -x "$go_bin" ]] || fail "Go not found: install Go (any release since 1.22) or set KOE_GO to the go binary"
    guide_dir="$root/../assets/guide"
    (cd "$guide_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" test -count=1 ./...) \
        || fail "the guide generator's tests fail: a rule does not catch what it must (../assets/guide)"
    (cd "$guide_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" run ./cmd/guide check -target android) \
        || fail "the guide or the what's-new notes break its rules (the lines above; ../assets/guide/README.md)"
    ok
fi

# --- 3c ------------------------------------------------------------------------------------------------
# The texts have one catalog for every app (../assets/texts); each build generates Android's engine texts from it.
if wanted texts; then
    step "texts: the catalog of texts and the engine's texts (../assets/texts)"
    go_bin="${KOE_GO:-$(command -v go || true)}"
    [[ -n "$go_bin" && -x "$go_bin" ]] || fail "Go not found: install Go (any release since 1.22) or set KOE_GO to the go binary"
    texts_dir="$root/../assets/texts"
    (cd "$texts_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" test -count=1 ./...) \
        || fail "the tests of the texts' catalog fail: a rule does not catch what it must (../assets/texts)"
    (cd "$texts_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" run ./cmd/texts check -target android) \
        || fail "the catalog of ../assets/texts breaks its rules, or one of its keys is unused (the lines above; ../assets/texts/README.md)"
    # The full check runs every JVM test in `test`.
    if (( quick )); then
        gradle :app:testDebugUnitTest --tests '*EngineTextsCatalogTest*' \
            || fail "EngineTextsCatalogTest: the engine's texts the build generates from ../assets/texts (the lines above)"
        gradle :core:voice:test --tests '*SpokenTextTest*' --tests '*SpokenAnswersTest*' \
            || fail "SpokenTextTest, SpokenAnswersTest: the voice's table the build generates from ../assets/texts (the lines above)"
    fi
    ok
fi

# --- 4 -------------------------------------------------------------------------------------------------
# Publisher material is optional. Its contact details stay placeholders, and the
# listings' texts must fit Play's fields.
if wanted release-docs; then
    step "Play release documents: Play's limits, no personal data, the screenshots (scripts/check-release-docs.sh)"
    scripts/check-release-docs.sh || fail "the Play release documents (docs/release)"
    ok
fi

# --- 4b ------------------------------------------------------------------------------------------------
if wanted agent-icons; then
    step "Agents' icons generated from the common source"
    command -v go >/dev/null || fail "go is not installed (the generator in ../assets/agents is a Go program)"
    go -C "$root/../assets/agents" run ./cmd/generate -root "$root/.." -check android \
        || fail "the agent icons' drawables are not what ../assets/agents generates (the lines above); run: go -C assets/agents run ./cmd/generate"
    ok
fi

# --- 5 -------------------------------------------------------------------------------------------------
if wanted build; then
    step "Build: assembleDebug (and the instrumented tests' APK)"
    gradle assembleDebug assembleDebugAndroidTest || fail "assembleDebug"
    ok
fi

# --- 6 -------------------------------------------------------------------------------------------------
if wanted lint; then
    step "Lint"
    gradle lint || fail "lint (report under $KOECODE_BUILD_DIR/app/reports/lint-results-debug.html)"
    ok
fi

# --- 7 -------------------------------------------------------------------------------------------------
if wanted test; then
    step "JVM tests of every module"
    gradle test :buildSrc:test || fail "JVM tests (reports under $KOECODE_BUILD_DIR/<module>/reports/tests)"
    ok
fi

# --- 7b ------------------------------------------------------------------------------------------------
# Mutations of the seeds and the corpus for a time per target; an exception other than a refusal, an
# OutOfMemoryError or an input that runs for more than 10 s fails the step.
if [[ -n "$only" ]] && wanted fuzz; then
    fuzz_seconds="${KOECODE_CHECK_FUZZ_SECONDS:-300}"
    step "Fuzzing of the Tailcat client's parsers ($fuzz_seconds s a target)"
    gradle :tailcat-kotlin:fuzz -Ptailcat.fuzz.seconds="$fuzz_seconds" \
        || fail "fuzzing (inputs under $KOECODE_BUILD_DIR/tailcat-kotlin/fuzz-findings)"
    ok
fi

# --- 8 -------------------------------------------------------------------------------------------------
if wanted koewire; then
    step "koewire's tests (KoeWire fixtures)"
    gradle koewireTest || fail "koewire's tests"
    ok
fi

# --- 9 -------------------------------------------------------------------------------------------------
# The adb commands of src/debug drive the voice from outside the app: they never reach a release.
if wanted voice-debug; then
    step "Release without the voice debug commands (verifyReleaseWithoutVoiceDebug)"
    gradle :app:verifyReleaseWithoutVoiceDebug || fail "verifyReleaseWithoutVoiceDebug"
    ok
fi

# --- 10 ------------------------------------------------------------------------------------------------
# The bundle and the APK for Play build with R8. The upload key is the publisher's and lives outside the
# repository: with none in the environment the release comes out unsigned (and says so), and no keystore or upload
# password may ever be tracked.
if wanted release; then
    step "Release builds (bundleRelease, assembleRelease) and no signing keys in the repository"
    tracked_keys="$(git -C "$root" ls-files | grep -iE '\.(jks|keystore|p12|pfx)$' || true)"
    [[ -z "$tracked_keys" ]] || fail "keystores tracked in the repository: $tracked_keys"
    tracked_secrets="$(git -C "$root" grep -lE '^[[:space:]]*koecode\.upload\.(storePassword|keyPassword)[[:space:]]*=' -- \
        ':!docs/release/signing.md' || true)"
    [[ -z "$tracked_secrets" ]] || fail "upload passwords in tracked files: $tracked_secrets"
    # An official release (scripts/release.sh) asks for the TelemetryDeck app id; the builds below do without it.
    if ! grep -q '^koecode\.telemetryDeckAppId=.' local.properties 2>/dev/null; then
        if refused="$(unset KOECODE_TELEMETRYDECK_APP_ID; gradle -q help -Pkoecode.requireTelemetry=true 2>&1)" ||
            [[ "$refused" != *"No TelemetryDeck app id"* ]]; then
            fail "an official release without the TelemetryDeck app id is not refused"
        fi
    fi
    gradle bundleRelease assembleRelease || fail "bundleRelease assembleRelease"
    [[ -f "$KOECODE_BUILD_DIR/app/outputs/bundle/release/app-release.aab" ]] || fail "no bundle at app/outputs/bundle/release"
    ok
fi

# --- 11 ------------------------------------------------------------------------------------------------
# The instrumented tests: the smoke test; FakeEngineTest (the Keystore identity's mTLS handshake and
# pairing by a link opened with `am start -d`); and SessionsAndChatUiTest, Compose tests against two fake
# engines playing the scenarios «demo» and «demo-2»; and those of the app in the background:
# NotificationActionTest (Permitir from the notification with the app in the background) and
# ConnectionLifecycleDeviceTest (closed 30 s after the app leaves the screen and back on return; about a
# minute); and the voice tests (VoiceCaptureDeviceTest, VoicePipelineDeviceTest:
# the WAVs of androidTest/assets/voice through Silero, the recognizers, the TTS and a tone; the system recognizer's
# test needs the es-ES pack and Parakeet's its model pushed with adb, else they are skipped).
# The voice mode tests (VoiceModeUiTest, VoiceScreenOffUiTest: voice on against the fake engine, a WAV
# dictated into the live capture, the service and the handoff; the recognition parts skipped without a recognizer).
# AgentTerminalUiTest (the chat's switch to the agent's terminal, its buffer, echo, Ctrl+C
# from the key row, a second viewer that drives and «Tomar el control», back to the chat, unsubscribed on leaving;
# the second viewer through the engine's control `agent_terminal_drive`).
# connectedDebugAndroidTest runs every class. The hosts run here, on this computer, which an emulator reaches at 10.0.2.2 (a device:
# `adb reverse` of every port and its control port + 100, and KOECODE_CHECK_ENGINE_HOST=127.0.0.1; the
# hosts listen on the loopback only). Their pairing windows stay open, so the tests pair on every run.
if [[ -z "${KOECODE_CHECK_DEVICE:-}" && -n "${KOECODE_CHECK_AVD:-}" ]] && { wanted device || wanted minified; }; then
    step "Emulator $KOECODE_CHECK_AVD, started for the tests on a device (scripts/emulator.sh)"
    started_device="$(scripts/emulator.sh start "$KOECODE_CHECK_AVD")" || fail "the emulator $KOECODE_CHECK_AVD did not start"
    export KOECODE_CHECK_DEVICE="$started_device"
    ok
fi
if ! wanted device; then
    :
elif [[ -n "${KOECODE_CHECK_DEVICE:-}" ]]; then
    step "Instrumented tests on $KOECODE_CHECK_DEVICE (with the fake hosts)"
    start_fake_hosts check "${KOECODE_CHECK_ENGINE_HOST:-10.0.2.2}" "${KOECODE_CHECK_ENGINE_PORT:-8777}" 2 --scenario demo \
        || fail "the fake hosts did not start ($hosts_log)"
    ANDROID_SERIAL="$KOECODE_CHECK_DEVICE" gradle connectedDebugAndroidTest "${host_args[@]}" \
        || fail "the instrumented tests on $KOECODE_CHECK_DEVICE (fake hosts log: $hosts_log)"
    stop_fake_hosts
    ok

    step "The preview through the real engine on $KOECODE_CHECK_DEVICE, by its address and by Tailcat"
    start_preview_engine check || fail "the preview engine did not start ($preview_log)"
    # The relay is on the computer's 127.0.0.1, as the engine's Tailcat address names it.
    "$ANDROID_HOME/platform-tools/adb" -s "$KOECODE_CHECK_DEVICE" reverse "tcp:$preview_relay" "tcp:$preview_relay" > /dev/null \
        || fail "adb reverse of the preview engine's relay"
    reversed_relay="$preview_relay"
    for route in host tailcat; do
        preview_args "${KOECODE_CHECK_ENGINE_HOST:-10.0.2.2}" || fail "no pairing link of the preview engine ($preview_log)"
        ANDROID_SERIAL="$KOECODE_CHECK_DEVICE" gradle :app:connectedDebugAndroidTest \
            "-Pandroid.testInstrumentationRunnerArguments.class=ai.koecode.android.web.PreviewThroughEngineDeviceTest" \
            "-Pandroid.testInstrumentationRunnerArguments.koecodePreviewRoute=$route" "${preview_args[@]}" \
            || fail "the preview through the engine by $route (engine: $preview_state/engine.log)"
    done
    stop_preview_engine
    ok
else
    printf '\n(The instrumented tests need a device: KOECODE_CHECK_DEVICE=<adb serial> or KOECODE_CHECK_AVD=<avd> scripts/check.sh)\n'
fi

# --- 12 ------------------------------------------------------------------------------------------------
# R8 breaks nothing loaded by name, reflection or JNI. The minified build (the
# release's code, the debug key) driven from testing/minified-smoke's own APK; the script starts its own hosts.
if wanted minified && [[ -n "${KOECODE_CHECK_DEVICE:-}" ]]; then
    step "Smoke test of the minified build on $KOECODE_CHECK_DEVICE (scripts/minified-smoke.sh)"
    scripts/minified-smoke.sh || fail "the minified smoke test on $KOECODE_CHECK_DEVICE (hosts log: $KOECODE_BUILD_DIR/fake-hosts-smoke.log)"
    ok
fi

# --- quick only ----------------------------------------------------------------------------------------
if (( ${#quick_tasks[@]} > 0 )); then
    step "Modules the change reaches: $quick_modules"
    gradle "${quick_tasks[@]}" || fail "the modules the change reaches (reports under $KOECODE_BUILD_DIR/<module>/reports)"
    ok
fi

printf '\n'
summary
printf '\ncheck: OK (%ds)\n' $(( SECONDS - started ))
