#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Signs the darwin universal binary of scripts/build.sh with hardened runtime
# and notarizes it (guide: docs/release.md).
#
# Usage: packaging/sign-darwin.sh [--adhoc] [--no-notarize] <koecode-darwin-universal>
#
#   (default)      sign with the Developer ID identity of
#                  $KOECODE_SIGN_IDENTITY, hardened runtime and a secure
#                  timestamp, then notarize with notarytool and wait for
#                  Accepted.
#   --adhoc        test mode: ad hoc signature (codesign -s -) with hardened
#                  runtime, no timestamp and no notarization. NOT publishable.
#   --no-notarize  sign with the real identity but skip notarization. NOT
#                  publishable.
#
# Either way it then checks codesign --verify --strict, the runtime flag and
# that lipo -archs says x86_64 and arm64.
#
# Environment (never printed):
#   KOECODE_SIGN_IDENTITY     the Developer ID Application identity, its name
#                             ("Developer ID Application: … (QS9964F28L)") or
#                             SHA-1 hash, as `security find-identity` shows it
#   KOECODE_SIGN_KEYCHAIN     optional: the keychain that holds it (the
#                             workflow's temporary keychain)
#   KOECODE_TEAM_ID           the team the signature must carry (default
#                             QS9964F28L, THINK BIG LABS)
# and, to notarize, those of packaging/notarize.sh.
set -euo pipefail

prog=sign-darwin.sh
die() {
	printf '%s: %s\n' "$prog" "$*" >&2
	exit 1
}

adhoc=0
notarize=1
file=""
while [[ $# -gt 0 ]]; do
	case "$1" in
	--adhoc)
		adhoc=1
		notarize=0
		;;
	--no-notarize) notarize=0 ;;
	-h | --help)
		sed -n '2,/^set -euo/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'
		exit 0
		;;
	-*) die "unknown option $1 (see --help)" ;;
	*)
		[[ -z "$file" ]] || die "one binary only"
		file="$1"
		;;
	esac
	shift
done
[[ -n "$file" ]] || die "no binary given (usage: $prog [--adhoc] [--no-notarize] <koecode-darwin-universal>)"
[[ -f "$file" ]] || die "$file does not exist"
[[ "$(uname -s)" == Darwin ]] || die "signing needs macOS (codesign, lipo, notarytool)"

# need <variable>...: fails naming the first one that is empty.
need() {
	local v
	for v in "$@"; do
		[[ -n "${!v:-}" ]] || die "$v is not set (see docs/release.md)"
	done
}

# Check the architectures first: signing the wrong file is pointless.
archs="$(lipo -archs "$file" 2>/dev/null)" || die "$file is not a Mach-O binary (lipo cannot read it)"
for a in x86_64 arm64; do
	[[ " $archs " == *" $a "* ]] || die "$file is not universal: lipo -archs says '$archs', want x86_64 arm64"
done

if [[ "$adhoc" == 1 ]]; then
	printf '==> codesign (ad hoc, hardened runtime) %s\n' "$file"
	codesign --force --sign - --options runtime "$file"
else
	need KOECODE_SIGN_IDENTITY
	[[ "$notarize" == 0 ]] || "$(dirname "$0")/notarize.sh" --check
	keychain=()
	if [[ -n "${KOECODE_SIGN_KEYCHAIN:-}" ]]; then
		keychain=(--keychain "$KOECODE_SIGN_KEYCHAIN")
	fi
	printf '==> codesign (Developer ID, hardened runtime, secure timestamp) %s\n' "$file"
	codesign --force --sign "$KOECODE_SIGN_IDENTITY" ${keychain[@]+"${keychain[@]}"} \
		--options runtime --timestamp "$file"
fi

printf '==> codesign --verify --strict\n'
codesign --verify --strict --verbose=2 "$file"
info="$(codesign -dv --verbose=2 "$file" 2>&1)"
flags="$(printf '%s\n' "$info" | awk '/^CodeDirectory / { for (i = 1; i <= NF; i++) if ($i ~ /^flags=/) { print $i; exit } }')"
[[ "$flags" == *runtime* ]] || die "$file has no hardened runtime (codesign -dv: ${flags:-no flags})"
printf '    %s\n' "$flags"
if [[ "$adhoc" == 0 ]]; then
	team="$(printf '%s\n' "$info" | sed -n 's/^TeamIdentifier=//p')"
	want="${KOECODE_TEAM_ID:-QS9964F28L}"
	[[ "$team" == "$want" ]] || die "$file is signed by team '$team', want $want"
	printf '    team %s\n' "$team"
	printf '%s\n' "$info" | grep -q '^Timestamp=' || die "$file has no secure timestamp"
fi
printf '    archs %s\n' "$archs"

if [[ "$notarize" == 0 ]]; then
	printf '%s: WARNING: %s is NOT notarized: not publishable, for tests only\n' "$prog" "$file" >&2
	exit 0
fi

# Notarize. A bare Mach-O goes to notarytool inside a zip and cannot be
# stapled; Gatekeeper asks Apple online (docs/release.md).
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
zip="$work/$(basename "$file").zip"
ditto -c -k --keepParent "$file" "$zip"
"$(dirname "$0")/notarize.sh" "$zip"
