#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs the real Codex e2e (e2e/codex_real_test.go and
# codex_lifecycle_test.go, build tags e2e,codex) on Linux: the image of
# scripts/ci-linux.sh with the official Linux build of Codex installed
# inside (the same version as on macOS), the repo mounted and the user's
# auth.json mounted read-only.
# scripts/ci-linux.sh itself never needs Codex nor credentials; this is the
# only script that does. Needs Docker and network (GitHub for the image,
# OpenAI for the tests).
#
# Usage: scripts/codex-linux.sh [go test flag...]
#        (default: -run Codex -v)
#
# Environment:
#   KOE_CODEX_VERSION      Codex installed in the image (default 0.167.2,
#                          the tested one), from the GitHub release
#                          rust-v<version>
#                          (codex-package-<arch>-unknown-linux-musl.tar.gz,
#                          checked against codex-package_SHA256SUMS).
#   KOECODE_CODEX_AUTH     the auth.json mounted read-only at
#                          /run/koecode/auth.json (default ~/.codex/auth.json).
#                          Without that file, or with "env", the key in
#                          $OPENAI_API_KEY (or $CODEX_API_KEY) is passed by
#                          name to the container instead (never on the
#                          command line).
#   KOECODE_CODEX_VERSION, KOECODE_CODEX_MODEL, KOECODE_CODEX_EFFORT,
#   KOECODE_CODEX_MAX_CALLS, KOECODE_CODEX_NO_PROMPT, KOECODE_MEMORY_SETTLE
#                          passed to the tests (see e2e/codex_real_test.go and
#                          codex_lifecycle_test.go;
#                          the version defaults to the installed one).
#   KOE_CODEX_SANDBOX_ARGS the `docker run` options Codex's Linux sandbox
#                          needs inside the container (default
#                          "--security-opt seccomp=unconfined --security-opt
#                          systempaths=unconfined"; "none" drops them).
#                          Measured with Codex 0.167.2 on Docker Desktop: Codex
#                          sandboxes commands with bubblewrap, and in a
#                          default container bwrap cannot create a user
#                          namespace (Docker's seccomp profile), nor, with
#                          seccomp unconfined only, mount /proc (Docker's
#                          masked /proc paths). The sessions' sandbox is never
#                          turned off: these options let it work.
#   KOE_CODEX_DOCKER_ARGS  extra `docker run` options.
#   KOE_LINUX_IMAGE, KOE_LINUX_CACHE
#                          the base image and the caches, as in ci-linux.sh
#                          (the Go caches are shared with it).
#
# The image is koecode-ci-linux-codex:<version>-<base image tag>; it is built
# once and reused. Each test copies the credential into its own CODEX_HOME,
# so the mounted file is only read.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
base="${KOE_LINUX_IMAGE:-golang:1.26}"
cache="${KOE_LINUX_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/koecode-ci-linux}"
version="${KOE_CODEX_VERSION:-0.167.2}"

args=("$@")
[[ ${#args[@]} -eq 0 ]] && args=(-run Codex -v)

if ! command -v docker >/dev/null 2>&1; then
	echo "codex-linux.sh: docker is not installed" >&2
	exit 1
fi

auth="${KOECODE_CODEX_AUTH:-$HOME/.codex/auth.json}"
if [[ "$auth" != "env" && -f "$auth" ]]; then
	auth="$(cd "$(dirname "$auth")" && pwd)/$(basename "$auth")"
	auth_args=(-v "$auth:/run/koecode/auth.json:ro" -e KOECODE_CODEX_AUTH=/run/koecode/auth.json)
elif [[ -n "${OPENAI_API_KEY:-}" ]]; then
	auth_args=(-e OPENAI_API_KEY -e KOECODE_CODEX_AUTH=env)
elif [[ -n "${CODEX_API_KEY:-}" ]]; then
	auth_args=(-e CODEX_API_KEY -e KOECODE_CODEX_AUTH=env)
else
	echo "codex-linux.sh: no Codex credential: no file at $auth and no OPENAI_API_KEY nor CODEX_API_KEY (log in with \`codex login\`, or set KOECODE_CODEX_AUTH)" >&2
	exit 1
fi

tag="koecode-ci-linux-codex:${version}-${base##*:}"
if ! docker image inspect "$tag" >/dev/null 2>&1; then
	echo "building $tag (Codex $version on $base)"
	# The package is the standalone installer's (codex-package.json,
	# bin/codex and its helpers, codex-path/rg), built with musl. procps gives
	# ps, which the memory test uses; bubblewrap is there for Codex's Linux
	# sandbox if it uses the system's.
	docker build -t "$tag" --build-arg BASE="$base" --build-arg VERSION="$version" - <<'EOF'
ARG BASE=golang:1.26
FROM ${BASE}
ARG VERSION
ARG TARGETARCH
RUN set -eu; \
	apt-get update && apt-get install -y --no-install-recommends procps bubblewrap && rm -rf /var/lib/apt/lists/*; \
	case "$TARGETARCH" in amd64) arch=x86_64 ;; arm64) arch=aarch64 ;; *) echo "unsupported arch $TARGETARCH" >&2; exit 1 ;; esac; \
	asset="codex-package-$arch-unknown-linux-musl.tar.gz"; \
	url="https://github.com/openai/codex/releases/download/rust-v$VERSION"; \
	cd /tmp; \
	curl -fsSL -o "$asset" "$url/$asset"; \
	curl -fsSL -o sums "$url/codex-package_SHA256SUMS"; \
	grep " $asset\$" sums | sha256sum -c -; \
	mkdir -p /opt/codex; \
	tar -xzf "$asset" -C /opt/codex; \
	rm -f "$asset" sums; \
	bin="$(find /opt/codex -path '*/bin/codex' -type f | head -n 1)"; \
	test -n "$bin"; \
	chmod -R a+rX /opt/codex; \
	ln -s "$bin" /usr/local/bin/codex; \
	codex --version
EOF
fi

mkdir -p "$cache/gocache" "$cache/gomodcache" "$cache/build" "$cache/home"
cache="$(cd "$cache" && pwd)"

tty_args=()
[[ -t 1 ]] && tty_args=(-t)

extra=()
sandbox="${KOE_CODEX_SANDBOX_ARGS:---security-opt seccomp=unconfined --security-opt systempaths=unconfined}"
if [[ "$sandbox" != "none" ]]; then
	read -r -a extra <<<"$sandbox"
fi
if [[ -n "${KOE_CODEX_DOCKER_ARGS:-}" ]]; then
	read -r -a more <<<"$KOE_CODEX_DOCKER_ARGS"
	extra+=("${more[@]}")
fi

exec docker run --rm --init ${tty_args[@]+"${tty_args[@]}"} ${extra[@]+"${extra[@]}"} \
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
	-e KOECODE_CODEX_BIN=/usr/local/bin/codex \
	-e KOECODE_CODEX_VERSION="${KOECODE_CODEX_VERSION:-$version}" \
	-e KOECODE_CODEX_MODEL="${KOECODE_CODEX_MODEL:-}" \
	-e KOECODE_CODEX_EFFORT="${KOECODE_CODEX_EFFORT:-}" \
	-e KOECODE_CODEX_MAX_CALLS="${KOECODE_CODEX_MAX_CALLS:-}" \
	-e KOECODE_CODEX_NO_PROMPT="${KOECODE_CODEX_NO_PROMPT:-}" \
	-e KOECODE_MEMORY_SETTLE="${KOECODE_MEMORY_SETTLE:-}" \
	"$tag" \
	go test -tags e2e,codex -count=1 -timeout 40m "${args[@]}" ./e2e/
