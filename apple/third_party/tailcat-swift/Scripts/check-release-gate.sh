#!/usr/bin/env bash
# Copyright (c) 2026 Think Big Labs S.L.
# SPDX-License-Identifier: BSD-3-Clause
#
# Proves that a release build of the fork ignores the address's insecure-relay
# flag: builds and runs the gate tests in the release configuration.
set -euo pipefail
cd "$(dirname "$0")/.."
scratch="${1:-${TMPDIR:-/tmp}/tailcat-swift-release}"
swift test -c release -Xswiftc -enable-testing --scratch-path "$scratch" \
    --filter InsecureRelayGateTests
