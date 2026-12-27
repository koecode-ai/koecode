#!/usr/bin/env bash
# Run in a disposable checkout. Check what each binary actually reports and, on macOS, that the app's engine
# links no C object made for a newer macOS than the app's.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d "$PWD/.version-test.XXXXXX")
trap 'rm -rf "$work"' EXIT
unset KOE_VERSION KOE_ENGINE_VERSION
export MARKETING_VERSION=3.0.0
revision=$(git rev-parse --short HEAD)
# A separate index simulates tracked changes without editing any source files.
export GIT_INDEX_FILE="$work/index"
git read-tree HEAD
[[ $(engine/scripts/version.sh) == "$revision" ]]
git read-tree --empty
[[ $(engine/scripts/version.sh) == "$revision-dirty" ]]

verify() {
	local actual
	actual=$(HOME="$work" "$1" version)
	[[ "$actual" == "koecode $revision-dirty "* ]] || { echo "wrong development version: $actual" >&2; exit 1; }
	echo "$1: $revision-dirty"
}

case $(uname -s) in
	Darwin)
		# A cache of its own, first used without a deployment target: its C objects are for this Mac's macOS.
		# The linker's warning about such an object is then an error. The target only has to be older than this Mac.
		export GOCACHE="$work/go-cache"
		(cd engine && env -u MACOSX_DEPLOYMENT_TARGET go build -trimpath -o "$work/koecode-host" ./cmd/koecode)
		PROJECT_DIR="$PWD/apple" BUILD_DIR="$work/build" TARGET_BUILD_DIR="$work/app" \
			CONFIGURATION=Debug CONTENTS_FOLDER_PATH=Contents CODE_SIGNING_ALLOWED=NO \
			MACOSX_DEPLOYMENT_TARGET=26.0 KOE_EXTRA_LDFLAGS="-extldflags=-Wl,-fatal_warnings" \
			PRODUCT_BUNDLE_IDENTIFIER=org.example.koecode.mac apple/scripts/build-engine.sh
		verify "$work/app/Contents/Helpers/koecode"
		;;
	Linux)
		KOE_DIST_DIR="$work/dist" engine/scripts/build.sh linux
		verify "$work/dist/koecode-linux-amd64"
		desktop/scripts/build-engine.sh x86_64-unknown-linux-gnu
		verify desktop/src-tauri/binaries/koecode-x86_64-unknown-linux-gnu
		;;
	*) exit 2 ;;
esac
