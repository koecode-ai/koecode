#!/bin/bash
# Run by the build phase «Generate the Guide» of the macOS and iOS targets (scripts/build-guide.sh ends with it,
# the one script phase both app targets run in every configuration): writes ../assets/pro/services.json, the facts
# about KoeCode's services that every app shares (the accounts service's and the push relay's release URL and
# audience, the service's published keys, the app platforms), into the bundle at <resources>/Pro/services.json,
# which `ProServices` reads. The app keeps no copy of those values (../assets/pro/README.md).
#
# A Release build fails while the accounts service's published keys are empty: such a build would trust no proof
# and never have Pro. The keys' one source is assets/signed/services.go (ReleaseAccountsKeys). Debug and Fast
# builds also trust the test-only key, so they build without them.
set -euo pipefail

fail() {
	# The "error:" prefix makes Xcode show the line in its issue navigator.
	echo "error: pro services: $*" >&2
	exit 1
}

: "${PROJECT_DIR:?run from Xcode}" "${TARGET_BUILD_DIR:?}" "${UNLOCALIZED_RESOURCES_FOLDER_PATH:?}" "${CONFIGURATION:?}"

source="$PROJECT_DIR/../assets/pro/services.json"
[[ -f "$source" ]] || fail "no $source. It lives in the repository's assets/pro/ folder; check it out."

keys="$(plutil -extract release_accounts_service.keys json -o - "$source")" ||
	fail "assets/pro/services.json has no release_accounts_service.keys (regenerate it: assets/pro/README.md)"
if [[ "$CONFIGURATION" == Release && "$keys" == "[]" ]]; then
	fail "the accounts service's published keys are empty (ReleaseAccountsKeys in assets/signed/services.go, then go test -run TestProCases -update there): a Release build would never have Pro"
fi

dest="$TARGET_BUILD_DIR/$UNLOCALIZED_RESOURCES_FOLDER_PATH/Pro"
mkdir -p "$dest"
cp "$source" "$dest/services.json"
