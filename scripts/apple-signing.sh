#!/bin/bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Leaves a job of GitHub able to sign for Apple, with a keychain of its own (.github/actions/apple-signing).
#
#   scripts/apple-signing.sh setup <certificate>   'Developer ID Application' or 'Apple Distribution'
#   scripts/apple-signing.sh cleanup               deletes what setup left, whatever happened
#
# Environment (never printed): KOECODE_SIGN_P12, the certificate with its private key in base64, and
# KOECODE_SIGN_P12_PASSWORD. KOECODE_TEAM_ID is the team it must be of. An app also needs KOECODE_PROFILES, a base64
# tar.gz of its provisioning profiles: apple/scripts/publisher-config.py puts them in place.
#
# Later steps get KOECODE_SIGN_KEYCHAIN, KOECODE_SIGN_IDENTITY and, for an app, KOE_EXPORT_OPTIONS.
set -euo pipefail
fail() {
    echo "::error::apple-signing.sh: $*" >&2
    exit 1
}
: "${RUNNER_TEMP:?}" "${GITHUB_ENV:?}"
root=$(cd "$(dirname "$0")/.." && pwd)
keychain="$RUNNER_TEMP/koecode-release.keychain-db"
p12="$RUNNER_TEMP/koecode-release.p12"
profiles="$RUNNER_TEMP/koecode-profiles"

if [[ ${1:-} == cleanup ]]; then
    rm -rf "$p12" "$profiles"
    [[ ! -f $keychain ]] || security delete-keychain "$keychain"
    exit
fi
[[ ${1:-} == setup && -n ${2:-} ]] || fail "usage: apple-signing.sh setup <certificate> | cleanup"
certificate=$2
for name in KOECODE_SIGN_P12 KOECODE_SIGN_P12_PASSWORD KOECODE_TEAM_ID; do
    [[ -n ${!name:-} ]] || fail "$name is not set (see engine/docs/release.md)"
done

password=$(openssl rand -base64 24)
echo "::add-mask::$password"
security create-keychain -p "$password" "$keychain"
security set-keychain-settings -lut 21600 "$keychain"
security unlock-keychain -p "$password" "$keychain"
(umask 077 && base64 --decode <<<"$KOECODE_SIGN_P12" >"$p12") || fail "the certificate is not a base64 .p12"
# -x: the key signs from the keychain and cannot be taken out of it.
security import "$p12" -k "$keychain" -f pkcs12 -P "$KOECODE_SIGN_P12_PASSWORD" -x -T /usr/bin/codesign \
    >/dev/null ||
    fail "cannot import the certificate (wrong password?)"
rm -f "$p12"
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$password" "$keychain" >/dev/null
# codesign and Xcode look in the search list: put the keychain first.
existing=()
while IFS= read -r line; do
    line=${line#"${line%%[![:space:]]*}"}
    line=${line//\"/}
    [[ -z $line ]] || existing+=("$line")
done < <(security list-keychains -d user)
security list-keychains -d user -s "$keychain" ${existing[@]+"${existing[@]}"}
identity=$(security find-identity -v -p codesigning "$keychain" |
    awk -v kind="\"$certificate: " -v team="($KOECODE_TEAM_ID)" 'index($0, kind) && index($0, team) { print $2; exit }')
[[ -n $identity ]] || fail "the certificate is not a valid «$certificate» of team $KOECODE_TEAM_ID"
{
    echo "KOECODE_SIGN_KEYCHAIN=$keychain"
    echo "KOECODE_SIGN_IDENTITY=$identity"
} >>"$GITHUB_ENV"
echo "signing identity: $identity ($certificate, team $KOECODE_TEAM_ID)"

if [[ -n ${KOECODE_PROFILES:-} ]]; then
    mkdir "$profiles"
    base64 --decode <<<"$KOECODE_PROFILES" | tar -xzf - -C "$profiles" || fail "the profiles are not a base64 tar.gz"
    python3 "$root/apple/scripts/publisher-config.py" "$certificate" "$profiles" "$RUNNER_TEMP/export-options.plist"
    echo "KOE_EXPORT_OPTIONS=$RUNNER_TEMP/export-options.plist" >>"$GITHUB_ENV"
fi
