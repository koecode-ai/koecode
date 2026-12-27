#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
set -euo pipefail

daemon="$(cd "$(dirname "$0")/.." && pwd)"
if [[ ${1:-} == --release ]]; then
	exec python3 "$daemon/../scripts/versions.py"
fi

# Even a tagged commit built locally must stay outside the updater's SemVer range.
if ! revision="$(git -C "$daemon" rev-parse --short HEAD 2>/dev/null)"; then
	echo dev
	exit 0
fi
if [[ -n "$(git -C "$daemon" status --porcelain --untracked-files=no -- .)" ]]; then
	revision="$revision-dirty"
fi
echo "$revision"
