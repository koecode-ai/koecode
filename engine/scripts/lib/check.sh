# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later

# shellcheck shell=bash
# The check harness of the shell tests (test-installer.sh, test-publish.sh,
# test-linux-e2e.sh). Source it from bash:
#
#	. "$root/scripts/lib/check.sh"
#
# Each check prints one line and is counted; summary prints the count and
# the failed checks and exits 1 when any failed. CHECK_LOG, when set, is a
# file every check's line is appended to as well.

passes=0
failures=()
CHECK_LOG=''

# die <message>: the message on stderr, after the script's name; exit 1.
die() {
	echo "${0##*/}: $*" >&2
	exit 1
}

# section <title>: a heading between groups of checks.
section() { printf '\n==> %s\n' "$*"; }

# ok <description> and bad <description>: one check passed or failed.
ok() {
	printf '  ok    %s\n' "$1"
	passes=$((passes + 1))
	[[ -z "$CHECK_LOG" ]] || printf 'ok    %s\n' "$1" >>"$CHECK_LOG"
}
bad() {
	printf '  FAIL  %s\n' "$1"
	failures+=("$1")
	[[ -z "$CHECK_LOG" ]] || printf 'FAIL  %s\n' "$1" >>"$CHECK_LOG"
}

# check <description> <command...>: ok when the command succeeds.
check() {
	local desc="$1"
	shift
	if "$@"; then ok "$desc"; else bad "$desc"; fi
}

# The usual commands of a check.
# contains <text> <needle>
contains() { [[ "$1" == *"$2"* ]]; }
# same <a> <b>
same() { [[ "$1" == "$2" ]]; }
# fails <command...>: the command fails.
fails() { ! "$@"; }

# summary [where]: "N checks passed, M failed <where>", then the failed
# checks and exit 1, or "<script>: all checks passed".
summary() {
	printf '\n%d checks passed, %d failed%s\n' "$passes" "${#failures[@]}" "${1:+ $1}"
	if [[ ${#failures[@]} -gt 0 ]]; then
		printf '  FAIL  %s\n' "${failures[@]}"
		exit 1
	fi
	echo "${0##*/}: all checks passed"
}
