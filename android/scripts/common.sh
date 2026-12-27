# Sourced by the scripts of this folder (check.sh, screenshots.sh, fake-hosts.sh, minified-smoke.sh): the
# repository as the working folder, the toolchain, the build folder outside the repository, and the fake hosts
# of the tests on a device (start_fake_hosts, stop_fake_hosts).

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
if [[ -z "${JAVA_HOME:-}" ]] && [[ -x /usr/libexec/java_home ]]; then
    JAVA_HOME="$(/usr/libexec/java_home -v 17)"
    export JAVA_HOME
fi
export KOECODE_BUILD_DIR="${KOECODE_BUILD_DIR:-$(cd "$root/.." && pwd)/build/android-check}"
mkdir -p "$KOECODE_BUILD_DIR"

# wait_for_hosts <log> <count> <pid> <seconds>: until <count> fake hosts writing to <log> listen on their
# control port, at most <seconds>. Fails (with the log on stderr) if process <pid> ends first. It counts
# occurrences, not lines: the hosts share the log and two of them can write on the same line.
wait_for_hosts() {
    local log=$1 count=$2 pid=$3 seconds=$4
    listening() { grep -o '"control_listening"' "$log" 2>/dev/null | wc -l; }
    for _ in $(seq 1 "$seconds"); do
        (( $(listening) >= count )) && return 0
        kill -0 "$pid" 2>/dev/null || { cat "$log" >&2; return 1; }
        sleep 1
    done
    (( $(listening) >= count ))
}

# start_fake_hosts <name> <engine host> <engine port> <count> [fake-hosts.sh options…]: starts <count> (1 or 2)
# fake engines in the background (scripts/fake-hosts.sh, the pairing window kept open, the second engine on
# <engine port> + 1), their state in $KOECODE_BUILD_DIR/fake-hosts-<name> and their log in
# $KOECODE_BUILD_DIR/fake-hosts-<name>.log, and waits until they listen (at most 240 s). It sets:
#   hosts_pid  their process, for stop_fake_hosts;
#   hosts_log  their log;
#   host_args  the Gradle arguments that point the instrumented tests at them, as <engine host> reaches them
#              (koecodeFakeEngine and, with two, koecodeFakeEngine2).
# Fails (the log on stderr) when they do not start.
start_fake_hosts() {
    local name=$1 host=$2 port=$3 count=$4
    shift 4
    local second=() arg="-Pandroid.testInstrumentationRunnerArguments"
    (( count == 2 )) && second=(--second)
    hosts_log="$KOECODE_BUILD_DIR/fake-hosts-$name.log"
    "$root/scripts/fake-hosts.sh" "${second[@]+"${second[@]}"}" --keep-window-open \
        --engine-port "$port" --link-host "$host" \
        --state-dir "$KOECODE_BUILD_DIR/fake-hosts-$name" --duration-seconds 3600 "$@" > "$hosts_log" 2>&1 &
    hosts_pid=$!
    host_args=("$arg.koecodeFakeEngine=$host:$port")
    (( count == 2 )) && host_args+=("$arg.koecodeFakeEngine2=$host:$(( port + 1 ))")
    wait_for_hosts "$hosts_log" "$count" "$hosts_pid" 240 \
        || { printf 'The fake hosts did not start in 240 s (%s)\n' "$hosts_log" >&2; return 1; }
}

# stop_fake_hosts: ends the fake hosts start_fake_hosts started, if they still run.
stop_fake_hosts() {
    [[ -n "${hosts_pid:-}" ]] || return 0
    kill "$hosts_pid" 2>/dev/null || true
    wait "$hosts_pid" 2>/dev/null || true
    hosts_pid=""
}

# start_preview_engine <name>: the real engine of the preview's tests (scripts/preview-engine.sh serve) in the
# background, its state in $KOECODE_BUILD_DIR/preview-engine-<name> and its log in
# $KOECODE_BUILD_DIR/preview-engine-<name>.log, and waits until it is ready (its builds included, at most 600 s).
# It sets:
#   preview_pid    its process, for stop_preview_engine;
#   preview_state  its state dir, for preview_args;
#   preview_log    its log;
#   preview_relay  the port of its relay, which a device reaches through `adb reverse` of the same port.
# Fails (the log on stderr) when it does not start.
start_preview_engine() {
    preview_state="$KOECODE_BUILD_DIR/preview-engine-$1"
    preview_log="$KOECODE_BUILD_DIR/preview-engine-$1.log"
    "$root/scripts/preview-engine.sh" serve "$preview_state" > "$preview_log" 2>&1 &
    preview_pid=$!
    for _ in $(seq 1 600); do
        [[ -f "$preview_state/ready" ]] && break
        kill -0 "$preview_pid" 2>/dev/null || { cat "$preview_log" >&2; return 1; }
        sleep 1
    done
    [[ -f "$preview_state/ready" ]] || { printf 'The preview engine did not start in 600 s (%s)\n' "$preview_log" >&2; return 1; }
    preview_relay="$(sed -n 's/^relay_port=//p' "$preview_state/ready")"
}

# preview_args <engine host>: sets preview_args, the Gradle arguments that point the instrumented tests at the
# preview engine as <engine host> reaches it: a fresh pairing link of its (koecodePreviewLink, which replaces the
# one before), the host, and the development server's ports.
preview_args() {
    local arg="-Pandroid.testInstrumentationRunnerArguments" link
    link="$("$root/scripts/preview-engine.sh" link "$preview_state")" || return 1
    preview_args=(
        "$arg.koecodePreviewLink=$link"
        "$arg.koecodePreviewHost=$1"
        "$arg.koecodePreviewPagePort=$(sed -n 's/^page_port=//p' "$preview_state/ready")"
        "$arg.koecodePreviewApiPort=$(sed -n 's/^api_port=//p' "$preview_state/ready")"
    )
}

# stop_preview_engine: ends the preview engine start_preview_engine started, if it still runs.
stop_preview_engine() {
    [[ -n "${preview_pid:-}" ]] || return 0
    kill "$preview_pid" 2>/dev/null || true
    wait "$preview_pid" 2>/dev/null || true
    preview_pid=""
}
