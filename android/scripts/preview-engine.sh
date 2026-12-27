#!/usr/bin/env bash
# The real engine of the preview's tests on a device, on this computer: the instrumented test of the preview
# through the engine (PreviewThroughEngineDeviceTest) and the screenshots of the preview's own pages. The fake
# engines (scripts/fake-hosts.sh) have no loopback tunnel, so these need the engine itself, built from ../engine.
#
#   scripts/preview-engine.sh serve <state dir>   builds and starts, until it gets SIGTERM or SIGINT:
#       - the engine (`koecode serve`, the koecode_testkey build) on 127.0.0.1, a port the system picks, which the
#         emulator reaches at 10.0.2.2, with remote access through the relay below and nothing of this computer's
#         own setup (its home, app folder and update address are in the state dir);
#       - the daemon's test relay (internal/testutil/testrelay) on 127.0.0.1, for the Tailcat route; a device
#         reaches it with `adb reverse` of its port, which the pairing link names on 127.0.0.1;
#       - the daemon's development server (internal/testutil/devserver) on ::1 only, as Vite listens: a page,
#         its API on a second port and a WebSocket echo. Nothing listens on the device's own loopback, so a page
#         that loads came through the engine.
#     Once all of them listen it writes <state dir>/ready: page_port, api_port and relay_port, one `name=value` a
#     line. Logs: engine.log, relay.log and devserver.log in the state dir.
#   scripts/preview-engine.sh link <state dir>    a fresh pairing link of that engine, with its Tailcat address,
#       base64url-encoded (an instrumentation argument cannot carry `&`). The engine has one pairing window at a
#       time and a new link replaces the one before, so take it right before the test that pairs with it.
#
# Needs Go: $KOE_GO, or `go` on the PATH (as the guide's step of check.sh).
set -euo pipefail

source "$(dirname "$0")/common.sh"

mode="${1:-}"
state="${2:-}"
[[ ( "$mode" == serve || "$mode" == link ) && -n "$state" ]] || {
    printf 'usage: scripts/preview-engine.sh serve|link <state dir>\n' >&2
    exit 2
}
state="$(mkdir -p "$state" && cd "$state" && pwd)"
bin="$state/bin"
data="$state/data"
# A Unix socket's path has at most 104 bytes on macOS, too few for the build folder: a short one in /tmp, named
# after the state dir (link mode finds it the same way), removed when the engine stops.
socket="/tmp/kcpe-$(printf '%s' "$state" | shasum | cut -c 1-12).sock"

# engine_env <command…>: runs the engine's binaries without what would reach the developer's setup: git's
# repository variables, the agents' credentials, their home.
engine_env() {
    local unset=() name
    for name in $(compgen -e); do
        case "$name" in
            GIT_*|*API_KEY*|*OAUTH_TOKEN*|*AUTH_TOKEN*) unset+=(-u "$name") ;;
        esac
    done
    env "${unset[@]+"${unset[@]}"}" \
        HOME="$state/home" KOECODE_APP_DIR="$state/app" KOECODE_APP_PREFS="$state/app/prefs.plist" \
        KOECODE_UPDATE_BASE="http://127.0.0.1:9/" "$@"
}

if [[ "$mode" == link ]]; then
    [[ -x "$bin/koecode" && -S "$socket" ]] || { printf 'preview-engine: no engine running in %s\n' "$state" >&2; exit 1; }
    # Until the engine's remote access is up: a link without its Tailcat address (tc) pairs only by a host.
    for _ in $(seq 1 120); do
        out="$(engine_env "$bin/koecode" pair --json --data-dir "$data" --socket "$socket" 2>/dev/null || true)"
        link="$(printf '%s' "$out" | sed -n 's/.*"link"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | sed 's/\\u0026/\&/g')"
        if [[ "$link" == *"tc="* ]]; then
            printf '%s' "$link" | base64 | tr '+/' '-_' | tr -d '=\n'
            printf '\n'
            exit 0
        fi
        sleep 0.5
    done
    printf 'preview-engine: no pairing link with remote access within 60 s (%s/engine.log)\n' "$state" >&2
    exit 1
fi

go_bin="${KOE_GO:-$(command -v go || true)}"
[[ -n "$go_bin" && -x "$go_bin" ]] || { printf 'preview-engine: Go not found (install it or set KOE_GO)\n' >&2; exit 1; }
daemon="$root/../engine"

rm -rf "$bin" "$data" "${state:?}/home" "$state/app" "$state/ready" "$socket"
mkdir -p "$bin" "$data" "$state/home" "$state/app"
(
    cd "$daemon"
    "$go_bin" build -tags koecode_testkey -o "$bin/koecode" ./cmd/koecode
    "$go_bin" build -o "$bin/testrelay" ./internal/testutil/testrelay
    "$go_bin" build -o "$bin/devserver" ./internal/testutil/devserver
)

pids=()
stop_all() {
    local pid
    for pid in "${pids[@]+"${pids[@]}"}"; do kill "$pid" 2>/dev/null || true; done
    for pid in "${pids[@]+"${pids[@]}"}"; do wait "$pid" 2>/dev/null || true; done
    rm -f "$state/ready" "$socket"
}
trap stop_all EXIT
trap 'exit 0' TERM INT

# first_line <file> <pattern> <pid>: the first line of <file> that matches <pattern>, once <pid> writes it (60 s).
first_line() {
    local file=$1 pattern=$2 pid=$3 line
    for _ in $(seq 1 600); do
        line="$(grep -m 1 -E "$pattern" "$file" 2>/dev/null || true)"
        [[ -n "$line" ]] && { printf '%s' "$line"; return 0; }
        kill -0 "$pid" 2>/dev/null || return 1
        sleep 0.1
    done
    return 1
}

"$bin/testrelay" -quiet -until-signal > "$state/relay.out" 2> "$state/relay.log" &
pids+=($!)
relay="$(first_line "$state/relay.out" '^relay ' "${pids[0]}")" || { printf 'preview-engine: the relay did not start (%s/relay.log)\n' "$state" >&2; exit 1; }
relay="${relay#relay }"

"$bin/devserver" -bind ::1 -watch-stdin=false > "$state/devserver.out" 2> "$state/devserver.log" &
pids+=($!)
ports="$(first_line "$state/devserver.out" 'page_port' "${pids[1]}")" || { printf 'preview-engine: the development server did not start (%s/devserver.log)\n' "$state" >&2; exit 1; }
page_port="$(printf '%s' "$ports" | sed -n 's/.*"page_port":\([0-9]*\).*/\1/p')"
api_port="$(printf '%s' "$ports" | sed -n 's/.*"api_port":\([0-9]*\).*/\1/p')"

# Connections from the local network are off by default: the engine's port opens only with the user's setting on.
mkdir -p "$data"
if [[ "${KOECODE_SETTINGS_AVD:-}" == "" ]]; then
    printf '{"enabled": true}\n' > "$data/local-network.json"
fi
engine_env "$bin/koecode" serve --embedded --data-dir "$data" --socket "$socket" \
    --listen 127.0.0.1:0 --tailcat-derp "$relay" --tailcat-derp-insecure --name preview-test \
    > "$state/engine.log" 2>&1 &
pids+=($!)
for _ in $(seq 1 600); do
    [[ -S "$socket" ]] && break
    kill -0 "${pids[2]}" 2>/dev/null || { cat "$state/engine.log" >&2; exit 1; }
    sleep 0.1
done
[[ -S "$socket" ]] || { printf 'preview-engine: the engine did not start (%s/engine.log)\n' "$state" >&2; exit 1; }

printf 'page_port=%s\napi_port=%s\nrelay_port=%s\n' "$page_port" "$api_port" "${relay##*:}" > "$state/ready.tmp"
mv "$state/ready.tmp" "$state/ready"
printf 'preview-engine: ready (page %s, API %s, relay %s)\n' "$page_port" "$api_port" "$relay"
# In the settings scenario the phone takes turns with a local socket client.
if [[ "${KOECODE_SETTINGS_AVD:-}" != "" ]]; then
    preview_cli() {
        engine_env "$bin/koecode" "$@" --data-dir "$data" --socket "$socket"
    }
    # Each marker is created after the device read and removed after the socket read.
    device_file() {
        "$ANDROID_HOME/platform-tools/adb" -s "$KOECODE_SETTINGS_AVD" shell run-as ai.koecode.android "$@"
    }
    check_direct() {
        local marker="cache/settings-$api_port-$1" status
        for _ in $(seq 1 600); do
            if device_file test -f "$marker" 2>/dev/null; then
                status=$(preview_cli local-network status)
                grep -Fx "Connections from the local network: $2" <<< "$status"
                grep -Fx "Additional address: $3" <<< "$status"
                device_file rm "$marker"
                return 0
            fi
            sleep 0.2
        done
        printf 'Timed out waiting for %s\n' "$1" >&2
        return 1
    }
    check_direct opened on none
    preview_cli local-network address studio.example
    check_direct added on studio.example
    check_direct rejected on studio.example
    check_direct replaced on desk.example:9999
    preview_cli local-network off
    check_direct closed off desk.example:9999
    check_direct cleared off none
    preview_cli local-network on
    check_direct reopened on none
    check_direct disabled off none
    check_direct disconnected off none
    preview_cli remote status | grep -Fx 'Remote access: off'
    preview_cli local-network status | grep -Fx 'Direct addresses: none'
    touch "$data/local-only"
fi
# Until stopped, or until one of them ends.
while true; do
    for pid in "${pids[@]}"; do
        kill -0 "$pid" 2>/dev/null || { printf 'preview-engine: a process ended (logs in %s)\n' "$state" >&2; exit 1; }
    done
    sleep 1
done
