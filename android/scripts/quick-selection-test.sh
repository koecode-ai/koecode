#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
#
# The tests of scripts/quick-selection.sh: what one changed file selects, and that every shared file a module's build
# file declares selects that module.
set -euo pipefail
cd "$(dirname "$0")/.."

failures=0
# value <word> <file…>: the line <word> of what those changed files select, padded with spaces.
value() {
    local word="$1"
    shift
    printf '%s\n' "$@" | scripts/quick-selection.sh | sed -n "s/^$word//p" | sed 's/$/ /'
}
# expect <word> <file> <value…>: <file> alone selects at least those values.
expect() {
    local word="$1" file="$2" got item
    shift 2
    got="$(value "$word" "$file")"
    for item in "$@"; do
        [[ "$got" == *" $item "* ]] && continue
        printf '%s: %s lacks %s (%s)\n' "$file" "$word" "$item" "$got" >&2
        failures=$((failures + 1))
    done
}
# expect_only <word> <file> <value>: <file> alone selects exactly that.
expect_only() {
    local got
    got="$(value "$1" "$2" | xargs)"
    [[ "$got" == "$3" ]] && return
    printf '%s: %s is «%s», not «%s»\n' "$2" "$1" "$got" "$3" >&2
    failures=$((failures + 1))
}

# A module's own file, and who depends on it.
expect_only tasks android/README.md ""
expect_only modules android/core/account/src/main/kotlin/A.kt ":core:account :app"
expect_only tasks android/core/account/src/main/kotlin/A.kt ":core:account:test :app:testDebugUnitTest :app:lintDebug"
expect tasks android/third_party/termux-terminal/terminal-emulator/src/main/java/A.java :termux-terminal-view:testDebugUnitTest :app:testDebugUnitTest
expect tasks android/app/src/androidTest/kotlin/A.kt :app:assembleDebugAndroidTest
expect steps android/core/ui/src/main/kotlin/A.kt texts
# What every module is built with.
for file in android/gradle/libs.versions.toml android/settings.gradle.kts android/build.gradle.kts android/gradle.properties; do
    expect tasks "$file" koewireTest :core:text:test :core:voice:test :core:ui:testDebugUnitTest :tailcat-kotlin:test :app:testDebugUnitTest
done
expect tasks android/buildSrc/build.gradle.kts :buildSrc:test :core:voice:test :app:testDebugUnitTest
# Shared tables no build file declares by its whole path.
expect tasks assets/chat-thread/scroll.json :app:testDebugUnitTest
expect tasks protocol/schema/koewire/fixtures/hello.json koewireTest :core:state:test
expect steps assets/texts/source/spoken.en.arb texts
expect steps assets/guide/source/index.json guide
expect steps assets/agents/icons/claude.svg agent-icons

# Every path outside android/ that a build file names, its comments aside, selects its module.
declared=0
while IFS=: read -r build path; do
    case "$path" in
        engine | assets/guide | assets/texts | protocol/clients/*) continue ;; # Folders, not inputs; koewire is a module.
    esac
    module=":$(dirname "$build" | tr / :)"
    [[ "$module" == :third_party:tailcat-kotlin ]] && module=:tailcat-kotlin
    [[ -d "../$path" ]] && path="$path/a"
    expect modules "$path" "$module"
    declared=$((declared + 1))
done < <(
    grep -nE '"(\.\./)?(assets|protocol|engine|apple)(/[^"]*)?"' app/build.gradle.kts core/*/build.gradle.kts testing/*/build.gradle.kts third_party/tailcat-kotlin/build.gradle.kts |
        grep -vE '^[^:]+:[0-9]+:[[:space:]]*(//|\*|/\*)' |
        while IFS= read -r line; do
            grep -oE '"(\.\./)?(assets|protocol|engine|apple)(/[^"]*)?"' <<< "${line#*:*:}" | tr -d '"' | sed "s|^\.\./||; s|^|${line%%:*}:|"
        done | sort -u
)
(( declared > 10 )) || { printf 'only %d shared files found in the build files\n' "$declared" >&2; failures=$((failures + 1)); }

(( failures == 0 )) || { printf 'quick-selection: %d failures\n' "$failures" >&2; exit 1; }
printf 'quick-selection: ok, with %d shared files of the build files\n' "$declared"
