#!/bin/bash
# Xcode build phase «Generate the Texts» of every target that shows text: the macOS, iOS and watchOS apps,
# VoiceActivityWidgetExtension, WatchWidgetExtension and NotificationServiceExtension. It writes the interface texts
# of the target's platform into its bundle, at <resources>/<lang>.lproj/Localizable.strings and
# Localizable.stringsdict, and, in the Mac and iOS apps, InfoPlist.strings. The generated L10n
# (Shared/Generated/L10n.swift and, on the Mac, macOS/Generated/L10n+Mac.swift) reads them.
#
# - The texts are written once, in the repository's assets/texts/source (its README.md). Its generator (Go, standard
#   library only) checks the catalog's rules before it writes, so a broken catalog (a key without its Spanish, an
#   argument a translation lacks) fails the build instead of shipping an app that shows a key or falls back to English.
#   Nothing of the tables is versioned in apple/ or written into its sources.
# - The platform is the target's: mac for macOS, ios for the iPhone and iPad and their extensions, watch for the
#   watch and its widget. Each bundle gets only the keys of its platform: the Mac's buying never reaches the phones.
# - The tables are generated into the target's temporary folder, then copied into the bundle as binary plists, which
#   is what Xcode makes of a .strings or .stringsdict resource; plutil also refuses a table that is not one.
# - The apps that speak, the Mac and the iPhone and iPad, also get the voice's table, <resources>/spoken.json
#   (`texts spoken`): every phrase of the voice in each of its languages and the words it understands, which the
#   generated Spoken (Shared/Generated/Spoken.swift) reads through SpokenTable. It is one file at the bundle's root,
#   not a table per language: the voice's languages are not the interface's, and no bundle gets a .lproj for them.
#   The watch and the extensions do not speak.
# - No network: GOTOOLCHAIN=local and GOPROXY=off, the generator has no dependency to download.
# - Go is found by scripts/find-go.sh ($KOE_GO, PATH and the usual places).
set -euo pipefail

fail() {
	# The "error:" prefix makes Xcode show the line in its issue navigator.
	echo "error: assets/texts: $*" >&2
	exit 1
}

: "${PROJECT_DIR:?run from Xcode}" "${TARGET_BUILD_DIR:?}" "${UNLOCALIZED_RESOURCES_FOLDER_PATH:?}" "${TARGET_TEMP_DIR:?}"
: "${PLATFORM_NAME:?}" "${WRAPPER_EXTENSION:?}"

case "$PLATFORM_NAME" in
macosx) platform=mac ;;
iphoneos | iphonesimulator) platform=ios ;;
watchos | watchsimulator) platform=watch ;;
*) fail "no texts for the platform $PLATFORM_NAME" ;;
esac
# Info.plist texts and the voice belong to the apps of the Mac and the iPhone and iPad, not to their extensions.
tables=(Localizable.strings Localizable.stringsdict)
speaks=false
if [[ "$WRAPPER_EXTENSION" == app && "$platform" != watch ]]; then
	tables+=(InfoPlist.strings)
	speaks=true
fi

generator="$PROJECT_DIR/../assets/texts"
[[ -f "$generator/go.mod" && -d "$generator/cmd/texts" ]] ||
	fail "no text catalog at $generator. It lives in the repository's assets/texts/ folder; check it out."
generator="$(cd "$generator" && pwd)"

# shellcheck source=find-go.sh
source "$PROJECT_DIR/scripts/find-go.sh"
go_bin="$(find_go)" ||
	fail "Go not found (looked in ${KOE_GO:+KOE_GO=$KOE_GO, }$FIND_GO_PLACES). The texts are generated with Go when the app builds: install Go (brew install go) or set KOE_GO to the go binary."

out="$TARGET_TEMP_DIR/Texts"
log="$TARGET_TEMP_DIR/Texts.log"
mkdir -p "$TARGET_TEMP_DIR"

# run_generator <what> <command> <out>: runs a command of the generator into <out>, or fails the build with each
# of its lines as an error, so Xcode shows the file and the key that break the rule.
run_generator() {
	if ! (cd "$generator" && env GOTOOLCHAIN=local GOPROXY=off \
		"$go_bin" run ./cmd/texts "$2" -target apple -out "$3") >"$log" 2>&1; then
		while IFS= read -r line; do
			if [[ -n "$line" ]]; then echo "error: assets/texts: $line" >&2; fi
		done <"$log"
		fail "$1 of $platform were not generated (assets/texts/README.md)"
	fi
	cat "$log"
}
run_generator "the texts" generate "$out"

resources="$TARGET_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH"
for lang in en es; do
	mkdir -p "$resources/$lang.lproj"
	for table in "${tables[@]}"; do
		src="$out/$platform/$lang.lproj/$table"
		[[ -f "$src" ]] || fail "the generator wrote no $platform/$lang.lproj/$table"
		/usr/bin/plutil -convert binary1 -o "$resources/$lang.lproj/$table" "$src" ||
			fail "$platform/$lang.lproj/$table is not a table"
	done
done

if [[ "$speaks" == true ]]; then
	run_generator "the voice's phrases" spoken "$TARGET_TEMP_DIR/Spoken"
	src="$TARGET_TEMP_DIR/Spoken/spoken.json"
	[[ -f "$src" ]] || fail "the generator wrote no spoken.json"
	# plutil reads JSON too, and refuses a file that is not.
	/usr/bin/plutil -convert binary1 -o /dev/null "$src" || fail "spoken.json is not JSON"
	cp "$src" "$resources/spoken.json"
fi
