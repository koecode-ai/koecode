#!/bin/bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
#
# upload-ios.sh <ipa>: sends a signed build, with its watch app, to App Store Connect. It is not a release: the build waits
# there until somebody gives it to testers or sends it for review.
#
# Environment (never printed): KOECODE_NOTARY_KEY_ID, KOECODE_NOTARY_ISSUER_ID and KOECODE_NOTARY_KEY, the App Store Connect
# API key that also notarizes. Both need the same role, Developer.
set -euo pipefail
ipa=$1
# Before the trap: with one, macOS's bash ends such an error as a success.
: "${KOECODE_NOTARY_KEY:?}" "${KOECODE_NOTARY_KEY_ID:?}" "${KOECODE_NOTARY_ISSUER_ID:?}"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
(umask 077 && printf '%s\n' "$KOECODE_NOTARY_KEY" >"$work/AuthKey.p8")
xcrun altool --upload-package "$ipa" --api-key "$KOECODE_NOTARY_KEY_ID" --api-issuer "$KOECODE_NOTARY_ISSUER_ID" \
    --p8-file-path "$work/AuthKey.p8"
