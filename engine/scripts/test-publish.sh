#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# The publication test: packaging/publish.sh run on this Mac against a
# simulated S3 bucket with a test Ed25519 key, and what it publishes checked
# with its clients (install.sh, and koecode update with internal/release).
#
# Usage: scripts/test-publish.sh
#
#   1. starts a simulated S3 (motoserver/moto in Docker) with an empty
#      bucket, and makes a test key with `releasetool keygen` in a temporary
#      folder outside the repository (removed at the end);
#   2. publishes v0.4.0 with `publish.sh --endpoint-url --no-notarize
#      --test-key` and checks the bucket's keys, their cache and content
#      type, and `koecode version` of each linux binary in a container of its
#      architecture;
#   3. mirrors the bucket into a folder served over HTTP (`releasetool dev serve`
#      in a Debian container, the image of scripts/test-installer.sh) and
#      checks that internal/release (`releasetool verify`), `koecode update`
#      of a v0.3.0 test build and install.sh with the test key accept it,
#      and refuse it when one byte of stable.json or of a binary is changed
#      in the bucket;
#   4. checks the ad hoc signed darwin binary: codesign --verify --strict,
#      the runtime flag and lipo -archs "x86_64 arm64";
#   5. publishes v0.5.1 and checks that stable.json moves, the upload order in the
#      script's output and in the bucket's request log, and the
#      invalidation; that the older v0.5.0 is then refused; and that v0.5.1 again uploads no binary, and is refused
#      when a published one is not the same;
#   6. runs `publish.sh --dry-run` with an `aws` in the PATH that only
#      records its calls, and checks that nothing reached the bucket;
#   7. looks for the test private key in every output and in the bucket.
#
# Needs macOS (the darwin binary is built and signed here), Docker, the aws
# CLI, jq and curl. No real AWS, CloudFront or Apple service is touched: the
# AWS credentials are fake ones for the simulated bucket, and the user's AWS
# configuration is not read.
#
# Environment:
#   KOECODE_BUILD_DIR          work folder parent (default: $TMPDIR); the
#                              binaries, mirrors and logs go to
#                              <it>/test-publish, kept for inspection.
#   KOE_PUBLISH_TEST_KEEP=1    leave the containers running at the end.
#
# It exits with 1 when any check fails, and lists the failed checks.
set -uo pipefail
# KOE_BUILD_DIR is the build folder's old name, still read for the plans launched before the rename.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root" || exit 1
# shellcheck source=SCRIPTDIR/lib/check.sh
. scripts/lib/check.sh
# shellcheck source=SCRIPTDIR/lib/docker-koe.sh
. scripts/lib/docker-koe.sh

[[ "$(uname -s)" == Darwin ]] || die "run it on macOS: the darwin binary is built and signed here"
for c in docker aws jq curl go codesign lipo perl; do
	command -v "$c" >/dev/null 2>&1 || die "$c is not installed"
done
[[ $# -eq 0 ]] || die "no arguments (see the header)"

work_parent="${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}}"
mkdir -p "$work_parent/test-publish" || die "cannot create $work_parent/test-publish"
work="$(cd "$work_parent/test-publish" && pwd)"
# Everything of a previous run goes; the folder is ours.
rm -rf "${work:?}"/*
logs="$work/logs"
mkdir -p "$logs" "$work/bin" "$work/test/bin" "$work/test/mirror" "$work/snap"

exec > >(tee "$logs/console.log") 2>&1

bucket=koecode-test-publish
s3=koecode-test-publish-s3
ctr=koecode-test-publish-linux
image=koecode-test-installer
srv_in=http://127.0.0.1:18099 # the HTTP server, seen from the container
srv=''                        # the same, seen from this Mac

key_dir=''

# succeeded_with <exit code> <output> <text>: exit 0 and the text is in it.
succeeded_with() { [[ "$1" == 0 && "$2" == *"$3"* ]]; }
# failed_with <exit code> <output> <text>: a failure that says the text.
failed_with() { [[ "$1" != 0 && "$2" == *"$3"* ]]; }
# refused <output> <text>: the output of «cmd; echo "[exit $?]"; …» shows
# that cmd failed, and has the text.
refused() { [[ "$1" != *"[exit 0]"* && "$1" == *"$2"* ]]; }
# empty_file <file>: missing or empty.
empty_file() { [[ ! -s "$1" ]]; }
# same_files <dir a> <dir b> <file...>: the same bytes in both.
same_files() {
	local a="$1" b="$2" f
	shift 2
	for f in "$@"; do cmp -s "$a/$f" "$b/$f" || return 1; done
}
# hardened <file>: codesign shows the runtime flag and lipo both archs.
hardened() {
	local info
	info="$(codesign -dv "$1" 2>&1)"
	grep -q -E '^CodeDirectory .*flags=0x[0-9a-f]+\([^)]*runtime' <<<"$info" &&
		[[ "$(lipo -archs "$1")" == "x86_64 arm64" ]]
}

on_exit() {
	docker logs "$s3" >"$logs/s3-server.log" 2>&1
	if [[ "${KOE_PUBLISH_TEST_KEEP:-}" != 1 ]]; then
		docker rm -f "$s3" "$ctr" >/dev/null 2>&1
	fi
	[[ -n "$key_dir" ]] && rm -rf "$key_dir"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# The simulated bucket's fake credentials; the user's AWS configuration and
# release variables are not used.
touch "$work/aws-config"
export AWS_ACCESS_KEY_ID=test-publish AWS_SECRET_ACCESS_KEY=test-publish
export AWS_REGION=us-east-1 AWS_DEFAULT_REGION=us-east-1 AWS_PAGER=''
export AWS_CONFIG_FILE="$work/aws-config" AWS_SHARED_CREDENTIALS_FILE="$work/aws-config"
export AWS_EC2_METADATA_DISABLED=true
unset AWS_PROFILE AWS_SESSION_TOKEN KOECODE_RELEASE_KEY KOECODE_RELEASE_BUCKET \
	KOECODE_RELEASE_DISTRIBUTION KOECODE_SIGN_IDENTITY KOECODE_NOTARY_KEY \
	KOECODE_NOTARY_KEY_FILE KOECODE_NOTARY_KEY_ID KOECODE_NOTARY_ISSUER_ID

docker_arch

# ---------------------------------------------------------------------------
# Tools, key, bucket and HTTP server.

section "tools and the test key"
go build -o "$work/bin/releasetool" ./tools/releasetool || die "cannot build tools/releasetool"
rt="$work/bin/releasetool"
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$work/test/bin/releasetool" ./tools/releasetool ||
	die "cannot build tools/releasetool for linux/$arch"
key_dir="$(mktemp -d "${TMPDIR:-/tmp}/koecode-publish-key.XXXXXX")" || die "no temporary folder"
"$rt" keygen -out "$key_dir" >"$logs/keygen.log" 2>&1 || die "releasetool keygen failed: $(cat "$logs/keygen.log")"
key="$key_dir/release.key"
pub="$("$rt" pubkey -key "$key")" || die "releasetool pubkey failed"
echo "test key in $key_dir (outside the repository, removed at the end); public $pub"
# What must never be printed: the PEM body, and the 32-byte seed
# in base64 and in hex.
secret_pem="$(grep -v '^-----' "$key" | tr -d '\n')"
secret_seed_b64="$(printf '%s' "$secret_pem" | base64 -d | tail -c 32 | base64)"
secret_seed_hex="$(printf '%s' "$secret_pem" | base64 -d | tail -c 32 | xxd -p -c 64)"
[[ ${#secret_pem} -gt 40 && ${#secret_seed_hex} -eq 64 ]] || die "cannot read the test key back"

section "simulated S3 (motoserver/moto) and bucket s3://$bucket"
docker rm -f "$s3" "$ctr" >/dev/null 2>&1
docker run -d --name "$s3" -p 127.0.0.1::5000 motoserver/moto:latest >"$logs/docker-s3.log" 2>&1 ||
	die "cannot start motoserver/moto: $(cat "$logs/docker-s3.log")"
s3_port="$(docker port "$s3" 5000 | sed -n 1p | sed 's/.*://')"
endpoint="http://127.0.0.1:$s3_port"
for _ in $(seq 1 60); do
	curl -s -o /dev/null "$endpoint/" && break
	sleep 0.5
done
aws_s3=(--endpoint-url "$endpoint" --region us-east-1)
aws "${aws_s3[@]}" s3 mb "s3://$bucket" >"$logs/mb.log" 2>&1 || die "cannot create the bucket: $(cat "$logs/mb.log")"
echo "bucket s3://$bucket at $endpoint"

# s3_state: whether the simulated S3's container is still running.
s3_state() { docker inspect -f '{{.State.Status}}, exit {{.State.ExitCode}}, OOM killed {{.State.OOMKilled}}' "$s3" 2>&1; }
# s3_requests: the simulated bucket's request log, one request per line.
s3_requests() { docker logs "$s3" 2>&1 | grep 'HTTP/1.1"'; }
s3_count() { s3_requests | wc -l | tr -d ' '; }
# s3_writes_after <n>: the keys written (PUT, POST) after the n-th request,
# in order, repeated ones (multipart parts) once.
s3_writes_after() {
	s3_requests | sed -n "$(($1 + 1)),\$p" | grep -oE '(PUT|POST) /[^ ?]+' |
		sed -E "s#^(PUT|POST) /$bucket/?##" | grep -v '^$' | uniq
}
# bucket_keys: every key of the bucket, sorted.
bucket_keys() {
	aws "${aws_s3[@]}" s3api list-objects-v2 --bucket "$bucket" --query 'Contents[].Key' --output text |
		tr '\t' '\n' | grep -v -x -e None -e '' | sort
}
# bucket_get <key> <file> / bucket_put <file> <key> <content type>
bucket_get() { aws "${aws_s3[@]}" s3 cp --only-show-errors "s3://$bucket/$1" "$2"; }
bucket_put() {
	aws "${aws_s3[@]}" s3 cp --only-show-errors --content-type "$3" \
		--cache-control 'public, max-age=300' "$1" "s3://$bucket/$2"
}
# mirror: the bucket, exactly, in the folder the HTTP server serves.
mirror() {
	rm -rf "$work/test/mirror"
	mkdir -p "$work/test/mirror"
	aws "${aws_s3[@]}" s3 sync --only-show-errors "s3://$bucket" "$work/test/mirror" ||
		die "cannot mirror the bucket (simulated S3: $(s3_state))"
}

section "the Linux machine ($image, linux/$arch) serving the bucket's mirror over HTTP"
if ! docker image inspect "$image" >/dev/null 2>&1; then
	docker build --platform "linux/$arch" -t "$image" scripts/test-installer >"$logs/docker-build.log" 2>&1 ||
		die "cannot build $image: see $logs/docker-build.log"
fi
docker run -d --name "$ctr" --platform "linux/$arch" -p 127.0.0.1::18099 \
	-v "$work/test:/test" "$image" sleep infinity >>"$logs/docker-s3.log" 2>&1 ||
	die "cannot start $ctr"
docker exec -d "$ctr" sh -c '/test/bin/releasetool dev serve -dir /test/mirror -addr 0.0.0.0:18099 >/test/serve.log 2>&1'
srv="http://127.0.0.1:$(docker port "$ctr" 18099 | sed -n 1p | sed 's/.*://')"
for _ in $(seq 1 40); do
	curl -s -o /dev/null "$srv/" && break
	sleep 0.25
done
echo "served on $srv (in the container: $srv_in)"

# as_koe <log name> <shell command>: runs it as the container's user koe;
# OUT is its output, RC its exit code.
as_koe() {
	local name="$1"
	shift
	container_exec "$logs/$name.log" '' "$*" -u koe -e HOME=/home/koe -e LANG=C.UTF-8 -e LC_ALL=C.UTF-8 "$ctr" sh -c "$*"
}

# ---------------------------------------------------------------------------
# Publishing.

# publish <log name> <publish.sh arguments...>: runs it against the
# simulated bucket; OUT is its output, RC its exit code, PUB_FROM the
# bucket's request count before it.
PUB_FROM=0
publish() {
	local name="$1"
	shift
	PUB_FROM="$(s3_count)"
	OUT="$(packaging/publish.sh "$@" 2>&1)"
	RC=$?
	printf '$ packaging/publish.sh %s\n%s\n[exit %s]\n' "$*" "$OUT" "$RC" >"$logs/$name.log"
}
publish_test() {
	local tag="$1"
	shift
	publish "publish-$tag" --publish --endpoint-url "$endpoint" --bucket "$bucket" --key "$key" \
		--no-notarize --test-key "$@" "$tag"
}

# class <key>: 1 a binary, 2 a manifest or its signature, 3 an installer.
classes() {
	awk '{ c = 9 }
		/^releases\//                  { c = 1 }
		/^stable\.json(\.sig)?$/        { c = 2 }
		/^install\.(sh|ps1)$/           { c = 3 }
		{ print c }'
}
# ordered: stdin's keys are binaries, then manifests, then installers, with
# each kind present and nothing else.
ordered() {
	local c
	c="$(classes | uniq | tr '\n' ' ')"
	[[ "$c" == "1 2 3 " ]]
}
# uploads: the keys of publish.sh's `upload` lines in OUT, in order.
uploads() { printf '%s\n' "$OUT" | awk '$1 == "upload" { print $2 }'; }

# check_order <tag>: the upload order and the invalidation of the
# publication in OUT.
check_order() {
	local tag="$1" writes inv up last
	writes="$(s3_writes_after "$PUB_FROM")"
	printf '%s\n' "$writes" >"$logs/writes-$tag.log"
	check "$tag: the bucket received binaries, then manifests, then install*.sh" ordered <<<"$writes"
	check "$tag: publish.sh printed the uploads in that order" ordered <<<"$(uploads)"
	check "$tag: the bucket's writes are publish.sh's uploads" same "$(sort -u <<<"$writes")" "$(uploads | sort -u)"
	inv="$(printf '%s\n' "$OUT" | grep '^invalidate ')"
	up="$(printf '%s\n' "$OUT" | grep -n -E '^(upload|invalidate) ' | tail -1)"
	last="${up#*:}"
	check "$tag: the CloudFront invalidation comes after the last upload" contains "$last" "invalidate "
	check "$tag: the invalidation is listed only (simulated bucket)" contains "$inv" "(listed only, not requested)"
	local p miss=''
	for p in stable.json stable.json.sig install.sh install.ps1; do
		contains "$inv " " /$p " || miss+=" /$p"
	done
	check "$tag: the invalidation covers the manifest and the installers${miss:+ (missing:$miss)}" same "$miss" ''
}

# snap <name>: the bucket's manifest and its signature now, in snap/<name>.
snap() {
	local d="$work/snap/$1" f
	mkdir -p "$d"
	for f in stable.json stable.json.sig; do
		if bucket_keys | grep -q -x -F "$f"; then bucket_get "$f" "$d/$f"; fi
	done
}
# version_of <snap>: the version its manifest announces.
version_of() {
	local f="$work/snap/$1/stable.json"
	if [[ -f "$f" ]]; then jq -r .version "$f"; else echo none; fi
}

# http_site <dir>: the manifest, its signature and every binary it
# names, downloaded over HTTP from the server into dir.
http_site() {
	local d="$1" u
	rm -rf "$d"
	mkdir -p "$d"
	curl -fsS -o "$d/stable.json" "$srv/stable.json" || return 1
	curl -fsS -o "$d/stable.json.sig" "$srv/stable.json.sig" || return 1
	for u in $(jq -r '.platforms[].url' "$d/stable.json" | sort -u); do
		mkdir -p "$d/$(dirname "$u")"
		curl -fsS -o "$d/$u" "$srv/$u" || return 1
	done
}
# verify_http <name> [releasetool verify args]: http_site, then
# internal/release's verification of it with the test key.
verify_http() {
	local name="$1"
	shift
	http_site "$work/http-$name" || {
		echo "cannot download the site over HTTP" >"$logs/verify-$name.log"
		return 1
	}
	"$rt" verify -site "$work/http-$name" -pub "$pub" -binaries "$@" >"$logs/verify-$name.log" 2>&1
}

# ---------------------------------------------------------------------------
# V0.4.0 in an empty bucket.

section "publish v0.4.0 into the empty bucket"
publish_test v0.4.0
check "v0.4.0: publish.sh succeeds" same "$RC" 0
[[ "$RC" == 0 ]] || {
	printf '%s\n' "$OUT" | tail -20
	die "publish.sh failed: see $logs/publish-v0.4.0.log"
}
check "v0.4.0: publish.sh warns that the result is not publishable" contains "$OUT" "NOT publishable"
keys_now="$(bucket_keys)"
printf '%s\n' "$keys_now" >"$logs/keys-v0.4.0.log"
for k in releases/v0.4.0/koecode-linux-amd64 releases/v0.4.0/koecode-linux-arm64 \
	releases/v0.4.0/koecode-darwin-universal stable.json stable.json.sig install.sh install.ps1; do
	check "v0.4.0: the bucket has $k" grep -q -x -F "$k" <<<"$keys_now"
done
check "v0.4.0: nothing else" \
	same "$(grep -v -E '^(releases/v0\.4\.0/koecode-(linux-amd64|linux-arm64|darwin-universal|windows-(amd64|arm64)\.exe)|stable\.json(\.sig)?|install\.(sh|ps1))$' <<<"$keys_now")" ''
meta() { aws "${aws_s3[@]}" s3api head-object --bucket "$bucket" --key "$1" --query '[ContentType,CacheControl]' --output text; }
check "v0.4.0: stable.json is application/json with a short cache" same "$(meta stable.json)" $'application/json\tpublic, max-age=300'
check "v0.4.0: install.sh is text with a short cache" same "$(meta install.sh)" $'text/plain; charset=utf-8\tpublic, max-age=300'
check "v0.4.0: the binaries have a long, immutable cache" \
	same "$(meta releases/v0.4.0/koecode-linux-amd64)" $'application/octet-stream\tpublic, max-age=31536000, immutable'
for f in install.sh install.ps1; do
	bucket_get "$f" "$work/$f"
	check "v0.4.0: $f is packaging/$f as it is" cmp -s "$work/$f" "packaging/$f"
done
check_order v0.4.0
snap s0
check "v0.4.0: stable.json announces v0.4.0" same "$(version_of s0)" v0.4.0

mirror
for a in amd64 arm64; do
	v="$(docker run --rm --pull missing --platform "linux/$a" -v "$work/test/mirror/releases/v0.4.0:/r:ro" \
		debian:stable-slim sh -c "cp /r/koecode-linux-$a /tmp/k && chmod +x /tmp/k && /tmp/k version" 2>&1 |
		grep -m1 '^koecode ')"
	echo "linux/$a: $v" >>"$logs/linux-version.log"
	check "v0.4.0: koecode-linux-$a in a linux/$a container says «${v}»" contains "$v" "koecode v0.4.0 (linux/$a"
done

# ---------------------------------------------------------------------------
# What was published, served over HTTP, is accepted by its clients.

section "v0.4.0 served over HTTP, accepted by internal/release, koecode update and install.sh"
check "internal/release verifies stable.json, its signature and the size and SHA-256 of all five binaries" \
	verify_http v040 -version v0.4.0
cat "$logs/verify-v040.log"
for f in koecode-linux-amd64 koecode-linux-arm64 koecode-darwin-universal koecode-windows-amd64.exe koecode-windows-arm64.exe; do
	check "the verification covered releases/v0.4.0/$f" grep -q "releases/v0.4.0/$f" "$logs/verify-v040.log"
done

# The test build of an older version that trusts the test key: the client
# of `koecode update`.
KOE_VERSION=v0.3.0 KOE_DIST_DIR="$work/test/client" KOE_BUILD_TAGS=koecode_testkey \
	KOE_EXTRA_LDFLAGS="-X koecode.ai/engine/internal/updater.testKey=$pub" \
	scripts/build.sh linux >"$logs/build-client.log" 2>&1 || die "cannot build the v0.3.0 test client: see $logs/build-client.log"

# fresh_client: a v0.3.0 test build in ~/kc of the container, with an empty
# data folder.
fresh_client="rm -rf ~/kc ~/kd && mkdir -p ~/kc && cp /test/client/koecode-linux-$arch ~/kc/koecode && chmod +x ~/kc/koecode"
upd="KOECODE_UPDATE_BASE=$srv_in ~/kc/koecode update --data-dir ~/kd"
# install: install.sh from the server, with the test key, binary only.
install="rm -rf ~/.local/bin && curl -fsSL $srv_in/install.sh | KOECODE_INSTALL_BASE=$srv_in KOECODE_INSTALL_PUBKEY=$pub sh -s -- --no-service"

as_koe update-check-good "$fresh_client && $upd --check"
check "koecode update --check (v0.3.0) accepts stable.json and sees v0.4.0" \
	succeeded_with "$RC" "$OUT" "from v0.3.0 to v0.4.0"
as_koe update-good "$fresh_client && $upd && ~/kc/koecode version"
check "koecode update installs v0.4.0 from the bucket (it now says koecode v0.4.0)" \
	succeeded_with "$RC" "$OUT" "koecode v0.4.0 (linux/"
as_koe install-good "$install && ~/.local/bin/koecode version"
check "install.sh with the test key installs v0.4.0 from the bucket" \
	succeeded_with "$RC" "$OUT" "koecode v0.4.0 (linux/"

# ---------------------------------------------------------------------------
# One byte changed in the bucket is refused.

section "one byte changed in stable.json, then in a binary"
bucket_get stable.json "$work/stable.json.orig"
cp "$work/stable.json.orig" "$work/stable.json.tampered"
# "v0.4.0" → "v0.4.9" in the version: one byte, still a well-formed
# manifest, so only the signature can catch it.
perl -0pi -e 's/"v0\.4\.0"/"v0.4.9"/' "$work/stable.json.tampered"
check "the tampered stable.json differs in exactly one byte" \
	same "$(cmp -l "$work/stable.json.orig" "$work/stable.json.tampered" | wc -l | tr -d ' ')" 1
bucket_put "$work/stable.json.tampered" stable.json application/json
mirror
check "internal/release refuses the tampered stable.json" fails verify_http tampered-manifest
check "… because of its signature" grep -q -i 'signature' "$logs/verify-tampered-manifest.log"
as_koe update-tampered-manifest "$fresh_client && $upd; echo \"[exit \$?]\"; ~/kc/koecode version"
check "koecode update refuses the tampered stable.json and keeps v0.3.0" \
	refused "$OUT" "koecode v0.3.0 (linux/"
as_koe install-tampered-manifest "$install; echo \"[exit \$?]\"; test -e ~/.local/bin/koecode || echo '[no binary]'"
check "install.sh refuses the tampered stable.json and installs nothing" \
	refused "$OUT" "[no binary]"
bucket_put "$work/stable.json.orig" stable.json application/json

bin="releases/v0.4.0/koecode-linux-$arch"
bucket_get "$bin" "$work/binary.orig"
cp "$work/binary.orig" "$work/binary.tampered"
perl -e 'open my $f, "+<", $ARGV[0] or die; my $o = int((-s $f) / 2); seek $f, $o, 0; read $f, my $b, 1; seek $f, $o, 0; print $f chr(ord($b) ^ 1); close $f' "$work/binary.tampered"
check "the tampered $bin differs in exactly one byte" \
	same "$(cmp -l "$work/binary.orig" "$work/binary.tampered" | wc -l | tr -d ' ')" 1
aws "${aws_s3[@]}" s3 cp --only-show-errors --content-type application/octet-stream "$work/binary.tampered" "s3://$bucket/$bin"
mirror
check "internal/release refuses the tampered $bin" fails verify_http tampered-binary
check "… because of its SHA-256" grep -q -i 'sha-\{0,1\}256' "$logs/verify-tampered-binary.log"
as_koe update-tampered-binary "$fresh_client && $upd; echo \"[exit \$?]\"; ~/kc/koecode version"
check "koecode update refuses the tampered binary and keeps v0.3.0" \
	refused "$OUT" "koecode v0.3.0 (linux/"
as_koe install-tampered-binary "$install; echo \"[exit \$?]\"; test -e ~/.local/bin/koecode || echo '[no binary]'"
check "install.sh refuses the tampered binary and installs nothing" \
	refused "$OUT" "[no binary]"
aws "${aws_s3[@]}" s3 cp --only-show-errors --content-type application/octet-stream \
	--cache-control 'public, max-age=31536000, immutable' "$work/binary.orig" "s3://$bucket/$bin"
mirror
check "the bucket is whole again (verified over HTTP)" verify_http v040-restored -version v0.4.0

# ---------------------------------------------------------------------------
# The darwin binary signed ad hoc.

section "koecode-darwin-universal as published"
darwin="$work/koecode-darwin-universal"
cp "$work/test/mirror/releases/v0.4.0/koecode-darwin-universal" "$darwin"
chmod +x "$darwin"
check "codesign --verify --strict passes" codesign --verify --strict "$darwin"
cs="$(codesign -dv "$darwin" 2>&1)"
printf '%s\n' "$cs" >"$logs/codesign.log"
check "codesign -dv shows the runtime flag (hardened runtime) and lipo -archs says x86_64 arm64" hardened "$darwin"
check "it runs here and says koecode v0.4.0" contains "$("$darwin" version 2>&1 | sed -n 1p)" "koecode v0.4.0 (darwin/"

# ---------------------------------------------------------------------------
# A newer version, and then an older one.

section "v0.5.1 moves stable.json, and the older v0.5.0 is refused"
publish_test v0.5.1
check "v0.5.1: publish.sh succeeds" same "$RC" 0
check_order v0.5.1
snap s1
check "v0.5.1: stable.json announces v0.5.1" same "$(version_of s1)" v0.5.1
publish_test v0.5.0
check "v0.5.0: refused" failed_with "$RC" "$OUT" "never goes back"
check "v0.5.0: nothing is written" same "$(s3_writes_after "$PUB_FROM")" ''

mirror
check "the final state verifies over HTTP" verify_http final -version v0.5.1
as_koe update-final "$fresh_client && $upd && ~/kc/koecode version"
check "koecode update (v0.3.0) goes to v0.5.1" \
	succeeded_with "$RC" "$OUT" "koecode v0.5.1 (linux/"

section "a published version again"
publish_test v0.5.1
check "v0.5.1 again: goes on, its binaries are the same" succeeded_with "$RC" "$OUT" "already published, the same bytes"
check "v0.5.1 again: no binary is written" fails contains "$(s3_writes_after "$PUB_FROM")" releases/
snap s2
check "v0.5.1 again: stable.json still announces v0.5.1" same "$(version_of s2)" v0.5.1
mirror
check "v0.5.1 again: the bucket verifies over HTTP" verify_http again
binary=releases/v0.5.1/koecode-linux-amd64
bucket_get "$binary" "$work/published-binary"
printf x >>"$work/published-binary"
bucket_put "$work/published-binary" "$binary" application/octet-stream
publish_test v0.5.1
check "v0.5.1 with another binary published: refused" failed_with "$RC" "$OUT" "is not the binary of this build"
check "v0.5.1 with another binary published: nothing is written" same "$(s3_writes_after "$PUB_FROM")" ''

# ---------------------------------------------------------------------------
# The dry run makes no call to the bucket.

section "publish.sh --dry-run (disposable key)"
mkdir -p "$work/fakebin"
cat >"$work/fakebin/aws" <<EOF
#!/bin/sh
# Stands in for the aws CLI during the dry run: records the call and fails.
echo "aws \$*" >>"$logs/dry-run-aws-calls.log"
exit 3
EOF
chmod +x "$work/fakebin/aws"
before="$(s3_count)"
dry_site="$work/dry-site"
PUB_FROM="$before"
OUT="$(PATH="$work/fakebin:$PATH" \
	packaging/publish.sh --dry-run --no-notarize --test-key --key "$key" --site "$dry_site" v0.7.0 2>&1)"
RC=$?
printf '$ packaging/publish.sh --dry-run --no-notarize --test-key --site %s v0.7.0\n%s\n[exit %s]\n' "$dry_site" "$OUT" "$RC" >"$logs/publish-dry-run.log"
check "dry run: publish.sh succeeds" same "$RC" 0
check "dry run: no aws call" empty_file "$logs/dry-run-aws-calls.log"
check "dry run: the simulated bucket got no request" same "$(s3_count)" "$before"
check "dry run: it lists the uploads in order" ordered <<<"$(uploads)"
for k in releases/v0.7.0/koecode-linux-amd64 releases/v0.7.0/koecode-linux-arm64 \
	releases/v0.7.0/koecode-darwin-universal stable.json stable.json.sig install.sh install.ps1; do
	check "dry run: it lists the upload of $k" grep -q -x -F "$k" <<<"$(uploads)"
done
check "dry run: the invalidation is listed only" contains "$(grep '^invalidate ' <<<"$OUT")" "/stable.json"
check "dry run: the staged site verifies" "$rt" verify -site "$dry_site" -pub "$pub" -version v0.7.0 -binaries
check "dry run: darwin passes codesign --verify --strict" codesign --verify --strict "$dry_site/releases/v0.7.0/koecode-darwin-universal"
check "dry run: darwin has the runtime flag and x86_64 arm64" hardened "$dry_site/releases/v0.7.0/koecode-darwin-universal"

# ---------------------------------------------------------------------------
# The private key appears nowhere.

section "the test private key in the outputs and the bucket"
s3_requests >"$logs/s3-requests.log"
cp "$work/test/serve.log" "$logs/serve.log" 2>/dev/null
leaks=''
for s in "$secret_pem" "$secret_seed_b64" "$secret_seed_hex"; do
	leaks+="$(grep -r -l -F -e "$s" "$logs" "$work/test/mirror" "$dry_site" "$work/snap" 2>/dev/null)"
done
check "the private key (PEM, seed in base64 and hex) is in no log, mirror or staged file" same "$leaks" ''
check "publish.sh printed the public half" grep -q -F "$pub" "$logs/publish-v0.4.0.log"

# ---------------------------------------------------------------------------

summary "(logs in $logs)"
