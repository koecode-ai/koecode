#!/bin/bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
#
# Measures how the live recognizer writes the names of a session, with and without the engine's
# vocabulary: name accuracy and control word error rate, per
# language, for SpeechTranscriber and DictationTranscriber without and with the terms.
#
#   scripts/voice-bench.sh <build-dir> [--runs N] [--realtime] [--verbose]
#                          [--locale es-ES|en-US] [--module SpeechTranscriber|DictationTranscriber]
#                          [--terms on|off] [--preset app|volatile|progressive]
#                          [--long [--timeline <dir>]]
#
# Needs macOS 26 and the system voices the corpus names (System Settings › Accessibility ›
# Spoken Content); it installs the recognizer models it lacks. The audio is synthesized with
# `say` into a temporary file that is deleted as soon as it is read: nothing is kept.
# --realtime feeds the audio at its own pace, to time the partial results and the drain.
# --long says the whole corpus as one dictation, in real time, to time how late each word shows.
set -euo pipefail

if [ $# -lt 1 ] || [ "${1#-}" != "$1" ]; then
    sed -n '6,18p' "$0" | sed 's/^# \{0,1\}//'
    exit 2
fi
build_dir="$1"
shift

here="$(cd "$(dirname "$0")" && pwd)"
app="$(cd "$here/.." && pwd)"
binary="$build_dir/voice-bench/voice-bench"
mkdir -p "$build_dir/voice-bench"

# The permission words are the voice's table, generated from the catalog as the app's build does; a command-line
# tool finds its resources beside its binary.
# shellcheck source=find-go.sh
source "$here/find-go.sh"
go_bin="$(find_go)" || { echo "voice-bench: Go not found ($FIND_GO_PLACES)" >&2; exit 1; }
"$go_bin" -C "$app/../assets/texts" run ./cmd/texts spoken -target apple -out "$build_dir/voice-bench/spoken" >/dev/null
cp "$build_dir/voice-bench/spoken/spoken.json" "$build_dir/voice-bench/spoken.json"

xcrun swiftc -O -parse-as-library -swift-version 5 \
    -module-cache-path "$build_dir/voice-bench/module-cache" \
    -o "$binary" \
    "$here/voice-bench/VoiceBench.swift" \
    "$app/Shared/Services/SpeechContextStrings.swift" \
    "$app/Shared/Services/LiveSpeechTranscriber.swift" \
    "$app/Shared/Services/VoiceLocalization.swift" \
    "$app/Shared/Generated/Spoken.swift" \
    "$app/Shared/Texts/SpokenTable.swift"

exec "$binary" --corpus "$here/voice-bench/corpus.json" "$@"
