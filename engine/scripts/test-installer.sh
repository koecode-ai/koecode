#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# The installer and service integration tests: the
# installer of packaging/ run against a local release site signed with a
# test key, on clean machines.
#
# Usage: scripts/test-installer.sh [linux] [nosystemd] [mac]
# With no argument it runs linux and nosystemd, plus mac on macOS.
#
#   linux      a Debian container with systemd as PID 1, polkit and an
#              unprivileged user (scripts/test-installer/Dockerfile), entered
#              with `su -l koe` (a real login session): the install (with
#              with a terminal, pairing finished by a client, reinstall
#              with a new version and without a terminal, --no-pair,
#              --no-service, tampered releases, no Ed25519-capable openssl
#              (it stops, unless --allow-unverified), curl pinned to https,
#              root) and the service (unit, enabled and active, linger,
#              `koecode status`, reinstall, uninstall twice, data kept,
#              linger refused by polkit, root).
#   nosystemd  the same image without systemd running:
#              `koecode service install` and the installer fail cleanly.
#   mac        the install and service on this Mac (it needs OpenSSL 3, Homebrew's openssl@3
#              too: with a test key the installer stops without it) with a
#              short temporary HOME, the engine
#              on a free port, the agent killed and brought back by launchd,
#              and uninstall; a trap boots the agent out and removes the
#              HOME even when a check fails, and launchd's gui/<uid> domain
#              and the real ~/Library/LaunchAgents are compared before and
#              after.
#
# Each part builds koecode at two test versions, makes a test Ed25519 key in a temporary folder (deleted at the
# end, never in the repository), publishes the release sites with
# `releasetool dev publish` (good and tampered ones) and serves them with
# `releasetool dev serve`. Nothing touches the real HOME, systemd or launchd
# agents of this machine.
#
# Environment:
#   KOECODE_BUILD_DIR         work folder parent (default: $TMPDIR); the
#                             binaries, sites and logs go to
#                             <it>/test-installer, kept for inspection.
#   KOE_INSTALL_TEST_ARCH     the containers' architecture, amd64 or arm64
#                             (default: Docker's). Use the native one: under
#                             Docker Desktop's emulation (amd64 on Apple
#                             silicon) systemd starts no user manager, so the
#                             service checks fail there.
#   KOE_INSTALL_TEST_KEEP=1   leave the containers running at the end.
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

# kept_all <before> <after>: every file listed before (one per line, sorted) is still listed after, and there was at
# least one. Uninstalling keeps the data; the engine may still write a file of its own while it stops.
kept_all() {
	[[ -n "$1" ]] || return 1
	[[ -z "$(comm -23 <(printf '%s\n' "$1") <(printf '%s\n' "$2"))" ]]
}

parts=("$@")
if [[ ${#parts[@]} -eq 0 ]]; then
	parts=(linux nosystemd)
	[[ "$(uname -s)" == Darwin ]] && parts+=(mac)
fi
for p in "${parts[@]}"; do
	case "$p" in
	linux | nosystemd | mac) ;;
	*)
		echo "test-installer.sh: unknown part $p (use linux, nosystemd and/or mac)" >&2
		exit 2
		;;
	esac
done

work_parent="${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}}"
mkdir -p "$work_parent/test-installer"
work="$(cd "$work_parent/test-installer" && pwd)"
logs="$work/logs"
rm -rf "$logs"
mkdir -p "$logs"

# Test versions: what `koecode version` of each build prints and what its
# manifest says.
V1=0.0.1-test.1
V2=0.0.1-test.2

image=koecode-test-installer
ctr_sd=koecode-test-installer-systemd
ctr_nosd=koecode-test-installer-nosystemd

key_dir=''
cleanups=()

on_exit() {
	local i
	for ((i = ${#cleanups[@]} - 1; i >= 0; i--)); do
		eval "${cleanups[$i]}" || true
	done
	[[ -n "$key_dir" ]] && rm -rf "$key_dir"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# ---------------------------------------------------------------------------
# Builds, key and sites.

releasetool="$work/bin/releasetool"
pub=''

build_tools() {
	section "releasetool and the test key"
	go build -o "$releasetool" ./tools/releasetool || die "cannot build tools/releasetool"
	key_dir="$(mktemp -d "${TMPDIR:-/tmp}/koecode-testkey.XXXXXX")" || die "no temporary folder"
	"$releasetool" dev keygen -dir "$key_dir" >/dev/null || die "releasetool dev keygen failed"
	pub="$(cat "$key_dir/test.pub")"
	echo "test key in $key_dir (removed at the end)"
}

# build_koecode <goos> <goarch> <version> <dist folder>
build_koecode() {
	local goos="$1" goarch="$2" v="$3" dist="$4" cgo=0
	[[ "$goos" == darwin ]] && cgo=1
	mkdir -p "$dist"
	GOOS="$goos" GOARCH="$goarch" CGO_ENABLED="$cgo" \
		go build -trimpath -ldflags "-s -w -X main.version=$v" \
		-o "$dist/koecode-$goos-$goarch" ./cmd/koecode ||
		die "cannot build koecode $v for $goos/$goarch"
}

# publish <site> <version> <dist> [tamper]
publish() {
	local args=(-key "$key_dir/test.key" -dist "$3" -out "$1" -version "$2")
	[[ -n "${4:-}" ]] && args+=(-tamper "$4")
	"$releasetool" dev publish "${args[@]}" >/dev/null 2>"$logs/publish.err" ||
		die "releasetool dev publish $* failed: $(cat "$logs/publish.err")"
}

TAMPERS=(sha256 size truncate signature wrongkey json channel drop)

# make_sites <goos> <goarch>: builds the two versions for one platform
# and writes the sites under $work/site-<goos>-<goarch>:
#   good/        V1
#   new/         V2
#   tamper-<t>/  V1 tampered with <t> (drop: without this platform)
# and the installer at its root.
make_sites() {
	local goos="$1" goarch="$2" t extra
	local d="$work/dist-$goos-$goarch" s="$work/site-$goos-$goarch"
	section "koecode $V1 and $V2 for $goos/$goarch, and the release sites"
	build_koecode "$goos" "$goarch" "$V1" "$d/v1"
	build_koecode "$goos" "$goarch" "$V2" "$d/v2"
	rm -rf "$s"
	mkdir -p "$s"
	cp packaging/install.sh "$s/"
	publish "$s/good" "$V1" "$d/v1"
	publish "$s/new" "$V2" "$d/v2"
	for t in "${TAMPERS[@]}"; do
		extra="$t"
		[[ "$t" == drop ]] && extra="drop=$goos-$goarch"
		publish "$s/tamper-$t" "$V1" "$d/v1" "$extra"
	done
	echo "sites in $s"
}

# ---------------------------------------------------------------------------
# Linux containers.

linux_ready=0
linux_prepare() {
	[[ "$linux_ready" == 1 ]] && return
	docker_arch KOE_INSTALL_TEST_ARCH
	make_sites linux "$arch"
	GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$work/bin-linux-$arch/releasetool" ./tools/releasetool ||
		die "cannot build releasetool for linux/$arch"
	section "image $image (linux/$arch)"
	docker build -q --platform "linux/$arch" -t "$image" scripts/test-installer >/dev/null ||
		die "docker build failed"
	linux_ready=1
}

SRV=http://127.0.0.1:18099

# start_container <name> <docker run args, image and command...>: a fresh
# container with the site and releasetool on /test (read only).
start_container() {
	local name="$1"
	shift
	docker rm -f "$name" >/dev/null 2>&1
	docker run -d --name "$name" --platform "linux/$arch" \
		-v "$work/site-linux-$arch:/test/site:ro" \
		-v "$work/bin-linux-$arch:/test/bin:ro" \
		"$@" >/dev/null || die "cannot start $name"
	if [[ "${KOE_INSTALL_TEST_KEEP:-}" != 1 ]]; then
		cleanups+=("docker rm -f $name >/dev/null 2>&1")
	fi
}

serve_in() {
	docker exec -d "$1" /test/bin/releasetool dev serve -dir /test/site -addr 127.0.0.1:18099
	local i
	for i in $(seq 1 50); do
		docker exec "$1" curl -fsS -o /dev/null "$SRV/install.sh" 2>/dev/null && return 0
		sleep 0.2
	done
	die "the release site does not answer in $1"
}

# The environment of every command of koe: the test key, English messages.
koe_env="export KOECODE_INSTALL_PUBKEY='@KEY@' LANG=C.UTF-8;"

# as_koe <container> <log name> <command>: runs <command> in a login
# session of koe (koe_login). Sets OUT and RC, and keeps the output in
# $logs/<log name>.log.
as_koe() { koe_login "$1" "$logs/$2.log" "${koe_env/@KEY@/$pub}" "$3"; }

# as_root <container> <command>: a command as root; sets OUT and RC.
as_root() { root_exec "$1" - "$2"; }

# Paths in koe's commands, expanded by koe's shell.
# shellcheck disable=SC2016
KC='$HOME/.local/bin/koecode'
# shellcheck disable=SC2016
UNIT='$HOME/.config/systemd/user/koecode.service'

# install_line <site> [installer args]: curl | sh as the README says.
install_line() {
	local site="$1"
	shift
	echo "curl -fsSL $SRV/install.sh | KOECODE_INSTALL_BASE=$SRV/$site sh -s -- $*"
}

# bin_state <container>: what ~/.local/bin holds (names, sizes, mtimes,
# SHA-256), to compare before and after a failed install.
bin_state() {
	as_root "$1" "cd /home/koe/.local/bin 2>/dev/null && ls -la --time-style=full-iso . && sha256sum koecode 2>/dev/null; true"
	printf '%s' "$OUT"
}

# engine_pids <container>: the pids of koe's engines, as root.
engine_pids() {
	as_root "$1" "pgrep -u koe -f 'koecode serve' || true"
	printf '%s' "$OUT"
}

wait_system() { wait_systemd "$1" - || die "systemd did not finish booting in $1 ($OUT)"; }

test_linux() {
	linux_prepare
	local c="$ctr_sd" out1 t0 t1 link i pid1 pid2 data_before data_after before after t

	section "linux/$arch with systemd: the install and the service"
	start_container "$c" --privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock "$image"
	wait_system "$c"
	serve_in "$c"

	as_root "$c" "loginctl show-user koe -p Linger 2>/dev/null || echo Linger=no"
	check "linger is off before the install" contains "$OUT" "Linger=no"

	# The client below pairs over the container's network, so the engine is
	# open to it, as a user turns it on (connections from the local network
	# are off by default; the install itself leaves the setting alone).
	as_koe "$c" local-network "mkdir -p \$HOME/.config/koecode && echo '{\"enabled\": true}' > \$HOME/.config/koecode/local-network.json"

	# One installer line, with a terminal
	# (script(1) gives it a pty; inside su, because `su -c` starts a new
	# session without a controlling terminal), up to the pairing; a client in the same
	# container pairs with the link, as the iPhone would, and the installer
	# ends.
	docker exec -i "$c" sh -c 'cat >/tmp/install1.sh; chmod 644 /tmp/install1.sh' \
		<<<"${koe_env/@KEY@/$pub} $(install_line good)"
	t0=$(date +%s)
	docker exec -d "$c" su -l koe -c "script -qfec 'sh /tmp/install1.sh' /tmp/install1.ts; echo \$? >/tmp/install1.rc"
	link=''
	for i in $(seq 1 240); do
		as_root "$c" "grep -ao 'koecode://pair[^[:space:]]*' /tmp/install1.ts 2>/dev/null | head -n1 | tr -d '\r'"
		if [[ -n "$OUT" ]]; then
			link="$OUT"
			break
		fi
		as_root "$c" "cat /tmp/install1.rc 2>/dev/null"
		[[ -n "$OUT" ]] && break
		sleep 0.25
	done
	t1=$(date +%s)
	check "with a terminal the installer opens the pairing (link, QR and PIN)" test -n "$link"
	as_koe "$c" status-1 "$KC status"
	check "koecode status answers while the pairing waits" test "$RC" = 0
	check "service active and status answering in under 60 s (took $((t1 - t0)) s)" test -n "$link" -a $((t1 - t0)) -lt 60
	if [[ -n "$link" ]]; then
		as_koe "$c" client-pair "$KC client pair '$link' --config-dir /tmp/koe-client --device-name test-installer"
		check "a client pairs with the installer's link" test "$RC" = 0
	fi
	for i in $(seq 1 40); do
		as_root "$c" "cat /tmp/install1.rc 2>/dev/null"
		[[ -n "$OUT" ]] && break
		sleep 0.25
	done
	check "the installer with a terminal ends with 0 after the pairing" test "$OUT" = 0
	as_root "$c" "cat /tmp/install1.ts"
	out1="$OUT"
	printf '%s\n' "$out1" >"$logs/install-1-tty.log"
	check "it verified the manifest signature with OpenSSL" contains "$out1" "Manifest signature: valid"
	check "it ran doctor before the service" contains "$out1" "Requirements (koecode doctor)"
	check "it shows the PIN" contains "$out1" "PIN"
	check "the pairing finished" contains "$out1" "Done: the KoeCode engine is installed."

	as_koe "$c" version-1 "test -x $KC && $KC version"
	check "\$HOME/.local/bin/koecode is executable and is the stable version $V1" contains "$OUT" "koecode $V1 "
	as_koe "$c" unit-1 "ls \$HOME/.config/systemd/user/; cat $UNIT"
	check "one unit, koecode.service, in ~/.config/systemd/user (2.1)" contains "$OUT" "koecode.service"
	check "the unit starts the absolute binary with serve" contains "$OUT" "ExecStart=/home/koe/.local/bin/koecode serve"
	check "the unit restarts the engine (Restart=always)" contains "$OUT" "Restart=always"
	as_koe "$c" enabled-1 "systemctl --user is-enabled koecode; systemctl --user is-active koecode"
	check "systemctl --user is-enabled and is-active say enabled and active" test "$OUT" = $'enabled\nactive'
	as_root "$c" "loginctl show-user koe -p Linger"
	check "linger is on after the install (2.2)" test "$OUT" = "Linger=yes"

	# Linger: with every session of koe closed, the user manager and the
	# engine stay (logind stops a user's manager 10 s after their last
	# session without linger).
	for i in $(seq 1 40); do
		# The user manager has a session of its own, of class manager.
		as_root "$c" "loginctl list-sessions --no-legend | awk '\$3 == \"koe\" && \$6 != \"manager\"' | wc -l"
		[[ "$OUT" == 0 ]] && break
		sleep 0.5
	done
	check "no login session of koe is open" test "$OUT" = 0
	as_root "$c" "loginctl list-sessions --no-legend"
	printf '%s\n' "$OUT" >"$logs/sessions.log"
	sleep 12
	as_root "$c" "systemctl is-active user@1000.service"
	check "koe's user manager keeps running with no session (linger)" test "$OUT" = active
	pid1="$(engine_pids "$c")"
	check "the engine runs with no session of koe" test -n "$pid1"

	# Reinstall with a new version, without a terminal (1.7, 2.5).
	as_koe "$c" install-2-notty "$(install_line new)"
	check "the reinstall without a terminal ends with 0" test "$RC" = 0
	check "without a terminal it says to pair with koecode pair (1.7)" contains "$OUT" "There is no terminal to pair from here"
	as_koe "$c" version-2 "$KC version"
	check "the binary is the new version $V2" contains "$OUT" "koecode $V2 "
	pid2="$(engine_pids "$c")"
	check "the service restarted the engine (pid $pid1 → $pid2)" test -n "$pid2" -a "$pid1" != "$pid2"
	as_root "$c" "readlink /proc/$pid2/exe"
	check "the running engine is the new binary" test "$OUT" = /home/koe/.local/bin/koecode
	as_koe "$c" status-2 "$KC status"
	check "koecode status answers after the reinstall" test "$RC" = 0
	# 1.10: no second unit, no staged binary, no temporary folder left (the
	# installer's mktemp -d is under /tmp).
	as_koe "$c" leftovers-2 "ls \$HOME/.config/systemd/user/ | grep -c koecode; ls -A \$HOME/.local/bin; find /tmp -mindepth 1 -maxdepth 1 -user koe -name 'tmp.*' | wc -l"
	check "after the reinstall: one unit, only koecode in ~/.local/bin, no temporary folder (1.10)" test "$OUT" = $'1\nkoecode\n0'

	# service install again (2.5).
	as_koe "$c" service-install-again "$KC service install"
	check "koecode service install again ends with 0" test "$RC" = 0
	as_koe "$c" units-again "ls \$HOME/.config/systemd/user/ | grep -c koecode; systemctl --user is-active koecode; $KC status >/dev/null && echo status-ok"
	check "still one unit, active, and status answers" test "$OUT" = $'1\nactive\nstatus-ok'
	check "the engine restarted again" test "$(engine_pids "$c")" != "$pid2"

	# Uninstall (2.6): data kept, linger kept, nothing left.
	as_root "$c" "cd /home/koe && find .config/koecode .local/state/koecode -type f 2>/dev/null | sort"
	data_before="$OUT"
	as_koe "$c" uninstall-1 "$KC service uninstall"
	check "koecode service uninstall ends with 0" test "$RC" = 0
	as_koe "$c" after-uninstall "test -e $UNIT && echo unit-left; systemctl --user is-enabled koecode 2>&1; systemctl --user is-active koecode 2>&1; true"
	check "the unit is gone, not enabled and not active" test "$(printf '%s' "$OUT" | grep -c -e unit-left -e '^enabled' -e '^active')" = 0
	check "no engine process is left" test -z "$(engine_pids "$c")"
	as_root "$c" "cd /home/koe && find .config/koecode .local/state/koecode -type f 2>/dev/null | sort"
	data_after="$OUT"
	check "the engine's data files are all still there after the uninstall" kept_all "$data_before" "$data_after"
	printf 'before:\n%s\nafter:\n%s\n' "$data_before" "$data_after" >"$logs/data-files.log"
	as_root "$c" "loginctl show-user koe -p Linger"
	check "the uninstall leaves linger on" test "$OUT" = "Linger=yes"
	as_koe "$c" uninstall-2 "$KC service uninstall"
	check "a second uninstall ends with 0 and says there was nothing to remove" \
		test "$RC" = 0 -a "$(contains "$OUT" "nothing to remove" && echo y)" = y

	# Tampered releases (1.3, 1.4): ~/.local/bin does not change and
	# no service is installed.
	before="$(bin_state "$c")"
	for t in "${TAMPERS[@]}"; do
		as_koe "$c" "tamper-$t" "$(install_line "tamper-$t")"
		after="$(bin_state "$c")"
		check "tampered ($t): the installer fails" test "$RC" != 0
		case "$t" in
		sha256) check "tampered ($t): it says the SHA-256 does not match" contains "$OUT" "the SHA-256 of the downloaded binary is not" ;;
		size | truncate) check "tampered ($t): it says the size does not match" contains "$OUT" "the downloaded binary has" ;;
		signature | wrongkey) check "tampered ($t): it says the signature is not valid" contains "$OUT" "the manifest signature is not valid" ;;
		json) check "tampered ($t): it says the manifest is not valid" contains "$OUT" "is not valid (" ;;
		channel) check "tampered ($t): it says the manifest is not valid" contains "$OUT" "is not valid (channel=another)" ;;
		drop) check "tampered ($t): it says there is no binary for linux-$arch" contains "$OUT" "has no binary for linux-$arch" ;;
		esac
		check "tampered ($t): ~/.local/bin did not change" test "$before" = "$after"
		as_koe "$c" "tamper-$t-unit" "test -e $UNIT && echo unit; ls -A \$HOME/.local/bin"
		check "tampered ($t): no unit and no leftover file in ~/.local/bin" test "$OUT" = koecode
	done
	check "tampered: no engine process" test -z "$(engine_pids "$c")"

	# 1.4, no Ed25519-capable tool: an openssl that cannot verify comes
	# first in the PATH. The installer fails closed: it stops and installs
	# nothing, and says how to go on.
	fake_openssl="mkdir -p /tmp/koe-fake && printf '#!/bin/sh\nexit 1\n' >/tmp/koe-fake/openssl && chmod 755 /tmp/koe-fake/openssl && export PATH=/tmp/koe-fake:\$PATH"
	before="$(bin_state "$c")"
	as_koe "$c" no-openssl "$fake_openssl && $(install_line good --no-service)"
	after="$(bin_state "$c")"
	check "no capable openssl: the installer fails" test "$RC" != 0
	check "no capable openssl: it says the signature cannot be verified" contains "$OUT" "No OpenSSL able to verify Ed25519"
	check "no capable openssl: it names the way out (--allow-unverified)" contains "$OUT" "run it again with --allow-unverified"
	check "no capable openssl: ~/.local/bin did not change" test "$before" = "$after"
	# With --allow-unverified it installs on SHA-256 and size only, so a bad
	# signature is not caught, and it says so.
	as_koe "$c" no-openssl-allowed "$fake_openssl && $(install_line tamper-signature --no-service --allow-unverified)"
	check "no capable openssl, --allow-unverified: it installs with SHA-256 and size only" test "$RC" = 0
	check "no capable openssl, --allow-unverified: it says so in a line" contains "$OUT" "the manifest signature is not verified (--allow-unverified)"
	as_koe "$c" version-3 "$KC version"
	check "no capable openssl, --allow-unverified: the binary is $V1" contains "$OUT" "koecode $V1 "
	# The option never skips a signature it can verify.
	as_koe "$c" allowed-bad-signature "$(install_line tamper-signature --no-service --allow-unverified)"
	check "--allow-unverified with OpenSSL 3: a bad signature still fails" test "$RC" != 0
	check "--allow-unverified with OpenSSL 3: it says the signature is not valid" contains "$OUT" "the manifest signature is not valid"
	# curl never leaves https: the installer, run against an https site
	# that does not answer, with a curl first in the PATH that records its
	# arguments.
	as_koe "$c" curl-proto "curl -fsSL -o /tmp/koe-install.sh $SRV/install.sh && mkdir -p /tmp/koe-curl && printf '#!/bin/sh\necho \"\$*\" >>/tmp/koe-curl/args\nexec /usr/bin/curl \"\$@\"\n' >/tmp/koe-curl/curl && chmod 755 /tmp/koe-curl/curl && rm -f /tmp/koe-curl/args && export PATH=/tmp/koe-curl:\$PATH && KOECODE_INSTALL_BASE=https://127.0.0.1:9 sh /tmp/koe-install.sh --no-service; cat /tmp/koe-curl/args"
	check "an https download pins curl to https, redirects included" contains "$OUT" "--proto =https --proto-redir =https -fsSL --retry 2 -o"

	# --no-service (1.8).
	as_koe "$c" no-service "$(install_line new --no-service)"
	check "--no-service ends with 0" test "$RC" = 0
	check "--no-service prints the next steps (service install, pair)" \
		test "$(contains "$OUT" "service install" && contains "$OUT" " pair" && echo y)" = y
	check "--no-service does not run doctor nor pair" \
		test "$(contains "$OUT" "Requirements (koecode doctor)" || contains "$OUT" "Pairing (" || echo y)" = y
	as_koe "$c" no-service-check "$KC version; test -e $UNIT && echo unit; true"
	check "--no-service installs $V2 and no unit" \
		test "$(contains "$OUT" "koecode $V2 " && ! contains "$OUT" unit && echo y)" = y
	check "--no-service starts no engine" test -z "$(engine_pids "$c")"

	# --no-pair.
	as_koe "$c" no-pair "curl -fsSL $SRV/install.sh | KOECODE_INSTALL_BASE=$SRV/new sh -s -- --no-pair"
	check "--no-pair ends with 0" test "$RC" = 0
	check "--no-pair installs the latest version" contains "$OUT" "Latest version: $V2"
	check "--no-pair says to pair later" contains "$OUT" "Pair the iPhone whenever you want with"
	as_koe "$c" no-pair-check "$KC version; systemctl --user is-active koecode; $KC status >/dev/null && echo status-ok"
	check "--no-pair: $V2 is installed and running" \
		test "$(contains "$OUT" "koecode $V2 " && contains "$OUT" $'active\nstatus-ok' && echo y)" = y
	as_koe "$c" uninstall-no-pair "$KC service uninstall"
	check "uninstall after --no-pair" test "$RC" = 0

	# Linger refused by polkit (2.3): the service is installed and active,
	# the exact command is printed, exit 0.
	as_root "$c" "loginctl disable-linger koe && mkdir -p /etc/polkit-1/rules.d && printf '%s\n' 'polkit.addRule(function(action, subject) {' '  if (action.id == \"org.freedesktop.login1.set-self-linger\") return polkit.Result.NO;' '});' >/etc/polkit-1/rules.d/00-koecode-test.rules && sleep 1"
	as_koe "$c" linger-denied "$KC service install"
	check "linger refused: service install ends with 0" test "$RC" = 0
	check "linger refused: it prints sudo loginctl enable-linger koe" contains "$OUT" "sudo loginctl enable-linger koe"
	as_koe "$c" linger-denied-check "systemctl --user is-active koecode"
	check "linger refused: the service is active" test "$OUT" = active
	as_root "$c" "loginctl show-user koe -p Linger"
	check "linger refused: linger stays off" test "$OUT" = "Linger=no"
	as_koe "$c" uninstall-3 "$KC service uninstall"
	as_root "$c" "rm -f /etc/polkit-1/rules.d/00-koecode-test.rules"

	# Root (1.6, 2.8).
	as_root "$c" "curl -fsSL $SRV/install.sh | KOECODE_INSTALL_BASE=$SRV/good KOECODE_INSTALL_PUBKEY='$pub' sh; echo \"[exit \$?]\"; ls /root/.local/bin 2>&1"
	printf '%s\n' "$OUT" >"$logs/root-installer.log"
	check "as root the installer refuses and installs nothing" \
		test "$(contains "$OUT" "Do not run the installer as root" && contains "$OUT" "[exit 1]" && contains "$OUT" "No such file" && echo y)" = y
	as_root "$c" "/home/koe/.local/bin/koecode service install; echo \"[exit \$?]\""
	printf '%s\n' "$OUT" >"$logs/root-service.log"
	check "as root service install refuses" \
		test "$(contains "$OUT" "not root" && ! contains "$OUT" "[exit 0]" && echo y)" = y

	# Spanish: the language rule of the binary.
	as_koe "$c" spanish "export LANG=es_ES.UTF-8; $(install_line tamper-sha256)"
	check "with LANG=es the installer speaks Spanish" contains "$OUT" "Verificación fallida"
}

test_nosystemd() {
	linux_prepare
	local c="$ctr_nosd"
	section "linux/$arch without systemd: scenario 2.4"
	start_container "$c" --user koe --entrypoint sleep "$image" infinity
	serve_in "$c"

	# The engine copied by hand, as the scenario says.
	docker cp "$work/dist-linux-$arch/v1/koecode-linux-$arch" "$c:/tmp/koecode" >/dev/null
	RC=0
	OUT="$(docker exec "$c" sh -c 'mkdir -p $HOME/bin && cp /tmp/koecode $HOME/bin/koecode && LANG=C.UTF-8 $HOME/bin/koecode service install' 2>&1)" || RC=$?
	printf '%s\n[exit %s]\n' "$OUT" "$RC" >"$logs/nosystemd-service.log"
	check "no systemd: service install fails" test "$RC" != 0
	check "no systemd: it explains the cause" contains "$OUT" "there is no systemd user manager"
	check "no systemd: it gives the alternative, koecode serve" contains "$OUT" "koecode serve"
	RC=0
	OUT="$(docker exec "$c" sh -c 'test -e $HOME/.config/systemd/user/koecode.service && echo unit; ls -A $HOME/.config/systemd/user 2>/dev/null; true' 2>&1)"
	check "no systemd: no unit file nor folder is left" test -z "$OUT"

	# The installer there: the binary is installed, the service step fails,
	# the installer says what to do and ends with non-zero.
	RC=0
	OUT="$(docker exec "$c" sh -c "export LANG=C.UTF-8 KOECODE_INSTALL_PUBKEY='$pub'; $(install_line good)" 2>&1)" || RC=$?
	printf '%s\n[exit %s]\n' "$OUT" "$RC" >"$logs/nosystemd-installer.log"
	check "no systemd: the installer ends with non-zero" test "$RC" != 0
	check "no systemd: the installer says the service failed and how to retry" contains "$OUT" "Could not install the service"
	OUT="$(docker exec "$c" sh -c '$HOME/.local/bin/koecode version' 2>&1)"
	check "no systemd: the binary is installed" contains "$OUT" "koecode $V1 "
}

# ---------------------------------------------------------------------------
# macOS.

LABEL=ai.koecode.standalone

# free_port: a TCP port nobody listens on, from 18700.
free_port() {
	local p
	for p in $(seq "${1:-18700}" 18999); do
		if ! listening "$p"; then
			echo "$p"
			return 0
		fi
	done
	return 1
}

# listening <port>: something accepts connections on 127.0.0.1:<port>.
listening() { nc -z 127.0.0.1 "$1" >/dev/null 2>&1; }

# launchd_pid: the pid launchd reports for the agent (the first "pid ="
# line: launchctl print nests other ones).
launchd_pid() {
	launchctl print "gui/$(id -u)/$LABEL" 2>/dev/null | awk '$1 == "pid" && $2 == "=" { print $3; exit }'
}

test_mac() {
	[[ "$(uname -s)" == Darwin ]] || die "the mac part runs on macOS"
	local uid domain h srv_port port srv_pid domain_before domain_after real_before real_after
	local pid1 pid2 i kc data_before data_after plist
	uid="$(id -u)"
	domain="gui/$uid"
	local goarch
	goarch="$(uname -m)"
	[[ "$goarch" == x86_64 ]] && goarch=amd64
	# Under Rosetta the installer picks arm64.
	[[ "$(sysctl -n sysctl.proc_translated 2>/dev/null)" == 1 ]] && goarch=arm64
	make_sites darwin "$goarch"

	section "macOS: install and service with a temporary HOME"
	if launchctl print "$domain/$LABEL" >/dev/null 2>&1; then
		bad "an agent $LABEL is already loaded in $domain: the test does not touch it"
		return
	fi
	domain_before="$(launchctl print "$domain" | grep -c "$LABEL")"
	real_before="$(ls -la "$HOME/Library/LaunchAgents" 2>&1)"

	# A short HOME: the engine's socket path must fit.
	h="$(mktemp -d /tmp/kcm.XXXXXX)" || die "no temporary HOME"
	plist="$h/Library/LaunchAgents/$LABEL.plist"
	kc="$h/.local/bin/koecode"
	srv_port="$(free_port 18700)" || die "no free port"
	"$releasetool" dev serve -dir "$work/site-darwin-$goarch" -addr "127.0.0.1:$srv_port" >"$logs/mac-serve.log" 2>&1 &
	srv_pid=$!
	# The trap: boot the agent out (it is ours: none was loaded before),
	# stop the server, kill any engine of the temporary HOME, remove it.
	cleanups+=("launchctl bootout $domain/$LABEL >/dev/null 2>&1; kill $srv_pid 2>/dev/null; pkill -f '$h/.local/bin/koecode' 2>/dev/null; rm -rf '$h'")
	for i in $(seq 1 50); do
		curl -fsS -o /dev/null "http://127.0.0.1:$srv_port/install.sh" 2>/dev/null && break
		sleep 0.1
	done
	port="$(free_port $((srv_port + 1)))" || die "no free port"

	# mac_run <log name> <command>: runs <command> with the temporary HOME,
	# no XDG folders, English, the test key; sets OUT and RC.
	mac_run() {
		RC=0
		OUT="$(env -u XDG_CONFIG_HOME -u XDG_STATE_HOME -u XDG_DATA_HOME -u XDG_CACHE_HOME \
			HOME="$h" LANG=C.UTF-8 LC_ALL= LC_MESSAGES= KOECODE_INSTALL_PUBKEY="$pub" \
			sh -c "$2" </dev/null 2>&1)" || RC=$?
		printf '$ %s\n%s\n[exit %s]\n' "$2" "$OUT" "$RC" >"$logs/$1.log"
	}

	# 4.1: install with --listen to a free port.
	mac_run mac-install "curl -fsSL http://127.0.0.1:$srv_port/install.sh | KOECODE_INSTALL_BASE=http://127.0.0.1:$srv_port/good sh -s -- --listen 127.0.0.1:$port --no-pair"
	check "mac: the installer ends with 0" test "$RC" = 0
	mac_run mac-version "'$kc' version"
	check "mac: \$HOME/.local/bin/koecode is the darwin binary $V1" contains "$OUT" "koecode $V1 (darwin/"
	check "mac: the plist is in \$HOME/Library/LaunchAgents" test -f "$plist"
	OUT="$(launchctl print "$domain/$LABEL" 2>&1)"
	printf '%s\n' "$OUT" >"$logs/mac-launchctl-print.log"
	check "mac: launchctl print $domain/$LABEL shows it running" contains "$OUT" "state = running"
	check "mac: the agent runs the temporary HOME's binary" contains "$OUT" "$kc"
	mac_run mac-status "'$kc' status"
	check "mac: koecode status answers (with that HOME)" test "$RC" = 0
	check "mac: the engine listens on 127.0.0.1:$port" listening "$port"

	# 4.2: kill the engine; launchd starts it again.
	pid1="$(launchd_pid)"
	OUT="$( [[ -n "$pid1" ]] && ps -p "$pid1" -o command= 2>/dev/null)"
	check "mac: launchd's pid ($pid1) is the engine of the temporary HOME" contains "$OUT" "$kc serve"
	# Only that process is killed, never another one.
	[[ -n "$pid1" ]] && contains "$OUT" "$kc serve" && kill -9 "$pid1"
	pid2=''
	for i in $(seq 1 60); do
		pid2="$(launchd_pid)"
		if [[ -n "$pid2" && "$pid2" != "$pid1" ]]; then
			mac_run mac-status-2 "'$kc' status"
			[[ "$RC" == 0 ]] && break
		fi
		sleep 0.25
	done
	check "mac: launchd started the engine again after kill -9 (pid $pid1 → $pid2)" test -n "$pid2" -a "$pid2" != "$pid1"
	check "mac: koecode status answers after the restart" test "$RC" = 0

	# 4.3: uninstall; the data stays, nothing left in launchd.
	data_before="$(cd "$h" && find Library/Application\ Support .config .local/state -type f 2>/dev/null | grep -v '/LaunchAgents/' | sort)"
	mac_run mac-uninstall "'$kc' service uninstall"
	check "mac: service uninstall ends with 0" test "$RC" = 0
	check "mac: the agent is no longer in launchd" bash -c "! launchctl print $domain/$LABEL >/dev/null 2>&1"
	check "mac: the plist is gone" test ! -e "$plist"
	check "mac: no engine of the temporary HOME is left" bash -c "! pgrep -f '$kc' >/dev/null"
	data_after="$(cd "$h" && find Library/Application\ Support .config .local/state -type f 2>/dev/null | grep -v '/LaunchAgents/' | sort)"
	printf 'before:\n%s\nafter:\n%s\n' "$data_before" "$data_after" >"$logs/mac-data-files.log"
	check "mac: the engine's data files are all still there after the uninstall" kept_all "$data_before" "$data_after"
	mac_run mac-uninstall-2 "'$kc' service uninstall"
	check "mac: a second uninstall ends with 0 (nothing to remove)" \
		test "$(test "$RC" = 0 && contains "$OUT" "nothing to remove" && echo y)" = y

	# launchd's domain and the real LaunchAgents are untouched.
	domain_after="$(launchctl print "$domain" | grep -c "$LABEL")"
	real_after="$(ls -la "$HOME/Library/LaunchAgents" 2>&1)"
	check "mac: launchctl print $domain has no $LABEL, before ($domain_before) and after ($domain_after)" \
		test "$domain_before" = 0 -a "$domain_after" = 0
	check "mac: the real ~/Library/LaunchAgents did not change" test "$real_before" = "$real_after"
}

# ---------------------------------------------------------------------------

command -v go >/dev/null 2>&1 || die "go is not installed"
build_tools
for p in "${parts[@]}"; do
	case "$p" in
	linux) test_linux ;;
	nosystemd) test_nosystemd ;;
	mac) test_mac ;;
	esac
done

summary "(logs in $logs)"
