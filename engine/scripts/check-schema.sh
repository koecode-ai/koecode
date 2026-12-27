#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Checks the protocol schema (KoeWire, in ../protocol/schema/koewire/) and everything generated from
# it, in CI order:
#   1. the AsyncAPI document validates (@asyncapi/cli);
#   2. the committed generated code and docs match the schema (koegen -check);
#   3. Go tests: the schema (metaschema, conventions, scope, fixtures), koegen
#      and internal/wire/koewire (codec and contract fixtures);
#   4. Swift tests of KoeWire (XCTest, contract fixtures included);
#   5. Kotlin tests of koewire (JUnit, contract fixtures included);
#   6. TypeScript tests of koewire: npm ci (the pinned lockfile), the
#      strict type check (tsc --noEmit, of the package and of its tests) and
#      vitest (contract fixtures, method catalog, CatalogText, runtime).
#
# Run from anywhere; it works from the daemon module root. Build outputs go
# under $KOECODE_BUILD_DIR when it is set (default: the tools' own folders, which
# are gitignored): there go the Swift and Gradle builds, npm's cache and
# vitest's. The TypeScript package's node_modules stays in its folder
# (gitignored), where Node resolves it.
set -euo pipefail
# KOE_BUILD_DIR is the build folder's old name, still read for the plans launched before the rename.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

step() { printf '\n==> %s\n' "$*"; }

swift_args=()
gradle_args=()
npm_env=()
vitest_env=()
if [[ -n "${KOECODE_BUILD_DIR:-}" ]]; then
	mkdir -p "$KOECODE_BUILD_DIR"
	build_dir="$(cd "$KOECODE_BUILD_DIR" && pwd)"
	swift_args=(--scratch-path "$build_dir/swift-koewire")
	gradle_args=(
		--project-cache-dir "$build_dir/kotlin-koewire-gradle-cache"
		"-Pkoewire.buildDir=$build_dir/kotlin-koewire"
		"-Pkotlin.project.persistent.dir=$build_dir/kotlin-koewire-persistent"
	)
	npm_env=("npm_config_cache=$build_dir/koewire-ts/npm-cache")
	# vitest.config.ts puts vite's cache under it.
	vitest_env=("KOECODE_BUILD_DIR=$build_dir")
fi

step "1/6 AsyncAPI document"
# CI=true keeps the CLI from sending usage metrics. The version is pinned so
# that a new CLI release cannot change the result.
CI=true npx --yes @asyncapi/cli@6.3.0 validate ../protocol/schema/koewire/koecode.asyncapi.yaml

step "2/6 koegen -check"
go run ./cmd/koegen -check

step "3/6 go test"
go test ./internal/schematest/... ./internal/koegen/... ./internal/wire/koewire/...

step "4/6 swift test (KoeWire)"
swift test --package-path ../protocol/clients/swift/KoeWire ${swift_args[@]+"${swift_args[@]}"}

step "5/6 gradlew test (koewire)"
# The wrapper lives in the library folder and must run from it.
(cd ../protocol/clients/kotlin/koewire && ./gradlew ${gradle_args[@]+"${gradle_args[@]}"} test)

step "6/6 TypeScript tests (koewire)"
# The tests read the fixtures from ../protocol/schema/koewire by their path in the module.
(
	cd ../protocol/clients/typescript/koewire
	node --version
	env ${npm_env[@]+"${npm_env[@]}"} npm ci --no-audit --no-fund --no-update-notifier
	npx --no-install tsc --noEmit -p tsconfig.json
	npx --no-install tsc --noEmit -p test/tsconfig.json
	env ${vitest_env[@]+"${vitest_env[@]}"} npx --no-install vitest run
)

printf '\nschema checks passed\n'
