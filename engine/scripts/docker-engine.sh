#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# A Linux engine in Docker, to pair a client with and try it by hand: a
# container (debian:stable-slim) with the koecode engine from dist/, git and
# Claude Code, run by an unprivileged user (koe). The engine listens on the
# container's 8765, published on this machine's 18765 (8765 is the Mac
# app's own engine).
#
# Usage: scripts/docker-engine.sh <command>
#   build    build the image (from dist/koecode-linux-<arch>; run
#            scripts/build.sh linux first)
#   up       build the image if missing or older than dist/ and the
#            scripts, and (re)create the container; the engine starts
#            with it (default command)
#   down     remove the container (the volume stays)
#   reset    remove the container and its volume
#   pair     open a pairing window; prints the link rewritten for this Mac
#            (127.0.0.1:18765) and the PIN
#   status   the container and the engine's pid
#   link <l> a koecode://pair link from the container rewritten for this Mac
#   log      the engine's log
#   sh       a shell in the container, as koe
#
# Claude Code's token (made with `claude setup-token`, saved in
# ~/.config/koecode-test/claude-token, mode 0600) is read when the container
# is created and passed as CLAUDE_CODE_OAUTH_TOKEN; it is never written into
# the image. Without it the engine runs but Claude Code cannot log in.
# ANTHROPIC_MODEL and CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC are passed on
# when set.
#
# Persistent data: the volume $KOE_BOX_VOLUME (default koecode-linux-home)
# on /home/koe holds the engine's data dir, Claude Code's config and
# conversations, and the test projects; it outlives `down` and `up`.
#
# Environment: KOE_BOX_NAME (container name),
# KOE_BOX_IMAGE (default koecode-linux-box), KOE_BOX_PORT (Mac port,
# default 18765), KOE_BOX_ARCH (default: Docker's), KOE_BOX_ENGINE_NAME
# (engine name, default linux-docker), KOE_TEST_CONFIG (default
# ~/.config/koecode-test).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
name="${KOE_BOX_NAME:-koecode-linux}"
image="${KOE_BOX_IMAGE:-koecode-linux-box}"
volume="${KOE_BOX_VOLUME:-koecode-linux-home}"
port="${KOE_BOX_PORT:-18765}"
engine_name="${KOE_BOX_ENGINE_NAME:-linux-docker}"
config="${KOE_TEST_CONFIG:-$HOME/.config/koecode-test}"
token_file="$config/claude-token"

die() {
	echo "docker-engine: $*" >&2
	exit 1
}

command -v docker >/dev/null 2>&1 || die "docker is not installed"

arch() {
	if [[ -n "${KOE_BOX_ARCH:-}" ]]; then
		echo "$KOE_BOX_ARCH"
		return
	fi
	case "$(docker version --format '{{.Server.Arch}}')" in
	arm64 | aarch64) echo arm64 ;;
	amd64 | x86_64) echo amd64 ;;
	*) die "unsupported Docker architecture" ;;
	esac
}

build() {
	local a bin ctx
	a="$(arch)"
	bin="$root/dist/koecode-linux-$a"
	[[ -x "$bin" ]] || die "no $bin: run scripts/build.sh linux"
	ctx="$(mktemp -d)"
	# Once: a RETURN trap would stay set and fire again in the caller.
	trap 'rm -rf "$ctx"; trap - RETURN' RETURN
	cp "$root/scripts/docker-engine/Dockerfile" "$root/scripts/docker-engine/engine-ctl" "$root/scripts/lib/engine.sh" "$ctx/"
	cp "$bin" "$ctx/koecode"
	chmod 0755 "$ctx/engine-ctl" "$ctx/koecode"
	echo "docker-engine: building $image (linux/$a)" >&2
	docker build --platform "linux/$a" --label "koecode.inputs=$(inputs)" -t "$image" "$ctx"
}

# inputs: a hash of what goes into the image (the binary, the Dockerfile,
# engine-ctl and lib/engine.sh), kept as its label koecode.inputs: up builds the
# image again when they changed.
inputs() {
	cat "$root/dist/koecode-linux-$(arch)" "$root/scripts/docker-engine/Dockerfile" \
		"$root/scripts/docker-engine/engine-ctl" "$root/scripts/lib/engine.sh" | shasum -a 256 | cut -d' ' -f1
}

current() {
	[[ "$(docker image inspect -f '{{index .Config.Labels "koecode.inputs"}}' "$image" 2>/dev/null)" == "$(inputs)" ]]
}

running() {
	[[ "$(docker inspect -f '{{.State.Running}}' "$name" 2>/dev/null)" == true ]]
}

up() {
	current || build
	docker rm -f "$name" >/dev/null 2>&1 || true
	local env_args=(-e "KOE_ENGINE_NAME=$engine_name")
	if [[ -r "$token_file" ]]; then
		# Through the environment of `docker run`, not its arguments.
		CLAUDE_CODE_OAUTH_TOKEN="$(tr -d '[:space:]' <"$token_file")"
		export CLAUDE_CODE_OAUTH_TOKEN
		env_args+=(-e CLAUDE_CODE_OAUTH_TOKEN)
	else
		echo "docker-engine: no $token_file: the engine runs, Claude Code cannot log in" >&2
	fi
	local v
	for v in ANTHROPIC_MODEL CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC; do
		[[ -n "${!v:-}" ]] && env_args+=(-e "$v")
	done
	docker run -d --init --name "$name" --hostname "$name" \
		-p "$port:8765" \
		-v "$volume:/home/koe" \
		"${env_args[@]}" \
		"$image" >/dev/null
	for _ in $(seq 1 40); do
		if docker exec "$name" engine-ctl pid >/dev/null 2>&1; then
			echo "docker-engine: $name up; engine $engine_name on the Mac's :$port" >&2
			return 0
		fi
		running || break
		sleep 0.5
	done
	docker logs "$name" >&2 || true
	die "the engine did not start in $name"
}

# pair_link <link>: the engine's link with its hosts and port replaced by
# the way this machine reaches it (the container's addresses are not routable).
pair_link() {
	sed -E -e "s/([?&])h=[^&]*/\\1h=127.0.0.1/" -e "s/([?&])p=[0-9]+/\\1p=$port/" <<<"$1"
}

pair_for_mac() {
	running || die "$name is not running: scripts/docker-engine.sh up"
	local line
	docker exec "$name" engine-ctl pair | while IFS= read -r line; do
		if [[ "$line" =~ (koecode://pair\?[^[:space:]]*) ]]; then
			echo "${line/${BASH_REMATCH[1]}/$(pair_link "${BASH_REMATCH[1]}")}"
		else
			echo "$line"
		fi
	done
}

case "${1:-up}" in
build) build ;;
up) up ;;
down) docker rm -f "$name" >/dev/null 2>&1 || true ;;
reset)
	docker rm -f "$name" >/dev/null 2>&1 || true
	docker volume rm "$volume" >/dev/null 2>&1 || true
	;;
pair) pair_for_mac ;;
status)
	running || {
		echo "$name: not running"
		exit 1
	}
	echo "$name: running; engine pid $(docker exec "$name" engine-ctl pid || echo none)"
	;;
log) docker exec "$name" engine-ctl log ;;
sh) exec docker exec -it "$name" bash -l ;;
link) pair_link "${2:?link}" ;;
*)
	echo "usage: $0 build|up|down|reset|pair|status|log|sh" >&2
	exit 2
	;;
esac
