#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs the real OpenCode e2e (e2e/opencode_real_test.go, build tags
# e2e,opencode) on Linux: the image of scripts/ci-linux.sh with OpenCode
# installed inside, the repo mounted and the user's auth.json mounted
# read-only. scripts/ci-linux.sh itself never needs OpenCode nor credentials;
# this is the only script that does. Needs Docker and network (the npm
# registry for the image, the model's provider for the tests).
#
# Usage: scripts/opencode-linux.sh [go test flag...]
#        (default: -run OpenCode -v)
#
# Environment:
#   KOE_OPENCODE_VERSION  OpenCode installed in the image (default 2.5.1,
#                         the tested one), from the npm package
#                         @opencode/cli-linux-<arch>.
#   KOECODE_OPENCODE_AUTH the auth.json mounted read-only at
#                         /run/koecode/auth.json (default: the user's,
#                         $XDG_DATA_HOME/opencode or ~/.local/share/opencode);
#                         "none" mounts nothing (free models only).
#   KOECODE_OPENCODE_VERSION, KOECODE_OPENCODE_MODEL
#                         passed to the tests (see e2e/opencode_real_test.go;
#                         the version defaults to the installed one).
#   KOE_LINUX_IMAGE, KOE_LINUX_CACHE
#                         the base image and the caches, as in ci-linux.sh
#                         (the Go caches are shared with it).
#
# The image is koecode-ci-linux-opencode:<version>-<base image tag>; it is
# built once and reused. Each test copies auth.json into its own XDG folders,
# so the mounted file is only read.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
base="${KOE_LINUX_IMAGE:-golang:1.26}"
cache="${KOE_LINUX_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/koecode-ci-linux}"
version="${KOE_OPENCODE_VERSION:-2.5.1}"

args=("$@")
[[ ${#args[@]} -eq 0 ]] && args=(-run OpenCode -v)

if ! command -v docker >/dev/null 2>&1; then
	echo "opencode-linux.sh: docker is not installed" >&2
	exit 1
fi

auth="${KOECODE_OPENCODE_AUTH:-${XDG_DATA_HOME:-$HOME/.local/share}/opencode/auth.json}"
auth_args=(-e KOECODE_OPENCODE_AUTH=none)
if [[ "$auth" != "none" ]]; then
	if [[ ! -f "$auth" ]]; then
		echo "opencode-linux.sh: no OpenCode credentials at $auth (log in with \`opencode auth login\`, or set KOECODE_OPENCODE_AUTH)" >&2
		exit 1
	fi
	auth="$(cd "$(dirname "$auth")" && pwd)/$(basename "$auth")"
	auth_args=(-v "$auth:/run/koecode/auth.json:ro" -e KOECODE_OPENCODE_AUTH=/run/koecode/auth.json)
fi

tag="koecode-ci-linux-opencode:${version}-${base##*:}"
if ! docker image inspect "$tag" >/dev/null 2>&1; then
	echo "building $tag (OpenCode $version on $base)"
	# The npm package @opencode/cli-linux-<arch> is the glibc build of the CLI,
	# the one the Debian-based golang image needs. procps gives ps, which the
	# memory test uses.
	docker build -t "$tag" --build-arg BASE="$base" --build-arg VERSION="$version" - <<'EOF'
ARG BASE=golang:1.26
FROM ${BASE}
ARG VERSION
ARG TARGETARCH
RUN set -eu; \
	command -v ps >/dev/null || { apt-get update && apt-get install -y --no-install-recommends procps && rm -rf /var/lib/apt/lists/*; }; \
	case "$TARGETARCH" in amd64) arch=x64 ;; arm64) arch=arm64 ;; *) echo "unsupported arch $TARGETARCH" >&2; exit 1 ;; esac; \
	mkdir -p /opt/opencode; \
	curl -fsSL "https://registry.npmjs.org/@opencode/cli-linux-$arch/-/cli-linux-$arch-$VERSION.tgz" \
		| tar -xz -C /opt/opencode --strip-components=1; \
	chmod 0755 /opt/opencode/bin/opencode; \
	/opt/opencode/bin/opencode --version
EOF
fi

mkdir -p "$cache/gocache" "$cache/gomodcache" "$cache/build" "$cache/home"
cache="$(cd "$cache" && pwd)"

# The tests open the agent's TUI in the engine's own PTY, so the container
# does not need a terminal; -t only keeps the output unbuffered when there is
# one.
tty_args=()
[[ -t 1 ]] && tty_args=(-t)

exec docker run --rm --init ${tty_args[@]+"${tty_args[@]}"} \
	--user "$(id -u):$(id -g)" \
	-v "$root:/src" \
	-v "$cache:/cache" \
	"${auth_args[@]}" \
	-w /src \
	-e HOME=/cache/home \
	-e USER="$(id -un)" \
	-e GOCACHE=/cache/gocache \
	-e GOMODCACHE=/cache/gomodcache \
	-e GOFLAGS=-buildvcs=false \
	-e GOTOOLCHAIN=local \
	-e KOECODE_BUILD_DIR=/cache/build \
	-e KOECODE_OPENCODE_BIN=/opt/opencode/bin/opencode \
	-e KOECODE_OPENCODE_VERSION="${KOECODE_OPENCODE_VERSION:-$version}" \
	-e KOECODE_OPENCODE_MODEL="${KOECODE_OPENCODE_MODEL:-}" \
	"$tag" \
	go test -tags e2e,opencode -count=1 -timeout 30m "${args[@]}" ./e2e/
