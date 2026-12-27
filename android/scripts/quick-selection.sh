#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
#
# What the quick check (scripts/check.sh --quick) runs for a change: reads the changed files on its input, one per
# line and relative to the repository's root, and prints three lines, each a word and its values:
#
#   steps <step>…      the steps of check.sh, besides the ones it always runs;
#   modules <module>…  the Gradle modules the change reaches: those it touches, those that read a shared file it
#                      changes (readers_of) and every one that depends on them, directly or not;
#   tasks <task>…      the Gradle tasks that check those modules.
#
# scripts/quick-selection-test.sh checks it, also that no shared file a build file declares is missing here.
#
#   scripts/changed-files.sh | android/scripts/quick-selection.sh
set -euo pipefail
cd "$(dirname "$0")/.."

# module_dirs prints each Gradle module of settings.gradle.kts and its folder ("<:path> <folder>"), and the
# included build koewire as the module "koewire".
module_dirs() {
    awk '
        /^[[:space:]]*\/\// { next }
        /^include\(/ {
            line = $0; sub(/\).*/, "", line)
            n = split(line, parts, "\"")
            for (i = 2; i <= n; i += 2) { m = parts[i]; d = substr(m, 2); gsub(":", "/", d); dir[m] = d; order[++k] = m }
        }
        /^project\(".*"\)\.projectDir/ {
            split($0, parts, "\""); dir[parts[2]] = parts[4]
        }
        END { for (i = 1; i <= k; i++) print order[i], dir[order[i]] }
    ' settings.gradle.kts
    echo "koewire ../protocol/clients/kotlin/koewire"
}

# module_deps <folder>: the modules the build file of <folder> depends on (project(":…"), and "koewire" for the
# libs.koewire dependency).
module_deps() {
    local file
    for file in "$1"/build.gradle.kts "$1"/build.gradle; do
        [[ -f "$file" ]] || continue
        grep -oE "project\(['\"][^'\"]+['\"]\)" "$file" | sed -E "s/project\(['\"]([^'\"]+)['\"]\)/\1/"
        grep -q 'libs\.koewire' "$file" && echo koewire
    done
    return 0
}

modules="$(module_dirs)"

# readers_of <file>: the modules that read <file>, outside their own folders, to build or in their tests.
readers_of() {
    case "$1" in
        # How every module is built.
        android/build.gradle.kts | android/settings.gradle.kts | android/gradle.properties | android/gradle/* | android/gradlew | android/buildSrc/*)
            awk '{ print $1 }' <<< "$modules" ;;
        apple/Shared/Views/KoePixelView.swift) echo :core:ui ;; # Koe's art and the home's wave are the Mac's.
        assets/agents/*) echo :app ;;
        assets/chat-thread/*) echo :core:state :app ;;
        assets/connection-notice/* | assets/loopback/*) echo :core:connection :app ;;
        assets/connections/*) echo :core:connection ;;
        assets/guide/*) echo :core:voice :app ;; # The catalog of texts is checked against the guide's index.
        assets/navigation/* | assets/plan-table/*) echo :app ;;
        # The account's tests build and start the local account service.
        assets/pro/* | assets/signed/* | engine/tools/appsim/* | engine/internal/pushrelay/pushrelaytest/* | engine/go.mod)
            echo :core:account :app ;;
        assets/texts/* | protocol/schema/koewire/texts.yaml) echo :core:voice :app ;;
        protocol/schema/koewire/fixtures/*) echo koewire :core:state :testing:fake-engine ;;
        protocol/schema/koewire/vectors/*) echo :core:connection :tailcat-kotlin ;;
    esac
}

# steps_of <file>: the steps of check.sh that check <file>.
steps_of() {
    case "$1" in
        assets/guide/* | android/*[Ww]hats*[Nn]ew*) echo guide ;;
        assets/texts/* | protocol/schema/koewire/texts.yaml) echo texts ;;
        android/docs/release/*) echo release-docs ;;
        assets/agents/*) echo agent-icons ;;
    esac
    case "$1" in
        # The shipped code may stop naming a key of the catalog.
        android/app/src/main/* | android/core/*/src/main/*) echo texts ;;
    esac
    case "$1" in
        android/*agent_icon_* | android/*AgentIconResources.kt) echo agent-icons ;;
    esac
}

# owner_of <file>: the module whose folder holds it, the deepest one.
owner_of() {
    local rel="../$1" best="" best_len=0 module dir
    [[ "$1" == android/* ]] && rel="${1#android/}"
    while read -r module dir; do
        if [[ "$rel" == "$dir"/* ]] && (( ${#dir} > best_len )); then best="$module"; best_len=${#dir}; fi
    done <<< "$modules"
    [[ -z "$best" ]] || echo "$best"
}

steps=" "
affected=" "
android_test=0
build_test=0
while IFS= read -r file; do
    [[ -n "$file" ]] || continue
    for step in $(steps_of "$file"); do [[ "$steps" == *" $step "* ]] || steps="$steps$step "; done
    for module in $(owner_of "$file") $(readers_of "$file"); do
        [[ "$affected" == *" $module "* ]] || affected="$affected$module "
    done
    [[ "$file" == android/*/src/androidTest/* ]] && android_test=1
    [[ "$file" == android/buildSrc/* ]] && build_test=1
done

# Every module that depends on an affected one, until nothing is added.
grew=1
while (( grew )); do
    grew=0
    while read -r module dir; do
        [[ "$affected" == *" $module "* ]] && continue
        for dep in $(module_deps "$dir"); do
            if [[ "$affected" == *" $dep "* ]]; then affected="$affected$module "; grew=1; break; fi
        done
    done <<< "$modules"
done

tasks=" "
for module in $affected; do
    dir="$(awk -v m="$module" '$1 == m { print $2 }' <<< "$modules")"
    if [[ "$module" == koewire ]]; then
        tasks="${tasks}koewireTest "
    elif grep -qE 'plugins\.android\.(application|library)' "$dir/build.gradle.kts" 2>/dev/null; then
        tasks="$tasks$module:testDebugUnitTest $module:lintDebug "
    elif grep -qE 'plugins\.android\.test' "$dir/build.gradle.kts" 2>/dev/null; then
        # The variants the module enables (minified-smoke has only `minified`).
        tasks="$tasks$module:assemble "
    else
        tasks="$tasks$module:test "
    fi
done
(( android_test )) && tasks="$tasks:app:assembleDebugAndroidTest "
(( build_test )) && tasks="$tasks:buildSrc:test "

print() { local line="$1$2"; echo "${line% }"; }
print steps "$steps"
print modules "$affected"
print tasks "$tasks"
