# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later

# shellcheck shell=bash
# Docker helpers of the shell tests that run koecode in a Linux container
# as the user koe (test-installer.sh, test-publish.sh, test-linux-e2e.sh). Source
# scripts/lib/check.sh first, for die.
#
# The commands in a container set OUT (their stdout and stderr) and RC
# (their exit code). Given a log file (not "-"), they also write to it the
# header, "$ <command>", OUT and "[exit RC]".

OUT=''
RC=0
arch=''

# docker_arch [variable]: sets arch to the Docker server's architecture
# (amd64 or arm64), or to the value of the environment variable named, when
# it is set; dies on any other.
docker_arch() {
	local var="${1:-}"
	command -v docker >/dev/null 2>&1 || die "docker is not installed"
	arch=''
	[[ -z "$var" ]] || arch="${!var:-}"
	[[ -n "$arch" ]] || arch="$(docker version -f '{{.Server.Arch}}' 2>/dev/null)"
	case "$arch" in
	amd64 | arm64) ;;
	*) die "unsupported Docker architecture «${arch}» (is Docker running?${var:+ set $var})" ;;
	esac
}

# container_exec <log file|-> <header> <command shown> <docker exec arguments...>:
# docker exec with those arguments (options, container, program).
container_exec() {
	local log="$1" header="$2" shown="$3"
	shift 3
	RC=0
	OUT="$(docker exec "$@" 2>&1)" || RC=$?
	[[ "$log" == - ]] || printf '%s$ %s\n%s\n[exit %s]\n' "$header" "$shown" "$OUT" "$RC" >"$log"
}

# root_exec <container> <log file|-> <command> [header]: <command> as root.
root_exec() { container_exec "$2" "${4:-}" "$3" "$1" sh -c "$3"; }

# koe_login <container> <log file|-> <environment> <command> [header]:
# <command> in a login session of koe (su -l: pam_systemd starts its user
# manager, as an SSH login would), without a terminal, after <environment>
# (shell text such as "export A=b;").
koe_login() { container_exec "$2" "${5:-}" "$4" "$1" su -l koe -c "$3 $4"; }

# wait_systemd <container> <log file|-> [header]: systemd as PID 1 finished
# booting (running or degraded) within 60 s; fails otherwise, with the last
# answer in OUT.
wait_systemd() {
	local _
	for _ in $(seq 1 120); do
		root_exec "$1" "$2" "systemctl is-system-running" "${3:-}"
		case "$OUT" in running | degraded) return 0 ;; esac
		sleep 0.5
	done
	return 1
}
