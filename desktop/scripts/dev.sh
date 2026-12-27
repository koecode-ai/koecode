#!/usr/bin/env bash
# `npm run dev`: the app with `tauri dev` and its own engine in /tmp/koe-dev/, never
# over the engine and data of the user's machine:
#
#   /tmp/koe-dev/data         the engine's --data-dir (sessions, logs/sidecar.log)
#   /tmp/koe-dev/koecode.sock its Unix socket (short: macOS allows 104 bytes)
#   127.0.0.1:$KOE_DEV_PORT   its TCP listener for remote devices (19765 unless said; never 8765 or 8865)
#
# The supervisor adopts the engine that already answers on that socket, or starts the sidecar
# (src-tauri/binaries/koecode-<triple>, built here from ../engine when it is missing or older than the engine's
# sources). The app's own data (engines.json, store/…) stays in the app's data directory of the identifier
# ai.koecode.desktop.
#
# Before that, the packages are installed again (`npm ci`, which never rewrites package-lock.json) when
# package-lock.json changed since the last install: a pull that adds a dependency no longer fails at the import.
#
#   KOE_DEV_DIR=/tmp/other npm run dev    another folder
#   npm run dev:web                       only the page, in a browser (no core: no engines)
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="${KOE_DEV_DIR:-/tmp/koe-dev}"
port="${KOE_DEV_PORT:-19765}"

case "$port" in
8765 | 8865)
	echo "dev: port $port is the user's engine's; choose another KOE_DEV_PORT" >&2
	exit 1
	;;
esac

# The packages: npm writes node_modules/.package-lock.json on each install, so a package-lock.json newer than it
# was changed since (a pull, a branch). A checkout that only touches its date costs one `npm ci`.
lock="$desktop/package-lock.json"
installed="$desktop/node_modules/.package-lock.json"
if [ ! -f "$installed" ] || [ "$lock" -nt "$installed" ]; then
	echo "dev: package-lock.json changed since the last install: npm ci"
	(cd "$desktop" && npm ci --no-audit --no-fund)
fi

# The sidecar: built when missing, and again when a source of the engine is newer than it. Only what goes into
# the binary counts: cmd/, internal/ and packaging/ with the files they embed, go.mod and go.sum; not the tests.
host="$(rustc -vV | sed -n 's/^host: //p')"
engine="$desktop/src-tauri/binaries/koecode-$host"
daemon="$desktop/../engine"
if [ ! -x "$engine" ]; then
	"$desktop/scripts/build-engine.sh"
else
	changed="$(find "$daemon/cmd" "$daemon/internal" "$daemon/packaging" "$daemon/go.mod" "$daemon/go.sum" \
		\( -name testdata -o -name testutil \) -prune -o -type f ! -name '*_test.go' -newer "$engine" -print -quit 2>/dev/null || true)"
	if [ -n "$changed" ]; then
		echo "dev: the engine's sources changed since the sidecar was built (${changed#"$daemon/"}…): rebuilding it"
		"$desktop/scripts/build-engine.sh"
		if [ -S "$dir/koecode.sock" ]; then
			echo "dev: an engine already answers on $dir/koecode.sock and is adopted as it is: stop it to run the new build" >&2
		fi
	fi
fi

mkdir -p "$dir/data"
export KOE_ENGINE_DATA_DIR="$dir/data"
export KOE_ENGINE_SOCKET="$dir/koecode.sock"
export KOE_ENGINE_LISTEN="127.0.0.1:$port"
# With KOECODE_BUILD_DIR, Rust's outputs go outside the tree, as everywhere else.
if [ -n "${KOECODE_BUILD_DIR:-}" ] && [ -z "${CARGO_TARGET_DIR:-}" ]; then
	export CARGO_TARGET_DIR="$KOECODE_BUILD_DIR/cargo-target"
fi

echo "dev: own engine in $dir (socket $KOE_ENGINE_SOCKET, listen $KOE_ENGINE_LISTEN)"
cd "$desktop"
exec npx tauri dev "$@"
