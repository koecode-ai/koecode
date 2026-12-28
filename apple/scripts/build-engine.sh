#!/bin/bash
# Xcode build phase of the macOS target («Build and Copy koecode Engine»):
# builds the koecode engine from ../engine and puts it in the app bundle at
# Contents/Helpers/koecode, with its LaunchAgent plist in
# Contents/Library/LaunchAgents.
#
# - Same recipe as ../engine/scripts/build.sh (cgo on, -trimpath,
#   -ldflags "-s -w -X main.version=…"): arm64 only in Debug and Fast, arm64 +
#   x86_64 joined by lipo in Release.
# - Go's output stays under $BUILD_DIR/embedded-engine, never in ../engine.
# - Go is found by scripts/find-go.sh ($KOE_GO, PATH and the usual places,
#   since Xcode runs phases with a minimal PATH). $KOE_DAEMON_DIR points at the engine's
#   source (default: the repository's engine/ folder, ../engine from here).
# - Release never builds with the test-only $KOE_BUILD_TAGS or
#   $KOE_EXTRA_LDFLAGS (koecode_testapp, koecode_testkey must not ship), and
#   fails if its binary carries a koecode_test* tag anyway (releasetool
#   buildtags).
# - Signed always, with hardened runtime when there is an identity, and ad hoc
#   too without one, because the linker signs only the arm64 slice and an unsigned x86_64 slice fails
#   `codesign --verify --deep` of the app.
set -euo pipefail

fail() {
	# The "error:" prefix makes Xcode show the line in its issue navigator.
	echo "error: koecode engine: $*" >&2
	exit 1
}

: "${PROJECT_DIR:?run from Xcode}" "${BUILD_DIR:?}" "${TARGET_BUILD_DIR:?}" \
	"${CONTENTS_FOLDER_PATH:?}" "${CONFIGURATION:?}" "${MACOSX_DEPLOYMENT_TARGET:?}"

daemon="${KOE_DAEMON_DIR:-$PROJECT_DIR/../engine}"
if [[ ! -f "$daemon/go.mod" || ! -d "$daemon/cmd/koecode" ]]; then
	fail "no engine source at $daemon. It lives in the repository's engine/ folder; check it out, or set KOE_DAEMON_DIR to its path."
fi
daemon="$(cd "$daemon" && pwd)"

# shellcheck source=find-go.sh
source "$PROJECT_DIR/scripts/find-go.sh"
go_bin="$(find_go)" ||
	fail "Go not found (looked in ${KOE_GO:+KOE_GO=$KOE_GO, }$FIND_GO_PLACES). Install Go (brew install go) or set KOE_GO to the go binary."
# go invokes clang for cgo and may fetch its toolchain: give it a sane PATH.
export PATH="$(dirname "$go_bin"):/usr/bin:/bin:/usr/sbin:/sbin:$PATH"

version="${KOE_VERSION:-$("$daemon/scripts/version.sh")}"
build="${KOE_BUILD_NUMBER:-}"
if [[ "$CONFIGURATION" == Release && -z "$build" ]]; then
	build="$CURRENT_PROJECT_VERSION"
fi
ldflags="-s -w -X main.version=$version -X main.appBuild=$build"
tags=()
if [[ "$CONFIGURATION" == Release ]]; then
	if [[ -n "${KOE_BUILD_TAGS:-}${KOE_EXTRA_LDFLAGS:-}" ]]; then
		echo "warning: koecode engine: Release ignores KOE_BUILD_TAGS and KOE_EXTRA_LDFLAGS (test builds only)"
	fi
	archs=(arm64 amd64)
else
	[[ -n "${KOE_EXTRA_LDFLAGS:-}" ]] && ldflags+=" $KOE_EXTRA_LDFLAGS"
	[[ -n "${KOE_BUILD_TAGS:-}" ]] && tags=(-tags "$KOE_BUILD_TAGS")
	archs=(arm64)
fi

# Go's build cache ignores MACOSX_DEPLOYMENT_TARGET, so on its own the variable lets the engine reuse C objects an
# earlier build made for this Mac's newer macOS. The cgo flags are part of the cache's key. They cover C and
# Objective-C (CFLAGS), C++ and the link, and are added to those go env gives, Go's defaults included.
min_macos="-mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
cgo_flags=()
for name in CGO_CFLAGS CGO_CXXFLAGS CGO_LDFLAGS; do
	value="$(cd "$daemon" && "$go_bin" env "$name")" || fail "go env $name failed"
	cgo_flags+=("$name=$value $min_macos")
done

out_dir="$BUILD_DIR/embedded-engine/$CONFIGURATION"
mkdir -p "$out_dir"

slices=()
for arch in "${archs[@]}"; do
	echo "==> koecode $version darwin/$arch ($CONFIGURATION)"
	# Xcode's own compiler settings would leak into cgo's clang otherwise.
	(cd "$daemon" && env -u CFLAGS -u CPPFLAGS -u LDFLAGS -u CC -u CXX -u LD \
		GOOS=darwin GOARCH="$arch" CGO_ENABLED=1 "${cgo_flags[@]}" \
		"$go_bin" build -trimpath ${tags[@]+"${tags[@]}"} -ldflags "$ldflags" \
		-o "$out_dir/koecode-darwin-$arch" ./cmd/koecode) ||
		fail "go build failed for darwin/$arch (see the output above)"
	slices+=("$out_dir/koecode-darwin-$arch")
done

if [[ ${#slices[@]} -gt 1 ]]; then
	binary="$out_dir/koecode-darwin-universal"
	lipo -create -output "$binary" "${slices[@]}"
else
	binary="${slices[0]}"
fi

# A Release engine never carries a test tag, whatever reached go build (GOFLAGS in the environment or in
# `go env -w` can add -tags): releasetool reads the build settings Go stamped in every slice and fails on any
# koecode_test* tag, so a Release app can never trust the test-only key nor reach a staging service.
if [[ "$CONFIGURATION" == Release ]]; then
	# Without cgo, which it does not need: the tool is for this Mac, and Xcode's deployment target would not fit
	# the C objects Go's build cache already holds.
	(cd "$daemon" && CGO_ENABLED=0 "$go_bin" run ./tools/releasetool buildtags "$binary") ||
		fail "the Release engine carries a test build tag (see the output above); unset GOFLAGS and build again"
fi

# Not Contents/MacOS: on a case-insensitive volume (the macOS default)
# MacOS/koecode is the app's own executable, MacOS/KoeCode.
helpers="$TARGET_BUILD_DIR/$CONTENTS_FOLDER_PATH/Helpers"
mkdir -p "$helpers"
dest="$helpers/koecode"
cp -f "$binary" "$dest"

identity="${EXPANDED_CODE_SIGN_IDENTITY:-${CODE_SIGN_IDENTITY:-}}"
if [[ "${CODE_SIGNING_ALLOWED:-YES}" == NO || -z "$identity" || "$identity" == - ]]; then
	codesign --force --sign - "$dest"
	echo "koecode signed ad hoc"
else
	codesign --force --sign "$identity" --options runtime "$dest"
	echo "koecode signed with hardened runtime"
fi

agents="$TARGET_BUILD_DIR/$CONTENTS_FOLDER_PATH/Library/LaunchAgents"
mkdir -p "$agents"
plist="$agents/ai.koecode.engine.plist"
cp -f "$PROJECT_DIR/macOS/LaunchAgents/ai.koecode.engine.plist" "$plist"
# The plist follows the build's bundle id: the publisher's prefix
# (Config/Local.xcconfig), and ….testhost for the test host.
/usr/libexec/PlistBuddy -c "Set :AssociatedBundleIdentifiers:0 $PRODUCT_BUNDLE_IDENTIFIER" "$plist"

echo "koecode $version ($(lipo -archs "$dest")) copied to the app bundle"
