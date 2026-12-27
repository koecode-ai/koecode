#!/usr/bin/env bash
# Starts the fake engines on this computer, for the emulator (it reaches the computer's loopback at
# 10.0.2.2) and for trying the app by hand. Never a real engine.
#
#   scripts/fake-hosts.sh [options]
#
#   --engine-port N         the fake KoeWire engine's port (default 8767; a real engine uses 8765)
#   --pin PIN               the engine's pairing PIN (default 123456)
#   --token TOKEN           the one-time token of its pairing link (default fake-token)
#   --link-host HOST        the host written in the pairing link (default 10.0.2.2, the emulator's
#                           computer)
#   --keep-window-open      a successful pairing does not close the engines' windows (same PIN and
#                           token for the next one): the instrumented tests pair on every run
#   --state-dir DIR         keeps certificates and paired devices between runs
#                           (default $KOECODE_BUILD_DIR/fake-hosts)
#   --notice-seconds N      the engine sends an engine.notice event every N seconds (default: none)
#   --fixtures              the engine replays protocol/schema/koewire/fixtures to every authenticated client
#   --duration-seconds N    stops by itself after N seconds (unattended runs)
#   --scenario NAME         the engine plays the scenario NAME (demo, demo-2, koe-sessions, home, chat-thread, plans, demo-en and demo-2-en in
#                           English, and store and store-en for the Play screenshots; testing/fake-engine, ai.koecode.testing.scenario):
#                           its sessions, projects, chats and answers (for the UI tests)
#   --beat-ms N             with a scenario, the time between the beats of an answer (default 300)
#   --second                with a scenario, a second engine (port engine+1, 8768) playing
#                           --second-scenario (default demo-2), for the session list with two engines
#   --second-scenario NAME  the scenario of the second engine
#
# With a scenario, each engine also listens for plain HTTP commands on its port + 100 (engine 8867,
# second engine 8868), reached from the emulator at 10.0.2.2:
#   curl http://127.0.0.1:8867/reset   the scenario starts over; the clients are dropped and reload it
#   curl http://127.0.0.1:8867/drop    connections cut without a word
#   curl http://127.0.0.1:8867/down    cut, and new connections refused: a host that fell
#   curl http://127.0.0.1:8867/up      back
#   curl -d '{"session_id":"…","text":"hola"}' 'http://127.0.0.1:8867/device_rpc?method=clipboard.copy'
#                                      a device call to the app (any KoeWire device method), answered with the
#                                      app's answer as JSON
#   curl -d 'hola' 'http://127.0.0.1:8867/agent_terminal_print?session_id=…'
#                                      that session's agent prints the body into its terminal
#
# Each engine prints one JSON line per event, prefixed with its name: the engine's first lines give its
# port, its SPKI SHA-256 and the pairing link to open on the emulator:
#   adb shell am start -a android.intent.action.VIEW -d '<link>'
# Ctrl-C stops everything.
set -euo pipefail

source "$(dirname "$0")/common.sh"

engine_port=8767
pin=123456
token=fake-token
link_host=10.0.2.2
state_dir="$KOECODE_BUILD_DIR/fake-hosts"
notice_seconds=""
fixtures=false
duration=""
keep_window=false
scenario=""
beat_ms=300
second=false
second_scenario=demo-2
while (( $# > 0 )); do
    case "$1" in
        --engine-port) engine_port="$2"; shift 2 ;;
        --pin) pin="$2"; shift 2 ;;
        --token) token="$2"; shift 2 ;;
        --link-host) link_host="$2"; shift 2 ;;
        --state-dir) state_dir="$2"; shift 2 ;;
        --notice-seconds) notice_seconds="$2"; shift 2 ;;
        --fixtures) fixtures=true; shift ;;
        --duration-seconds) duration="$2"; shift 2 ;;
        --keep-window-open) keep_window=true; shift ;;
        --scenario) scenario="$2"; shift 2 ;;
        --beat-ms) beat_ms="$2"; shift 2 ;;
        --second) second=true; shift ;;
        --second-scenario) second_scenario="$2"; shift 2 ;;
        -h|--help) sed -n '2,42p' "$0"; exit 0 ;;
        *) printf 'Unknown option: %s (see --help)\n' "$1" >&2; exit 2 ;;
    esac
done
mkdir -p "$state_dir/engine"
fixtures_dir="$root/../protocol/schema/koewire/fixtures"
if [[ "$second" == true && -z "$scenario" ]]; then
    printf -- '--second needs --scenario\n' >&2; exit 2
fi

./gradlew --console=plain -q -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" :testing:fake-engine:installDist
engine_bin="$KOECODE_BUILD_DIR/testing-fake-engine/install/fake-engine/bin/fake-engine"
[[ -x "$engine_bin" ]] || { printf 'No fake engine at %s\n' "$engine_bin" >&2; exit 1; }

engine_args=(--port "$engine_port" --pin "$pin" --token "$token" --link-host "$link_host" --state-dir "$state_dir/engine")
[[ -n "$notice_seconds" ]] && engine_args+=(--notice-seconds "$notice_seconds")
[[ "$fixtures" == true ]] && engine_args+=(--fixtures "$fixtures_dir")
[[ -n "$duration" ]] && engine_args+=(--duration-seconds "$duration")
[[ "$keep_window" == true ]] && engine_args+=(--keep-window-open true)

# The scenario options of a host on port $1 playing $2.
scenario_args() {
    printf '%s\n' --scenario "$2" --fixtures-dir "$fixtures_dir" --beat-ms "$beat_ms" --control-port "$(( $1 + 100 ))"
}
if [[ -n "$scenario" ]]; then
    while IFS= read -r arg; do engine_args+=("$arg"); done < <(scenario_args "$engine_port" "$scenario")
fi

pids=()
stop() {
    local pid
    for pid in "${pids[@]+"${pids[@]}"}"; do kill "$pid" 2>/dev/null || true; done
    wait 2>/dev/null || true
}
trap stop EXIT INT TERM

# Process substitution, not a pipe: $! is then the host itself, which stop() can kill.
"$engine_bin" "${engine_args[@]}" > >(sed -u 's/^/engine | /') 2>&1 &
pids+=($!)

if [[ "$second" == true ]]; then
    second_port=$(( engine_port + 1 ))
    mkdir -p "$state_dir/engine2"
    engine2_args=(--port "$second_port" --pin "$pin" --token "$token" --link-host "$link_host" --state-dir "$state_dir/engine2")
    [[ -n "$duration" ]] && engine2_args+=(--duration-seconds "$duration")
    [[ "$keep_window" == true ]] && engine2_args+=(--keep-window-open true)
    while IFS= read -r arg; do engine2_args+=("$arg"); done < <(scenario_args "$second_port" "$second_scenario")
    "$engine_bin" "${engine2_args[@]}" > >(sed -u 's/^/engine2 | /') 2>&1 &
    pids+=($!)
fi

wait
