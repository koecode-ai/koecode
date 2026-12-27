#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Checks the engine's public documents and the monorepo's root files
# (tools/docscheck), so they cannot drift from the repository and the
# binary, and keeps the project's internal data out of every file:
#   - every relative link of the public documents resolves to a file of the
#     repository (and its #anchor to a heading of a Markdown file);
#   - every `koecode …` command of the README names a command, subcommand
#     and flags the binary has (its --help), and every URL of
#     get.koecode.ai is one of the published installers;
#   - the public documents carry no internal data: local paths, the Apple
#     team ID, AWS ARNs or account IDs, a CloudFront
#     distribution ID or a KoeCode plan branch;
#   - no file of engine/ (code, tests, schema, generated clients, scripts,
#     packaging, docs, tracked or new) and no root file carries process
#     data: a macOS home path, a KoeCode plan number, a requirement, user
#     story or development task id, a task id or a personal email address,
#     nor a term of ../scripts/public-tree.private in a checkout that has
#     that file;
#   - no file of desktop/, assets/ or docs/ carries a requirement, user
#     story or development task id. The rest looks like their data there.
#     apple/scripts/check-references.py and android/scripts/check.sh check
#     their own folders.
# Run by scripts/ci.sh, step 1.
#
# Usage: scripts/docs-check.sh
# Environment: KOECODE_BUILD_DIR, where the koecode binary it checks against is
# built (default: a temporary folder, removed at the end).
set -euo pipefail
# KOE_BUILD_DIR is the build folder's old name, still read for the plans launched before the rename.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

# The documents a reader outside the project gets to: the README, the
# security policy, every document of docs/, the schema's READMEs and those
# of the generated client packages.
public=(
	engine/README.md
	engine/SECURITY.md
	engine/docs/agent-tests.md
	engine/docs/alerts.md
	engine/docs/development.md
	engine/docs/engine.md
	engine/docs/protocol.md
	engine/docs/security.md
	engine/docs/updates.md
	protocol/schema/README.md
	protocol/schema/koewire/README.md
	protocol/clients/swift/KoeWire/README.md
	protocol/clients/kotlin/koewire/README.md
	protocol/clients/typescript/koewire/README.md
)
# Check links in the release guide, service contracts and generated index.
# The generator verifies individual reference pages.
linked=(
	"${public[@]}"
	engine/docs/release.md
	docs/account.md
	docs/push.md
	docs/relay.md
	docs/release.md
	protocol/schema/koewire/docs/index.md
)
# Their koecode commands are checked against the binary.
commands=(
	README.md
)
# The files that may carry one kind of process data (path:kind, a folder
# ending in /): the spec-kit templates in software-full, with
# their requirement and user story ids; the tests that check the product's
# commit subjects, digests and log lines, which name a user's plan by its
# number; a third-party author's address in the licences; docscheck's own
# test data.
allow=(
	engine/internal/plantemplates/builtin/software-full/:requirement
	engine/cmd/koecode/serve_planrun_test.go:plan
	engine/internal/provider/claudecode/history_test.go:plan
	engine/internal/domain/autonomy/feed_test.go:plan
	engine/internal/domain/plans/datamark_test.go:plan
	engine/internal/domain/plans/planstatus_test.go:plan
	engine/THIRD_PARTY_LICENSES:email
	'engine/tools/docscheck/main_test.go:*'
)
# The same for the folders checked only for ids: names of devices in tests
# with a real engine, and messages of the desktop's scripts.
allow_ids=(
	desktop/packages/organization/real/:requirement
	desktop/packages/project/real/:requirement
	desktop/scripts/package-gate.sh:requirement
)
# The monorepo's public root files, relative to the root: the checks of
# the public documents for those in Markdown, and of internal data for all.
root_links=(
	README.md
	CONTRIBUTING.md
	CLA.md
	CODE_OF_CONDUCT.md
	SECURITY.md
)
root_public=(
	"${root_links[@]}"
	NOTICE
)

# Names this script cannot list. Public checkouts do not have the file and
# run every other check.
private=()
if [[ -f "$root/../scripts/public-tree.private" ]]; then
	private=(-private "$root/../scripts/public-tree.private")
fi

join() {
	local IFS=,
	echo "$*"
}

if [[ -n "${KOECODE_BUILD_DIR:-}" ]]; then
	mkdir -p "$KOECODE_BUILD_DIR/docs-check"
	bin_dir="$(cd "$KOECODE_BUILD_DIR/docs-check" && pwd)"
else
	bin_dir="$(mktemp -d)"
	trap 'rm -rf "$bin_dir"' EXIT
fi
go build -o "$bin_dir/koecode" ./cmd/koecode
go build -o "$bin_dir/docscheck" ./tools/docscheck

# Command checks read the installers relative to the engine module.
"$bin_dir/docscheck" -root "$root" -koecode "$bin_dir/koecode" \
	-commands "$(join "${commands[@]}")"

"$bin_dir/docscheck" -root "$root/.." ${private[@]+"${private[@]}"} \
	-links "$(join "${linked[@]}")" \
	-public "$(join "${public[@]}")" \
	-scan engine -scan protocol -allow "$(join "${allow[@]}")"

"$bin_dir/docscheck" -root "$root/.." -keys requirement \
	-scan desktop -scan assets -scan docs -allow "$(join "${allow_ids[@]}")"

# The root files: the public ones above, and every other file at the top
# (LICENSE, CLAUDE.md, .gitignore…) for process data.
"$bin_dir/docscheck" -root "$root/.." ${private[@]+"${private[@]}"} \
	-links "$(join "${root_links[@]}")" \
	-public "$(join "${root_public[@]}")" \
	-scan ':(glob)*'
