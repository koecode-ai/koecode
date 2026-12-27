#!/usr/bin/env bash
# Copyright (c) 2026 Think Big Labs S.L.
# SPDX-License-Identifier: BSD-3-Clause
#
# Runs the fork's tests on macOS (no Internet needed) and the release gate.
set -euo pipefail
cd "$(dirname "$0")/.."
base="${1:-${TMPDIR:-/tmp}/tailcat-swift}"
swift test --scratch-path "$base/debug"
Scripts/check-release-gate.sh "$base/release"
