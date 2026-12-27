#!/usr/bin/env bash
# The harness of real engines: N `koecode serve`, built from ../engine, each with its own
# --data-dir, a short socket, a free TCP port and the daemon's fake `claude` as the agent of every session.
# It never touches the engine of the user's machine: everything lives in one temporary root, the ports
# 8765 and 8865 are refused, and so is the user's engine socket. The tests use it through `startEngines(n)`
# (@koe/testing/real); by hand:
#
#   scripts/real-engines.sh up <n>                 builds, makes the root (/tmp/koe-e1-XXXX), starts n engines
#                                                  and prints the root as JSON (see `describe`)
#   scripts/real-engines.sh describe <root>        the root as JSON: {root, bin, engineBin, relay, engines: [{index,
#                                                  name, dataDir, socket, port, home, log, running}]}
#   scripts/real-engines.sh start <root> <i>       starts engine i again (same --data-dir, socket and port)
#   scripts/real-engines.sh stop <root> <i>        stops engine i (SIGTERM, as a service stop; SIGKILL after 10 s)
#   scripts/real-engines.sh pair <root> <i>        opens engine i's pairing window: `koecode pair --json`
#                                                  ({address, port, fp, pin, link (with the token t), …})
#   scripts/real-engines.sh client <root> <i> <args…>
#                                                  `koecode client <args…>` on engine i's local socket, as
#                                                  «another client» (its own config dir in the root)
#   scripts/real-engines.sh down <root>            stops every engine and deletes the root
#   scripts/real-engines.sh build                  only builds koecode, the fake claude and the test servers; prints
#                                                  the bin dir
#
# Engines are numbered from 1 and named koe-e1-<i>. The root holds, per engine, e<i>/ (data, home, log) and
# e<i>.sock; the binaries go to $KOECODE_BUILD_DIR/real-engines/bin when KOECODE_BUILD_DIR is set (outside the tree,
# kept between runs, as every other output), else to <root>/bin. Besides koecode and claude, the bin dir has the
# engine's test servers, which the tests run as a user's processes: testrelay (the local relay) and devserver (a
# development server like Vite's, only on ::1 by default: engine/internal/testutil/devserver). Every engine runs
# with a temporary HOME, PATH with the fake claude first, no app folder to import, and no update server.
#
# Remote access is on by default in the engine, so no engine of the harness ever reaches the public relays:
# without KOE_REAL_DERP each names a relay map where nothing answers (its remote access stays «failed»);
# with it, each uses that local relay, without checking its certificate.
#
#   KOE_REAL_DERP=local          the harness starts a DERP relay of its own on 127.0.0.1 (the engine's
#                                internal/testutil/testrelay) and the engines use it; `down` stops it
#   KOE_REAL_DERP=127.0.0.1:3340 a local DERP relay (host:port) for the engines' remote access
#
#   KOE_REAL_PORTS=19801,19802   the ports to use, in order (otherwise free ones the system gives)
#   KOE_REAL_ROOT=/tmp/koe-e1-x  the root to make (otherwise mktemp -d /tmp/koe-e1-XXXX)
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
daemon="$desktop/../engine"

die() {
	echo "real-engines: $*" >&2
	exit 1
}

# The user's engine: its default socket and data on this system (the engine's platform.DefaultDirs).
user_state_dir() {
	case "$(uname -s)" in
	Darwin) echo "$HOME/Library/Application Support/KoeCode/engine" ;;
	*) echo "${XDG_STATE_HOME:-$HOME/.local/state}/koecode" ;;
	esac
}

# Refuses what belongs to the user's engine.
check_port() {
	case "$1" in
	8765 | 8865) die "port $1 is the user's engine's (or the Android harness'): refused" ;;
	'' | *[!0-9]*) die "bad port «$1»" ;;
	esac
}

# The path with its symbolic links resolved (/tmp is /private/tmp on macOS), also when it does not exist yet.
physical() {
	local path=$1 rest=""
	while [ ! -d "$path" ]; do
		rest="/$(basename "$path")$rest"
		path="$(dirname "$path")"
	done
	echo "$(cd "$path" && pwd -P)$rest"
}

check_paths() {
	local socket data user
	socket="$(physical "$(dirname "$1")")/$(basename "$1")"
	data="$(physical "$2")"
	user="$(physical "$(user_state_dir)")"
	[ "$socket" != "$user/engine.sock" ] || die "$socket is the user's engine socket: refused"
	case "$data/" in
	"$user/"*) die "$data is inside the user's engine data ($user): refused" ;;
	esac
}

bin_dir() {
	local root=$1
	if [ -n "${KOECODE_BUILD_DIR:-}" ]; then
		echo "$KOECODE_BUILD_DIR/real-engines/bin"
	else
		echo "$root/bin"
	fi
}

build() {
	local bin=$1
	command -v go >/dev/null || die "go is not installed (the engines are built from ../engine)"
	[ -f "$daemon/go.mod" ] || die "no engine sources in $daemon"
	mkdir -p "$bin"
	# Go's build cache makes this a moment when nothing changed. The engine has the koecode_testkey tag: the updater's
	# test key, the test faults and the push relay's test address instead of the production ones. And koecode_testapp:
	# the plans' load guard reads an idle machine, as in the engine's own tests. These
	# tests run beside other sessions' builds; on a busy machine (load over 3 per core) the guard would hold the plan's
	# step agents and the plan test would time out. Its other effect, taking the Mac app's
	# test host signed ad hoc for the Mac app, never applies here: no such host talks to these engines.
	(cd "$daemon" && go build -tags koecode_testkey,koecode_testapp -o "$bin/koecode" ./cmd/koecode &&
		go build -o "$bin/claude" ./internal/testutil/fakeclaude) >&2 ||
		die "the engine did not build"
	(cd "$daemon" && go build -o "$bin/testrelay" ./internal/testutil/testrelay) >&2 ||
		die "the local relay did not build"
	(cd "$daemon" && go build -o "$bin/devserver" ./internal/testutil/devserver) >&2 ||
		die "the development server did not build"
}

# The harness' own DERP relay (KOE_REAL_DERP=local): on 127.0.0.1, its address in <root>/relay.
start_relay() {
	local root=$1 bin addr
	bin="$(cat "$root/bin.path")"
	nohup "$bin/testrelay" -until-signal -quiet >"$root/relay.out" 2>"$root/relay.log" </dev/null &
	echo $! >"$root/relay.pid"
	for _ in $(seq 1 40); do
		# Its first line is «relay 127.0.0.1:<port>».
		addr="$(head -1 "$root/relay.out" 2>/dev/null | sed -n 's/^relay //p' || true)"
		if [ -n "$addr" ]; then
			echo "$addr" >"$root/relay"
			return 0
		fi
		kill -0 "$(cat "$root/relay.pid")" 2>/dev/null || die "the local relay ended while starting: $(cat "$root/relay.log")"
		sleep 0.25
	done
	die "the local relay did not start in 10 s"
}

stop_relay() {
	local root=$1 pid
	[ -f "$root/relay.pid" ] || return 0
	pid="$(cat "$root/relay.pid")"
	kill -TERM "$pid" 2>/dev/null || true
	for _ in $(seq 1 20); do
		kill -0 "$pid" 2>/dev/null || break
		sleep 0.25
	done
	kill -KILL "$pid" 2>/dev/null || true
	rm -f "$root/relay.pid" "$root/relay"
}

# The relay the engines use: the harness' own, the one KOE_REAL_DERP names, or none.
relay_of() {
	local root=$1
	if [ -f "$root/relay" ]; then
		cat "$root/relay"
	elif [ -n "${KOE_REAL_DERP:-}" ] && [ "$KOE_REAL_DERP" != local ]; then
		echo "$KOE_REAL_DERP"
	fi
}

# The engine's binary.
engine_bin() {
	echo "$(cat "$1/bin.path")/koecode"
}

# A free TCP port on 127.0.0.1, other than the refused ones.
free_port() {
	local port
	for _ in 1 2 3 4 5; do
		port="$(node -e 'const s=require("net").createServer();s.listen(0,"127.0.0.1",()=>{console.log(s.address().port);s.close()})')"
		case "$port" in 8765 | 8865) continue ;; esac
		echo "$port"
		return 0
	done
	die "no free port"
}

engine_dir() { echo "$1/e$2"; }

need_engine() {
	local root=$1 i=$2
	[ -f "$root/.koe-real-engines" ] || die "$root is not a root of this harness"
	[ -d "$(engine_dir "$root" "$i")" ] || die "no engine $i in $root"
}

pid_of() {
	local file
	file="$(engine_dir "$1" "$2")/engine.pid"
	[ -f "$file" ] && cat "$file"
}

running() {
	local pid
	pid="$(pid_of "$1" "$2" || true)"
	[ -n "$pid" ] && kill -0 "$pid" 2>/dev/null
}

start() {
	local root=$1 i=$2 dir port socket bin
	need_engine "$root" "$i"
	dir="$(engine_dir "$root" "$i")"
	port="$(cat "$dir/port")"
	socket="$root/e$i.sock"
	bin="$(cat "$root/bin.path")"
	check_port "$port"
	check_paths "$socket" "$dir/data"
	running "$root" "$i" && die "engine $i already runs (pid $(pid_of "$root" "$i"))"
	rm -f "$socket"
	mkdir -p "$dir/data" "$dir/home" "$dir/app"
	# Connections from the local network are off by default: the engine's port opens only with the user's
	# setting on (local-network.json in the data folder), kept from an earlier start when there is one.
	[ -f "$dir/data/local-network.json" ] || printf '{"enabled": true}\n' >"$dir/data/local-network.json"
	# Never the public relays (see the header): a local relay, or a relay map where nothing answers.
	local relay=(--tailcat-derp-map "http://127.0.0.1:9/no-relay-map-in-tests.json") derp
	derp="$(relay_of "$root")"
	if [ -n "$derp" ]; then
		relay=(--tailcat-derp "$derp" --tailcat-derp-insecure)
	fi
	# --embedded: the desktop app's engine (no update nor import of its own); --listen explicit, so on macOS it
	# does not wait for the Mac app's hand-over. The engine's own process group, so a stop of the test's
	# process group does not reach it first.
	HOME="$dir/home" PATH="$bin:$PATH" KOECODE_APP_DIR="$dir/app" KOECODE_APP_PREFS="$dir/app/prefs.plist" \
		KOECODE_UPDATE_BASE="http://127.0.0.1:9/" KOECODE_CLIENT_DIR="$root/client" \
		nohup "$(engine_bin "$root")" serve --embedded --data-dir "$dir/data" --socket "$socket" --listen "127.0.0.1:$port" \
		--name "koe-e1-$i" --debug "${relay[@]}" >>"$dir/engine.log" 2>&1 </dev/null &
	echo $! >"$dir/engine.pid"
	for _ in $(seq 1 60); do
		if [ -S "$socket" ] && (echo >"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
			return 0
		fi
		running "$root" "$i" || {
			tail -20 "$dir/engine.log" >&2
			die "engine $i ended while starting"
		}
		sleep 0.25
	done
	die "engine $i: no socket or port after 15 s (log $dir/engine.log)"
}

stop() {
	local root=$1 i=$2 pid
	need_engine "$root" "$i"
	running "$root" "$i" || return 0
	pid="$(pid_of "$root" "$i")"
	kill -TERM "$pid" 2>/dev/null || true
	for _ in $(seq 1 40); do
		kill -0 "$pid" 2>/dev/null || {
			rm -f "$(engine_dir "$root" "$i")/engine.pid"
			return 0
		}
		sleep 0.25
	done
	kill -KILL "$pid" 2>/dev/null || true
	rm -f "$(engine_dir "$root" "$i")/engine.pid"
}

describe() {
	local root=$1 n i dir first=1
	[ -f "$root/.koe-real-engines" ] || die "$root is not a root of this harness"
	n="$(cat "$root/count")"
	local relay json=null
	relay="$(relay_of "$root")"
	[ -z "$relay" ] || json="\"$relay\""
	printf '{"root":"%s","bin":"%s","engineBin":"%s","relay":%s,"engines":[' "$root" "$(cat "$root/bin.path")" "$(engine_bin "$root")" "$json"
	for i in $(seq 1 "$n"); do
		dir="$(engine_dir "$root" "$i")"
		[ $first = 1 ] || printf ','
		first=0
		printf '{"index":%d,"name":"koe-e1-%d","dataDir":"%s","socket":"%s","port":%s,"home":"%s","log":"%s","running":%s}' \
			"$i" "$i" "$dir/data" "$root/e$i.sock" "$(cat "$dir/port")" "$dir/home" "$dir/engine.log" \
			"$(running "$root" "$i" && echo true || echo false)"
	done
	printf ']}\n'
}

up() {
	local n=$1 root bin i port dir
	case "$n" in '' | *[!0-9]* | 0) die "usage: $0 up <n> (n ≥ 1)" ;; esac
	local ports=()
	if [ -n "${KOE_REAL_PORTS:-}" ]; then
		IFS=, read -r -a ports <<<"$KOE_REAL_PORTS"
		[ "${#ports[@]}" -ge "$n" ] || die "KOE_REAL_PORTS has ${#ports[@]} ports for $n engines"
		for port in "${ports[@]}"; do check_port "$port"; done
	fi
	if [ -n "${KOE_REAL_ROOT:-}" ]; then
		root="$KOE_REAL_ROOT"
		[ ! -e "$root" ] || die "$root exists already"
		mkdir -p "$root"
	else
		# Short: the socket's path must fit 104 bytes on macOS.
		root="$(mktemp -d /tmp/koe-e1-XXXX)"
	fi
	root="$(cd "$root" && pwd -P)"
	touch "$root/.koe-real-engines"
	echo "$n" >"$root/count"
	bin="$(bin_dir "$root")"
	echo "$bin" >"$root/bin.path"
	mkdir -p "$root/client"
	# A failure leaves nothing behind.
	trap 'down "$root" >/dev/null 2>&1 || true' EXIT
	# Before building: nothing of the user's engine, whatever the root.
	for i in $(seq 1 "$n"); do check_paths "$root/e$i.sock" "$(engine_dir "$root" "$i")/data"; done
	# check.sh already built these for this run. Standalone harnesses still build their own.
	[ "${KOE_REAL_BUILT_BIN:-}" = "$bin" ] || build "$bin"
	[ "${KOE_REAL_DERP:-}" != local ] || start_relay "$root"
	for i in $(seq 1 "$n"); do
		dir="$(engine_dir "$root" "$i")"
		mkdir -p "$dir"
		port="${ports[$((i - 1))]:-$(free_port)}"
		check_port "$port"
		echo "$port" >"$dir/port"
		start "$root" "$i"
	done
	trap - EXIT
	describe "$root"
}

pair() {
	local root=$1 i=$2
	need_engine "$root" "$i"
	running "$root" "$i" || die "engine $i is not running"
	HOME="$(engine_dir "$root" "$i")/home" "$(engine_bin "$root")" pair --json \
		--data-dir "$(engine_dir "$root" "$i")/data" --socket "$root/e$i.sock"
}

client() {
	local root=$1 i=$2
	shift 2
	need_engine "$root" "$i"
	HOME="$(engine_dir "$root" "$i")/home" KOECODE_CLIENT_DIR="$root/client" \
		"$(engine_bin "$root")" client "$@" --socket "$root/e$i.sock" --device-name "real-engines client"
}

down() {
	local root=$1 n i
	[ -f "$root/.koe-real-engines" ] || die "$root is not a root of this harness"
	n="$(cat "$root/count")"
	for i in $(seq 1 "$n"); do
		[ -d "$(engine_dir "$root" "$i")" ] && stop "$root" "$i"
	done
	stop_relay "$root"
	rm -rf "$root"
}

cmd="${1:-}"
[ -n "$cmd" ] && shift
case "$cmd" in
up)
	[ $# -eq 1 ] || die "usage: $0 up <n>"
	up "$1"
	;;
describe)
	[ $# -eq 1 ] || die "usage: $0 describe <root>"
	describe "$1"
	;;
start | stop | pair)
	[ $# -eq 2 ] || die "usage: $0 $cmd <root> <i>"
	"$cmd" "$1" "$2"
	;;
client)
	[ $# -ge 3 ] || die "usage: $0 client <root> <i> <args…>"
	client "$@"
	;;
down)
	[ $# -eq 1 ] || die "usage: $0 down <root>"
	down "$1"
	;;
build)
	bin="${KOECODE_BUILD_DIR:+$KOECODE_BUILD_DIR/real-engines/bin}"
	[ -n "$bin" ] || bin="$(mktemp -d /tmp/koe-e1-bin-XXXX)"
	build "$bin"
	echo "$bin"
	;;
*)
	sed -n '2,45p' "$0" | sed 's/^# \{0,1\}//'
	exit 2
	;;
esac
