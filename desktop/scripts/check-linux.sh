#!/usr/bin/env bash
# Runs the check (scripts/check.sh) on Linux, in a container: the build machine of the packages
# (scripts/package/Dockerfile, with Rust, Node, Go and Tauri's libraries) over a clean Ubuntu image. The CI workflow
# runs it on its runner; on this Mac it is the way to see the check pass on Linux before pushing.
#
#   scripts/check-linux.sh [--base <image>] [<arguments of scripts/check.sh>]
#
#   --base <image>   the Ubuntu the machine is built on: ubuntu:22.04 (the default, the oldest system the packages
#                    support, the same image scripts/package.sh builds them on) or ubuntu:24.04
#
#   scripts/check-linux.sh                              every step, on Ubuntu 22.04
#   scripts/check-linux.sh --base ubuntu:24.04          every step, on Ubuntu 24.04
#   scripts/check-linux.sh --only rust,plugins          the arguments after --base go to scripts/check.sh as they are
#
# The architecture is the Docker server's (arm64 on Apple silicon, amd64 on the CI runner). The sources are what git
# knows of desktop/ and engine/ (tracked, or new and not ignored), plus what the check reads elsewhere in the
# monorepo (READS_OUTSIDE below), as they are on disk, copied into the container without macOS metadata: nothing of
# the host's node_modules or build outputs goes in, and nothing comes back. In the container they become a git
# repository (every file added, nothing committed), as some tests ask git which files the repository has. The tree
# starts without node_modules, as a fresh clone does, and partial runs may need npm packages without selecting
# the install step. The Rust, npm and Go caches and the check's outputs (its KOECODE_BUILD_DIR, one folder per base
# image) live in the same Docker volumes as scripts/package.sh's, so the next run is incremental. Rust builds without
# debug information nor incremental data there: a check needs neither, and they would take most of the disk. The
# container is removed when it ends, and its exit code is the check's.
#
# Nothing here touches an engine of the host: the check's real engines run inside the container.
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
root="$(cd "$desktop/.." && pwd)"

die() {
	echo "check-linux: $*" >&2
	exit 2
}

base=ubuntu:22.04
if [ "${1:-}" = --base ]; then
	[ -n "${2:-}" ] || die "--base needs an image (ubuntu:22.04 or ubuntu:24.04)"
	base="$2"
	shift 2
fi
case "$base" in
ubuntu:22.04 | ubuntu:24.04) ;;
*) die "unsupported base image '$base' (ubuntu:22.04 or ubuntu:24.04)" ;;
esac
command -v docker >/dev/null || die "docker is not installed (the check runs in a Linux container)"

arch="$(docker version --format '{{.Server.Arch}}')"
case "$arch" in
amd64 | arm64) ;;
*) die "unsupported Docker architecture '$arch' (amd64 or arm64)" ;;
esac
# ubuntu:22.04 → ubuntu22.04: the same tag scripts/package.sh gives the 22.04 machine.
flavour="${base//:/}"
image="koecode-desktop-package:$flavour-$arch"

docker build --platform "linux/$arch" --build-arg "BASE=$base" -t "$image" "$desktop/scripts/package"

# Outside desktop/ and engine/ the check reads the Android app's voice model and test recordings koe-voice's tests run on, the Apple app's resources
# the texts' tests compare with, its Monaco, the guide's illustrations and the app icon, which the window's build takes, and the
# code of both apps, where the step `text-catalog` looks for each key's use (assets/texts/usage.go: with part of an app there,
# the keys only the rest names would be unused); the
# guide's source and generator (assets/guide), which the build and the step `guide` run; the agents' icons' source and
# generator (assets/agents: the step `agent-icons`, and the module engine/go.mod replaces); the signed objects
# (assets/signed, another module engine/go.mod replaces); the loopback URL cases the state and sessions tests read
# (assets/loopback); the engine's folders and socket on each system, which the engine supervisor's tests read
# (assets/engine-paths); the rule for «has Pro» and the services' facts, which koe-account takes in at build and
# @koe/account's tests read (assets/pro); «Vincula tu móvil»'s stores, badges and illustration, which the window imports
# and the step `mobile-apps` checks (assets/mobile-apps); the project icons' list, which the window imports, the step
# `project-icons` checks and engine/go.mod replaces koecode.ai/projecticons with (assets/project-icons); the empty
# home's drawings, which the window imports (assets/home); the common catalog of texts, whose engine table the build
# generates and the step `text-catalog` checks (assets/texts); the shared test tables for chat, connections, navigation,
# panel layout and step plans; and the root's .gitignore.
# The CI workflow's paths list them too, but for the apps' code: a change there does not run the desktop's CI.
READS_OUTSIDE=(
	release.json
	.gitignore
	.github/workflows/desktop.yml # commonTables.test.ts checks both path filters.
	android/app android/core apple
	assets/guide
	assets/agents
	assets/signed
	assets/loopback
	assets/engine-paths
	assets/pro
	assets/mobile-apps
	assets/project-icons
	assets/home
	assets/texts
	assets/chat-thread assets/connection-notice assets/connections
	assets/navigation assets/panel-layout assets/plan-table
)

sources() {
	local f
	git -C "$root" ls-files -z --cached --others --exclude-standard -- desktop engine protocol "${READS_OUTSIDE[@]}" |
		while IFS= read -r -d '' f; do
			if [ -f "$root/$f" ]; then printf '%s\0' "$f"; fi
		done
}

# Local runs reuse package caches. Actions jobs must not inherit another
# job's target or leave it behind. Docker removes anonymous volumes with --rm.
cache="koecode-desktop-build-cache-$arch:"
registry="koecode-desktop-cargo-registry-$arch:"
if [[ "${GITHUB_ACTIONS:-}" == true ]]; then
	cache=""
	registry=""
fi

echo "check-linux: scripts/check.sh $* on $base ($arch)"
sources | (cd "$root" && COPYFILE_DISABLE=1 tar --no-xattrs --null -T - -cf -) |
	docker run --rm -i --platform "linux/$arch" \
		-v "${cache}/cache" \
		-v "${registry}/opt/cargo/registry" \
		-e "KOECODE_BUILD_DIR=/cache/check-$flavour" \
		-e npm_config_cache=/cache/npm -e GOMODCACHE=/cache/gomod -e GOCACHE=/cache/gobuild \
		-e XDG_CACHE_HOME=/cache/xdg -e CARGO_INCREMENTAL=0 -e CARGO_PROFILE_DEV_DEBUG=0 -e CARGO_PROFILE_TEST_DEBUG=0 \
		"$image" \
		bash -c 'mkdir -p /work && tar -x -C /work && git init -q -b check-linux /work &&
			git -C /work add -A && cd /work/desktop &&
			if [[ $# -gt 0 && ! ( $1 == --skip && ",${2// /,}," != *,install,* ) ]]; then
				npm ci --no-audit --no-fund || exit 1
			fi &&
			exec scripts/check.sh "$@"' \
		check-linux "$@"
