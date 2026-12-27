#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Stage a release by default. Only --publish allows network writes.
# Production takes the complete signed output of the release workers.
# See docs/release.md and packaging/manifest.md.
# Usage: packaging/publish.sh [options] <tag>
#
#   --key FILE           signing key (Ed25519, PKCS#8 PEM); default: the PEM
#                        in $KOECODE_RELEASE_KEY
#   --bucket NAME        default $KOECODE_RELEASE_BUCKET
#   --distribution ID    CloudFront distribution; default
#                        $KOECODE_RELEASE_DISTRIBUTION
#   --region REGION      default $AWS_REGION (us-east-1 with --endpoint-url)
#   --publish            upload after verification
#   --dry-run            build, sign and stage locally, print every upload and
#                        the invalidation, and make no call to S3 or CloudFront
#                        (the bucket's state is unknown)
#   --endpoint-url URL   use this S3 endpoint (a simulated bucket); the
#                        CloudFront invalidation is only listed
#   --no-notarize        sign darwin ad hoc and skip notarization: NOT
#                        publishable, refused without --dry-run/--endpoint-url
#   --test-key           test binaries that trust the signing key's public
#                        half (-tags koecode_testkey): NOT publishable,
#                        refused without --dry-run/--endpoint-url
#   --from-dist DIR      publish the binaries already built (and darwin
#                        already signed and notarized) in DIR, as the release
#                        workflow does. With --dry-run it signs and checks
#                        them without publishing; with --test-key too, missing
#                        ones are skipped
#   --site DIR           stage into DIR (new or empty) instead of a temporary
#                        folder; it is kept
#
# A published binary is never rewritten. Run again after a publication cut in
# the middle, it goes on only if every binary already in the bucket has the
# same bytes, and uploads the others.
#
# AWS credentials come from the aws CLI (AWS_PROFILE). Nothing secret is
# printed.
set -euo pipefail

prog=publish.sh
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

die() {
	printf '%s: %s\n' "$prog" "$*" >&2
	exit 1
}
say() { printf '%s\n' "$*"; }

key_file=""
bucket="${KOECODE_RELEASE_BUCKET:-}"
distribution="${KOECODE_RELEASE_DISTRIBUTION:-}"
region="${AWS_REGION:-}"
dry_run=1
mode_set=0
endpoint=""
no_notarize=0
test_key=0
from_dist=""
site=""
tag=""

# value <option> <next argument>: the option's value, which must exist.
value() {
	[[ $# -ge 2 && -n "$2" ]] || die "$1 needs a value"
	printf '%s' "$2"
}
while [[ $# -gt 0 ]]; do
	case "$1" in
	--key)
		key_file="$(value "$@")"
		shift
		;;
	--bucket)
		bucket="$(value "$@")"
		shift
		;;
	--distribution)
		distribution="$(value "$@")"
		shift
		;;
	--region)
		region="$(value "$@")"
		shift
		;;
	--endpoint-url)
		endpoint="$(value "$@")"
		shift
		;;
	--from-dist)
		from_dist="$(value "$@")"
		shift
		;;
	--site)
		site="$(value "$@")"
		shift
		;;
	--dry-run | --publish)
		[[ "$mode_set" == 0 ]] || die "choose one publication mode"
		mode_set=1
		[[ "$1" != --publish ]] || dry_run=0
		;;
	--no-notarize) no_notarize=1 ;;
	--test-key) test_key=1 ;;
	-h | --help)
		sed -n '2,/^set -euo/p' "$0" | sed -e '$d' -e 's/^# \{0,1\}//'
		exit 0
		;;
	-*) die "unknown option $1 (see --help)" ;;
	*)
		[[ -z "$tag" ]] || die "one tag only (got $tag and $1)"
		tag="$1"
		;;
	esac
	shift
done
[[ -n "$tag" ]] || die "no tag given (usage: $prog [options] vX.Y.Z; see --help)"

if [[ "$dry_run" == 1 ]]; then
	no_notarize=1
	[[ "$test_key" == 1 && -n "$key_file" || -n "$from_dist" ]] || die "use scripts/release rehearse engine for a disposable signing key"
elif [[ -z "$endpoint" ]]; then
	[[ -n "$from_dist" ]] || die "publication requires signed --from-dist binaries"
fi
# A test publication never reaches the real bucket.
if [[ "$dry_run" == 0 && -z "$endpoint" ]]; then
	[[ "$no_notarize" == 0 ]] || die "--no-notarize gives a binary that is not publishable: use it with --dry-run or --endpoint-url only"
	[[ "$test_key" == 0 ]] || die "--test-key gives binaries that are not publishable: use it with --dry-run or --endpoint-url only"
fi

work="$(mktemp -d "${TMPDIR:-/tmp}/koecode-publish.XXXXXX")"
cleanup() { rm -rf "$work"; }
trap cleanup EXIT

# --- 1. checks, before building or uploading anything ----------------------

say "==> releasetool"
go build -o "$work/releasetool" ./tools/releasetool
rt="$work/releasetool"

"$rt" tag "$tag" || exit 1

key_args=()
if [[ -n "$key_file" ]]; then
	[[ -r "$key_file" ]] || die "--key $key_file: cannot read the file"
	key_args=(-key "$key_file")
else
	[[ -n "${KOECODE_RELEASE_KEY:-}" ]] || die "KOECODE_RELEASE_KEY is not set and no --key file was given (see docs/release.md)"
fi
# pubkey names the file or the variable on error, never its content.
signing_pub="$("$rt" pubkey ${key_args[@]+"${key_args[@]}"})" || exit 1

verify_args=()
if [[ "$test_key" == 1 ]]; then
	verify_args=(-pub "$signing_pub")
	say "    test build: the binaries trust the signing key (koecode_testkey)"
else
	# The key lines of release.pub: the current key and the next one. A
	# release is signed with either (the next one only to rotate, §11).
	release_pubs="$(awk '!/^[ \t]*(#|$)/ { gsub(/[ \t\r]/, ""); print }' packaging/keys/release.pub | tr '\n' ' ')"
	release_pubs="${release_pubs% }"
	[[ "$release_pubs" != UNSET ]] ||
		die "packaging/keys/release.pub is UNSET: generate the two production key pairs first (docs/release.md), or use --test-key with --dry-run/--endpoint-url"
	[[ " $release_pubs " == *" $signing_pub "* ]] ||
		die "the signing key is neither key of packaging/keys/release.pub embedded in the binaries"
	verify_args=(-pub-file packaging/keys/release.pub)
fi

packaging/gen-installers.sh --check || die "packaging/install*.sh are out of date: run packaging/gen-installers.sh and commit them"

if [[ "$dry_run" == 1 ]]; then
	bucket="${bucket:-<bucket>}"
	distribution="${distribution:-<distribution>}"
else
	command -v aws >/dev/null 2>&1 || die "the aws CLI is not installed"
	[[ -n "$bucket" ]] || die "KOECODE_RELEASE_BUCKET is not set and no --bucket was given (see docs/release.md)"
	if [[ -n "$endpoint" ]]; then
		region="${region:-us-east-1}"
	else
		[[ -n "$region" ]] || die "AWS_REGION is not set and no --region was given (see docs/release.md)"
		[[ -n "$distribution" ]] || die "KOECODE_RELEASE_DISTRIBUTION is not set and no --distribution was given (see docs/release.md)"
	fi
fi

export AWS_PAGER=""
aws_args=(--region "${region:-us-east-1}")
if [[ -n "$endpoint" ]]; then
	aws_args+=(--endpoint-url "$endpoint")
fi

# keys <prefix>: the bucket's keys under prefix, one per line.
keys() {
	local out
	out="$(aws s3api list-objects-v2 "${aws_args[@]}" --bucket "$bucket" --prefix "$1" \
		--query 'Contents[].Key' --output text)" || return 1
	printf '%s\n' "$out" | tr '\t' '\n' | grep -v -x -e None -e '' || true
}

current=""
existing=""
if [[ "$dry_run" == 1 ]]; then
	say "==> dry run: no call to S3 or CloudFront; the bucket's state is unknown"
else
	say "==> bucket s3://$bucket${endpoint:+ at $endpoint}"
	# By hand, the aws CLI's profile says which account is written to.
	[[ -z "${AWS_PROFILE:-}" ]] || say "    using named AWS profile"
	existing="$(keys "releases/$tag/")" || die "cannot list s3://$bucket (credentials, region or bucket name?)"
	[[ -z "$existing" ]] || say "    $tag is already there, whole or in part: its binaries must be these"
	current="$work/current"
	mkdir -p "$current"
	found="$(keys stable.json)" || die "cannot list s3://$bucket/stable.json"
	if printf '%s\n' "$found" | grep -q -x -F stable.json; then
		aws s3 cp "${aws_args[@]}" --only-show-errors "s3://$bucket/stable.json" "$current/stable.json"
		say "    current stable.json: $(awk -F'"' '/"version"/ { print $4; exit }' "$current/stable.json")"
	else
		say "    current stable.json: none"
	fi
fi

# --- 2. build and sign -------------------------------------------------------

if [[ -n "$from_dist" ]]; then
	[[ -d "$from_dist" ]] || die "--from-dist $from_dist is not a folder"
	dist="$(cd "$from_dist" && pwd)"
	say "==> binaries from $dist (built and signed by the workflow)"
	if [[ -f "$dist/koecode-darwin-universal" && "$(uname -s)" == Darwin ]]; then
		codesign --verify --strict "$dist/koecode-darwin-universal" ||
			die "$dist/koecode-darwin-universal is not validly signed"
	fi
else
	dist="$work/dist"
	targets=(linux windows)
	if [[ "$(uname -s)" == Darwin ]]; then
		targets+=(darwin)
	elif [[ "$dry_run" == 0 ]]; then
		die "the darwin binary builds and signs on macOS only: publish from a Mac, or build elsewhere and use --from-dist"
	fi
	build_env=(KOE_VERSION="$tag" KOE_DIST_DIR="$dist")
	if [[ "$test_key" == 1 ]]; then
		build_env+=(KOE_BUILD_TAGS=koecode_testkey
			KOE_EXTRA_LDFLAGS="-X koecode.ai/engine/internal/updater.testKey=$signing_pub")
	fi
	say "==> build ${targets[*]} ($tag)"
	env "${build_env[@]}" scripts/build.sh "${targets[@]}"
	if [[ -f "$dist/koecode-darwin-universal" ]]; then
		if [[ "$no_notarize" == 1 ]]; then
			packaging/sign-darwin.sh --adhoc "$dist/koecode-darwin-universal"
		else
			packaging/sign-darwin.sh "$dist/koecode-darwin-universal"
		fi
	fi
fi

# The binary this machine can run must say the tag.
native=""
case "$(uname -s)/$(uname -m)" in
Darwin/*) native=koecode-darwin-universal ;;
Linux/x86_64) native=koecode-linux-amd64 ;;
Linux/aarch64 | Linux/arm64) native=koecode-linux-arm64 ;;
esac
if [[ -n "$native" && -x "$dist/$native" ]]; then
	got="$("$dist/$native" version | sed -n 1p)"
	[[ "$got" == "koecode $tag "* ]] || die "$native says '$got', want koecode $tag"
	say "    $native version: $got"
fi

# No binary to publish was built with koecode_testapp, which takes any
# process signed ad hoc as the Mac app's test host for the Mac app.
bins=()
for b in "$dist"/koecode-*; do
	[[ -f "$b" ]] && bins+=("$b")
done
if [[ ${#bins[@]} -gt 0 ]]; then
	scripts/testapp-check.sh --absent "${bins[@]}" || die "a binary was built with koecode_testapp: nothing uploaded"
	say "    no binary takes the Mac app's test host for the app"
	# Nor with any other test tag (koecode_test*, in every architecture),
	# but the koecode_testkey of a --test-key build, which never reaches the
	# real bucket.
	tag_args=()
	[[ "$test_key" == 0 ]] || tag_args=(-allow koecode_testkey)
	"$rt" buildtags ${tag_args[@]+"${tag_args[@]}"} "${bins[@]}" >/dev/null ||
		die "a binary was built with a test tag: nothing uploaded"
	say "    no binary was built with a test tag${tag_args[*]:+ (but koecode_testkey)}"
fi

# --- 3. stage, sign and verify the manifest --------------------------------

if [[ -z "$site" ]]; then
	if [[ "$dry_run" == 1 ]]; then
		site="$(mktemp -d "${TMPDIR:-/tmp}/koecode-site.XXXXXX")"
	else
		site="$work/site"
	fi
fi
stage_args=(-dist "$dist" -site "$site" -version "$tag")
[[ -z "$current" ]] || stage_args+=(-current "$current")
if [[ "$dry_run" == 1 && "$test_key" == 1 ]]; then
	stage_args+=(-partial)
fi
installers=(install.sh install.ps1)
say "==> stage into $site"
out="$("$rt" stage ${key_args[@]+"${key_args[@]}"} "${stage_args[@]}")" || die "staging failed: nothing uploaded"
printf '%s\n' "$out" | sed 's/^/    /'
if [[ "$dry_run" == 1 && ! -f "$site/releases/$tag/koecode-darwin-universal" ]]; then
	say "    dry run without the darwin binary (no macOS here): it would come from the macOS job"
fi
say "==> verify with the key the binaries embed"
out="$("$rt" verify -site "$site" "${verify_args[@]}" -version "$tag" -binaries)" ||
	die "the staged release does not verify: nothing uploaded"
printf '%s\n' "$out" | sed 's/^/    /'
cp "${installers[@]/#/packaging/}" "$site/"

# What an earlier publication of this version left, cut in the middle or not.
# Installed engines may have it already: it stays, and must be the same.
while IFS= read -r key; do
	[[ -n "$key" ]] || continue
	aws s3 cp "${aws_args[@]}" --only-show-errors "s3://$bucket/$key" "$work/published" ||
		die "cannot read s3://$bucket/$key: nothing uploaded"
	cmp -s "$work/published" "$site/$key" ||
		die "s3://$bucket/$key is already published and is not the binary of this build: nothing uploaded. Publish the same build, or a new version (docs/release.md)"
	say "    $key: already published, the same bytes"
done <<<"$existing"

# --- 4. upload and invalidate -----------------------------------------------

# upload <site-relative path> <content type> <cache control>
upload() {
	say "upload     $1  ($2; $3)"
	[[ "$dry_run" == 1 ]] && return 0
	aws s3 cp "${aws_args[@]}" --only-show-errors \
		--content-type "$2" --cache-control "$3" \
		"$site/$1" "s3://$bucket/$1"
}

say "==> upload to s3://$bucket${endpoint:+ at $endpoint}"
binary_cache="public, max-age=31536000, immutable"
short_cache="public, max-age=300"
for f in "$site/releases/$tag"/*; do
	! grep -q -x -F "releases/$tag/$(basename "$f")" <<<"$existing" || continue
	upload "releases/$tag/$(basename "$f")" application/octet-stream "$binary_cache"
done
upload stable.json "application/json" "$short_cache"
upload stable.json.sig "text/plain; charset=utf-8" "$short_cache"
paths=(/stable.json /stable.json.sig)
for f in "${installers[@]}"; do
	upload "$f" "text/plain; charset=utf-8" "$short_cache"
	paths+=("/$f")
done

if [[ "$dry_run" == 1 || -n "$endpoint" || -z "$distribution" ]]; then
	say "invalidate ${distribution:-<distribution>} ${paths[*]}  (listed only, not requested)"
else
	id="$(aws cloudfront create-invalidation --distribution-id "$distribution" \
		--paths "${paths[@]}" --query 'Invalidation.Id' --output text)"
	say "invalidate $distribution ${paths[*]}  (requested: $id)"
fi

if [[ "$no_notarize" == 1 && -z "$from_dist" && -f "$dist/koecode-darwin-universal" ]]; then
	printf '%s: WARNING: darwin signed ad hoc and not notarized: NOT publishable\n' "$prog" >&2
fi
if [[ "$test_key" == 1 ]]; then
	printf '%s: WARNING: test binaries that trust a test key: NOT publishable\n' "$prog" >&2
fi
if [[ "$dry_run" == 1 ]]; then
	say "==> dry run done: staged in $site; nothing uploaded"
else
	say "==> published $tag"
fi
