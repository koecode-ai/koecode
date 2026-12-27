#!/usr/bin/env bash
# Checks the Apple apps, step by step, and stops at the first step that fails (exit code 1). Each step has a
# name, for --only and --skip:
#   1. headers       every Swift file of apple/ starts with the licence header, `// SPDX-License-Identifier:
#                    GPL-3.0-or-later` and then the `// Copyright` line (the files git tracks and the new ones it
#                    does not ignore), except the vendored code in third_party/, which keeps its own headers;
#   2. references    no file of apple/ names plans, requirement or scenario ids, task UUIDs, real home folders,
#                    nor the private names listed by KOECODE_PRIVATE_REFERENCES when set
#                    (scripts/check-references.py, which lists the patterns and the allowed exceptions);
#   3. no-purchase   nothing of buying reaches the iPhone and iPad: no price, trial, Checkout, portal, link to Pro
#                    or account pages nor text sending the person to buy, in the Swift and property lists of iOS/,
#                    Shared/ and the iOS extensions and in the iPhone's tables generated from ../assets/texts
#                    (scripts/check-no-purchase.py, which first checks that each of its rules catches a sample;
#                    needs Go); buying is the Mac's and lives in macOS/;
#  3b. macos-only    the store badges of the welcome's «Link your phone» (Google Play's among them) reach no target
#                    but the Mac app: no file of the folders the iOS, watchOS and extension targets are built from
#                    (Shared/ included) names Google Play, StoreBadges or MobileApps (scripts/check-macos-only.py,
#                    which first checks that the rule finds them in macOS/; App Store Review Guideline 2.3.10);
#   4. guide         the guide's generator passes its tests, which first check that each rule catches a break,
#                    and `guide check -target apple` passes: the source follows every rule of the guide (no
#                    amount, web address nor purchase where the Apple apps ship it), apple/ has no guide page of
#                    its own, and the what's-new notes link to pages the Apple guide has (assets/guide/README.md);
#  4b. texts         the text catalog's generator passes its tests, which first check that each rule catches a
#                    break, and `texts check -target apple` passes: the catalog follows its rules, among them that
#                    every code of ../protocol/schema/koewire/texts.yaml has its Spanish in source/engine.es.arb, apple/ holds
#                    no table of texts of its own (only ProjectIcons.strings), and the Apple tables can be written;
#                    then `texts swift -check`: Shared/Generated/L10n.swift and macOS/Generated/L10n+Mac.swift are
#                    what the catalog generates (assets/texts/README.md). The build phases «Generate the Texts» and
#                    «Generate the Engine's Texts» write each bundle's tables from it (needs Go);
#   5. agent-icons   the agents' icons of the asset catalogue (Shared/Assets.xcassets/AgentIcons) are what the
#                    common source generates (../assets/agents, its README): the generator runs in check mode
#                    for apple and names each id whose image set is missing, extra or stale (needs Go);
#  5b. mobile-apps   the welcome's «Link your phone» in the macOS target (the badges' image sets in
#                    macOS/Assets.xcassets/StoreBadges and macOS/Generated/MobileApps.swift) is what the common source
#                    generates (../assets/mobile-apps, its README): its tests, then its generator in check mode, which
#                    names each file that is missing, extra or stale (needs Go);
#  5c. project-icons the icons a project may choose (Shared/Generated/ProjectIcons.swift and the ProjectIcons.strings
#                    tables of Shared/Resources) are what the common source generates (../assets/project-icons, its
#                    README): its tests, then its generator in check mode, which names each file that is missing,
#                    extra or stale (needs Go);
#  5d. home-art      the drawings of the empty home (the image sets of Shared/Assets.xcassets/Home) are what the
#                    common source generates (../assets/home, its README): its tests, which check the drawings
#                    against its rules, then its generator in check mode, which names each file that is missing,
#                    extra or stale (needs Go);
#   6. swift6-macos  the engine client (Shared/Engine) compiles in Swift 6 language mode in the macOS target,
#                    with no warning and no error;
#   7. swift6-ios    the same in the iOS target (built for the simulator), whose default actor isolation is the
#                    main actor;
#   8. warnings-macos  the Mac app builds, in the language mode the project sets, with no compile warning in our own
#                    code; those of the packages, third_party/ and Xcode's tools are counted and allowed;
#   9. warnings-ios  the same in the iOS app, built for the simulator, with the watch app and the extensions it embeds;
#  10. simulators    the lock of scripts/simulators.sh, which the scripts and sessions share KoeCode's two
#                    simulators with, waits for a live holder, takes over a dead one's and is released (no
#                    simulator is booted).
#  11. tailcat       the tests of our Tailcat fork (third_party/tailcat-swift) pass, and a release build of it always
#                    checks the relay's certificate.
#
#   scripts/check.sh
#   scripts/check.sh --only headers          # only these steps (names separated by commas)
#   scripts/check.sh --skip swift6-ios       # every step but these
#   scripts/check.sh --quick [--base <ref>]  # the quick check: only what the change reaches (below)
#
# The quick check is the level for a contained change.
# It reads the change from the repository's scripts/changed-files.sh (what this branch committed since it left
# origin/main, or <ref>, with what is staged, modified and new) and runs:
#   - headers, references, no-purchase and macos-only, always (a few seconds);
#   - guide, when ../assets/guide or a what's-new note (a path with whatsnew, WhatsNew or whats-new) changed;
#   - texts, when ../assets/texts, ../protocol/schema/koewire/texts.yaml, the generated L10n (Shared/Generated/L10n.swift,
#     macOS/Generated/L10n+Mac.swift) or a texts build phase's script (scripts/build-texts.sh,
#     scripts/build-engine-texts.sh) changed, and then mac-tests too, with TextTablesTests and
#     EngineTextCatalogTests among its suites (the tables the build put in the app bundle); and texts alone when a
#     Swift file the apps ship changed, which may stop naming a key of the catalog (its rule «Unused keys»);
#   - mac-tests with the suites that read a common table where it is among its own, when the table changed, even
#     alone: PanelLayoutCasesTests and PanelIslandCasesTests for ../assets/panel-layout (the panels' cases and the
#     island's), NavigationCasesTests for ../assets/navigation (the navigation stack's cases) and
#     PlanTableCasesTests for ../assets/plan-table (the Plan tab's steps);
#   - agent-icons, when ../assets/agents or Shared/Assets.xcassets/AgentIcons changed;
#   - mobile-apps, when ../assets/mobile-apps, macOS/Assets.xcassets/StoreBadges or macOS/Generated changed;
#   - project-icons, when ../assets/project-icons, Shared/Generated or a ProjectIcons.strings changed;
#   - home-art, when ../assets/home or Shared/Assets.xcassets/Home changed;
#   - swift6-macos and swift6-ios, when Shared/Engine changed;
#   - mac-tests (quick only): when Swift, the project or Config/ changed in Shared/, macOS/, macOSTests/,
#     KoeCode.xcodeproj or Config/, scripts/run-mac-tests.sh builds the Mac app and its tests and runs the
#     suites the change reaches (scripts/quick-tests.py: the test files changed and those that name a Swift file
#     changed); with none, it only builds;
#   - ios-build (quick only): when iOS/, Shared/ or an iOS extension (NotificationServiceExtension/,
#     VoiceActivityWidget/) changed, a Debug build of the iOS app for the simulator, unsigned.
# The watchOS app, iOSTests and the scenario scripts are the full check's.
#
# How the Swift 6 steps work. Xcode sets the language mode per target, and Shared/Engine is compiled into the app
# targets with the rest of Shared/: it cannot become a module of its own, because it uses the app's models
# (AppState, the plans, the tasks…). So the step builds the app target with KOECODE_APP_SWIFT_VERSION=6, the
# build setting the macOS and iOS targets take their SWIFT_VERSION from (5.0 in the project; the packages and the
# extensions keep theirs), with one compiler job per file and building on after errors. The rest of the target
# is not Swift 6 clean yet, so the build itself fails; the step passes when every file of Shared/Engine was
# compiled in Swift 6 mode by a job that succeeded and none of them has a warning or an error.
#
# How the warnings steps work. An incremental build skips the files that did not change, and their warnings with them,
# so they delete the intermediates of our own targets first and keep the packages'. The warnings come from the build's
# result bundle, as xcresulttool gives them, and scripts/own-warnings.py keeps ours. The project does not turn warnings
# into errors: a new Xcode may add some, and that must not stop anybody from building.
#
# Build outputs go to $KOECODE_BUILD_DIR (default: <repo>/../build/apple-check, outside apple/), the logs too
# (swift6-<scheme>.log). Pointing it at the derived data of your usual builds saves disk, but the next normal
# build then compiles the app targets again.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
export KOECODE_BUILD_DIR="${KOECODE_BUILD_DIR:-$(cd "$root/.." && pwd)/build/apple-check}"
mkdir -p "$KOECODE_BUILD_DIR"

# --only and --skip: the names of the steps above, separated by commas.
steps="headers references no-purchase macos-only guide texts agent-icons mobile-apps project-icons home-art swift6-macos swift6-ios warnings-macos warnings-ios simulators tailcat"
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

# The quick check chooses the steps from the change (see the top of this file).
mac_tests=0
ios_build=0
# Suites the quick check runs besides those scripts/quick-tests.py picks.
extra_suites=()
changed=""
if (( quick )); then
    changed="$("$root/../scripts/changed-files.sh" ${base_args[@]+"${base_args[@]}"})"
    only=",headers,references,no-purchase,macos-only"
    while IFS= read -r file; do
        case "$file" in
            assets/guide/*) only="$only,guide" ;;
            assets/texts/* | protocol/schema/koewire/texts.yaml | apple/scripts/build-engine-texts.sh | apple/scripts/build-texts.sh \
                | apple/Shared/Generated/L10n.swift | apple/macOS/Generated/L10n+Mac.swift)
                only="$only,texts"
                mac_tests=1
                extra_suites+=(-only-testing:macOSTests/TextTablesTests -only-testing:macOSTests/EngineTextCatalogTests) ;;
            engine/tools/appsim/* | engine/internal/pushrelay/pushrelaytest/* | assets/signed/* | assets/pro/*)
                mac_tests=1
                extra_suites+=(-only-testing:macOSTests/ProAccountTests -only-testing:macOSTests/ProBuyingTests
                    -only-testing:macOSTests/ProEnginesTests -only-testing:macOSTests/ProProofTests
                    -only-testing:macOSTests/PushRelayAccountTests) ;;
            assets/panel-layout/*)
                mac_tests=1
                extra_suites+=(-only-testing:macOSTests/PanelLayoutCasesTests -only-testing:macOSTests/PanelIslandCasesTests) ;;
            assets/navigation/*)
                mac_tests=1
                extra_suites+=(-only-testing:macOSTests/NavigationCasesTests) ;;
            assets/plan-table/*)
                mac_tests=1
                extra_suites+=(-only-testing:macOSTests/PlanTableCasesTests) ;;
            assets/agents/*) only="$only,agent-icons" ;;
            assets/mobile-apps/*) only="$only,mobile-apps" ;;
            assets/project-icons/*) only="$only,project-icons" ;;
            assets/home/*) only="$only,home-art" ;;
        esac
        case "$file" in
            apple/*[Ww]hats[Nn]ew* | apple/*whats-new*) only="$only,guide" ;;
        esac
        # A Swift file the apps ship may stop naming a key of the catalog: texts check finds the unused key.
        case "$file" in
            apple/*Tests/* | apple/scripts/* | apple/third_party/*) ;;
            apple/*.swift) only="$only,texts" ;;
        esac
        case "$file" in
            apple/Shared/Assets.xcassets/AgentIcons/*) only="$only,agent-icons" ;;
            apple/macOS/Assets.xcassets/StoreBadges/* | apple/macOS/Generated/*) only="$only,mobile-apps" ;;
            apple/Shared/Generated/* | apple/Shared/Resources/*.lproj/ProjectIcons.strings) only="$only,project-icons" ;;
            apple/Shared/Assets.xcassets/Home/*) only="$only,home-art" ;;
            apple/Shared/Engine/*) only="$only,swift6-macos,swift6-ios" ;;
            apple/third_party/tailcat-swift/*) only="$only,tailcat" ;;
        esac
        case "$file" in
            apple/Shared/*.swift | apple/macOS/*.swift | apple/macOSTests/*.swift | apple/KoeCode.xcodeproj/* | apple/Config/*) mac_tests=1 ;;
        esac
        case "$file" in
            apple/iOS/* | apple/Shared/* | apple/NotificationServiceExtension/* | apple/VoiceActivityWidget/*) ios_build=1 ;;
        esac
    done <<< "$changed"
    printf 'quick check against %s: %s files of apple/ changed; steps: %s%s%s\n' \
        "$("$root/../scripts/changed-files.sh" ${base_args[@]+"${base_args[@]}"} --print-base | cut -c1-9)" \
        "$(grep -c '^apple/' <<< "$changed" || true)" "$(tr ',' '\n' <<< "$only" | awk 'NF && !seen[$0]++' | paste -sd ' ' -)" \
        "$( (( mac_tests )) && echo ' mac-tests')" "$( (( ios_build )) && echo ' ios-build')"
fi
# wanted <step>: whether the step runs, after --only and --skip.
wanted() {
    [[ -z "$only" || "$only," == *",$1,"* ]] && [[ "$skip," != *",$1,"* ]]
}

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
fail() {
    printf '\n' >&2
    summary >&2
    printf '  FAILED  %s\n\ncheck: FAILED: %s\n' "$current" "$*" >&2
    exit 1
}

# engine_swift6 <scheme> <destination> <module>: builds <scheme> with its app target (module <module>) in
# Swift 6 mode and checks Shared/Engine as described at the top.
engine_swift6() {
    local scheme=$1 destination=$2 module=$3
    local log="$KOECODE_BUILD_DIR/swift6-$scheme.log"
    local engine_dir="$root/Shared/Engine"
    # An incremental build skips the files that did not change, and their warnings with them.
    touch "$engine_dir"/*.swift
    xcodebuild build -project KoeCode.xcodeproj -scheme "$scheme" -configuration Debug \
        -destination "$destination" -derivedDataPath "$KOECODE_BUILD_DIR" \
        -skipPackagePluginValidation -skipMacroValidation \
        -IDEBuildingContinueBuildingAfterErrors=YES \
        KOECODE_APP_SWIFT_VERSION=6 SWIFT_ENABLE_BATCH_MODE=NO \
        ARCHS="$(uname -m)" ONLY_ACTIVE_ARCH=YES \
        CODE_SIGNING_ALLOWED=NO COMPILER_INDEX_STORE_ENABLE=NO \
        >"$log" 2>&1 || true

    grep -qE -- "-module-name $module .*-swift-version 6( |$)" "$log" \
        || fail "the $scheme target was not compiled in Swift 6 mode (log: $log)"

    local diagnostics
    diagnostics="$(grep -E "^$engine_dir/[^:]+:[0-9]+:[0-9]+: (warning|error):" "$log" | sort -u || true)"
    [[ -z "$diagnostics" ]] || {
        printf '%s\n' "${diagnostics//$root\//}" >&2
        fail "Shared/Engine has $(printf '%s\n' "$diagnostics" | wc -l | tr -d ' ') Swift 6 diagnostics in $scheme (log: $log)"
    }

    local failed
    failed="$(sed -n '/The following build commands failed:/,$p' "$log" | grep -F "$engine_dir/" || true)"
    [[ -z "$failed" ]] || fail "compiler jobs of Shared/Engine failed in $scheme: ${failed//$root\//} (log: $log)"

    local file missing=()
    for file in "$engine_dir"/*.swift; do
        grep -qE "^SwiftCompile normal [a-z0-9_]+ $file " "$log" || missing+=("${file#"$root"/}")
    done
    (( ${#missing[@]} == 0 )) || fail "not compiled in $scheme: ${missing[*]} (log: $log)"

    local others
    others="$(grep -E "^/[^:]+:[0-9]+:[0-9]+: error:" "$log" | sort -u | wc -l | tr -d ' ')"
    printf '%s files of Shared/Engine clean in Swift 6 (%s errors elsewhere in the target)\n' \
        "$(ls "$engine_dir"/*.swift | wc -l | tr -d ' ')" "$others"
}

# own_warnings <scheme> <destination>: builds <scheme> as described at the top and fails on a warning in our code.
own_warnings() {
    local scheme=$1 destination=$2
    local out="$KOECODE_BUILD_DIR/warnings-$scheme"
    rm -rf "$KOECODE_BUILD_DIR/Build/Intermediates.noindex/KoeCode.build" "$out.xcresult"
    xcodebuild build -project KoeCode.xcodeproj -scheme "$scheme" -configuration Debug \
        -destination "$destination" -derivedDataPath "$KOECODE_BUILD_DIR" -resultBundlePath "$out.xcresult" \
        -skipPackagePluginValidation -skipMacroValidation \
        ARCHS="$(uname -m)" ONLY_ACTIVE_ARCH=YES \
        CODE_SIGNING_ALLOWED=NO COMPILER_INDEX_STORE_ENABLE=NO \
        >"$out.log" 2>&1 \
        || { grep -E ' error: ' "$out.log" | sort -u | head -30 >&2
             fail "the $scheme app does not build (log: $out.log)"; }
    xcrun xcresulttool get build-results --path "$out.xcresult" >"$out.json" \
        || fail "xcresulttool does not read the $scheme build's results ($out.xcresult)"
    rm -rf "$out.xcresult"
    python3 "$root/scripts/own-warnings.py" --root "$root" "$out.json" \
        || fail "compile warnings in our code in $scheme (the lines above; log: $out.log)"
}

# --- 1 ------------------------------------------------------------------------------------------------
if wanted headers; then
    step "Licence header in every Swift file"
    spdx="// SPDX-License-Identifier: GPL-3.0-or-later"
    files=()
    while IFS= read -r file; do files+=("$file"); done \
        < <(git -C "$root" ls-files --cached --others --exclude-standard -- '*.swift' ':(exclude)third_party/*')
    (( ${#files[@]} > 0 )) || fail "git lists no Swift file in $root"
    missing=()
    for file in "${files[@]}"; do
        [[ -f "$file" ]] || continue
        { IFS= read -r first; IFS= read -r second; } < "$file" || true
        [[ "$first" == "$spdx" && "$second" == "// Copyright "* ]] || missing+=("$file")
    done
    (( ${#missing[@]} == 0 )) || {
        printf '  %s\n' "${missing[@]}" >&2
        fail "${#missing[@]} Swift files do not start with \"$spdx\" and a \"// Copyright\" line"
    }
    printf '%s Swift files with the licence header\n' "${#files[@]}"
    ok
fi

# --- 2 ------------------------------------------------------------------------------------------------
if wanted references; then
    step "No internal references"
    python3 "$root/scripts/check-references.py" --root "$root" \
        || fail "internal references in apple/ (the lines above; patterns and exceptions in scripts/check-references.py)"
    ok
fi

# --- 3 ------------------------------------------------------------------------------------------------
if wanted no-purchase; then
    step "Nothing of buying on the iPhone and iPad"
    python3 "$root/scripts/check-no-purchase.py" --selftest \
        || fail "a rule of scripts/check-no-purchase.py no longer catches its sample (the lines above)"
    # It reads the iPhone's tables, which it generates from ../assets/texts with Go.
    # shellcheck source=find-go.sh
    source "$root/scripts/find-go.sh"
    KOE_GO="$(find_go)" || fail "Go not found (looked in $FIND_GO_PLACES); install Go or set KOE_GO"
    KOE_GO="$KOE_GO" python3 "$root/scripts/check-no-purchase.py" --root "$root" \
        || fail "buying reaches the iPhone and iPad (the lines above; buying goes in macOS/, rules in scripts/check-no-purchase.py)"
    ok
fi

# --- 3b -----------------------------------------------------------------------------------------------
if wanted macos-only; then
    step "The store badges only in the Mac app"
    python3 "$root/scripts/check-macos-only.py" --root "$root" \
        || fail "the store badges of «Link your phone» reach a target the App Store reviews (the lines above)"
    ok
fi

# --- 4 ------------------------------------------------------------------------------------------------
if wanted guide; then
    step "The guide and the what's-new notes"
    # shellcheck source=find-go.sh
    source "$root/scripts/find-go.sh"
    go_bin="$(find_go)" || fail "Go not found (looked in $FIND_GO_PLACES); install Go or set KOE_GO"
    guide_dir="$root/../assets/guide"
    (cd "$guide_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" test -count=1 ./...) \
        || fail "the guide generator's tests fail: a rule does not catch what it must (assets/guide)"
    (cd "$guide_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" run ./cmd/guide check -target apple) \
        || fail "the guide or the what's-new notes break its rules (the lines above; assets/guide/README.md)"
    ok
fi

# --- 4b -----------------------------------------------------------------------------------------------
if wanted texts; then
    step "texts: the text catalog, the engine's texts and the generated L10n (assets/texts)"
    # shellcheck source=find-go.sh
    source "$root/scripts/find-go.sh"
    go_bin="$(find_go)" || fail "Go not found (looked in $FIND_GO_PLACES); install Go or set KOE_GO"
    texts_dir="$root/../assets/texts"
    (cd "$texts_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" test -count=1 ./...) \
        || fail "the text catalog's tests fail: a rule does not catch what it must (assets/texts)"
    (cd "$texts_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" run ./cmd/texts check -target apple) \
        || fail "the text catalog breaks its rules, or apple/ holds a table of its own (the lines above; assets/texts/README.md)"
    (cd "$texts_dir" && GOTOOLCHAIN=local GOPROXY=off "$go_bin" run ./cmd/texts swift -check) \
        || fail "the generated L10n is out of date with assets/texts (the line above names it); run: go -C assets/texts run ./cmd/texts swift"
    ok
fi

# --- 5 ------------------------------------------------------------------------------------------------
if wanted agent-icons; then
    step "Agents' icons generated from the common source"
    command -v go >/dev/null || fail "go is not installed (the generator in ../assets/agents is a Go program)"
    go -C "$root/../assets/agents" run ./cmd/generate -root "$root/.." -check apple \
        || fail "Shared/Assets.xcassets/AgentIcons is not what ../assets/agents generates (the lines above); run: go -C assets/agents run ./cmd/generate"
    ok
fi

# --- 5b -----------------------------------------------------------------------------------------------
if wanted mobile-apps; then
    step "«Link your phone» generated from the common source"
    command -v go >/dev/null || fail "go is not installed (the generator in ../assets/mobile-apps is a Go program)"
    (cd "$root/../assets/mobile-apps" && GOTOOLCHAIN=local GOPROXY=off go test -count=1 ./...) \
        || fail "the tests of ../assets/mobile-apps fail (the lines above)"
    go -C "$root/../assets/mobile-apps" run ./cmd/generate -root "$root/.." -check \
        || fail "the Mac's «Link your phone» is not what ../assets/mobile-apps generates (the lines above); run: go -C assets/mobile-apps run ./cmd/generate"
    ok
fi

# --- 5c -----------------------------------------------------------------------------------------------
if wanted project-icons; then
    step "Project icons generated from the common source"
    command -v go >/dev/null || fail "go is not installed (the generator in ../assets/project-icons is a Go program)"
    (cd "$root/../assets/project-icons" && GOTOOLCHAIN=local GOPROXY=off go test -count=1 ./...) \
        || fail "the tests of ../assets/project-icons fail (the lines above)"
    go -C "$root/../assets/project-icons" run ./cmd/generate -root "$root/.." -check \
        || fail "the project icons are not what ../assets/project-icons generates (the lines above); run: go -C assets/project-icons run ./cmd/generate"
    ok
fi

# --- 5d -----------------------------------------------------------------------------------------------
if wanted home-art; then
    step "The empty home's drawings generated from the common source"
    command -v go >/dev/null || fail "go is not installed (the generator in ../assets/home is a Go program)"
    (cd "$root/../assets/home" && GOTOOLCHAIN=local GOPROXY=off go test -count=1 ./...) \
        || fail "the tests of ../assets/home fail (the lines above)"
    go -C "$root/../assets/home" run ./cmd/generate -root "$root/.." -check \
        || fail "Shared/Assets.xcassets/Home is not what ../assets/home generates (the lines above); run: go -C assets/home run ./cmd/generate"
    ok
fi

# --- 6 ------------------------------------------------------------------------------------------------
if wanted swift6-macos; then
    step "Shared/Engine in Swift 6, macOS target"
    engine_swift6 macOS "platform=macOS" KoeCode
    ok
fi

# --- 7 ------------------------------------------------------------------------------------------------
if wanted swift6-ios; then
    step "Shared/Engine in Swift 6, iOS target (main actor by default)"
    engine_swift6 iOS "generic/platform=iOS Simulator" iOS
    ok
fi

# --- 8 ------------------------------------------------------------------------------------------------
if wanted warnings-macos; then
    step "No compile warning of our own, macOS app"
    own_warnings macOS "platform=macOS"
    ok
fi

# --- 9 ------------------------------------------------------------------------------------------------
if wanted warnings-ios; then
    step "No compile warning of our own, iOS app with its watch app and extensions"
    own_warnings iOS "generic/platform=iOS Simulator"
    ok
fi

# --- 10 ------------------------------------------------------------------------------------------------
if wanted simulators; then
    step "The simulators' lock"
    /bin/bash "$root/scripts/simulators.sh" selftest \
        || fail "the lock of scripts/simulators.sh does not hold (the lines above)"
    ok
fi

# --- 11 ------------------------------------------------------------------------------------------------
if wanted tailcat; then
    step "The Tailcat fork's tests"
    "$root/third_party/tailcat-swift/Scripts/test.sh" "$KOECODE_BUILD_DIR/tailcat-swift" \
        || fail "the Tailcat fork's tests (the lines above; third_party/tailcat-swift/VENDORED.md)"
    ok
fi

# --- quick only ---------------------------------------------------------------------------------------
if (( mac_tests )); then
    step "Mac app and tests: build, and the suites the change reaches"
    suites=()
    while IFS= read -r suite; do [[ -n "$suite" ]] && suites+=("$suite"); done \
        < <(python3 "$root/scripts/quick-tests.py" --root "$root" <<< "$changed")
    for suite in ${extra_suites[@]+"${extra_suites[@]}"}; do
        [[ " ${suites[*]-} " == *" $suite "* ]] || suites+=("$suite")
    done
    if (( ${#suites[@]} == 0 )); then
        printf 'no suite reached: building only\n'
        KOECODE_MAC_TESTS_BUILD_ONLY=1 "$root/scripts/run-mac-tests.sh" "$KOECODE_BUILD_DIR" \
            || fail "the Mac app or its tests do not build (the lines above)"
    else
        printf '%s suites: %s\n' "${#suites[@]}" "${suites[*]//-only-testing:macOSTests\//}"
        "$root/scripts/run-mac-tests.sh" "$KOECODE_BUILD_DIR" "${suites[@]}" \
            || fail "the Mac tests the change reaches (the lines above)"
    fi
    ok
fi

if (( ios_build )); then
    step "iOS app: Debug build for the simulator"
    xcodebuild build -project KoeCode.xcodeproj -scheme iOS -configuration Debug \
        -destination "generic/platform=iOS Simulator" -derivedDataPath "$KOECODE_BUILD_DIR" \
        -skipPackagePluginValidation -skipMacroValidation \
        ARCHS="$(uname -m)" ONLY_ACTIVE_ARCH=YES \
        CODE_SIGNING_ALLOWED=NO COMPILER_INDEX_STORE_ENABLE=NO \
        -quiet > "$KOECODE_BUILD_DIR/ios-build.log" 2>&1 \
        || { grep -E ': error:' "$KOECODE_BUILD_DIR/ios-build.log" | sort -u | head -30 >&2
             fail "the iOS app does not build (log: $KOECODE_BUILD_DIR/ios-build.log)"; }
    ok
fi

printf '\n'
summary
printf '\ncheck: OK (%ds)\n' $(( SECONDS - started ))
