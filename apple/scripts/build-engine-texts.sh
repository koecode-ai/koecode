#!/bin/bash
# Xcode build phase of the macOS and iOS apps and of NotificationServiceExtension («Generate the Engine's Texts»):
# writes the engine's texts table into the bundle, at <resources>/en.lproj/EngineTexts.strings and
# <resources>/es.lproj/EngineTexts.strings. Shared/Texts/EngineTextRenderer.swift reads it.
#
# - The engine's texts are written once, in the repository's assets/texts/ (its README.md, «The engine's texts»):
#   the English is protocol/schema/koewire/texts.yaml's and the Spanish is assets/texts/source/engine.es.arb. Its generator
#   (Go, standard library only) checks the catalog's rules before it writes, so a code without its Spanish fails the
#   build instead of shipping an app that falls back to English. Nothing of the table is versioned in apple/.
# - The table is generated into the target's temporary folder, then copied into the bundle as a binary plist, which
#   is what Xcode makes of a .strings resource; plutil also refuses a table that is not one.
# - No network: GOTOOLCHAIN=local and GOPROXY=off, the generator has no dependency to download.
# - Go is found by scripts/find-go.sh ($KOE_GO, PATH and the usual places).
set -euo pipefail

fail() {
	# The "error:" prefix makes Xcode show the line in its issue navigator.
	echo "error: assets/texts: $*" >&2
	exit 1
}

: "${PROJECT_DIR:?run from Xcode}" "${TARGET_BUILD_DIR:?}" "${UNLOCALIZED_RESOURCES_FOLDER_PATH:?}" "${TARGET_TEMP_DIR:?}"

generator="$PROJECT_DIR/../assets/texts"
[[ -f "$generator/go.mod" && -d "$generator/cmd/texts" ]] ||
	fail "no text catalog at $generator. It lives in the repository's assets/texts/ folder; check it out."
generator="$(cd "$generator" && pwd)"

# shellcheck source=find-go.sh
source "$PROJECT_DIR/scripts/find-go.sh"
go_bin="$(find_go)" ||
	fail "Go not found (looked in ${KOE_GO:+KOE_GO=$KOE_GO, }$FIND_GO_PLACES). The engine's texts are generated with Go when the app builds: install Go (brew install go) or set KOE_GO to the go binary."

out="$TARGET_TEMP_DIR/EngineTexts"
log="$TARGET_TEMP_DIR/EngineTexts.log"
mkdir -p "$TARGET_TEMP_DIR"
if ! (cd "$generator" && env GOTOOLCHAIN=local GOPROXY=off \
	"$go_bin" run ./cmd/texts engine -target apple -out "$out") >"$log" 2>&1; then
	# Every line of the generator as an error, so Xcode shows the code that breaks the rule.
	while IFS= read -r line; do
		if [[ -n "$line" ]]; then echo "error: assets/texts: $line" >&2; fi
	done <"$log"
	fail "the engine's texts table was not generated (assets/texts/README.md, «The engine's texts»)"
fi
cat "$log"

resources="$TARGET_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH"
for lang in en es; do
	src="$out/$lang.lproj/EngineTexts.strings"
	[[ -f "$src" ]] || fail "the generator wrote no $lang.lproj/EngineTexts.strings"
	mkdir -p "$resources/$lang.lproj"
	/usr/bin/plutil -convert binary1 -o "$resources/$lang.lproj/EngineTexts.strings" "$src" ||
		fail "$lang.lproj/EngineTexts.strings is not a strings table"
done
