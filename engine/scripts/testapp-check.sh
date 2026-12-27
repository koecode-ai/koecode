#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Checks the koecode_testapp build tag: a binary built with it takes the
# Mac app's test host, signed ad hoc, for the Mac app (mac_app); a release
# binary never does, and does not even contain the test host's requirement.
#
#   scripts/testapp-check.sh [RELEASE_BINARY]
#       macOS only. RELEASE_BINARY is a darwin binary built as a release is
#       (scripts/build.sh as it is); without it, scripts/build.sh darwin
#       builds one into a temporary folder. It also builds
#       `koecode` with -tags koecode_testapp. The client is `koecode client
#       rpc`, copied and signed ad hoc (codesign -s -) with an identifier.
#       Each engine runs in a temporary data folder and home, on its own
#       socket, and it checks:
#         - the release binary does not contain the test host's requirement
#           (--absent below), and the test build does;
#         - test build, client ai.koecode.mac.testhost or its legacy
#           identifier: role mac_app, and neither
#           legacy.import nor identity.import answers unauthorized;
#         - release binary, the same clients: role cli, and legacy.import
#           and identity.import answer unauthorized;
#         - test build, a client with another identifier (and the app's own
#           identifier, ad hoc): role cli and unauthorized.
#
#   scripts/testapp-check.sh --absent FILE...
#       Fails when a file contains the test host's requirement: a binary
#       built with koecode_testapp. packaging/publish.sh runs it on what it
#       publishes, and scripts/ci.sh (step 6) on the release binaries.
#
# Run by scripts/ci.sh, step 6, on macOS. It never touches the user's
# engine, socket, app data or preferences.
set -euo pipefail

prog="testapp-check.sh"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

die() {
	printf '%s: %s\n' "$prog" "$*" >&2
	exit 1
}

# The bundle ids of the app's test host (internal/platform/codesign_testapp.go).
test_hosts=(ai.koecode.mac.testhost ai.koecode.macos.testhost)

# absent fails when a file contains one of the test host's identifiers.
absent() {
	local f id
	for f in "$@"; do
		[[ -f "$f" ]] || die "$f is not a file"
		for id in "${test_hosts[@]}"; do
			if LC_ALL=C grep -aqF "$id" "$f"; then
				die "$f contains the test host's requirement ($id): it was built with koecode_testapp and must not ship"
			fi
		done
	done
}

if [[ "${1:-}" == --absent ]]; then
	shift
	[[ $# -gt 0 ]] || die "--absent needs at least one file"
	absent "$@"
	exit 0
fi
[[ $# -le 1 ]] || die "usage: $prog [RELEASE_BINARY] | --absent FILE..."
[[ "$(uname -s)" == Darwin ]] || die "the role checks need macOS (code signatures)"
command -v codesign >/dev/null 2>&1 || die "codesign is missing"

# Short paths: a Unix socket path must fit in 104 bytes.
work="$(mktemp -d /tmp/koe-testapp.XXXXXX)"
pids=()
cleanup() {
	local p
	for p in ${pids[@]+"${pids[@]}"}; do
		kill "$p" 2>/dev/null || true
	done
	rm -rf "$work"
}
trap cleanup EXIT

release="${1:-}"
if [[ -z "$release" ]]; then
	echo "==> build the release binaries (scripts/build.sh darwin)"
	KOE_DIST_DIR="$work/dist" scripts/build.sh darwin >/dev/null
	release="$work/dist/koecode-darwin-universal"
fi
[[ -x "$release" ]] || die "$release is not an executable"

echo "==> the release binary does not contain the test host's requirement"
absent "$release"
echo "    $release: absent"

echo "==> build koecode with -tags koecode_testapp"
testapp="$work/koecode-testapp"
go build -tags koecode_testapp -o "$testapp" ./cmd/koecode
if (absent "$testapp") 2>/dev/null; then
	die "the test build does not contain the test host's requirement: the check above proves nothing"
fi

# client <id>: a copy of the koecode client signed ad hoc as <id>.
client() {
	local out="$work/client-$1"
	if [[ ! -x "$out" ]]; then
		cp "$testapp" "$out"
		codesign --force --sign - --identifier "$1" "$out" 2>/dev/null
	fi
	echo "$out"
}

# start <name> <binary>: runs `koecode serve` in its own folders and waits
# for its socket. It sets dir and sock.
start() {
	dir="$work/$1"
	sock="$dir/s"
	mkdir -p "$dir/home"
	env -i HOME="$dir/home" PATH=/usr/bin:/bin TMPDIR=/tmp LANG=en_US.UTF-8 \
		"$2" serve --data-dir "$dir/data" --socket "$sock" --listen 127.0.0.1:0 --name "testapp-$1" \
		>"$dir/out" 2>&1 &
	pids+=($!)
	echo $! >"$dir/pid"
	for _ in $(seq 100); do
		[[ -S "$sock" ]] && return 0
		kill -0 "$(cat "$dir/pid")" 2>/dev/null || break
		sleep 0.1
	done
	cat "$dir/out" >&2
	die "$1: koecode serve did not start"
}

stop() {
	local pid
	pid="$(cat "$dir/pid")"
	kill "$pid" 2>/dev/null || true
	for _ in $(seq 100); do
		kill -0 "$pid" 2>/dev/null || return 0
		sleep 0.1
	done
	kill -9 "$pid" 2>/dev/null || true
}

# call <client> <method> <params>: sets answer to the engine's answer (its
# error code, or ok) and cpid to the client's pid.
call() {
	local out
	env -i HOME="$dir/home" PATH=/usr/bin:/bin TMPDIR=/tmp LANG=en_US.UTF-8 KOECODE_CLIENT_DIR="$dir/client" \
		"$1" client rpc "$2" "$3" --socket "$sock" --data-dir "$dir/data" >"$dir/call.out" 2>&1 &
	cpid=$!
	if wait "$cpid"; then
		answer=ok
		return
	fi
	out="$(cat "$dir/call.out")"
	if [[ "$out" =~ answered\ ([a-z_]+) ]]; then
		answer="${BASH_REMATCH[1]}"
	else
		answer="failed: $out"
	fi
}

# expect <engine> <client id> <role>: the client's role, as the engine's log
# records it, and the answers of legacy.import and identity.import.
expect() {
	local engine="$1" id="$2" role="$3" c want_legacy want_identity log
	c="$(client "$id")"
	if [[ "$role" == mac_app ]]; then
		# No source of app data in a --data-dir engine, and empty params.
		want_legacy=unavailable want_identity=invalid_params
	else
		want_legacy=unauthorized want_identity=unauthorized
	fi
	call "$c" legacy.import '{"global":true}'
	[[ "$answer" == "$want_legacy" ]] || die "$engine, client $id: legacy.import answered $answer, want $want_legacy"
	log="$dir/data/logs/engine.log"
	grep -qF "\"pid\":$cpid,\"role\":\"$role\"" "$log" ||
		die "$engine, client $id: the engine did not take it for $role: $(grep -F "\"pid\":$cpid," "$log" || echo 'no log line')"
	call "$c" identity.import '{}'
	[[ "$answer" == "$want_identity" ]] || die "$engine, client $id: identity.import answered $answer, want $want_identity"
	printf '    %-8s %-28s %-8s legacy.import %s, identity.import %s\n' "$engine" "$id" "$role" "$want_legacy" "$want_identity"
}

echo "==> roles (engine, ad hoc client, role)"
start testapp "$testapp"
for id in "${test_hosts[@]}"; do
	expect testapp "$id" mac_app
done
expect testapp ai.koecode.mac.other cli
expect testapp ai.koecode.mac cli
stop

start release "$release"
for id in "${test_hosts[@]}"; do
	expect release "$id" cli
done
stop

echo "testapp-check passed"
