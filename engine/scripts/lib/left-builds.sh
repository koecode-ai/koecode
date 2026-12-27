# shellcheck shell=bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Sourced by ci.sh and test-left-builds.sh: finds the build folders the
# tests of this run left behind. Sourcing it notes the ones already there:
# a run that was killed cannot remove its own, and must not fail every
# later run on the same machine.

# left_builds lists the folders of programs the tests built
# (internal/testutil/testbin: <TempDir>/<prefix>-<pid>-*) whose test binary
# has ended: testbin.Main removes them when the tests end, so one left
# means a test binary did not get there. Another user's are not ours: their
# processes look ended from here.
left_builds() {
	local d name pid
	for d in "${TMPDIR:-/tmp}"/fakeclaude-* "${TMPDIR:-/tmp}"/fakeopencode-* "${TMPDIR:-/tmp}"/fakecodex-* "${TMPDIR:-/tmp}"/koecode-e2e-bin-*; do
		[[ -d "$d" && -O "$d" ]] || continue
		name="${d##*/}"
		[[ "$name" =~ ^(fakeclaude|fakeopencode|fakecodex|koecode-e2e-bin)-([0-9]+)-[^-]+$ ]] || continue
		pid="${BASH_REMATCH[2]}"
		kill -0 "$pid" 2>/dev/null || echo "$d"
	done
}

# check_builds fails when this run left folders of its builds behind.
check_builds() {
	local d left=()
	while IFS= read -r d; do
		[[ -n "$d" && $'\n'"$builds_before"$'\n' != *$'\n'"$d"$'\n'* ]] && left+=("$d")
	done < <(left_builds)
	if [[ ${#left[@]} -gt 0 ]]; then
		echo "the tests left these build folders behind (testbin):" >&2
		printf '%s\n' "${left[@]}" >&2
		return 1
	fi
}

builds_before="$(left_builds)"
