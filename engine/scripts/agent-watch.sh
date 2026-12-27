#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# The agent watch (docs/agent-tests.md, «The watch»): compares what the
# agents publish (their versions, Codex's and ACP's schemas, the ACP
# registry's protocol matrix, OpenCode's OpenAPI, the Claude Code SDK's
# types, the releases of the agents with recordings) with what the engine
# pins or generates, through tools/agentwatch. A newer release of an agent
# with recordings goes to the job's output for the canary («The canary»,
# tools/agentwatch -canary), which the workflow runs. It needs Go, Node and npm, and the network; no agent
# binary, no account and no AI quota.
#
# Usage: scripts/agent-watch.sh [-issues] [-update] [-only ids]
#   -issues   open or update an issue per finding (gh, with GH_TOKEN in CI)
#   -update   rewrite tools/agentwatch/baseline.json from what is published now
# It exits 1 when a check could not run.
#
# The TypeScript compiler the Claude Code check reads the SDK with is
# installed in a temporary folder, removed at the end.
set -euo pipefail

# typescript is the compiler's version: the last of the compiler written in
# TypeScript, whose API sdktypes.mjs uses.
typescript=6.0.3

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/agent-watch.XXXXXX")"
trap 'rm -rf "$tmp"' EXIT

npm install --prefix "$tmp" --no-save --no-audit --no-fund --silent "typescript@$typescript" >&2
export AGENTWATCH_TYPESCRIPT="$tmp/node_modules/typescript"

GOFLAGS="${GOFLAGS:+$GOFLAGS }-trimpath" go run ./tools/agentwatch "$@"
