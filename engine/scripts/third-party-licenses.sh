#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Regenerates THIRD_PARTY_LICENSES, the licences of the Go modules and of
# the Go standard library the koecode binary links (tools/thirdparty). It
# fails on a module without a licence, or with one that is not known to be
# compatible with the GPLv3.
#
# Usage: scripts/third-party-licenses.sh [--check]
#   --check  do not write: fail if the file is out of date (scripts/ci.sh).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

args=()
case "${1:-}" in
"") ;;
--check) args=(-check) ;;
*)
	echo "usage: scripts/third-party-licenses.sh [--check]" >&2
	exit 2
	;;
esac

go mod download
go run ./tools/thirdparty ${args[@]+"${args[@]}"}
