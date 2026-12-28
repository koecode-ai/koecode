#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Builds the koecode release binaries into dist/ and records their sizes in
# dist/sizes.txt:
#   linux   koecode-linux-amd64 and koecode-linux-arm64, static
#           (CGO_ENABLED=0, so `file` says "statically linked");
#   darwin  koecode-darwin-arm64 and koecode-darwin-amd64 with cgo (the
#           engine checks code signatures through the Security framework),
#           joined by lipo into koecode-darwin-universal. Needs macOS.
#   windows koecode-windows-amd64.exe and koecode-windows-arm64.exe, static
#           (CGO_ENABLED=0), from any system. Unsigned: the release
#           workflow signs them with Authenticode (docs/release.md).
#
# Usage: scripts/build.sh [linux] [darwin] [windows]
# With no argument it builds linux, plus darwin when it runs on macOS.
#
# The version stamped into the binaries is $KOE_VERSION, or the development revision (scripts/version.sh). The output folder is $KOE_DIST_DIR (default: dist/ in the module
# root, which is gitignored).
#
# For test builds only (packaging/publish.sh --test-key), $KOE_BUILD_TAGS
# adds Go build tags (e.g. koecode_testkey) and $KOE_EXTRA_LDFLAGS adds
# linker flags after the default ones (e.g. -X ...updater.testKey=<pub>).
# Both are empty by default, and a release never sets them.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

targets=("$@")
if [[ ${#targets[@]} -eq 0 ]]; then
	targets=(linux)
	[[ "$(uname -s)" == Darwin ]] && targets+=(darwin)
fi
for t in "${targets[@]}"; do
	case "$t" in
	linux | darwin | windows) ;;
	*)
		echo "build.sh: unknown target $t (use linux, darwin and/or windows)" >&2
		exit 2
		;;
	esac
done

version="${KOE_VERSION:-$("$root/scripts/version.sh")}"
dist="${KOE_DIST_DIR:-$root/dist}"
mkdir -p "$dist"
dist="$(cd "$dist" && pwd)"

ldflags="-s -w -X main.version=$version"
if [[ -n "${KOE_EXTRA_LDFLAGS:-}" ]]; then
	ldflags+=" $KOE_EXTRA_LDFLAGS"
fi
tags=()
if [[ -n "${KOE_BUILD_TAGS:-}" ]]; then
	tags=(-tags "$KOE_BUILD_TAGS")
	printf '==> test build: tags %s\n' "$KOE_BUILD_TAGS"
fi
built=()

# build <goos> <goarch> <cgo> <output name>
build() {
	local goos="$1" goarch="$2" cgo="$3" out="$4"
	local flags="$ldflags"
	if [[ "$goos" == darwin ]]; then
		# The standalone LaunchAgent needs its own local network usage description.
		flags+=" -linkmode external -extldflags '-sectcreate __TEXT __info_plist \"$root/scripts/Info.plist\"'"
	fi
	printf '==> %s/%s (CGO_ENABLED=%s) -> %s\n' "$goos" "$goarch" "$cgo" "$out"
	GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="$cgo" \
		go build -trimpath ${tags[@]+"${tags[@]}"} -ldflags "$flags" -o "$dist/$out" ./cmd/koecode
	built+=("$out")
}

for t in "${targets[@]}"; do
	case "$t" in
	linux)
		build linux amd64 0 koecode-linux-amd64
		build linux arm64 0 koecode-linux-arm64
		;;
	darwin)
		if [[ "$(uname -s)" != Darwin ]]; then
			echo "build.sh: the darwin binaries need cgo and lipo, so they build on macOS only" >&2
			exit 2
		fi
		# Go passes -arch to clang itself, so both architectures build on
		# either kind of Mac.
		build darwin arm64 1 koecode-darwin-arm64
		build darwin amd64 1 koecode-darwin-amd64
		printf '==> lipo -> koecode-darwin-universal\n'
		lipo -create -output "$dist/koecode-darwin-universal" \
			"$dist/koecode-darwin-arm64" "$dist/koecode-darwin-amd64"
		built+=(koecode-darwin-universal)
		;;
	windows)
		go run ./tools/conpty
		build windows amd64 0 koecode-windows-amd64.exe
		build windows arm64 0 koecode-windows-arm64.exe
		;;
	esac
done

# sizes.txt lists every binary in dist/, so a linux build on one machine and
# a darwin build on another can share the folder.
filesize() {
	if stat -c %s "$1" >/dev/null 2>&1; then
		stat -c %s "$1"
	else
		stat -f %z "$1"
	fi
}
{
	printf '# koecode %s, built %s\n' "$version" "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
	printf '# bytes\tMiB\tfile\n'
	for f in "$dist"/koecode-*; do
		[[ -f "$f" ]] || continue
		bytes="$(filesize "$f")"
		awk -v b="$bytes" -v n="$(basename "$f")" 'BEGIN { printf "%d\t%.1f\t%s\n", b, b / 1048576, n }'
	done
} >"$dist/sizes.txt"

printf '\nbuilt %s in %s\n' "${built[*]}" "$dist"
cat "$dist/sizes.txt"
if command -v file >/dev/null 2>&1; then
	for out in "${built[@]}"; do
		file "$dist/$out"
	done
fi
