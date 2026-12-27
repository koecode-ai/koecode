#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Sends a signed file to Apple's notary service and waits for Accepted. The
# engine (packaging/sign-darwin.sh) and the Mac app (apple/scripts/release.sh)
# both go through here.
#
# Usage: packaging/notarize.sh [--check] <zip or dmg>
#
#   --check   only that the credentials are set, before signing anything
#
# Environment (never printed):
#   KOECODE_NOTARY_KEY_ID     App Store Connect API key ID
#   KOECODE_NOTARY_ISSUER_ID  App Store Connect API issuer ID
#   KOECODE_NOTARY_KEY        the API key's .p8 content (PEM), or
#   KOECODE_NOTARY_KEY_FILE   the path of the .p8 file
#   KOECODE_NOTARY_PROFILE    by hand, instead of the three above: the name of
#                             a notarytool keychain profile of the team
#                             (`xcrun notarytool store-credentials`)
#   KOECODE_NOTARY_TIMEOUT    how long to wait for Apple (default 1h)
set -euo pipefail

die() {
	printf 'notarize.sh: %s\n' "$*" >&2
	exit 1
}

if [[ -z "${KOECODE_NOTARY_PROFILE:-}" ]]; then
	for v in KOECODE_NOTARY_KEY_ID KOECODE_NOTARY_ISSUER_ID; do
		[[ -n "${!v:-}" ]] || die "$v is not set (see docs/release.md)"
	done
	[[ -n "${KOECODE_NOTARY_KEY:-}${KOECODE_NOTARY_KEY_FILE:-}" ]] ||
		die "KOECODE_NOTARY_KEY (or KOECODE_NOTARY_KEY_FILE) is not set (see docs/release.md)"
fi
[[ "${1:-}" != --check ]] || exit 0
file="${1:?usage: notarize.sh [--check] <zip or dmg>}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
if [[ -n "${KOECODE_NOTARY_PROFILE:-}" ]]; then
	# The credentials stay in the login keychain; notarytool reads them there.
	auth=(--keychain-profile "$KOECODE_NOTARY_PROFILE")
	printf '    notarytool keychain profile %s\n' "$KOECODE_NOTARY_PROFILE"
else
	keyfile="${KOECODE_NOTARY_KEY_FILE:-}"
	if [[ -z "$keyfile" ]]; then
		keyfile="$work/AuthKey.p8"
		(
			umask 077
			printf '%s\n' "$KOECODE_NOTARY_KEY" >"$keyfile"
		)
	fi
	[[ -r "$keyfile" ]] || die "KOECODE_NOTARY_KEY_FILE: cannot read the .p8 file"
	auth=(--key "$keyfile" --key-id "$KOECODE_NOTARY_KEY_ID" --issuer "$KOECODE_NOTARY_ISSUER_ID")
fi

printf '==> notarytool submit --wait (timeout %s)\n' "${KOECODE_NOTARY_TIMEOUT:-1h}"
status=0
xcrun notarytool submit "$file" "${auth[@]}" --wait --timeout "${KOECODE_NOTARY_TIMEOUT:-1h}" \
	--output-format json >"$work/submit.json" || status=$?
id="$(plutil -extract id raw -o - "$work/submit.json" 2>/dev/null || true)"
result="$(plutil -extract status raw -o - "$work/submit.json" 2>/dev/null || true)"
printf '    submission %s: %s\n' "${id:-unknown}" "${result:-no result}"
if [[ "$status" != 0 || "$result" != Accepted ]]; then
	if [[ -n "$id" ]]; then
		printf 'notarize.sh: notarization log:\n' >&2
		xcrun notarytool log "$id" "${auth[@]}" >&2 || true
	else
		cat "$work/submit.json" >&2 || true
	fi
	die "notarization of $file was not Accepted (${result:-notarytool exit $status}): nothing is published"
fi
printf '==> notarized: Accepted\n'
