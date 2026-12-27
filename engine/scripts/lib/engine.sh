# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later

# shellcheck shell=bash disable=SC2154 # the caller sets the layout (engine_bin…)
# How an engine is started, stopped and paired on the machine it runs on,
# in one place. Source it from bash; it defines the functions below and
# nothing else. They read the layout from engine_bin, engine_data,
# engine_sock, engine_pidfile, engine_log, engine_port and engine_name,
# which the caller sets.
#
# Its users: scripts/docker-engine/engine-ctl, inside the container of
# scripts/docker-engine.sh (the image carries this file).

# engine_pid: the engine's pid, when it runs.
engine_pid() {
	local p
	p="$(cat "$engine_pidfile" 2>/dev/null)" || return 1
	[[ -n "$p" ]] && kill -0 "$p" 2>/dev/null && echo "$p"
}

# engine_start: start the engine in the background (in a session of its
# own where setsid exists, so it outlives the shell that started it) and
# return when it listens on its socket and its TCP port. The engine's
# connections from the local network are off by default; a test engine
# reached over TCP has them on, as a user turns them on (local-network.json
# in its data folder, which is its config folder too), unless the folder
# already says otherwise.
engine_start() {
	local p
	if p="$(engine_pid)"; then
		echo "engine: already running ($p)" >&2
		return 0
	fi
	mkdir -p "$engine_data" "$(dirname "$engine_sock")" "$(dirname "$engine_log")"
	[[ -e "$engine_data/local-network.json" ]] || echo '{"enabled": true}' >"$engine_data/local-network.json"
	local detach=()
	command -v setsid >/dev/null 2>&1 && detach=(setsid)
	${detach[@]+"${detach[@]}"} "$engine_bin" serve --listen ":$engine_port" --name "$engine_name" \
		--data-dir "$engine_data" --socket "$engine_sock" >>"$engine_log" 2>&1 </dev/null &
	echo $! >"$engine_pidfile"
	local _
	for _ in $(seq 1 40); do
		if [[ -S "$engine_sock" ]] && (exec 3<>"/dev/tcp/127.0.0.1/$engine_port") 2>/dev/null; then
			echo "engine: $(engine_pid) listening on :$engine_port" >&2
			return 0
		fi
		engine_pid >/dev/null || break
		sleep 0.5
	done
	tail -n 20 "$engine_log" >&2
	echo "engine: it did not start" >&2
	return 1
}

# engine_stop: stop the engine (SIGTERM; waits up to 30 s).
engine_stop() {
	local p _
	p="$(engine_pid)" || return 0
	kill -TERM "$p"
	for _ in $(seq 1 60); do
		kill -0 "$p" 2>/dev/null || {
			rm -f "$engine_pidfile"
			return 0
		}
		sleep 0.5
	done
	echo "engine: $p did not stop" >&2
	return 1
}

# engine_pair: open a pairing window (koecode pair): the link and the PIN;
# it ends when a device pairs.
engine_pair() {
	"$engine_bin" pair --data-dir "$engine_data" --socket "$engine_sock"
}

