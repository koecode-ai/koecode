#!/bin/bash
# Xcode build phase of the macOS and iOS targets («Generate the Guide»): writes the in-app guide of the Apple
# apps into the bundle, at <resources>/Guide/ (guide-index.json and guide-<page>.<en|es>.md).
#
# - The guide is written once, in the repository's assets/guide/ (its README.md); its generator (Go, standard
#   library only) filters it for the Apple target and checks its rules. Nothing of the guide is versioned in apple/.
# - The phase wipes Guide/ before writing, so an incremental build keeps no page the source dropped.
# - No network: GOTOOLCHAIN=local and GOPROXY=off, the generator has no dependency to download.
# - Go is found by scripts/find-go.sh ($KOE_GO, PATH and the usual places).
# - It ends with scripts/build-pro-services.sh: the services' facts of assets/pro into the bundle, and the check that
#   a Release build has the accounts service's keys.
set -euo pipefail

fail() {
	# The "error:" prefix makes Xcode show the line in its issue navigator.
	echo "error: guide: $*" >&2
	exit 1
}

: "${PROJECT_DIR:?run from Xcode}" "${TARGET_BUILD_DIR:?}" "${UNLOCALIZED_RESOURCES_FOLDER_PATH:?}"

generator="$PROJECT_DIR/../assets/guide"
[[ -f "$generator/go.mod" && -d "$generator/cmd/guide" ]] ||
	fail "no guide source at $generator. It lives in the repository's assets/guide/ folder; check it out."
generator="$(cd "$generator" && pwd)"

# shellcheck source=find-go.sh
source "$PROJECT_DIR/scripts/find-go.sh"
go_bin="$(find_go)" ||
	fail "Go not found (looked in ${KOE_GO:+KOE_GO=$KOE_GO, }$FIND_GO_PLACES). The guide is generated with Go when the app builds: install Go (brew install go) or set KOE_GO to the go binary."

dest="$TARGET_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH/Guide"
(cd "$generator" && env GOTOOLCHAIN=local GOPROXY=off \
	"$go_bin" run ./cmd/guide generate -target apple -out "$dest") ||
	fail "the generator failed (see the output above; assets/guide/README.md)"

# The same phase writes the services' facts of assets/pro into the bundle, and fails a Release build without the
# service's keys: it is the one script phase both app targets run in every configuration.
exec /bin/bash "$PROJECT_DIR/scripts/build-pro-services.sh"
