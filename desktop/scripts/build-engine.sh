#!/usr/bin/env bash
# Builds the app's own engine (the sidecar) from ../engine for the platform of whoever develops:
#
#   src-tauri/binaries/koecode-<target triple>      (with .exe on Windows)
#
# which is what `bundle.externalBin: ["binaries/koecode"]` of src-tauri/tauri.conf.json looks for. Tauri copies
# it, without the triple, next to the app's executable (target/debug/koecode with `tauri dev`), where the
# supervisor finds it (crates/koe-engine-supervisor). The Tauri crate does not build without it.
#
#   scripts/build-engine.sh             the host's triple (rustc -vV)
#   scripts/build-engine.sh <triple>    another one Go can cross-compile (CGO off)
#
# The version stamped into the engine (`koecode version`) is $KOE_ENGINE_VERSION, or the development revision.
# On Linux the engine is always static (CGO off), as the engine's own release builds it
# (../engine/scripts/build.sh): the packages of scripts/package.sh build it here, with their version.
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
daemon="$desktop/../engine"

die() {
	echo "build-engine: $*" >&2
	exit 1
}

command -v go >/dev/null || die "go is not installed (the engine is built from ../engine)"
[ -f "$daemon/go.mod" ] || die "no engine sources in $daemon"

host="$(rustc -vV 2>/dev/null | sed -n 's/^host: //p')"
triple="${1:-$host}"
[ -n "$triple" ] || die "no target triple: rustc is not installed and none was given"

case "$triple" in
aarch64-*) goarch=arm64 ;;
x86_64-*) goarch=amd64 ;;
*) die "unsupported architecture in $triple" ;;
esac
case "$triple" in
*-apple-darwin) goos=darwin ;;
*-linux-*) goos=linux ;;
*-windows-*) goos=windows ;;
*) die "unsupported system in $triple (the engine runs on macOS, Linux and Windows)" ;;
esac
exe=""
if [ "$goos" = windows ]; then
	exe=".exe"
	go -C "$daemon" run ./tools/conpty "$goarch"
fi

version="${KOE_ENGINE_VERSION:-$("$daemon/scripts/version.sh")}"
out="$desktop/src-tauri/binaries/koecode-$triple$exe"
mkdir -p "$(dirname "$out")"

env=(GOOS="$goos" GOARCH="$goarch")
# A native build keeps Go's default for cgo (macOS needs it); a cross build cannot use the host's C toolchain, and
# the Linux and Windows engines need no C at all.
if [ "$triple" != "$host" ] || [ "$goos" != darwin ]; then
	env+=(CGO_ENABLED=0)
fi

(cd "$daemon" && env "${env[@]}" go build -trimpath -ldflags "-X main.version=$version -X main.appBuild=${KOE_BUILD_NUMBER:-}" -o "$out" ./cmd/koecode)
echo "$out"
