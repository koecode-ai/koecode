#!/usr/bin/env bash
# The package gate: one command on this Mac that says whether the Linux packages still install and work on a
# clean Ubuntu. It builds the packages with scripts/package.sh and tries them in containers that stand for a
# clean machine (systemd as PID 1, an unprivileged user in a real login session, Xvfb), driving the packaged app
# through its webview with WebDriver (tauri-driver and WebKitWebDriver, scripts/package-gate/webdriver.ts).
#
#   scripts/package-gate.sh [--reuse] [--drop-dependency <package>]
#
#   --reuse                      use the packages of the previous run instead of building them (to work on the
#                                gate's steps; the packages must be there). Their key is gone, so the updates
#                                steps are left out and the run ends with 2: it is never the gate's green
#   --drop-dependency <package>  repack the .deb without that declared dependency before the dependency check:
#                                the gate must then fail there, naming the library that does not resolve
#
# What it does, in order:
#   setup       two test signing keys of Tauri's updater (the one the packages trust and another one), made in a
#               temporary folder outside the repository and removed at the end; the fake claude of the engine's
#               repository (internal/testutil/fakeclaude) and the engine repository's local release server
#               (tools/devrelease serve), both for linux/<arch>;
#   packages    scripts/package.sh <arch> <version A> and <version B>, test builds signed with the first key, and
#               the update manifests (scripts/write-manifest.ts) the updates steps serve: B, A again, an older one,
#               and three bad ones (a signature swapped, a package changed after signing, another key);
#   deps        scripts/check-package-deps.sh on the .deb in clean ubuntu:22.04 and ubuntu:24.04: every library
#               of every executable resolves (it stops the gate when it fails); then the check's own proof: the
#               .deb repacked without its WebKitGTK dependency must fail it, naming libwebkit2gtk;
#   deb         a new container of scripts/package-gate/Dockerfile: apt installs the .deb (menu entry, icon, the
#               engine at /usr/bin/koecode); the app, opened by koe under Xvfb, writes and starts the engine's
#               systemd user unit and the window says its own engine is connected; the quit question is reached
#               through the webview; a session created by `koecode client` with the fake claude shows in the
#               sidebar under the own engine, and answers a prompt;
#   engine      the same machine: «Salir» leaves the engine's unit active with the same pid and the session
#               working; reopening adopts it; «Salir y detener las sesiones» stops it for good (engine.shutdown as
#               desktop_app, exit 0, still inactive 30 s later); reopening starts it again with the session and its
#               conversation; kill -9 is back in less than 10 s and the window reconnects; closing the last login
#               session stops the engine without linger, and leaves it running after «Mantener el motor con la
#               sesión cerrada» (Linger=yes);
#   licenses    the native Help menu (driven with xdotool: WebDriver only reaches the webview): «Acerca de» with
#               the versions and its button to «Licencias», and «Licencias» itself: every entry of the list, and
#               the full texts of one;
#   updates     the local release server on 127.0.0.1:8099 in the machine: the same version and an older one are
#               up to date and download nothing; the three bad manifests install nothing and say the signature is
#               not valid; B installs (sudo without a password, only for dpkg), the app reopens in B, and its
#               engine, still A with an idle session, restarts into B once, keeping the session's conversation;
#               then `koecode service uninstall` and `apt remove` take everything away;
#   appimage    another new container, without the .deb: the AppImage (extracted, there is no FUSE) copies its
#               engine to ~/.local/lib/koecode/, the unit points at that copy, and the window is connected; B
#               published before the app opens is found by the check at its start, replaces the .AppImage file,
#               and the stable copy and the engine move to B;
#   nosystemd   a container without systemd: the .deb's app starts its engine as its own process, works, and
#               Settings says nobody will restart the engine and «Mantener el motor…» cannot be changed.
#
# Every container, its home volume and the test key are removed at the end, also when a step fails or the gate is
# interrupted. What stays is the work folder: $KOECODE_BUILD_DIR/package-gate ($TMPDIR without KOECODE_BUILD_DIR), with
# the packages, the logs of every command (logs/) and the list of checks (checks.txt). The build caches of
# scripts/package.sh stay in their Docker volumes.
#
# The gate never runs an engine on this Mac: every engine is inside a container, on ports Docker publishes on a
# random port of 127.0.0.1 (never 8765 or 8865), and nothing touches the box of engine/scripts/linux-box.sh.
#
# Needs Docker (privileged containers: systemd as PID 1), node, go and jq; network for apt and the build. A full run
# takes about 15 minutes, most of it waiting on purpose (the engine's 30 s, logind's delays, the updates).
#
# Environment:
#   KOECODE_BUILD_DIR         the work folder's parent (default $TMPDIR)
#   KOE_PACKAGE_GATE_KEEP=1   leave the containers and their volumes at the end (the key is removed anyway)
#
# It exits with 1 when any check fails, listing the failed checks; 2 when it was a --reuse run that passed.
set -uo pipefail
# KOE_BUILD_DIR is the build folder's old name, still read for the plans launched before the rename.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
root="$(cd "$desktop/.." && pwd)"
cd "$desktop" || exit 1

die() {
	echo "package-gate: $*" >&2
	exit 1
}

reuse=0
drop=''
while [[ $# -gt 0 ]]; do
	case "$1" in
	--reuse) reuse=1 ;;
	--drop-dependency)
		[[ $# -ge 2 && -n "$2" ]] || die "--drop-dependency needs a package name"
		drop="$2"
		shift
		;;
	*) die "unknown argument $1 (see the header of scripts/package-gate.sh)" ;;
	esac
	shift
done
for c in docker node go jq; do
	command -v "$c" >/dev/null 2>&1 || die "$c is not installed"
done

arch="$(docker version -f '{{.Server.Arch}}' 2>/dev/null)"
case "$arch" in
amd64) appimage_arch=x86_64 ;;
arm64) appimage_arch=aarch64 ;;
*) die "unsupported Docker architecture «${arch}» (is Docker running?)" ;;
esac

# The test versions: A is the one installed, B the update.
VA=0.9.1
VB=0.9.2

work_parent="${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}}"
mkdir -p "$work_parent/package-gate" || die "cannot create $work_parent/package-gate"
work="$(cd "$work_parent/package-gate" && pwd)"
logs="$work/logs"
# Everything of a previous run goes but the packages (kept for --reuse).
rm -rf "${work:?}/logs" "${work:?}/bin" "${work:?}/negative" "${work:?}/webdriver" "${work:?}/sites" "${work:?}/texts" "${work:?}/checks.txt"
mkdir -p "$logs" "$work/bin" "$work/negative" "$work/webdriver" "$work/sites" "$work/texts" "$work/A" "$work/B"
exec > >(tee "$logs/console.log") 2>&1

# The app's texts, as the catalog's generator writes them for the desktop (what `localized` compares with).
GOTOOLCHAIN=local GOPROXY=off "${KOE_GO:-go}" -C "$root/assets/texts" run ./cmd/texts generate -target desktop -repo "$root" -out "$work/texts" ||
	die "assets/texts: cannot generate the desktop's texts"

run_id="$(date +%s)-$$"
image="koecode-desktop-gate:ubuntu24.04-$arch"
builder="koecode-desktop-package:ubuntu22.04-$arch"
containers=()
volumes=()
key_dir=''
failures=()
passes=0
started=$SECONDS

on_exit() {
	local rc=$? c v
	if [[ "${KOE_PACKAGE_GATE_KEEP:-}" == 1 ]]; then
		echo "package-gate: kept containers ${containers[*]-none} and volumes ${volumes[*]-none}" >&2
	else
		for c in ${containers[@]+"${containers[@]}"}; do docker rm -f "$c" >/dev/null 2>&1; done
		for v in ${volumes[@]+"${volumes[@]}"}; do docker volume rm -f "$v" >/dev/null 2>&1; done
	fi
	[[ -n "$key_dir" ]] && rm -rf "$key_dir"
	exit "$rc"
}
trap on_exit EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

section() { printf '\n==> %s\n' "$*"; }
ok() {
	printf '  ok    %s\n' "$1"
	passes=$((passes + 1))
	printf 'ok    %s\n' "$1" >>"$work/checks.txt"
}
bad() {
	printf '  FAIL  %s\n' "$1"
	failures+=("$1")
	printf 'FAIL  %s\n' "$1" >>"$work/checks.txt"
}
# check <description> <command...>: ok when the command succeeds.
check() {
	local desc="$1"
	shift
	if "$@"; then ok "$desc"; else bad "$desc"; fi
}
contains() { [[ "$1" == *"$2"* ]]; }
lacks() { [[ "$1" != *"$2"* ]]; }
same() { [[ "$1" == "$2" ]]; }

# ---------------------------------------------------------------------------
# Commands in a container. Each sets OUT (stdout and stderr) and RC, and leaves its log in logs/<log name>.log.

OUT=''
RC=0
# as_root <container> <log name> <command>
as_root() {
	local ctr="$1" name="$2"
	shift 2
	RC=0
	OUT="$(docker exec "$ctr" bash -c "$*" 2>&1)" || RC=$?
	printf '# %s, root\n$ %s\n%s\n[exit %s]\n' "$ctr" "$*" "$OUT" "$RC" >"$logs/$name.log"
}
# as_koe <container> <log name> <command>: in a login session of koe (su -l: pam_systemd and its user manager, as
# a desktop login would).
as_koe() {
	local ctr="$1" name="$2"
	shift 2
	RC=0
	OUT="$(docker exec "$ctr" su -l koe -c "$*" 2>&1)" || RC=$?
	printf '# %s, koe (su -l, a login session)\n$ %s\n%s\n[exit %s]\n' "$ctr" "$*" "$OUT" "$RC" >"$logs/$name.log"
}
# wd <machine> <log name> <command> [<argument>...]: the WebDriver driver against the app in that machine.
wd() {
	local machine="$1" name="$2"
	shift 2
	RC=0
	OUT="$(node scripts/package-gate/webdriver.ts "$(cat "$work/webdriver/$machine.url")" "$work/webdriver/$machine.session" "$@" 2>&1)" || RC=$?
	printf '# WebDriver on %s\n$ webdriver.ts %s\n%s\n[exit %s]\n' "$machine" "$*" "$OUT" "$RC" >"$logs/$name.log"
}

# machine <name> [nosystemd]: a new container of the gate's image with a new volume for koe's home, booted (systemd
# as PID 1), with Xvfb, and tauri-driver in a login session of koe (reached from the Mac through socat). With
# nosystemd it is the same image without systemd: an unprivileged container whose PID 1 only waits, and
# tauri-driver in a D-Bus session of its own, as on a system without systemd. Its container name is ctr_<name>.
machine() {
	local name="$1" kind="${2:-systemd}" ctr="koecode-desktop-gate-$1-$run_id" vol="koecode-desktop-gate-$1-home-$run_id" port state=''
	volumes+=("$vol")
	docker volume create "$vol" >/dev/null || die "cannot create the volume $vol"
	containers+=("$ctr")
	if [[ "$kind" == nosystemd ]]; then
		docker run -d --name "$ctr" --hostname "koecode-gate-$name" --platform "linux/$arch" \
			-v "$vol:/home/koe" -p 127.0.0.1::4446 --entrypoint sleep \
			"$image" infinity >"$logs/$name-run.log" 2>&1 || die "cannot start $ctr: $(cat "$logs/$name-run.log")"
		docker exec "$ctr" chown koe:koe /home/koe
	else
		docker run -d --name "$ctr" --hostname "koecode-gate-$name" --platform "linux/$arch" \
			--privileged --cgroupns=private --tmpfs /run --tmpfs /run/lock \
			-v "$vol:/home/koe" -p 127.0.0.1::4446 \
			"$image" >"$logs/$name-run.log" 2>&1 || die "cannot start $ctr: $(cat "$logs/$name-run.log")"
		for _ in $(seq 1 120); do
			state="$(docker exec "$ctr" systemctl is-system-running 2>/dev/null)"
			case "$state" in running | degraded) break ;; esac
			sleep 0.5
		done
		case "$state" in running | degraded) ;; *) die "systemd did not boot in $ctr (it says «$state»)" ;; esac
	fi
	docker exec -d "$ctr" Xvfb :99 -screen 0 1280x800x24 -nolisten tcp
	docker exec -d "$ctr" socat TCP-LISTEN:4446,fork,reuseaddr TCP:127.0.0.1:4444
	port="$(docker port "$ctr" 4446/tcp | sed -n 's#^127\.0\.0\.1:\([0-9]*\)$#\1#p' | head -1)"
	[[ -n "$port" ]] || die "the WebDriver port of $ctr is not published: $(docker port "$ctr")"
	echo "http://127.0.0.1:$port" >"$work/webdriver/$name.url"
	printf -v "ctr_$name" '%s' "$ctr"
	printf -v "kind_$name" '%s' "$kind"
	start_driver "$name"
	echo "machine $name: container $ctr, volume $vol, WebDriver on 127.0.0.1:$port"
}

# start_driver <name>: tauri-driver in a new login session of koe in that machine (again after its sessions were
# closed), and waits until it answers.
start_driver() {
	local name="$1" ctr="koecode-desktop-gate-$1-$run_id" kind run url
	kind="$(eval echo "\${kind_$name:-systemd}")"
	# The AppImage runs extracted: Docker has no FUSE.
	run='export DISPLAY=:99 APPIMAGE_EXTRACT_AND_RUN=1; exec tauri-driver --port 4444 --native-port 4445 >>/tmp/tauri-driver.log 2>&1'
	[[ "$kind" == nosystemd ]] && run='export DISPLAY=:99 APPIMAGE_EXTRACT_AND_RUN=1; exec dbus-run-session -- tauri-driver --port 4444 --native-port 4445 >>/tmp/tauri-driver.log 2>&1'
	docker exec -d "$ctr" su -l koe -c "$run"
	url="$(cat "$work/webdriver/$name.url")"
	for _ in $(seq 1 40); do
		curl -fsS -o /dev/null "$url/status" 2>/dev/null && return 0
		sleep 0.5
	done
	echo "package-gate: tauri-driver does not answer in $ctr" >&2
}

# drop_machine <name>: its container and volume go now (the exit trap would take them anyway).
drop_machine() {
	local ctr="koecode-desktop-gate-$1-$run_id" vol="koecode-desktop-gate-$1-home-$run_id"
	[[ "${KOE_PACKAGE_GATE_KEEP:-}" == 1 ]] && return 0
	docker rm -f "$ctr" >/dev/null 2>&1
	docker volume rm -f "$vol" >/dev/null 2>&1
}

# repack_without <in.deb> <out.deb> <package>: the .deb as it is, but for that package gone from its Depends (also
# from an alternative «a | b»), as a .deb built without declaring it would be.
repack_without() {
	local dir out
	dir="$(cd "$(dirname "$1")" && pwd)"
	out="$(cd "$(dirname "$2")" && pwd)"
	# shellcheck disable=SC2016 # expanded in the container.
	docker run --rm --platform "linux/$arch" -v "$dir:/in:ro" -v "$out:/out" ubuntu:24.04 bash -c '
		set -euo pipefail
		dpkg-deb -R "/in/$1" /tmp/x
		depends="$(sed -n "s/^Depends: //p" /tmp/x/DEBIAN/control)"
		kept=()
		IFS="," read -ra items <<<"$depends"
		for item in "${items[@]}"; do
			item="$(echo "$item" | sed "s/^ *//; s/ *$//")"
			alternatives=()
			IFS="|" read -ra alts <<<"$item"
			for a in "${alts[@]}"; do
				a="$(echo "$a" | sed "s/^ *//; s/ *$//")"
				[ "${a%% *}" = "$3" ] || alternatives+=("$a")
			done
			[ ${#alternatives[@]} -eq 0 ] || kept+=("$(printf "%s | " "${alternatives[@]}" | sed "s/ | $//")")
		done
		[ "$(printf "%s, " "${kept[@]}" | sed "s/, $//")" != "$depends" ] || { echo "no dependency $3 in: $depends" >&2; exit 1; }
		sed -i "s/^Depends: .*/Depends: $(printf "%s, " "${kept[@]}" | sed "s/, $//")/" /tmp/x/DEBIAN/control
		dpkg-deb --root-owner-group -b /tmp/x "/out/$2" >/dev/null
		echo "Depends: $(dpkg-deb -f "/out/$2" Depends)"
	' repack "$(basename "$1")" "$(basename "$2")" "$3"
}

# poll <seconds> <container> <command>: runs the command (bash, as root) every half second until it succeeds or
# the seconds pass. Sets RC, OUT (its last output) and WAITED (the seconds it took).
WAITED=0
poll() {
	local secs="$1" ctr="$2" cmd="$3" t0=$SECONDS
	while :; do
		RC=0
		OUT="$(docker exec "$ctr" bash -c "$cmd" 2>&1)" || RC=$?
		[[ "$RC" == 0 || $((SECONDS - t0)) -ge "$secs" ]] && break
		sleep 0.5
	done
	WAITED=$((SECONDS - t0))
}

# unit <container> <property>: a property of koe's koecode.service (MainPID, ActiveState, NRestarts…), read as root.
unit() { docker exec "$1" systemctl --user -M koe@ show koecode -p "$2" --value 2>/dev/null; }

# app_pid <container>: the pid of koe's app, empty when it does not run.
app_pid() { docker exec "$1" pgrep -u koe -x koecode-desktop 2>/dev/null | head -1; }

# engine_log <container> <pattern>: how many lines of the engine's log have that text.
engine_log() { docker exec "$1" bash -c "grep -c -- '$2' /home/koe/.local/state/koecode/logs/engine.log 2>/dev/null || true"; }

# localized <text> <key>: the text is that key of the catalog (assets/texts), in English or in Spanish.
localized() {
	local en es
	en="$(jq -r --arg k "$2" '.[$k] // empty' "$work/texts/en.json")"
	es="$(jq -r --arg k "$2" '.[$k] // empty' "$work/texts/es.json")"
	[[ -n "$en" && ("$1" == "$en" || "$1" == "$es") ]]
}

# close_sessions <container>: closes every login session of koe, as logging out of the desktop would (tauri-driver
# and the app go with them).
close_sessions() {
	docker exec "$1" bash -c 'for s in $(loginctl list-sessions --no-legend | awk '"'"'$3 == "koe" {print $1}'"'"'); do loginctl terminate-session "$s"; done' >/dev/null 2>&1
}

# quit_app <machine> <log name> <answer>: Ctrl+Q and that answer (quit or quit_and_stop_sessions); then waits until
# the app's process is gone. RC is 0 when it went.
quit_app() {
	local m="$1" name="$2" answer="$3" ctr
	ctr="$(eval echo "\$ctr_$m")"
	wd "$m" "$name" quit-dialog "$answer"
	poll 20 "$ctr" '! pgrep -u koe -x koecode-desktop >/dev/null'
	local gone=$RC
	wd "$m" "$name-close" close
	RC=$gone
}

# help_item <machine> <log name> <index>: clicks that item (0 is the first) of the app's native Help menu, with
# xdotool on the machine's display: the menu bar's first menu is opened with a click, Right moves to Help, and the
# item's place comes from the height of the app menu's two items (Settings and Quit, fixed by the shell).
help_item() {
	local m="$1" name="$2" index="$3" ctr
	ctr="$(eval echo "\$ctr_$m")"
	RC=0
	# shellcheck disable=SC2016 # expanded in the container.
	OUT="$(docker exec -u koe -e DISPLAY=:99 "$ctr" bash -c '
		popup() {
			local w best=""
			for w in $(xdotool search --onlyvisible --name "^koecode-desktop$" 2>/dev/null); do
				eval "$(xdotool getwindowgeometry --shell "$w")"
				[ "$HEIGHT" -gt 20 ] || continue
				[ -z "$best" ] || [ "$X" -gt "${best%% *}" ] && best="$X $Y $WIDTH $HEIGHT"
			done
			[ -n "$best" ] && echo "$best"
		}
		w="$(xdotool search --onlyvisible --name "^KoeCode$" | head -1)"
		[ -n "$w" ] || { echo "no window named KoeCode"; exit 1; }
		xdotool mousemove --window "$w" 20 10 click 1
		sleep 0.8
		app="$(popup)" || { echo "the app menu did not open"; exit 1; }
		xdotool key Right
		sleep 0.8
		help="$(popup)" || { echo "the Help menu did not open"; exit 1; }
		read -r _ _ _ app_h <<<"$app"
		read -r x y width h <<<"$help"
		[ "$x" -gt "${app%% *}" ] || { echo "the Help menu did not open (still $app)"; exit 1; }
		item=$((app_h / 2))
		echo "Help menu at $x,$y (${width}x$h), items of $item px: item $1"
		xdotool mousemove $((x + 40)) $((y + item * $1 + item / 2)) click 1
	' help "$index" 2>&1)" || RC=$?
	printf '# %s, koe: xdotool, Help menu item %s\n%s\n[exit %s]\n' "$ctr" "$index" "$OUT" "$RC" >"$logs/$name.log"
}

# serve <container> <site>: the local release server (devrelease serve, on 127.0.0.1:8099 as the test builds
# expect) publishes $work/sites/<site>. It starts the first time; its log of requests is /tmp/updates-server.log.
serve() {
	local ctr="$1" site="$2"
	docker exec "$ctr" bash -c 'mkdir -p /srv/updates /usr/local/lib/koecode-gate && rm -rf /srv/updates/*'
	docker cp "$work/sites/$site/." "$ctr:/srv/updates/" >/dev/null
	docker exec "$ctr" chmod -R a+rX /srv/updates
	if ! docker exec "$ctr" pgrep -f 'devrelease serve' >/dev/null; then
		docker cp "$work/bin/devrelease" "$ctr:/usr/local/lib/koecode-gate/devrelease" >/dev/null
		docker exec -d "$ctr" bash -c 'exec /usr/local/lib/koecode-gate/devrelease serve -dir /srv/updates -addr 127.0.0.1:8099 >>/tmp/updates-server.log 2>&1'
		poll 10 "$ctr" 'grep -q "serving" /tmp/updates-server.log'
		[[ "$RC" == 0 ]] || bad "updates: the release server starts on 127.0.0.1:8099 in $ctr ($OUT)"
	fi
}

# downloads <container>: how many packages the release server has handed out.
downloads() { docker exec "$1" bash -c "grep -cE 'GET /.*\.(deb|AppImage)$' /tmp/updates-server.log || true"; }

# install_claude <container>: the fake claude as `claude` (every prompt is answered «Recibido: <prompt>»).
install_claude() {
	docker exec "$1" mkdir -p /usr/local/lib/koecode-gate
	docker cp "$work/bin/fakeclaude" "$1:/usr/local/lib/koecode-gate/fakeclaude" >/dev/null
	docker cp "$work/bin/fakeclaude-script.json" "$1:/usr/local/lib/koecode-gate/script.json" >/dev/null
	as_root "$1" "$2" "printf '%s\n' '#!/bin/sh' '# The fake claude of the engine repository, for the package gate.' 'export FAKECLAUDE_SCRIPT=/usr/local/lib/koecode-gate/script.json FAKECLAUDE_LOG=/tmp/fakeclaude.log' 'exec /usr/local/lib/koecode-gate/fakeclaude \"\$@\"' >/usr/local/bin/claude && chmod 755 /usr/local/bin/claude /usr/local/lib/koecode-gate/fakeclaude && chmod 644 /usr/local/lib/koecode-gate/script.json"
}

# update_state <machine> <log name> <state>: waits until Settings › Help and About is in that state
# (data-update-state); OUT is its text.
update_state() {
	wd "$1" "$2" wait ".koe-distribution-updates[data-update-state=\"$3\"] [data-update-text=\"$3\"]"
}

# ---------------------------------------------------------------------------
# Setup.

section "setup: the test keys, the fake claude, the release server and the gate's image"
key_dir="$(mktemp -d "${TMPDIR:-/tmp}/koecode-package-gate-key.XXXXXX")" || die "no temporary folder"
npx tauri signer generate --ci -p "" -w "$key_dir/updater.key" >"$logs/keygen.log" 2>&1 ||
	die "tauri signer generate failed: $(cat "$logs/keygen.log")"
npx tauri signer generate --ci -p "" -w "$key_dir/other.key" >>"$logs/keygen.log" 2>&1 ||
	die "tauri signer generate failed: $(cat "$logs/keygen.log")"
test_pubkey="$(cat "$key_dir/updater.key.pub")"
echo "test keys of the updater in a temporary folder outside the repository (removed at the end)"
(cd "$root/engine" && GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$work/bin/fakeclaude" ./internal/testutil/fakeclaude) ||
	die "cannot build the fake claude for linux/$arch"
(cd "$root/engine" && GOOS=linux GOARCH="$arch" CGO_ENABLED=0 go build -o "$work/bin/devrelease" ./tools/devrelease) ||
	die "cannot build the release server (engine/tools/devrelease) for linux/$arch"
# The fake claude's script: empty, so every prompt gets its default turn (it answers «Recibido: <prompt>»).
echo '{}' >"$work/bin/fakeclaude-script.json"

# ---------------------------------------------------------------------------
# The packages.

deb="$work/A/koecode_${VA}_${arch}.deb"
appimage="$work/A/koecode_${VA}_${appimage_arch}.AppImage"
deb_b="$work/B/koecode_${VB}_${arch}.deb"
appimage_b="$work/B/koecode_${VB}_${appimage_arch}.AppImage"
# package <version> <folder>: scripts/package.sh, a test build signed with the test key, into that folder.
package() {
	local v="$1" out="$2" t0=$SECONDS
	if ! KOECODE_BUILD_DIR="$work/build" TAURI_SIGNING_PRIVATE_KEY="$(cat "$key_dir/updater.key")" \
		TAURI_SIGNING_PRIVATE_KEY_PASSWORD="" KOE_UPDATER_TEST_PUBKEY="$test_pubkey" \
		scripts/package.sh "$arch" "$v" >"$logs/package-$v.log" 2>&1; then
		tail -30 "$logs/package-$v.log"
		die "scripts/package.sh $arch $v failed: see $logs/package-$v.log"
	fi
	rm -f "$out"/koecode_*
	cp "$work/build/packages/$arch/koecode_${v}_"* "$out/"
	grep '^package: ' "$logs/package-$v.log"
	echo "built in $((SECONDS - t0)) s"
}
if [[ "$reuse" == 1 ]]; then
	section "packages: the previous run's ($VA, $arch); the updates are left out, their key is gone"
	[[ -f "$deb" && -f "$appimage" ]] || die "--reuse: no packages of a previous run in $work/A"
	docker image inspect "$builder" >/dev/null 2>&1 || die "--reuse: no image $builder (run the gate once without it)"
else
	section "packages: scripts/package.sh $arch $VA and $VB, test builds signed with the test key"
	package "$VA" "$work/A"
	package "$VB" "$work/B"
fi
check "packages: the .deb ($(basename "$deb"))" test -s "$deb"
check "packages: the AppImage ($(basename "$appimage"))" test -s "$appimage"
check "packages: their updater signatures (.sig)" test -s "$deb.sig" -a -s "$appimage.sig"

if [[ "$reuse" == 0 ]]; then
	section "packages: the update manifests (scripts/write-manifest.ts), served on http://127.0.0.1:8099"
	base=http://127.0.0.1:8099/
	deb_key="linux-$appimage_arch-deb"
	# B, with its packages: the update.
	mkdir -p "$work/sites/B"
	cp "$deb_b" "$appimage_b" "$work/sites/B/"
	node scripts/write-manifest.ts --base-url "$base" --out "$work/sites/B/latest.json" "$work/B" ||
		die "scripts/write-manifest.ts failed for $VB"
	check "packages: latest.json of $VB has the .deb and the AppImage of linux-$appimage_arch, signed" \
		test "$(jq -r --arg v "$VB" '[.version == $v, (.platforms | keys | length == 2), (.platforms[] | .signature | length > 0)] | all' "$work/sites/B/latest.json")" = true
	# A, the installed version, and an older one: nothing to update.
	mkdir -p "$work/sites/same" "$work/sites/older"
	node scripts/write-manifest.ts --base-url "$base" --out "$work/sites/same/latest.json" "$work/A" ||
		die "scripts/write-manifest.ts failed for $VA"
	jq '.version = "0.9.0"' "$work/sites/same/latest.json" >"$work/sites/older/latest.json"
	# A signature swapped: the .deb's entry with the AppImage's signature (the same key, another file).
	mkdir -p "$work/sites/swapped"
	cp "$deb_b" "$work/sites/swapped/"
	jq --arg k "$deb_key" --arg a "linux-$appimage_arch-appimage" '.platforms[$k].signature = .platforms[$a].signature' \
		"$work/sites/B/latest.json" >"$work/sites/swapped/latest.json"
	# A package changed after it was signed: one byte more at its end.
	mkdir -p "$work/sites/tampered"
	cp "$deb_b" "$work/sites/tampered/"
	printf 'x' >>"$work/sites/tampered/$(basename "$deb_b")"
	cp "$work/sites/B/latest.json" "$work/sites/tampered/latest.json"
	# Another key: the same package signed with a key the app does not trust (bound to its version, as a build does).
	mkdir -p "$work/sites/other-key"
	cp "$deb_b" "$work/sites/other-key/"
	npx tauri signer sign -f "$key_dir/other.key" -p "" --app-version "$VB" "$work/sites/other-key/$(basename "$deb_b")" \
		>"$logs/sign-other-key.log" 2>&1 || die "cannot sign with the other key: see $logs/sign-other-key.log"
	jq --arg k "$deb_key" --arg sig "$(cat "$work/sites/other-key/$(basename "$deb_b").sig")" '.platforms[$k].signature = $sig' \
		"$work/sites/B/latest.json" >"$work/sites/other-key/latest.json"
	rm -f "$work/sites/other-key/"*.sig
	echo "manifests: $(cd "$work/sites" && echo *)"
fi

section "the gate's image ($image, from scripts/package-gate/Dockerfile)"
docker build --platform "linux/$arch" --build-arg "BUILDER=$builder" -t "$image" scripts/package-gate \
	>"$logs/gate-image.log" 2>&1 || die "cannot build $image: see $logs/gate-image.log"
echo "built"

# ---------------------------------------------------------------------------
# The dependency check, and its proof.

checked_deb="$deb"
if [[ -n "$drop" ]]; then
	section "deps: the .deb repacked without its dependency $drop (--drop-dependency)"
	checked_deb="$work/negative/dropped/$(basename "$deb")"
	mkdir -p "$(dirname "$checked_deb")"
	repack_without "$deb" "$checked_deb" "$drop" || die "cannot repack the .deb without $drop"
fi

section "deps: scripts/check-package-deps.sh in clean ubuntu:22.04 and ubuntu:24.04"
RC=0
scripts/check-package-deps.sh "$checked_deb" ubuntu:22.04 ubuntu:24.04 >"$logs/deps.log" 2>&1 || RC=$?
grep -E 'installed|needs|fails|ok$|every library resolves on' "$logs/deps.log" | grep -v ': every library resolves$' | sed 's/^/  /'
if [[ "$RC" != 0 ]]; then
	bad "deps: every library of every executable of the .deb resolves on ubuntu:22.04 and ubuntu:24.04"
	grep -E 'needs .*, which no installed package provides' "$logs/deps.log" | sed 's/^check-package-deps: /  missing: /'
	die "the dependency check failed (see $logs/deps.log): declare the dependency in bundle.linux.deb.depends of src-tauri/tauri.conf.json"
fi
ok "deps: every library of every executable of the .deb resolves on ubuntu:22.04 and ubuntu:24.04"

section "deps: the check's proof: the .deb without its WebKitGTK dependency must fail it"
negative="$work/negative/$(basename "$deb")"
RC=0
repack_without "$deb" "$negative" libwebkit2gtk-4.1-0 >"$logs/negative-repack.log" 2>&1 || RC=$?
cat "$logs/negative-repack.log"
check "deps: the .deb repacked without libwebkit2gtk-4.1-0" same "$RC" 0
RC=0
scripts/check-package-deps.sh "$negative" ubuntu:24.04 >"$logs/negative-deps.log" 2>&1 || RC=$?
grep -E 'needs libwebkit2gtk' "$logs/negative-deps.log" | head -3 | sed 's/^/  /'
check "deps: the check fails on it" test "$RC" -ne 0
check "deps: naming the library that does not resolve (libwebkit2gtk-4.1.so.0)" \
	grep -q 'needs libwebkit2gtk-4.1.so.0, which no installed package provides' "$logs/negative-deps.log"

# ---------------------------------------------------------------------------
# The .deb on a clean machine.

section "deb: a new clean machine (ubuntu:24.04, systemd, koe in a login session, Xvfb, tauri-driver)"
ctr_deb=''
machine deb
d="$ctr_deb"
as_root "$d" deb-clean "grep PRETTY_NAME /etc/os-release; echo \"PID 1: \$(cat /proc/1/comm)\"; id koe; loginctl show-user koe -p Linger 2>/dev/null || echo Linger=no; command -v koecode koecode-desktop || echo 'no koecode'; ls -A /home/koe"
check "deb: Ubuntu 24.04 with systemd as PID 1" contains "$OUT" "PID 1: systemd"
check "deb: koe is an unprivileged user (uid 1000) with linger off" contains "$OUT" "uid=1000(koe)"
check "deb: nothing of KoeCode on the machine" contains "$OUT" "no koecode"

docker cp "$deb" "$d:/tmp/" >/dev/null
t_install=$SECONDS
as_root "$d" deb-install "apt-get update -qq >/dev/null && apt-get install -y --no-install-recommends /tmp/$(basename "$deb")"
check "deb: apt install ./$(basename "$deb") ends with 0, asking for nothing by hand" same "$RC" 0
as_root "$d" deb-files "dpkg -s koecode | grep -E '^(Status|Version)'; grep -E '^(Name|Exec|Icon)=' /usr/share/applications/koecode.desktop; ls /usr/share/icons/hicolor/*/apps/koecode-desktop.png; ls -l /usr/bin/koecode /usr/bin/koecode-desktop; koecode version | head -1"
check "deb: dpkg says koecode $VA is installed" contains "$OUT" "Version: $VA"
check "deb: the menu entry (koecode.desktop) opens koecode-desktop" contains "$OUT" "Exec=koecode-desktop"
check "deb: with its icon in hicolor" contains "$OUT" "/apps/koecode-desktop.png"
check "deb: the engine at /usr/bin/koecode, a path without the version, says koecode $VA" contains "$OUT" "koecode $VA (linux/$arch"

section "deb: koe opens the app under Xvfb"
wd deb deb-open open /usr/bin/koecode-desktop
check "deb: the app opens (WebDriver) and its welcome lets the window in" same "$RC" 0
wd deb deb-connected connected
connected_secs=$((SECONDS - t_install))
check "deb: the window says its own engine is connected ($connected_secs s from apt install)" same "$RC" 0
check "deb: from apt install to the own engine connected in less than 2 minutes" test "$connected_secs" -lt 120
as_koe "$d" deb-unit "systemctl --user is-active koecode; grep '^ExecStart=' ~/.config/systemd/user/koecode.service"
check "deb: systemctl --user is-active koecode says active" same "$(head -1 <<<"$OUT")" active
check "deb: the unit runs /usr/bin/koecode serve --embedded" contains "$OUT" "ExecStart=/usr/bin/koecode serve --embedded"
wd deb deb-quit-dialog quit-dialog cancel
check "deb: Ctrl+Q in the webview asks how to quit" same "$RC" 0
check "deb: offering «Salir» and «Salir y detener las sesiones»" same "$OUT" $'quit\nquit_and_stop_sessions'

section "deb: a session of koecode client with the fake claude shows in the sidebar"
install_claude "$d" claude-install
check "deb: claude is the fake of the engine repository" same "$RC" 0
as_koe "$d" project-create "mkdir -p ~/gate-project && cd ~/gate-project && git init -q && koecode client project create gate /home/koe/gate-project --json"
project="$(jq -r '.id // empty' <<<"$OUT" 2>/dev/null)"
check "deb: koecode client created a project" test -n "$project"
as_koe "$d" session-create "koecode client session create '$project' --name gate-session --json"
session="$(jq -r '.id // empty' <<<"$OUT" 2>/dev/null)"
check "deb: koecode client created a session with the fake claude, and it is ready" test -n "$session" -a "$RC" = 0
wd deb deb-session session gate-session
check "deb: the session shows in the sidebar, under the own engine" contains "$OUT" "own/$session"
as_koe "$d" session-send "timeout 60 koecode client send '$session' 'gate A' --wait"
check "deb: the session answers a prompt (its conversation)" contains "$OUT" "Recibido: gate A"

# ---------------------------------------------------------------------------
# The own engine in systemd: the same machine.

section "engine: «Salir» leaves the engine running"
pid1="$(unit "$d" MainPID)"
restarts1="$(unit "$d" NRestarts)"
quit_app deb engine-quit quit
check "engine: «Salir» ends the app's process" same "$RC" 0
check "engine: the unit is still active" same "$(unit "$d" ActiveState)" active
check "engine: with the same pid of the engine ($pid1)" same "$(unit "$d" MainPID)" "$pid1"
as_koe "$d" engine-quit-send "timeout 60 koecode client send '$session' 'sin ventana' --wait"
check "engine: koecode client still drives the session" contains "$OUT" "Recibido: sin ventana"

section "engine: reopening the app adopts the running engine"
wd deb engine-reopen open /usr/bin/koecode-desktop
wd deb engine-reopen-connected connected
check "engine: the reopened window says its own engine is connected" same "$RC" 0
wd deb engine-reopen-session session gate-session
check "engine: with the session in the sidebar" contains "$OUT" "own/$session"
check "engine: the unit was not restarted: the same pid ($pid1)" same "$(unit "$d" MainPID)" "$pid1"
check "engine: and the same number of restarts ($restarts1)" same "$(unit "$d" NRestarts)" "$restarts1"

section "engine: «Salir y detener las sesiones» stops it for good"
shutdowns="$(engine_log "$d" 'shutdown: a client asks to stop the engine')"
quit_app deb engine-stop quit_and_stop_sessions
check "engine: the app closes" same "$RC" 0
poll 20 "$d" "test \"\$(systemctl --user -M koe@ show koecode -p ActiveState --value)\" = inactive"
check "engine: the unit is inactive" same "$RC" 0
as_root "$d" engine-stop-unit "systemctl --user -M koe@ show koecode -p ActiveState -p Result -p ExecMainStatus; grep 'shutdown: a client asks to stop the engine' /home/koe/.local/state/koecode/logs/engine.log | tail -1"
check "engine: the engine exited with 0" contains "$OUT" $'\nExecMainStatus=0'
check "engine: asked by the app with engine.shutdown, as desktop_app" test "$(engine_log "$d" 'shutdown: a client asks to stop the engine')" -eq $((shutdowns + 1)) -a -n "$(grep '"role":"desktop_app"' <<<"$OUT")"
sleep 30
check "engine: and it is still inactive 30 s later" same "$(unit "$d" ActiveState)" inactive
check "engine: with no engine process left" test -z "$(docker exec "$d" pgrep -u koe -x koecode)"

section "engine: reopening the app starts the unit again"
wd deb engine-restart open /usr/bin/koecode-desktop
wd deb engine-restart-connected connected
check "engine: the window says its own engine is connected" same "$RC" 0
check "engine: the unit is active again" same "$(unit "$d" ActiveState)" active
pid2="$(unit "$d" MainPID)"
check "engine: with a new engine ($pid1 -> $pid2)" test -n "$pid2" -a "$pid2" != "$pid1" -a "$pid2" != 0
wd deb engine-restart-session session gate-session
check "engine: the session is back in the sidebar" contains "$OUT" "own/$session"
as_koe "$d" engine-restart-history "koecode client history '$session' --json"
check "engine: with its conversation" contains "$OUT" "Recibido: gate A"

section "engine: kill -9, and systemd brings it back"
docker exec "$d" kill -9 "$pid2"
poll 20 "$d" "p=\$(systemctl --user -M koe@ show koecode -p MainPID --value); test \"\$(systemctl --user -M koe@ show koecode -p ActiveState --value)\" = active -a \"\$p\" != 0 -a \"\$p\" != $pid2"
check "engine: after kill -9 the unit is active with a new engine in less than 10 s ($WAITED s)" test "$RC" = 0 -a "$WAITED" -lt 10
wd deb engine-kill-connected connected
check "engine: the open window reconnects by itself" same "$RC" 0
as_koe "$d" engine-kill-send "timeout 60 koecode client send '$session' 'tras kill' --wait"
check "engine: and the session answers again" contains "$OUT" "Recibido: tras kill"

section "engine: closing the last login session, without linger and with it"
check "engine: koe has no linger" contains "$(docker exec "$d" loginctl show-user koe -p Linger)" "Linger=no"
quit_app deb engine-logout-quit quit
close_sessions "$d"
# logind stops the user's manager (and the engine with it) UserStopDelaySec (10 s) after the last session.
poll 40 "$d" '! pgrep -u koe -x koecode >/dev/null && ! systemctl is-active -q user@1000.service'
check "engine: without linger, the engine stops when koe's last session closes (in $WAITED s)" same "$RC" 0
start_driver deb
wd deb engine-linger-open open /usr/bin/koecode-desktop
wd deb engine-linger-connected connected
check "engine: the app starts the engine again" same "$RC" 0
wd deb engine-linger-settings settings engines
wd deb engine-linger-settings-card click '[data-navigates][data-kind="own"]'
wd deb engine-linger-off wait '[data-setting="keep-engine"] input[role="switch"]:not(:checked):not(:disabled)'
check "engine: «Mantener el motor con la sesión cerrada» is off and can be changed" same "$RC" 0
wd deb engine-linger-click click '[data-setting="keep-engine"] input[role="switch"]'
wd deb engine-linger-on wait '[data-setting="keep-engine"] input[role="switch"]:checked'
check "engine: switching it on" same "$RC" 0
check "engine: loginctl show-user says Linger=yes" contains "$(docker exec "$d" loginctl show-user koe -p Linger)" "Linger=yes"
wd deb engine-linger-back sessions
wd deb engine-linger-again settings engines
wd deb engine-linger-again-card click '[data-navigates][data-kind="own"]'
wd deb engine-linger-shown wait '[data-setting="keep-engine"] input[role="switch"]:checked'
check "engine: Settings shows it on again when reopened" same "$RC" 0
pid4="$(unit "$d" MainPID)"
quit_app deb engine-linger-quit quit
close_sessions "$d"
poll 30 "$d" "test -z \"\$(loginctl list-sessions --no-legend | awk '\$3 == \"koe\"')\""
sleep 15
check "engine: with linger, the engine keeps running after koe's last session closed (pid $pid4)" \
	test -n "$pid4" -a "$(docker exec "$d" pgrep -u koe -x koecode)" = "$pid4"
start_driver deb

section "licenses: «Acerca de» and «Licencias» from the native Help menu"
wd deb licenses-open open /usr/bin/koecode-desktop
wd deb licenses-connected connected
check "licenses: the app opens again, with its engine connected" same "$RC" 0
# Linger back off, from the switch.
wd deb licenses-linger-settings settings engines
wd deb licenses-linger-settings-card click '[data-navigates][data-kind="own"]'
wd deb licenses-linger-click click '[data-setting="keep-engine"] input[role="switch"]:checked'
wd deb licenses-linger-off wait '[data-setting="keep-engine"] input[role="switch"]:not(:checked)'
check "engine: switching «Mantener el motor…» off again (Linger=no)" \
	test "$RC" = 0 -a -n "$(docker exec "$d" loginctl show-user koe -p Linger | grep -x Linger=no)"
wd deb licenses-sessions sessions
help_item deb licenses-help-about 0
wd deb licenses-about wait '[role="dialog"][data-dialog="about"] [data-version="app"]'
check "licenses: Help › «Acerca de KoeCode» opens «Acerca de», with the app's version ($VA)" same "$OUT" "$VA"
check "licenses: and the bundled engine's version ($VA)" same "$OUT" "$VA"
wd deb licenses-about-copyright wait '[role="dialog"][data-dialog="about"] [data-about="copyright"]'
check "licenses: and the copyright line" contains "$OUT" "Think Big Labs"
wd deb licenses-about-button click '[role="dialog"][data-dialog="about"] [data-action="licenses"]'
wd deb licenses-from-about wait '[role="dialog"][data-dialog="licenses"] [data-licenses="list"]'
check "licenses: its button opens «Licencias»" same "$RC" 0
wd deb licenses-close click '[role="dialog"][data-dialog="licenses"] .koe-ui-dialog-primary'
wd deb licenses-closed gone '[role="dialog"]'
help_item deb licenses-help-licenses 1
wd deb licenses-list wait '[role="dialog"][data-dialog="licenses"] [data-licenses="list"]' data-licenses
check "licenses: Help › «Licencias» opens the list" same "$OUT" list
wd deb licenses-count count '[data-licenses="list"] [data-license-entry]'
entries="$(jq '.entries | length' packages/distribution/licenses/third-party-licenses.json)"
check "licenses: with every entry of the list ($OUT of $entries)" same "$OUT" "$entries"
wd deb licenses-engine wait '[data-license-entry="KoeCode engine (koecode)"]'
check "licenses: each with its name, license and copyright (the engine: GPL-3.0-or-later, © 2026 Think Big Labs)" \
	test "$RC" = 0 -a -n "$(grep 'GPL-3.0-or-later' <<<"$OUT" | grep 'Think Big Labs')"
wd deb licenses-tauri-click click '[data-license-entry="tauri"]'
wd deb licenses-detail wait '[data-licenses="detail"] [data-license="license"]'
check "licenses: an entry opens its detail (tauri: $OUT)" contains "$OUT" "Apache-2.0 OR MIT"
wd deb licenses-texts count '[data-licenses="detail"] [data-license-text]'
check "licenses: with the full text of each of its two licenses, inside the app" same "$OUT" 2
wd deb licenses-text wait '[data-licenses="detail"] [data-license-text]'
check "licenses: a full license text, not a name" test "${#OUT}" -gt 500
wd deb licenses-back click '[data-licenses="detail"] [data-action="back"]'
wd deb licenses-back-list wait '[data-licenses="list"]' data-licenses
check "licenses: and back to the list" same "$OUT" list
wd deb licenses-close2 click '[role="dialog"][data-dialog="licenses"] .koe-ui-dialog-primary'

# ---------------------------------------------------------------------------
# Updates of the .deb.

if [[ "$reuse" == 0 ]]; then
	section "updates: the same version, and an older one, are up to date"
	serve "$d" same
	wd deb updates-settings settings help
	wd deb updates-app-version wait '.koe-distribution-updates [data-version="app"]'
	check "updates: Settings › Help and About says the app's version ($VA)" same "$OUT" "$VA"
	for site in same older; do
		before="$(downloads "$d")"
		[[ "$site" == older ]] && serve "$d" older
		wd deb "updates-$site-check" click '[data-action="check-updates"]'
		update_state deb "updates-$site" up_to_date
		check "updates: latest.json with $([[ $site == same ]] && echo "the same version ($VA)" || echo 'an older version (0.9.0)'): up to date" localized "$OUT" update_up_to_date
		check "updates: and nothing downloaded" same "$(downloads "$d")" "$before"
	done

	app1="$(app_pid "$d")"
	for site in swapped tampered other-key; do
		section "updates: a bad manifest ($site) installs nothing"
		serve "$d" "$site"
		wd deb "updates-$site-check" click '[data-action="check-updates"]'
		update_state deb "updates-$site-found" available
		check "updates: ($site) $VB is offered" contains "$OUT" "$VB"
		wd deb "updates-$site-install" click '[data-action="install-update"]'
		update_state deb "updates-$site" error
		check "updates: ($site) the app says the signature is not valid" localized "$OUT" update_error_signature
		check "updates: ($site) koecode $VA is still the one installed" \
			same "$(docker exec "$d" dpkg-query -W -f '${Version}' koecode)" "$VA"
		check "updates: ($site) and the app still runs, the same process" same "$(app_pid "$d")" "$app1"
	done

	section "updates: the .deb of $VB installs and the app reopens in it"
	pid5="$(unit "$d" MainPID)"
	restart_asks="$(engine_log "$d" 'restart: a client asks to restart')"
	serve "$d" B
	wd deb updates-b-check click '[data-action="check-updates"]'
	update_state deb updates-b-found available
	check "updates: $VB is offered" contains "$OUT" "$VB"
	wd deb updates-b-install click '[data-action="install-update"]'
	poll 180 "$d" "test \"\$(dpkg-query -W -f '\${Version}' koecode)\" = $VB && p=\$(pgrep -u koe -x koecode-desktop) && test -n \"\$p\" -a \"\$p\" != $app1 && readlink /proc/\$p/exe"
	check "updates: dpkg says $VB is installed (sudo, only for dpkg, in $WAITED s)" same "$(docker exec "$d" dpkg-query -W -f '${Version}' koecode)" "$VB"
	check "updates: the app reopened by itself, a new process of /usr/bin/koecode-desktop" same "$OUT" /usr/bin/koecode-desktop
	check "updates: the package came from the local server" test "$(downloads "$d")" -ge 1
	wd deb updates-b-close close

	section "updates: the engine, still $VA with an idle session, restarts into $VB"
	poll 120 "$d" "su -l koe -c 'koecode client info --json' | grep -q '\"engine_version\": \"$VB\"'"
	check "updates: engine.info says $VB (in $WAITED s)" same "$RC" 0
	check "updates: the unit started a new engine" test "$(unit "$d" MainPID)" != "$pid5"
	check "updates: the app asked engine.restart_when_idle once, without force" \
		test "$(engine_log "$d" 'restart: a client asks to restart')" -eq $((restart_asks + 1)) -a "$(engine_log "$d" '"force":false,"role":"desktop_app"')" -ge 1
	as_koe "$d" updates-b-history "koecode client history '$session' --json"
	check "updates: the session keeps its conversation" contains "$OUT" "Recibido: gate A"
	as_koe "$d" updates-b-send "timeout 60 koecode client send '$session' 'en B' --wait"
	check "updates: and answers on the new engine" contains "$OUT" "Recibido: en B"
	sleep 5
	check "updates: the app asked only once for this pair of versions" \
		test "$(engine_log "$d" 'restart: a client asks to restart')" -eq $((restart_asks + 1))
	# The reopened app is not WebDriver's: it goes, and WebDriver opens the app again to read its version.
	docker exec "$d" pkill -u koe -x koecode-desktop
	poll 20 "$d" '! pgrep -u koe -x koecode-desktop >/dev/null'
	wd deb updates-b-open open /usr/bin/koecode-desktop
	wd deb updates-b-settings settings help
	wd deb updates-b-version wait '.koe-distribution-updates [data-version="app"]'
	check "updates: the app is $VB" same "$OUT" "$VB"
	check "updates: and carries the engine $VB" same "$OUT" "$VB"
fi
wd deb deb-close close

section "deb: koecode service uninstall, then apt remove"
check "deb: the README says to run koecode service uninstall before apt remove" grep -q 'koecode service uninstall' README.md
as_koe "$d" service-uninstall "koecode service uninstall; echo \"[uninstall \$?]\"; test -e ~/.config/systemd/user/koecode.service && echo 'unit present' || echo 'unit gone'"
check "deb: koecode service uninstall removes the user's unit" contains "$OUT" "unit gone"
as_root "$d" deb-remove "apt-get remove -y koecode >/dev/null 2>&1; echo \"[remove \$?]\"; for f in /usr/bin/koecode /usr/bin/koecode-desktop /usr/share/applications/koecode.desktop; do test -e \$f && echo \"present: \$f\" || echo \"gone: \$f\"; done; dpkg -s koecode 2>&1 | grep '^Status' || echo 'not installed'"
check "deb: apt remove ends with 0" contains "$OUT" "[remove 0]"
check "deb: the app, its engine and its menu entry are gone" lacks "$OUT" "present:"
drop_machine deb

# ---------------------------------------------------------------------------
# The AppImage on a clean machine.

section "appimage: a new clean machine, without the .deb"
ctr_appimage=''
machine appimage
a="$ctr_appimage"
app="/home/koe/Applications/KoeCode.AppImage"
docker exec "$a" mkdir -p /home/koe/Applications
docker cp "$appimage" "$a:$app" >/dev/null
as_root "$a" appimage-clean "chown -R koe:koe /home/koe/Applications && chmod 755 $app; command -v koecode || echo 'no koecode'; ls -A /home/koe/.local/lib/koecode 2>/dev/null || echo 'no stable copy'"
check "appimage: no koecode installed and no stable copy before" same "$OUT" $'no koecode\nno stable copy'
# B is published before the app opens: the check at its start («Buscar actualizaciones automáticamente», on by
# default) finds it.
[[ "$reuse" == 0 ]] && serve "$a" B
wd appimage appimage-open open "$app"
check "appimage: the AppImage opens (extracted, no FUSE)" same "$RC" 0
wd appimage appimage-connected connected
check "appimage: the window says its own engine is connected" same "$RC" 0
as_koe "$a" appimage-copy "ls -l ~/.local/lib/koecode/; ~/.local/lib/koecode/koecode version | head -1; systemctl --user is-active koecode; grep '^ExecStart=' ~/.config/systemd/user/koecode.service"
check "appimage: the engine was copied to ~/.local/lib/koecode/koecode ($VA)" contains "$OUT" "koecode $VA (linux/$arch"
check "appimage: the unit runs that copy with serve --embedded" contains "$OUT" "ExecStart=/home/koe/.local/lib/koecode/koecode serve --embedded"
check "appimage: the unit points at nothing inside the AppImage" lacks "$(grep '^ExecStart=' <<<"$OUT")" "/tmp/"
check "appimage: and it is active" contains "$OUT" $'\nactive\n'

if [[ "$reuse" == 0 ]]; then
	section "updates: the AppImage finds $VB at its start, replaces its file and reopens in it"
	sha_b="$(shasum -a 256 "$appimage_b" | cut -d' ' -f1)"
	pid6="$(unit "$a" MainPID)"
	app2="$(app_pid "$a")"
	wd appimage updates-ai-settings settings help
	update_state appimage updates-ai-found available
	check "updates: (AppImage) the check at the start offers $VB, before anyone asks" contains "$OUT" "$VB"
	check "updates: (AppImage) nothing downloaded until it is accepted" same "$(downloads "$a")" 0
	wd appimage updates-ai-install click '[data-action="install-update"]'
	poll 180 "$a" "test \"\$(sha256sum $app | cut -d' ' -f1)\" = $sha_b && p=\$(pgrep -u koe -x koecode-desktop) && test -n \"\$p\" -a \"\$p\" != $app2"
	check "updates: (AppImage) the .AppImage file is now $VB's, and the app reopened by itself (in $WAITED s)" same "$RC" 0
	check "updates: (AppImage) still where it was, executable" test -n "$(docker exec "$a" find "$app" -perm -u+x)"
	wd appimage updates-ai-close close
	# Without the .deb there is no koecode on the PATH: the client is the stable copy's.
	poll 120 "$a" "su -l koe -c '~/.local/lib/koecode/koecode client info --json' | grep -q '\"engine_version\": \"$VB\"'"
	check "updates: (AppImage) its engine restarts into $VB (in $WAITED s)" same "$RC" 0
	check "updates: (AppImage) a new engine of the unit" test "$(unit "$a" MainPID)" != "$pid6"
	as_koe "$a" updates-ai-copy "\$HOME/.local/lib/koecode/koecode version | head -1; grep '^ExecStart=' \$HOME/.config/systemd/user/koecode.service"
	check "updates: (AppImage) the stable copy of the engine is $VB" contains "$OUT" "koecode $VB (linux/$arch"
	check "updates: (AppImage) the unit still runs the stable copy" contains "$OUT" "ExecStart=/home/koe/.local/lib/koecode/koecode serve --embedded"
	check "updates: (AppImage) no temporary file left next to it" same "$(docker exec "$a" ls -A /home/koe/.local/lib/koecode)" koecode
	check "updates: (AppImage) restart_when_idle asked once, without force, as desktop_app" \
		same "$(engine_log "$a" '"msg":"restart: a client asks to restart","force":false,"role":"desktop_app"')" 1
	docker exec "$a" pkill -u koe -x koecode-desktop
	poll 20 "$a" '! pgrep -u koe -x koecode-desktop >/dev/null'
	wd appimage updates-ai-open open "$app"
	wd appimage updates-ai-settings2 settings help
	wd appimage updates-ai-version wait '.koe-distribution-updates [data-version="app"]'
	check "updates: (AppImage) the app is $VB" same "$OUT" "$VB"
fi
wd appimage appimage-close close
drop_machine appimage

# ---------------------------------------------------------------------------
# A system without systemd.

section "nosystemd: a container without systemd; the .deb's app starts its engine as its own process"
ctr_nosystemd=''
machine nosystemd nosystemd
n="$ctr_nosystemd"
docker cp "$deb" "$n:/tmp/" >/dev/null
as_root "$n" nosystemd-install "echo \"PID 1: \$(cat /proc/1/comm)\"; apt-get update -qq >/dev/null && apt-get install -y --no-install-recommends /tmp/$(basename "$deb") >/dev/null 2>&1; echo \"[install \$?]\""
check "nosystemd: PID 1 is not systemd" lacks "$OUT" "PID 1: systemd"
check "nosystemd: apt installs the .deb" contains "$OUT" "[install 0]"
wd nosystemd nosystemd-open open /usr/bin/koecode-desktop
check "nosystemd: the app opens" same "$RC" 0
wd nosystemd nosystemd-connected connected
check "nosystemd: the window says its own engine is connected" same "$RC" 0
as_root "$n" nosystemd-engine "p=\$(pgrep -u koe -x koecode); echo \"engine \$p, parent \$(ps -o comm= -p \$(ps -o ppid= -p \$p))\"; test -e /home/koe/.config/systemd/user/koecode.service && echo 'unit written' || echo 'no unit'"
check "nosystemd: the engine is a process of the app (the window's way of E-1)" contains "$OUT" "parent koecode-desktop"
check "nosystemd: and no unit was written" contains "$OUT" "no unit"
as_koe "$n" nosystemd-info "koecode client info --json"
check "nosystemd: and it works (engine.info answers, $VA)" contains "$OUT" "\"engine_version\": \"$VA\""
wd nosystemd nosystemd-settings settings engines
wd nosystemd nosystemd-settings-card click '[data-navigates][data-kind="own"]'
wd nosystemd nosystemd-keep wait '[data-setting="keep-engine"][data-unavailable="no_systemd"] input[role="switch"]:disabled:not(:checked)'
check "nosystemd: «Mantener el motor con la sesión cerrada» is off and cannot be changed" same "$RC" 0
wd nosystemd nosystemd-keep-why wait '[data-setting="keep-engine"] .koe-ui-form-row-detail'
check "nosystemd: with its reason, localized" localized "$OUT" keep_engine_unavailable_no_systemd
wd nosystemd nosystemd-close close
drop_machine nosystemd

# ---------------------------------------------------------------------------

section "result"
echo "$passes checks passed, ${#failures[@]} failed, in $((SECONDS - started)) s; logs in $logs"
if [[ ${#failures[@]} -gt 0 ]]; then
	printf '  FAIL  %s\n' "${failures[@]}"
	exit 1
fi
if [[ "$reuse" == 1 ]]; then
	echo "package-gate: every check passed, but --reuse left the updates out: not the gate's green"
	exit 2
fi
echo "package-gate: green"
