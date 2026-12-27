#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Runs the Linux part of the CI locally: steps 1–3, 5 and 7 of
# scripts/ci.sh (gofmt and vet, staticcheck, go test -race, the end-to-end
# tests, the security checks) in a golang:1.27 container with the repo
# mounted. Needs Docker. Pull the image now and then (docker pull
# golang:1.27): step 7 checks the Go release in it for vulnerabilities.
#
# Usage: scripts/ci-linux.sh [step...]   (default: 1 2 3 5 7)
#
# KOE_E2E_RUN is passed on to ci.sh: step 5 then runs only the end-to-end
# tests it matches, e.g. KOE_E2E_RUN=TestUpdateRollback scripts/ci-linux.sh 5
# (the rollback on Linux).
#
# The container runs as the calling user. Go's build and module caches
# (under its HOME) and the pinned tools (in its GOPATH's bin) live in
# $KOE_LINUX_CACHE (default: ~/.cache/koecode-ci-linux), so later runs are
# incremental. The image is
# $KOE_LINUX_IMAGE (default golang:1.27); the platform is Docker's default,
# so on Apple silicon the tests run on linux/arm64.
#
# KOE_LINUX_NETWORK is passed to docker run --network: with
# KOE_LINUX_NETWORK=none the container has no network at all, which shows
# the CI needs no external network. The Go module
# cache and staticcheck must then be in $KOE_LINUX_CACHE already, from an
# earlier run with the network.
#
# It never needs OpenCode, Codex nor credentials: it vets and staticchecks
# the real-agent e2e (tags e2e,opencode and e2e,codex) without running them;
# they have their own scripts, scripts/opencode-linux.sh and
# scripts/codex-linux.sh.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# The monorepo's root is mounted, and the engine is worked on in engine/:
# the checks read ../.github/workflows (engine-ci.yml, release.yml).
repo="$(cd "$root/.." && pwd)"
image="${KOE_LINUX_IMAGE:-golang:1.27}"
cache="${KOE_LINUX_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/koecode-ci-linux}"

steps=("$@")
[[ ${#steps[@]} -eq 0 ]] && steps=(1 2 3 5 7)

if ! command -v docker >/dev/null 2>&1; then
	echo "ci-linux.sh: docker is not installed" >&2
	exit 1
fi

mkdir -p "$cache/gomodcache" "$cache/gopath" "$cache/build" "$cache/home"
cache="$(cd "$cache" && pwd)"

tty_args=()
[[ -t 1 ]] && tty_args=(-t)

net_args=()
[[ -n "${KOE_LINUX_NETWORK:-}" ]] && net_args=(--network "$KOE_LINUX_NETWORK")

# In a git worktree .git is a file that points outside the mounted folder,
# to the main checkout's: that folder is mounted read-only at /gitcommon,
# and a .git file of the container's own, mounted over the worktree's,
# points there, so the checks that ask git (the files a change touches,
# docs-check) read the worktree. (A mount at the same path is not seen
# where the container runtime keeps /Users for itself, and GIT_DIR would
# reach the tests' own repositories.) -buildvcs=false: go build still
# does not read its state.
git_args=()
common="$(git -C "$repo" rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
gitdir="$(git -C "$repo" rev-parse --path-format=absolute --git-dir 2>/dev/null || true)"
if [[ -n "$common" && "$common" != "$repo/.git" && "$gitdir" == "$common"/* ]]; then
	gitfile="$cache/worktrees/$(basename "$gitdir").git"
	mkdir -p "$cache/worktrees"
	printf 'gitdir: /gitcommon/%s\n' "${gitdir#"$common"/}" >"$gitfile"
	git_args=(-v "$common:/gitcommon:ro" -v "$gitfile:/src/.git:ro")
fi

exec docker run --rm --init ${tty_args[@]+"${tty_args[@]}"} \
	${net_args[@]+"${net_args[@]}"} \
	--user "$(id -u):$(id -g)" \
	-v "$repo:/src" \
	-v "$cache:/cache" \
	${git_args[@]+"${git_args[@]}"} \
	-w "/src/$(basename "$root")" \
	-e HOME=/cache/home \
	-e USER="$(id -un)" \
	-e GOMODCACHE=/cache/gomodcache \
	-e GOPATH=/cache/gopath \
	-e GOFLAGS=-buildvcs=false \
	-e GOTOOLCHAIN=local \
	-e KOECODE_BUILD_DIR=/cache/build \
	-e KOE_E2E_RUN="${KOE_E2E_RUN:-}" \
	"$image" \
	scripts/ci.sh "${steps[@]}"
