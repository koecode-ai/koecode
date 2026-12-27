#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# shellcheck disable=SC2016,SC2088 # jq programs go in single quotes, and the ~ of a command run in the container expands in its shell (as_koe_nologin).
# The end-to-end test on Linux: from a clean Linux machine to
# a session driven from `koecode client`, with the pieces as they are
# published: the installer, the systemd user service, the signed updates
# with their rollback and the alerts through the push relay.
#
# Usage: scripts/test-linux-e2e.sh
#
#   setup  a test Ed25519 key made with `releasetool keygen` in a temporary
#          folder outside the repository (removed at the end); the versions
#          A, B and C built for linux with -tags koecode_testkey and that key
#          (C stamped with updater.testFault=hang: it never listens, so it
#          never confirms the update marker); each published with
#          packaging/publish.sh --dry-run --test-key --from-dist into a
#          release folder on this Mac, served over HTTP by `releasetool dev
#          serve` (the containers reach it as host.docker.internal); A is
#          published at the start;
#   1      a new container of scripts/test-linux-e2e/Dockerfile (systemd as PID 1,
#          the unprivileged user koe) and a new volume for its home: no
#          koecode and no engine data before the install;
#   2      koe, in a login session (su -l: pam_systemd, as SSH would), runs
#          `curl -fsSL <server>/install.sh | sh` pointed at the local server
#          and the test key: ~/.local/bin/koecode says A, the signature and
#          SHA-256 were checked and the installer says how to pair;
#   3      the unit is enabled and active, Linger=yes and `koecode status`
#          answers; after `docker restart`, with no login session of koe,
#          the engine is active again and answers;
#   4      `koecode doctor` with the engine running: no failure of a
#          requirement the image meets;
#   5      the fake claude of the repository (internal/testutil/fakeclaude)
#          installed as /usr/local/bin/claude, the engine's update base set
#          to the local server (~/.config/koecode/update.json); `koecode
#          pair` in the container and `koecode client pair` on this Mac
#          with the link rewritten to the published port; `koecode client
#          engines` and `koecode devices list` list each other;
#   6      over TCP+mTLS from this Mac: a project, a session, `send --wait`
#          with a permission answered from the Mac, `history`;
#   7      B published; `koecode update` with the engine idle: B runs,
#          confirms (no marker, no copy of A left), the session is still
#          there and the Mac's client drives it without pairing again;
#   8      C published; B's periodic check (every 5 s, updater.testCheck)
#          applies it; C never listens and its watchdog gives B back within
#          60 s plus a margin of 30 s; the rollback is recorded with its
#          reason, B's later checks hold C (no loop) and the Mac drives one
#          more turn;
#   9      the simulated push relay (tools/pushrelaysim, its address
#          stamped into the builds as pushrelay.testRelayURL): the made-up
#          iPhone's APNs token and keys registered with device.register_push
#          from the Mac's client; a prompt sent with no client left
#          connected makes the agent ask a permission: the engine's alert
#          (reason permission, with the session and the request that
#          permission.answer needs) reaches the simulated iPhone, encrypted
#          to its keys, through the relay; once the permission is answered
#          from the Mac, its withdrawal (PushResolved) follows with the same
#          id;
#   and    no private key, APNs token, auth secret, token of Claude or
#          local path in the evidence.
#
# Every run makes a new container and a new volume and removes them at the
# end, also when a check fails (trap); it never touches the box of
# scripts/docker-engine.sh nor the Mac's engine. The evidence goes to
# <work>/evidence (rewritten on every run), without the private key, local
# paths of this Mac or tokens, so it can be shared.
#
# Needs Docker (Desktop on the Mac, with privileged containers: systemd as
# PID 1 needs them), go, jq, curl and perl.
#
# Environment:
#   KOECODE_BUILD_DIR       work folder parent (default: $TMPDIR); builds,
#                           the release folder, the evidence and the full
#                           logs go to <it>/linux-e2e, kept for inspection.
#   KOE_LINUX_E2E_ARCH        the container's architecture, amd64 or arm64
#                           (default: Docker's, the native one; under
#                           emulation systemd starts no user manager).
#   KOE_LINUX_E2E_KEEP=1      leave the container, its volume and the server
#                           running at the end.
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

[[ $# -eq 0 ]] || die "no arguments (see the header)"
for c in docker go jq curl; do
	command -v "$c" >/dev/null 2>&1 || die "$c is not installed"
done

started=$SECONDS
started_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

work_parent="${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}}"
mkdir -p "$work_parent/linux-e2e" || die "cannot create $work_parent/linux-e2e"
work="$(cd "$work_parent/linux-e2e" && pwd)"
# Everything of a previous run goes; the folder is ours.
rm -rf "${work:?}"/*
logs="$work/logs"
site="$work/site"
mkdir -p "$logs" "$site" "$work/bin" "$work/dist" "$work/stage"

out="$work/evidence"
mkdir -p "$out"
CHECK_LOG="$out/checks.txt"

exec > >(tee "$logs/console.log") 2>&1

# The test versions: A is installed, B is a good update, C never confirms
# the update marker (the rollback of scenario 8).
VA=v0.9.1
VB=v0.9.2
VC=v0.9.3

image=koecode-linux-e2e
base_image=debian:stable-slim
run_id="$(date +%s)-$$"
ctr="koecode-linux-e2e-$run_id"
vol="koecode-linux-e2e-home-$run_id"

key_dir=''
server_pid=''
pr_pid=''
send_pid=''
pr_token=''
pr_auth=''

# lacks <text> <needle>: the text does not have the needle.
lacks() { [[ "$1" != *"$2"* ]]; }
# jqt <filter>: jq -e on stdin, quiet: true when the filter yields true.
jqt() { jq -e "$@" >/dev/null 2>&1; }

# other_pid <pgrep -a line> <pid>: the line names a process, not that pid.
other_pid() {
	local p="${1%% *}"
	[[ -n "$p" && "$p" != "$2" ]]
}
now_ms() { perl -MTime::HiRes=time -e 'printf "%d\n", time*1000'; }
# ms_to_s <milliseconds>: seconds with one decimal.
ms_to_s() { awk -v m="$1" 'BEGIN { printf "%.1f", m / 1000 }'; }
# doctor_line_ok <doctor output> <check name>: the check's line is there
# and is not a failure.
doctor_line_ok() {
	local line
	line="$(grep -E "^\[[a-zA-Z]+\] +$2: " <<<"$1" | head -1)"
	[[ -n "$line" && "$line" != "[FAIL]"* ]]
}
# doctor_only_agent_fails <doctor output>: every failure is the agent
# CLI's («agents: none found»).
doctor_only_agent_fails() {
	! grep -E '^\[FAIL\]' <<<"$1" | grep -v -q -E '^\[FAIL\] +agents: '
}

on_exit() {
	local rc=$?
	if [[ "${KOE_LINUX_E2E_KEEP:-}" == 1 ]]; then
		echo "test-linux-e2e.sh: kept container $ctr, volume $vol and the server (pid ${server_pid:-none})" >&2
	else
		docker rm -f "$ctr" >/dev/null 2>&1
		docker volume rm -f "$vol" >/dev/null 2>&1
		[[ -n "$server_pid" ]] && kill "$server_pid" 2>/dev/null
		[[ -n "$pr_pid" ]] && kill "$pr_pid" 2>/dev/null
	fi
	[[ -n "$send_pid" ]] && kill "$send_pid" 2>/dev/null
	[[ -n "$key_dir" ]] && rm -rf "$key_dir"
	exit "$rc"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# sed_re <text>: the text as a sed regular expression (with # as the
# delimiter), its special characters escaped.
sed_re() { printf '%s' "$1" | sed -e 's/[]\/$*.^[#]/\\&/g'; }

# scrub: stdin without this Mac's paths (the repository, the work folder,
# the home), so the evidence can be published.
scrub() {
	local s=(-e "s#$work#<work>#g" -e "s#$root#<repo>#g" -e "s#$HOME#<home>#g")
	[[ -n "$key_dir" ]] && s+=(-e "s#$key_dir#<key-dir>#g")
	# The simulated iPhone's token and auth secret, and a pairing link's
	# one-time token.
	[[ -n "$pr_token" ]] && s+=(-e "s#$pr_token#<apns-token>#g")
	[[ -n "$pr_auth" ]] && s+=(-e "s#$(sed_re "$pr_auth")#<auth-secret>#g")
	s+=(-e 's#\([?&]t=\)[^&[:space:]"]*#\1<token>#g')
	sed "${s[@]}"
}

# evidence <file> <title>: appends stdin, scrubbed, to <work>/evidence/<file>
# under a title.
evidence() {
	{
		printf '### %s\n' "$2"
		scrub
		printf '\n'
	} >>"$out/$1"
}

# ---------------------------------------------------------------------------
# Setup: tools, the test key, the three versions and the release folder.

docker_arch KOE_LINUX_E2E_ARCH

section "tools and the test key"
go build -o "$work/bin/releasetool" ./tools/releasetool || die "cannot build tools/releasetool"
rt="$work/bin/releasetool"
key_dir="$(mktemp -d "${TMPDIR:-/tmp}/koecode-linux-e2e-key.XXXXXX")" || die "no temporary folder"
"$rt" keygen -out "$key_dir" >"$logs/keygen.log" 2>&1 || die "releasetool keygen failed: $(cat "$logs/keygen.log")"
key="$key_dir/release.key"
pub="$("$rt" pubkey -key "$key")" || die "releasetool pubkey failed"
echo "test key outside the repository (removed at the end); public half $pub"

# The simulated push relay (scenario 9), started before the builds: its
# address is stamped into the test builds (pushrelay.testRelayURL). It makes
# up one iPhone, whose APNs token and keys it writes into the key's folder
# (outside the repository); they never reach the evidence (secrets_check).
go build -o "$work/bin/pushrelaysim" ./tools/pushrelaysim || die "cannot build tools/pushrelaysim"
pr_secrets="$key_dir/push.json"
"$work/bin/pushrelaysim" -addr 127.0.0.1:0 -secrets "$pr_secrets" >"$logs/pushrelaysim.log" 2>&1 &
pr_pid=$!
pr_port=''
for _ in $(seq 1 50); do
	pr_port="$(sed -n 's#^serving on http://127\.0\.0\.1:\([0-9]*\)$#\1#p' "$logs/pushrelaysim.log" | head -1)"
	[[ -n "$pr_port" ]] && break
	sleep 0.1
done
[[ -n "$pr_port" ]] || die "pushrelaysim did not start: $(cat "$logs/pushrelaysim.log")"
pr_mac="http://127.0.0.1:$pr_port"
pr_srv="http://host.docker.internal:$pr_port"
pr_token="$(jq -r .token "$pr_secrets")"
pr_auth="$(jq -r .auth "$pr_secrets")"
pr_audience="$(jq -r .audience "$pr_secrets")"
echo "simulated push relay on $pr_mac (from the container: $pr_srv)"

# The Mac's koecode (koecode client) and the fake claude of the repository
# for the container's architecture (scenario 5).
go build -o "$work/bin/koecode" ./cmd/koecode || die "cannot build koecode for this Mac"
koe_mac="$work/bin/koecode"
GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$work/bin/fakeclaude-linux" ./internal/testutil/fakeclaude ||
	die "cannot build fakeclaude for linux/$arch"

# build_version <tag> [extra -X flags]: koecode <tag> for linux/amd64 and
# linux/arm64 with the koecode_testkey tag, trusting the test key.
build_version() {
	local tag="$1" extra="-X koecode.ai/engine/internal/pushrelay.testRelayURL=$pr_srv -X koecode.ai/engine/internal/pushrelay.testRelayAudience=$pr_audience${2:+ $2}"
	KOE_VERSION="$tag" KOE_DIST_DIR="$work/dist/$tag" KOE_BUILD_TAGS=koecode_testkey \
		KOE_EXTRA_LDFLAGS="-X koecode.ai/engine/internal/updater.testKey=$pub $extra" \
		scripts/build.sh linux >"$logs/build-$tag.log" 2>&1 ||
		die "cannot build $tag: see $logs/build-$tag.log"
	echo "built $tag (linux/amd64, linux/arm64) with $extra"
}

section "the versions A ($VA), B ($VB) and C ($VC), test builds"
build_version "$VA"
# B checks the channel every 5 s (updater.testCheck): after C is rolled
# back, its checks show that C is held and not applied again (scenario 8).
build_version "$VB" "-X koecode.ai/engine/internal/updater.testCheck=5s"
build_version "$VC" "-X koecode.ai/engine/internal/updater.testFault=hang"

# publish_version <tag>: packaging/publish.sh stages <tag> with the
# test key from the binaries already built, as a dry run (no S3, no
# CloudFront), and its uploads are copied into the served folder in the
# order publish.sh lists them: binaries, then the manifests, then
# install*.sh.
publish_version() {
	local tag="$1" stage="$work/stage/$1" f
	section "publishing $tag into the local release folder (publish.sh --dry-run --test-key)"
	if ! packaging/publish.sh --dry-run --test-key --key "$key" --from-dist "$work/dist/$tag" \
		--site "$stage" "$tag" >"$logs/publish-$tag.log" 2>&1; then
		tail -20 "$logs/publish-$tag.log" >&2
		die "publish.sh $tag failed: see $logs/publish-$tag.log"
	fi
	mkdir -p "$site/releases/$tag"
	cp "$stage/releases/$tag"/* "$site/releases/$tag/"
	for f in stable.json stable.json.sig install.sh; do
		cp "$stage/$f" "$site/$f.tmp" && mv -f "$site/$f.tmp" "$site/$f"
	done
	grep -E '^(==>|upload|invalidate|    )' "$logs/publish-$tag.log" | evidence 00-publish.txt "packaging/publish.sh --dry-run --test-key --key <test key> --from-dist <dist>/$tag --site <stage> $tag"
	check "$tag: publish.sh staged it and stable.json announces it" \
		same "$(jq -r .version "$site/stable.json")" "$tag"
}

publish_version "$VA"

section "the release folder served over HTTP from this Mac"
"$work/bin/releasetool" dev serve -dir "$site" -addr 127.0.0.1:0 >"$logs/serve.log" 2>&1 &
server_pid=$!
port=''
for _ in $(seq 1 50); do
	port="$(sed -n 's#^serving .* on http://127\.0\.0\.1:\([0-9]*\)$#\1#p' "$logs/serve.log" | head -1)"
	[[ -n "$port" ]] && break
	sleep 0.1
done
[[ -n "$port" ]] || die "releasetool dev serve did not start: $(cat "$logs/serve.log")"
srv_mac="http://127.0.0.1:$port"
# The containers reach this Mac's loopback as host.docker.internal.
srv="http://host.docker.internal:$port"
curl -fsS -o /dev/null "$srv_mac/stable.json" || die "the release folder does not answer on $srv_mac"
echo "served on $srv_mac (from the container: $srv)"

{
	echo "date: $started_at"
	echo "commit: $(git rev-parse --short HEAD)$(git diff --quiet HEAD -- . 2>/dev/null || echo ' (with local changes)')"
	echo "architecture: linux/$arch"
	echo "versions: A $VA, B $VB, C $VC (C: updater.testFault=hang)"
	echo "builds: scripts/build.sh linux with KOE_BUILD_TAGS=koecode_testkey and -X updater.testKey=<public half>"
	echo "test key: public half $pub (the private half lives in a temporary folder outside the repository, removed at the end)"
	echo "release folder: served by releasetool dev serve on the Mac; from the container $srv"
	echo "push relay: the simulated one (tools/pushrelaysim) on the Mac; from the container $pr_srv, stamped into the builds as pushrelay.testRelayURL"
	echo "claude: the fake of the repository (internal/testutil/fakeclaude), installed in the container as claude"
} | evidence 00-setup.txt "The test's setup"

# ---------------------------------------------------------------------------
# The clean machine.

# as_root <log name> <command>: a command as root in the container; OUT is
# its output (stdout and stderr), RC its exit code.
as_root() {
	local name="$1"
	shift
	root_exec "$ctr" "$logs/$name.log" "$*" $'# whoami: root\n'
}

# The environment of koe's commands: the local server and the test key,
# English messages.
koe_env="export KOECODE_INSTALL_BASE='$srv' KOECODE_INSTALL_PUBKEY='$pub' LANG=C.UTF-8;"

# as_koe <log name> <command>: <command> in a login session of koe (su -l:
# pam_systemd starts its user manager, as an SSH login would), without a
# terminal. Sets OUT and RC.
as_koe() {
	local name="$1"
	shift
	koe_login "$ctr" "$logs/$name.log" "$koe_env" "$*" $'# whoami: koe (su -l, a login session)\n'
}

# as_koe_nologin <log name> <command>: <command> as koe with no login
# session at all (docker exec -u: no PAM), talking to koe's user manager on
# its bus; how the engine is checked after the restart. Sets OUT and RC.
as_koe_nologin() {
	local name="$1"
	shift
	container_exec "$logs/$name.log" $'# whoami: koe (docker exec -u koe, no login session)\n' "$*" \
		-u koe -w /home/koe -e HOME=/home/koe -e USER=koe -e LANG=C.UTF-8 \
		-e XDG_RUNTIME_DIR=/run/user/1000 -e DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus \
		-e PATH=/home/koe/.local/bin:/usr/local/bin:/usr/bin:/bin \
		"$ctr" sh -c "$*"
}

# keep <evidence file> <log name>: the log of a command, into the evidence.
keep() { evidence "$1" "$2" <"$logs/$2.log"; }

# wait_system <log name>: systemd as PID 1 finished booting (running or
# degraded) within 60 s.
wait_system() { wait_systemd "$ctr" "$logs/$1.log" $'# whoami: root\n'; }

# koe_sessions: koe's login sessions (the user manager's own session, of
# class manager, does not count).
koe_sessions() {
	docker exec "$ctr" sh -c "loginctl list-sessions --no-legend | awk '\$3 == \"koe\" && \$6 != \"manager\"' | wc -l" 2>/dev/null | tr -d ' '
}

# systemd_pending <reason>: systemd cannot run as PID 1 in this Docker: the
# points that need it stay pending, never passed with an engine started by
# hand.
systemd_pending() {
	{
		echo "systemd did not start as PID 1 in this Docker ($1)."
		echo "Scenarios 3 and 4 (and every later one) stay PENDING: the test does not start the engine by hand."
		echo "What it takes: Docker running privileged containers with a private cgroup namespace and tmpfs on /run"
		echo "(scripts/test-linux-e2e.sh), or a Linux VM with systemd."
		docker logs "$ctr" 2>&1 | tail -40
	} | evidence 03-service.txt "PENDING: systemd as PID 1"
	bad "systemd as PID 1 in Docker on this Mac ($1): scenarios 3 and later PENDING, see $out/03-service.txt"
	exit 1
}

section "the test's image ($image, linux/$arch, from $base_image)"
docker pull -q --platform "linux/$arch" "$base_image" >"$logs/pull.log" 2>&1 || true
docker build -q --platform "linux/$arch" -t "$image" scripts/test-linux-e2e >"$logs/docker-build.log" 2>&1 ||
	die "cannot build $image: see $logs/docker-build.log"

section "scenario 1: a new container and volume, before the install"
docker volume create "$vol" >/dev/null || die "cannot create the volume $vol"
docker run -d --name "$ctr" --hostname koecode-linux-e2e --platform "linux/$arch" \
	--privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock \
	-v "$vol:/home/koe" -p 127.0.0.1::8765 \
	"$image" >"$logs/docker-run.log" 2>&1 || die "cannot start $ctr: $(cat "$logs/docker-run.log")"
echo "container $ctr, volume $vol"
wait_system boot-1 || systemd_pending "systemctl is-system-running said «$OUT»"

{
	echo "base image: $base_image $(docker image inspect -f '{{index .RepoDigests 0}}' "$base_image" 2>/dev/null | sed 's/.*@/@/')"
	echo "test image: $image (scripts/test-linux-e2e/Dockerfile), id $(docker image inspect -f '{{.Id}}' "$image" | cut -c1-19)"
	echo "container: a new one for this run, with a new volume on /home/koe; both removed at the end"
	echo "docker: $(docker version -f '{{.Server.Version}} {{.Server.Os}}/{{.Server.Arch}}' 2>/dev/null)"
} | evidence 01-clean-machine.txt "Image and container"
as_root clean-system "grep PRETTY_NAME /etc/os-release; uname -m; echo \"PID 1: \$(cat /proc/1/comm)\"; systemctl --version | head -1; systemctl is-system-running"
keep 01-clean-machine.txt clean-system
check "scenario 1: the machine runs Debian with systemd as PID 1" contains "$OUT" "PID 1: systemd"
uname_m="$(sed -n 2p <<<"$OUT")"
case "$arch" in
arm64) check "scenario 1: the machine's architecture is $arch ($uname_m)" same "$uname_m" aarch64 ;;
amd64) check "scenario 1: the machine's architecture is $arch ($uname_m)" same "$uname_m" x86_64 ;;
esac
as_root clean-user "id koe; loginctl show-user koe -p Linger 2>/dev/null || echo Linger=no"
keep 01-clean-machine.txt clean-user
check "scenario 1: koe is an unprivileged user (uid 1000)" contains "$OUT" "uid=1000(koe)"
check "scenario 1: koe has linger off" contains "$OUT" "Linger=no"
as_root clean-koecode "command -v koecode || echo 'koecode: not in PATH'; find / -xdev \\( -path /proc -o -path /sys \\) -prune -o -name 'koecode*' -print 2>/dev/null | head -20; echo '(end of find)'"
keep 01-clean-machine.txt clean-koecode
check "scenario 1: no koecode anywhere on the machine" same "$OUT" $'koecode: not in PATH\n(end of find)'
as_root clean-data "cd /home/koe && for d in .local/bin/koecode .config/koecode .local/state/koecode .config/systemd/user/koecode.service; do test -e \$d && echo \"present: \$d\" || echo \"absent: \$d\"; done; ls -A /home/koe"
keep 01-clean-machine.txt clean-data
check "scenario 1: no engine data, binary or unit in koe's home" lacks "$OUT" "present:"

# ---------------------------------------------------------------------------
# Scenario 2: the install.

section "scenario 2: curl -fsSL <server>/install.sh | sh, as koe"
install_line="curl -fsSL $srv/install.sh | sh"
t0=$SECONDS
as_koe install "$install_line"
install_secs=$((SECONDS - t0))
keep 02-install.txt install
check "scenario 2: the installer ends with 0 (in ${install_secs} s)" same "$RC" 0
check "scenario 2: it checked the manifest's Ed25519 signature with the test key" contains "$OUT" "Manifest signature: valid (Ed25519)."
check "scenario 2: it checked the binary's size and SHA-256 against the manifest" contains "$OUT" "Binary verified:"
check "scenario 2: it installed $VA from stable.json" contains "$OUT" "Latest version: $VA"
check "scenario 2: it ran koecode doctor before the service" contains "$OUT" "Requirements (koecode doctor)"
check "scenario 2: it says how to pair (no terminal here: koecode pair)" contains "$OUT" "koecode pair"
as_koe version-a "ls -l ~/.local/bin/koecode; ~/.local/bin/koecode version"
keep 02-install.txt version-a
check "scenario 2: ~/.local/bin/koecode version says $VA" contains "$OUT" "koecode $VA (linux/$arch"

# ---------------------------------------------------------------------------
# Scenario 3: the service, and the restart without a login session.

section "scenario 3: the systemd user service and linger"
as_koe unit "cat ~/.config/systemd/user/koecode.service; systemctl --user is-enabled koecode; systemctl --user is-active koecode"
keep 03-service.txt unit
check "scenario 3: the unit runs ~/.local/bin/koecode serve" contains "$OUT" "ExecStart=/home/koe/.local/bin/koecode serve"
check "scenario 3: the unit is enabled and active" same "$(tail -2 <<<"$OUT")" $'enabled\nactive'
as_root linger "loginctl show-user koe -p Linger"
if [[ "$OUT" != Linger=yes ]]; then
	# The installer prints the command when polkit refuses it; the test
	# runs it as root, as the user would with sudo, and records it.
	keep 03-service.txt linger
	as_root linger-root "loginctl enable-linger koe && loginctl show-user koe -p Linger"
	keep 03-service.txt linger-root
	echo "linger: enabled by root, as the installer told to" | evidence 03-service.txt "Linger enabled by the test as root"
else
	keep 03-service.txt linger
fi
check "scenario 3: loginctl show-user koe gives Linger=yes" same "$OUT" "Linger=yes"
as_koe status-1 "koecode status"
keep 03-service.txt status-1
check "scenario 3: koecode status answers" same "$RC" 0
as_koe systemctl-status-1 "systemctl --user status koecode --no-pager --lines=5"
keep 03-service.txt systemctl-status-1

section "scenario 3: docker restart, no login session of koe"
for _ in $(seq 1 40); do
	[[ "$(koe_sessions)" == 0 ]] && break
	sleep 0.5
done
check "scenario 3: no login session of koe is left before the restart" same "$(koe_sessions)" 0
as_root engine-pid-1 "pgrep -u koe -f 'koecode serve'"
pid_before="$OUT"
as_root boot-time-1 "ps -o lstart= -p 1"
boot_before="$OUT"
t0="$(now_ms)"
docker restart -t 20 "$ctr" >"$logs/docker-restart.log" 2>&1 || die "docker restart failed: $(cat "$logs/docker-restart.log")"
wait_system boot-2 || systemd_pending "after the restart, systemctl is-system-running said «$OUT»"
back=''
for _ in $(seq 1 60); do
	as_koe_nologin active-2 "systemctl --user is-active koecode"
	if [[ "$OUT" == active ]]; then
		back="$(ms_to_s $(($(now_ms) - t0)))"
		break
	fi
	sleep 1
done
check "scenario 3: after the restart the unit is active again${back:+ (in $back s)}, with no login" test -n "$back"
as_root restart-sessions "echo \"PID 1 started: \$(ps -o lstart= -p 1) (before the restart: $boot_before)\"; loginctl list-sessions --no-legend; echo \"sessions of koe (not its manager): \$(loginctl list-sessions --no-legend | awk '\$3 == \"koe\" && \$6 != \"manager\"' | wc -l)\"; systemctl is-active user@1000.service; pgrep -u koe -fa 'koecode serve'"
echo "docker restart -t 20 (systemd shuts down on SIGRTMIN+3); the unit was active again ${back:-never} s after the restart began" |
	evidence 03-restart.txt "The restart"
keep 03-restart.txt restart-sessions
check "scenario 3: the machine booted again (PID 1 started anew)" lacks "$(head -1 <<<"$OUT")" "PID 1 started: $boot_before ("
check "scenario 3: no login session of koe was opened after the restart" contains "$OUT" "sessions of koe (not its manager): 0"
check "scenario 3: koe's user manager runs (linger)" contains "$OUT" $'\nactive\n'
check "scenario 3: a new engine process runs (before: ${pid_before:-none})" other_pid "$(grep 'koecode serve' <<<"$OUT")" "$pid_before"
as_koe_nologin status-2 "systemctl --user is-enabled koecode; systemctl --user is-active koecode; koecode status"
keep 03-restart.txt status-2
check "scenario 3: after the restart koecode status answers, without a login" same "$RC" 0
check "scenario 3: and the unit is still enabled and active" same "$(head -2 <<<"$OUT")" $'enabled\nactive'
check "scenario 3: koecode status names the version $VA" contains "$OUT" "$VA"

# ---------------------------------------------------------------------------
# Scenario 4: koecode doctor.

section "scenario 4: koecode doctor with the engine running"
as_koe doctor "koecode doctor"
keep 04-doctor.txt doctor
doctor_out="$OUT"
for line in user git port clock disk; do
	check "scenario 4: doctor's ${line} line is not a failure" doctor_line_ok "$doctor_out" "$line"
done
# The image has no agent CLI (scenario 5 installs one): that is the only
# failure allowed, a requirement the image does not meet.
check "scenario 4: no doctor failure but the agent CLI's" doctor_only_agent_fails "$doctor_out"

# ---------------------------------------------------------------------------
# Scenario 5: the agent CLI, pairing the Mac's koecode client.

# The engine's name is the machine's host name; the client of this Mac
# keeps its pairing in the work folder, never in the user's.
engine=koecode-linux-e2e
client_dir="$work/client"
mkdir -p "$client_dir"

# kc <log name> <client command...>: koecode client of this Mac against the
# container's engine, over TCP with mTLS, JSON out. Sets OUT and RC.
kc() {
	local name="$1"
	shift
	RC=0
	OUT="$("$koe_mac" client "$@" --config-dir "$client_dir" --engine "$engine" --json 2>&1)" || RC=$?
	printf '# on the Mac: koecode client (TCP+mTLS to the container)\n$ koecode client %s\n%s\n[exit %s]\n' "$*" "$OUT" "$RC" >"$logs/$name.log"
}

# The fake claude's script: a prompt with «Away» waits 4 s (the client
# that sent it is gone by then) and then asks a permission (scenario 9);
# else one with «permission» runs a Bash tool that asks a permission
# (scenario 6); any other prompt is answered.
fake_script="$work/fakeclaude-script.json"
jq -n '
	def tool($cmd; $after): {tool: {name: "Bash", input: {command: $cmd}, permission: true, after: $after}};
	def done($text): [{say: $text}, {hook: "Stop", fields: {stop_hook_active: false}}];
	{turns: [[{
		prompt_contains: [
			{when: ["Away"], steps: [
				{sleep_ms: 4000},
				tool("ls -a"; done("Done while away: {{prompt}}"))]},
			{when: ["permission"], steps: [tool("ls"; done("Done after the permission: {{prompt}}"))]}
		],
		default: done("Reply: {{prompt}}")
	}]]}' >"$fake_script"

section "scenario 5: the agent CLI (the fake claude of the repository) and the update base"
docker exec "$ctr" mkdir -p /usr/local/lib/koecode-e2e
docker cp "$work/bin/fakeclaude-linux" "$ctr:/usr/local/lib/koecode-e2e/fakeclaude" >/dev/null
docker cp "$fake_script" "$ctr:/usr/local/lib/koecode-e2e/script.json" >/dev/null
as_root claude-install "printf '%s\n' '#!/bin/sh' '# The fake claude of the KoeCode repository (internal/testutil/fakeclaude), for the end-to-end test.' 'export FAKECLAUDE_SCRIPT=/usr/local/lib/koecode-e2e/script.json FAKECLAUDE_LOG=/tmp/fakeclaude.log' 'exec /usr/local/lib/koecode-e2e/fakeclaude \"\$@\"' >/usr/local/bin/claude && chmod 755 /usr/local/bin/claude /usr/local/lib/koecode-e2e/fakeclaude && chmod 644 /usr/local/lib/koecode-e2e/script.json && cat /usr/local/bin/claude"
keep 05-pair.txt claude-install
check "scenario 5: claude is the fake of the repository, in /usr/local/bin" same "$RC" 0
# The engine's updates come from the local server: its settings' base
# (update.json, the updater's way for local servers), not get.koecode.ai.
as_koe update-base "mkdir -p ~/.config/koecode && printf '{\"base\": \"%s\"}\n' '$srv' >~/.config/koecode/update.json && cat ~/.config/koecode/update.json && command -v claude"
keep 05-pair.txt update-base
check "scenario 5: the engine's update base is the local server" contains "$OUT" "\"base\": \"$srv\""

section "scenario 5: koecode pair in the container, koecode client pair on the Mac"
host_port="$(docker port "$ctr" 8765/tcp | sed -n 's#^127\.0\.0\.1:\([0-9]*\)$#\1#p' | head -1)"
[[ -n "$host_port" ]] || die "the container's port 8765 is not published: $(docker port "$ctr")"
echo "the container's 8765 is 127.0.0.1:$host_port on this Mac"
docker exec -d -u koe -w /home/koe -e HOME=/home/koe -e LANG=C.UTF-8 \
	-e XDG_RUNTIME_DIR=/run/user/1000 -e PATH=/home/koe/.local/bin:/usr/local/bin:/usr/bin:/bin \
	"$ctr" sh -c 'koecode pair >/tmp/pair.out 2>&1; echo "[exit $?]" >>/tmp/pair.out'
link=''
for _ in $(seq 1 40); do
	link="$(docker exec "$ctr" cat /tmp/pair.out 2>/dev/null | grep -o 'koecode://pair?[^[:space:]]*' | head -1)"
	[[ -n "$link" ]] && break
	sleep 0.5
done
check "scenario 5: koecode pair printed a koecode://pair link" test -n "$link"
# The link names the container's addresses and port 8765; the Mac reaches
# it on the published port of its loopback: the link is rewritten so.
mac_link="$(sed -e 's#\([?&]h=\)[^&]*#\1127.0.0.1#' -e 's#&p=[0-9]*##' <<<"$link")&p=$host_port"
echo "link rewritten for the Mac: hosts 127.0.0.1, port $host_port"
RC=0
OUT="$("$koe_mac" client pair "$mac_link" --config-dir "$client_dir" --device-name "Mac (e2e test)" --json 2>&1)" || RC=$?
printf '# on the Mac\n$ koecode client pair <link with h=127.0.0.1&p=%s> --device-name "Mac (e2e test)" --json\n%s\n[exit %s]\n' "$host_port" "$OUT" "$RC" >"$logs/client-pair.log"
keep 05-pair.txt client-pair
check "scenario 5: koecode client pair paired with the engine $engine" same "$(jq -r '.name // empty' <<<"$OUT" 2>/dev/null)" "$engine"
pair_out=''
for _ in $(seq 1 30); do
	pair_out="$(docker exec "$ctr" cat /tmp/pair.out 2>/dev/null)"
	[[ "$pair_out" == *"[exit "* ]] && break
	sleep 0.5
done
# The QR is left out of the evidence (it is the link again).
grep -v -E '[█▀▄]' <<<"$pair_out" | evidence 05-pair.txt "koecode pair (in the container, as koe; the QR left out)"
check "scenario 5: koecode pair saw the Mac's device and ended with 0" contains "$pair_out" $'paired'
check "scenario 5: koecode pair ended with 0" contains "$pair_out" "[exit 0]"
RC=0
OUT="$("$koe_mac" client engines --config-dir "$client_dir" --json 2>&1)" || RC=$?
printf '# on the Mac\n$ koecode client engines --json\n%s\n[exit %s]\n' "$OUT" "$RC" >"$logs/client-engines.log"
keep 05-pair.txt client-engines
check "scenario 5: koecode client engines lists $engine" jqt --arg n "$engine" 'any(.[]; .name == $n)' <<<"$OUT"
as_koe devices-1 "koecode devices list"
keep 05-pair.txt devices-1
check "scenario 5: koecode devices in the container lists the Mac's client" contains "$OUT" "Mac (e2e test)"

# ---------------------------------------------------------------------------
# Scenario 6: a session driven from the Mac.

# session_activity <log name>: the session's activity (idle, working,
# waiting_permission…), from the Mac.
session_activity() {
	kc "$1" sessions
	jq -r --arg s "$sess" 'map(select(.id == $s))[0] | "\(.status)/\(.activity)"' <<<"$OUT" 2>/dev/null
}
# wait_activity <log name> <status/activity> <seconds>
wait_activity() {
	local end=$((SECONDS + $3))
	while ((SECONDS < end)); do
		[[ "$(session_activity "$1")" == "$2" ]] && return 0
		sleep 0.5
	done
	return 1
}

section "scenario 6: project, session, a turn with a permission, history (TCP+mTLS)"
as_koe project-dir "mkdir -p ~/e2e-project && cd ~/e2e-project && git init -q && echo '# e2e' >README.md && ls -A"
kc project-create project create e2e /home/koe/e2e-project
keep 06-session.txt project-create
project="$(jq -r '.id // empty' <<<"$OUT" 2>/dev/null)"
check "scenario 6: the project was created" test -n "$project"
kc session-create session create "$project" --name e2e
keep 06-session.txt session-create
sess="$(jq -r '.id // empty' <<<"$OUT" 2>/dev/null)"
check "scenario 6: the session was created" test -n "$sess"
check "scenario 6: the session's agent is ready" wait_activity session-ready running/idle 60
send_out="$work/send-1.json"
"$koe_mac" client send "$sess" "I need a permission to list" --wait --config-dir "$client_dir" --engine "$engine" --json >"$send_out" 2>&1 &
send_pid=$!
check "scenario 6: the turn asks a permission" wait_activity session-waiting running/waiting_permission 60
kc permission-1 permission "$sess" allow
keep 06-session.txt permission-1
check "scenario 6: the permission was answered (allow) from the Mac" same "$RC" 0
RC=0
wait "$send_pid" || RC=$?
send_pid=''
printf '# on the Mac\n$ koecode client send <session> "I need a permission to list" --wait --json\n%s\n[exit %s]\n' "$(cat "$send_out")" "$RC" >"$logs/send-1.log"
keep 06-session.txt send-1
check "scenario 6: send --wait ended with the turn finished" same "$(jq -r '.outcome // empty' "$send_out" 2>/dev/null)" finished
check "scenario 6: the reply came after the permission" contains "$(jq -r '.response // empty' "$send_out" 2>/dev/null)" "Done after the permission"
kc history-1 history "$sess"
keep 06-session.txt history-1
check "scenario 6: history has the answered permission" jqt 'any(.items[]; .kind == "permission")' <<<"$OUT"
check "scenario 6: history has the reply" contains "$OUT" "Done after the permission: I need a permission to list"
echo "claude used: the fake of the repository (internal/testutil/fakeclaude), as /usr/local/bin/claude; no token of Claude is used" |
	evidence 06-session.txt "The claude of the session"

# ---------------------------------------------------------------------------
# Scenarios 7 and 8: the updates.

# engine_version <log name>: what ~/.local/bin/koecode version says (its
# second word).
engine_version() {
	as_koe_nologin "$1" "~/.local/bin/koecode version"
	awk '{print $2; exit}' <<<"$OUT"
}
# engine_answers <log name> <version>: koecode status answers and names it.
engine_answers() {
	as_koe_nologin "$1" "koecode status"
	[[ "$RC" == 0 && "$OUT" == *"Version: $2 "* ]]
}
state_dir=/home/koe/.local/state/koecode
# journal <log name>: the engine's unit in the journal, from the start.
journal() { as_root "$1" "journalctl _UID=1000 _SYSTEMD_USER_UNIT=koecode.service --no-pager -o short-iso | tail -60"; }
# engine_log <log name> <pattern>: the engine log's update lines.
engine_log() { as_root "$1" "grep -h -E '$2' $state_dir/logs/engine.log* 2>/dev/null | tail -20"; }

# previous_kept <ls -l of the bin folder and the marker>: the copy of the
# previous binary that the marker names is in the folder.
previous_kept() {
	local copy
	copy="$(sed -n 's/^ *"previous": "\(.*\)",*$/\1/p' <<<"$1")"
	[[ -n "$copy" ]] && grep -q -- " ${copy##*/}\$" <<<"$1"
}

publish_version "$VB"

section "scenario 7: koecode update to $VB with the engine idle"
check "scenario 7: the session is idle before the update" same "$(session_activity before-update)" running/idle
t0="$(now_ms)"
as_koe update-b "koecode update"
keep 07-update.txt update-b
check "scenario 7: koecode update asked the engine to apply $VB" same "$RC" 0
seen_previous=''
on_b=''
for _ in $(seq 1 120); do
	if [[ -z "$seen_previous" ]]; then
		as_root bin-trial "ls -l /home/koe/.local/bin; cat $state_dir/update-marker.json 2>/dev/null"
		previous_kept "$OUT" && seen_previous="$OUT"
	fi
	if engine_answers status-b "$VB"; then
		on_b="$(ms_to_s $(($(now_ms) - t0)))"
		break
	fi
	sleep 0.5
done
check "scenario 7: the engine runs $VB${on_b:+ ($on_b s after koecode update)}" test -n "$on_b"
keep 07-update.txt status-b
confirmed=''
for _ in $(seq 1 60); do
	as_root marker-b "ls -A $state_dir; ls -l /home/koe/.local/bin"
	if [[ "$OUT" != *update-marker.json* && "$OUT" != *koecode.previous* ]]; then
		confirmed="$(ms_to_s $(($(now_ms) - t0)))"
		break
	fi
	sleep 0.5
done
if [[ -n "$seen_previous" ]]; then
	printf '%s\n' "$seen_previous" | evidence 07-update.txt "During the trial: the copy of the previous binary, and the marker"
fi
keep 07-update.txt marker-b
check "scenario 7: the marker was confirmed (no marker, no copy left)${confirmed:+ ($confirmed s)}" test -n "$confirmed"
journal journal-b
keep 07-update.txt journal-b
check "scenario 7: the journal says $VB was on trial and confirmed" contains "$OUT" "Update to version $VB confirmed"
check "scenario 7: the journal says $VB started on trial (the watchdog armed)" contains "$OUT" "Trying version $VB (start 1 of"
# The trial of B lasts about a second: the copy of A is in the evidence
# when the poll saw it; scenario 8 checks the copy during C's 60 s.
[[ -n "$seen_previous" ]] || echo "the poll did not see the copy of the previous binary during B's short trial (scenario 8 checks it)" |
	evidence 07-update.txt "During the trial"
as_koe_nologin version-b "~/.local/bin/koecode version; systemctl --user is-active koecode; koecode status"
keep 07-update.txt version-b
check "scenario 7: koecode version says $VB" contains "$OUT" "koecode $VB ("
check "scenario 7: the unit is active" contains "$OUT" $'\nactive\n'
check "scenario 7: koecode status says $VB and lists the session" contains "$OUT" "Version: $VB "
check "scenario 7: the session of scenario 6 is still there" contains "$OUT" "e2e"
kc after-b sessions
keep 07-update.txt after-b
check "scenario 7: the Mac's client reconnects without pairing again and sees the session" jqt --arg s "$sess" 'any(.[]; .id == $s)' <<<"$OUT"
# The engine's restart leaves the sessions registered and stopped; the
# Mac starts the agent again, resuming its conversation.
kc restart-b restart "$sess"
keep 07-update.txt restart-b
check "scenario 7: the session's agent restarted from the Mac" wait_activity after-b-ready running/idle 60
kc turn-b send "$sess" "Hello after the update" --wait
keep 07-update.txt turn-b
check "scenario 7: a turn from the Mac on $VB" contains "$(jq -r '.response // empty' <<<"$OUT" 2>/dev/null)" "Reply: Hello after the update"

publish_version "$VC"

section "scenario 8: $VC never confirms; $VB's periodic check applies it and the watchdog rolls it back"
# B checks every 5 s (updater.testCheck) and, idle under systemd, applies
# the channel's newer version by itself.
t0="$(now_ms)"
c_at=''
for _ in $(seq 1 60); do
	if [[ "$(engine_version version-c)" == "$VC" ]]; then
		c_at="$(now_ms)"
		break
	fi
	sleep 0.5
done
check "scenario 8: $VB applied $VC on its own check${c_at:+ ($(ms_to_s $((c_at - t0))) s after publishing)}" test -n "$c_at"
[[ -n "$c_at" ]] || c_at="$(now_ms)"
sleep 8
as_root trial-c "ls -l /home/koe/.local/bin; cat $state_dir/update-marker.json; echo; pgrep -u koe -fa 'koecode serve'"
keep 08-rollback.txt trial-c
check "scenario 8: during $VC's trial the previous binary ($VB) is kept, and the marker names it" previous_kept "$OUT"
as_koe_nologin trial-c-status "koecode status"
keep 08-rollback.txt trial-c-status
check "scenario 8: $VC does not answer (it never listens)" test "$RC" != 0
# The limit: the watchdog's 60 s from C's start, plus the margin of the
# restarts (systemd's RestartSec=2 twice, B's start) and of this poll.
limit=90
back=''
while (($(now_ms) - c_at < limit * 1000)); do
	if engine_answers status-back "$VB"; then
		back="$(ms_to_s $(($(now_ms) - c_at)))"
		break
	fi
	sleep 1
done
keep 08-rollback.txt status-back
echo "$VC installed at t=0; the engine answered as $VB again after ${back:-more than $limit} s (limit: the watchdog's 60 s plus a margin of 30 s for systemd's restarts, RestartSec=2, and B's start)" |
	evidence 08-rollback.txt "The rollback's time"
if [[ -z "$back" ]]; then
	journal journal-c-timeout
	keep 08-rollback.txt journal-c-timeout
	engine_log engine-log-c-timeout 'update:'
	keep 08-rollback.txt engine-log-c-timeout
fi
check "scenario 8: back to $VB within $limit s of $VC's install${back:+ ($back s)}" test -n "$back"
as_koe_nologin after-c "~/.local/bin/koecode version; systemctl --user is-active koecode; ls -A /home/koe/.local/bin; cat $state_dir/update-rollback.json; echo; koecode update --check"
keep 08-rollback.txt after-c
check "scenario 8: koecode version says $VB" contains "$OUT" "koecode $VB ("
check "scenario 8: the unit is active" contains "$OUT" $'\nactive\n'
check "scenario 8: the rollback is recorded with its reason (deadline)" contains "$OUT" '"reason": "deadline"'
check "scenario 8: koecode update --check says $VC was rolled back to $VB" contains "$OUT" "Last rollback: version $VC"
journal journal-c
keep 08-rollback.txt journal-c
check "scenario 8: the journal says $VC was not running in time and $VB is back" contains "$OUT" "Version $VC was not running in time: back to $VB"
# No loop: B's checks every 5 s see C and hold it.
sleep 12
engine_log engine-log-held 'update: (the channel.s version was rolled back|checked|on trial|deadline passed|confirmed)'
keep 08-rollback.txt engine-log-held
check "scenario 8: $VB's later checks hold $VC and do not apply it again" contains "$OUT" "\"available\":\"$VC\",\"newer\":true,\"held\":true"
as_koe_nologin after-c-2 "~/.local/bin/koecode version; systemctl --user is-active koecode"
keep 08-rollback.txt after-c-2
check "scenario 8: still $VB 12 s later (no loop)" contains "$OUT" "koecode $VB ("
journal journal-c-2
check "scenario 8: $VC was started once (one rollback in the journal)" same "$(grep -c "Version $VC was not running in time" <<<"$OUT")" 1
kc after-c-sessions sessions
keep 08-rollback.txt after-c-sessions
check "scenario 8: the session is still there, seen from the Mac" jqt --arg s "$sess" 'any(.[]; .id == $s)' <<<"$OUT"
kc restart-c restart "$sess"
keep 08-rollback.txt restart-c
check "scenario 8: the session's agent restarted from the Mac" wait_activity after-c-ready running/idle 60
kc turn-c send "$sess" "One more turn after the rollback" --wait
keep 08-rollback.txt turn-c
check "scenario 8: one more turn from the Mac on $VB" contains "$(jq -r '.response // empty' <<<"$OUT" 2>/dev/null)" "Reply: One more turn after the rollback"

# ---------------------------------------------------------------------------
# Scenario 9: the alerts through the simulated push relay.

section "scenario 9: the alerts through the simulated push relay, no client connected"
# The iPhone's APNs token and keys, as the app hands them: device.register_push
# from a paired device (the Mac's client).
RC=0
OUT="$("$koe_mac" client rpc device.register_push "$(jq -c '{provider, token, environment, keys: {p256dh, auth}}' "$pr_secrets")" \
	--config-dir "$client_dir" --engine "$engine" --json 2>&1)" || RC=$?
printf '# on the Mac (the token and keys come from the simulated iPhone; never shown)\n$ koecode client rpc device.register_push {"provider":"apns","token":"<apns-token>","environment":"production","keys":{"p256dh":"<p256dh>","auth":"<auth-secret>"}}\n%s\n[exit %s]\n' "$OUT" "$RC" >"$logs/register-push.log"
keep 09-alerts.txt register-push
check "scenario 9: device.register_push registered the simulated iPhone (apns, production)" same "$RC" 0
as_koe alerts-status "koecode alerts status"
keep 09-alerts.txt alerts-status
check "scenario 9: koecode alerts status shows the iPhone through APNs" contains "$OUT" "APNs"
# The engine's alert: one per event (its id), the permission's reason and
# body, the session it opens and the request that permission.answer takes.
alert_jq='[.[] | select(.platform == "apns" and .environment == "production" and .token == "<token>" and .kind == "alert"
	and .plain.v == 2 and .plain.alert.family == "needs_you" and .plain.alert.reason == "permission"
	and .plain.alert.body.code == "alert_permission" and .plain.alert.session_id == $s
	and .plain.alert.reply.kind == "permission" and ((.plain.alert.reply.tool_use_id // "") != ""))]'
kc send-alert send "$sess" "Away: ask your permission while nobody is connected"
keep 09-alerts.txt send-alert
check "scenario 9: the prompt was sent (no --wait: the client is gone)" same "$RC" 0
pushes=''
for _ in $(seq 1 60); do
	pushes="$(curl -fsS "$pr_mac/_sim/pushes")"
	jqt --arg s "$sess" "$alert_jq | length > 0" <<<"$pushes" && break
	sleep 0.5
done
as_koe status-alert "koecode status"
keep 09-alerts.txt status-alert
check "scenario 9: no device was connected (koecode status: Connected devices: 0)" contains "$OUT" "Connected devices: 0"
check "scenario 9: the session waits for a permission" contains "$(session_activity alert-waiting)" waiting_permission
printf '%s\n' "$pushes" | evidence 09-alerts.txt "The pushes the simulated relay delivered, decrypted with the iPhone's key (token replaced by the simulator)"
check "scenario 9: the engine's permission alert reached the simulated iPhone through APNs production, decrypted with its key" \
	jqt --arg s "$sess" "$alert_jq | length == 1" <<<"$pushes"
alert_id="$(jq -r --arg s "$sess" "$alert_jq | .[0].plain.alert.id // empty" <<<"$pushes" 2>/dev/null)"
kc permission-alert permission "$sess" allow
keep 09-alerts.txt permission-alert
check "scenario 9: the permission answered afterwards from the Mac" same "$RC" 0
resolved=''
for _ in $(seq 1 60); do
	resolved="$(curl -fsS "$pr_mac/_sim/pushes" | jq -c --arg id "$alert_id" '[.[] | select(.kind == "resolved" and .plain.id == $id)]')"
	[[ -n "$alert_id" && "$(jq length <<<"$resolved")" -gt 0 ]] && break
	sleep 0.5
done
printf '%s\n' "$resolved" | evidence 09-alerts.txt "The withdrawal the simulated relay delivered once the permission was answered"
check "scenario 9: the answered permission's alert was withdrawn from the iPhone with the same id (PushResolved)" \
	jqt --arg id "$alert_id" 'any(.[]; .platform == "apns" and .token == "<token>" and .plain.v == 2 and .plain.id == $id)' <<<"$resolved"

# ---------------------------------------------------------------------------
# No secret in the evidence: the private key, the simulated iPhone's token
# and auth secret, a token of Claude.

secrets_check() {
	local found=() line
	while IFS= read -r line; do
		[[ ${#line} -ge 16 && "$line" != -----* ]] || continue
		grep -rqF -- "$line" "$out" && found+=("a line of the private test key")
	done <"$key"
	grep -rqF -- "$pr_token" "$out" && found+=("the APNs token")
	grep -rqF -- "$pr_auth" "$out" && found+=("the auth secret")
	if [[ -r "$HOME/.config/koecode-test/claude-token" ]]; then
		line="$(tr -d '[:space:]' <"$HOME/.config/koecode-test/claude-token")"
		[[ -n "$line" ]] && grep -rqF -- "$line" "$out" && found+=("the token of Claude")
	fi
	grep -rqF -- "$HOME" "$out" && found+=("this Mac's home")
	grep -rq -- '/Users/' "$out" && found+=("/Users/")
	if [[ ${#found[@]} -gt 0 ]]; then
		printf '  found: %s\n' "${found[@]}"
		return 1
	fi
}
section "the evidence has no secret"
check "evidence: no private key, APNs token, auth secret, Claude token or local path in the evidence" secrets_check

# ---------------------------------------------------------------------------

duration=$((SECONDS - started))
{
	echo "duration: ${duration} s"
	echo "checks: $passes ok, ${#failures[@]} failed"
} | evidence 00-setup.txt "Result"
summary "in $duration s (evidence in $out, logs in $logs)"
