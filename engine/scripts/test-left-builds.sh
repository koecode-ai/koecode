#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Tests lib/left-builds.sh: a folder an earlier, killed run left does not
# fail this one, and a folder this run leaves does.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMPDIR="$(mktemp -d "${TMPDIR:-/tmp}/koecode-left-builds.XXXXXX")"
export TMPDIR
trap 'rm -rf "$TMPDIR"' EXIT

# A process that has ended, as the test binary of a killed run.
true &
ended=$!
wait "$ended"

mkdir "$TMPDIR/koecode-e2e-bin-$ended-1"
# shellcheck source=scripts/lib/left-builds.sh
source "$here/lib/left-builds.sh"
check_builds || { echo "test-left-builds: an earlier run's folder fails this one" >&2; exit 1; }

mkdir "$TMPDIR/fakeclaude-$ended-2" "$TMPDIR/fakecodex-$$-3"
if out="$(check_builds 2>&1)"; then
	echo "test-left-builds: a folder this run left passes" >&2
	exit 1
fi
if [[ "$out" != *"/fakeclaude-$ended-2"* || "$out" == *koecode-e2e-bin* || "$out" == *fakecodex* ]]; then
	echo "test-left-builds: wrong folders: $out" >&2
	exit 1
fi
echo "test-left-builds: ok"
