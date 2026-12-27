#!/usr/bin/env bash
# Checks the desktop app, step by step, and stops at the first step that fails (exit code 1; 2 for a wrong
# argument):
#   0. install and types: `npm ci` (locked) and `tsc --noEmit` of every package (`npm run typecheck`);
#   1. texts: no visible literal in the interface code (scripts/check-texts.ts); the texts themselves are the common
#      catalog's (step 1b);
#   1a. guide: the guide's generator and its rules (`go test` in ../assets/guide), its one source and this app's tree
#      (`go run ./cmd/guide check -target desktop`: no guide page or index kept in desktop/, the release notes'
#      guide= links); the window's build generates the pages (packages/distribution/vite/guide.ts). Needs Go;
#   1b. text catalog: the common catalog of texts and its rules (`go test` and `go run ./cmd/texts check -target
#      desktop` in ../assets/texts), the engine's texts included: every code of ../protocol/schema/koewire/texts.yaml has its
#      Spanish in assets/texts/source/engine.es.arb; and the desktop's keys, packages/texts/src/generated/keys.ts, are
#      what the catalog generates (`go run ./cmd/texts typescript -check`). The window's build generates the interface
#      table (packages/texts/vite/texts.ts) and the engine's (packages/shell/vite/engineTexts.ts). Needs Go;
#   2. lockfiles: package-lock.json and Cargo.lock match the manifests (`npm ci --dry-run`, `cargo metadata
#      --locked`); a lockfile that does not is never fixed here, it is regenerated when branches are merged
#      (never by hand); then the check's own test of that step (`selftest`: --self-test, below);
#   3b. licenses: the third-party license list (and the packages' copyright file) is the one the lockfiles, the
#      engine's Go modules and the attribution files give now, and every license in it is identified
#      (scripts/licenses.ts --check; `node scripts/licenses.ts` writes it again);
#   3c. agent icons: the agents' icons in packages/sessions/assets/agents are what the generator of the monorepo's
#      common source writes from assets/agents/icons (its `cmd/generate -check desktop`; `go -C assets/agents run
#      ./cmd/generate` from the root writes them again); it names the platform and the id missing, extra or stale.
#      Needs Go;
#   3d. app icons: the app's icons in src-tauri/icons (Linux's, Windows' .ico and the .icns of tauri dev) are what
#      scripts/app-icons.ts makes from the Mac's icon in ../apple (`--check`, by their pixels; `node
#      scripts/app-icons.ts` writes them again); it names the file that is missing or stale;
#   3e. mobile apps: «Vincula tu móvil»'s common source (../assets/mobile-apps: the stores' listings and official
#      badges, the devices' illustration), which the window imports where it is, follows its rules (`go test` there:
#      the badges unmodified, the App Store's first, each listing in its language, the grid and its palettes). Needs Go;
#   3f. project icons: the project icons' common source (../assets/project-icons/icons.json: their order, symbols and
#      names), which the window imports where it is, follows its rules (`go test` there). Needs Go;
#   4. TS tests: Vitest, every package's project (Android's translated tests, registries, components…), the app's
#      and the tools';
#   5. the Vite build of the window (`npm run build`), without the TelemetryDeck app id and with no trace of its SDK;
#   6. Rust: the engine sidecar (scripts/build-engine.sh, from ../engine), `cargo fmt --check`, `cargo clippy
#      --locked` without warnings and `cargo test --locked --workspace`; then koe-voice with its feature `dev` (the
#      development commands of the voice, which the app never enables): clippy and its tests `dev_`; and
#      koe-distribution with its feature `test-updates` (the updater of the package tests' builds): clippy and
#      its tests `updates`;
#   7. plugins: every crate of src-tauri has its `.plugin` line in lib.rs, its permission line in
#      capabilities/default.json and every command in its default permission (scripts/check-plugins.ts);
#   8. the Tauri app: `tauri build --debug --no-bundle` (unsigned), with the window's build where step 5 left it;
#   8b. release: the app carries no development command of the voice (scripts/check-voice-release.sh: koe-voice's
#      features in the app's graph, and the app's binary that step 8 left);
#   9. real engines: the Vitest project `real` (scripts/real-engines.sh + koe-conn-bridge), two `koecode serve`
#      with temporary --data-dir. Minutes; it needs Go.
#
#   scripts/check.sh                      every step
#   scripts/check.sh --only rust,plugins  only those steps (names: install texts guide text-catalog lockfiles
#                                         selftest licenses agent-icons app-icons mobile-apps project-icons
#                                         tests vite rust plugins tauri release real)
#   scripts/check.sh --skip real          every step but those
#   scripts/check.sh --self-test          the check's own test: in a copy of the tree, the lockfiles step
#                                         passes as they are and fails with an altered package-lock.json or
#                                         Cargo.lock. Nothing of this tree is touched.
#   scripts/check.sh --quick [--base <ref>]  the quick check: only what the change reaches (below)
#
# The quick check is the level for a contained change.
# It reads the change from the repository's scripts/changed-files.sh (what this branch committed since it left
# origin/main, or <ref>, with what is staged, modified and new) and runs:
#   - `npm ci` when the lockfiles changed or node_modules is missing; texts, always (seconds);
#   - guide when ../assets/guide or a what's-new note changed; text-catalog, with the tests of the texts' plugins and
#     tables (packages/texts' and packages/shell's EngineTextCatalogTests), when ../assets/texts or ../protocol/schema/koewire/texts.yaml
#     changed, or a TypeScript file of packages/ or app/, which may stop naming a key of the catalog;
#     lockfiles and licenses when a package.json, a
#     package-lock.json, a Cargo.toml or the Cargo.lock changed; agent-icons when ../assets/agents or the
#     desktop's agent icons changed; app-icons when the Mac's icon (../apple/Shared/AppIcon.icon, its macOS icon
#     set), src-tauri/icons or scripts/app-icons.ts changed; mobile-apps, and the TypeScript steps, when
#     ../assets/mobile-apps changed; project-icons, and the TypeScript steps, when ../assets/project-icons changed;
#     the TypeScript steps when the empty home's drawings changed (../assets/home); the tests of
#     each common table that changed (COMMON_TABLES, below), even with nothing of desktop/ changed;
#   - with a TypeScript change (desktop/ or ../protocol/clients/typescript): the types of every package (`npm run
#     typecheck`) and `vitest run --changed <base>`: the tests whose module graph reaches a changed file;
#   - with a Rust change (crates/, src-tauri/, the Cargo files): the engine sidecar when it is missing, `cargo fmt
#     --check`, and clippy without warnings and the tests of the crates the change touches and of every crate of
#     the workspace that depends on one of them (cargo metadata), and koe-voice's feature `dev` (clippy and its tests
#     `dev_`) when koe-voice is among them; then the plugins of lib.rs.
# The Vite build, the Tauri app, the release check, the real engines and koe-distribution's feature are the full
# check's.
#
# With KOECODE_BUILD_DIR the outputs go outside the tree, as in engine/: Rust's target to
# $KOECODE_BUILD_DIR/cargo-target (unless CARGO_TARGET_DIR says otherwise), the Vite build to
# $KOECODE_BUILD_DIR/app-dist and the harness's binaries to $KOECODE_BUILD_DIR/real-engines/bin. Without it, Rust writes target/ and Vite app/dist (both ignored by git).
# In a build folder cargo also builds without incremental compilation and with line tables as its only debug
# information. Measured on desktop/ (cargo 1.95, `cargo clippy` and `cargo test --no-run` of the workspace): a clean
# target of 3.50 GB takes 2.42 GB, and the 8 GB of incremental/ that three checkouts had piled up are not written at
# all. Backtraces keep their file and line; a debugger shows less. A target shared by several checkouts was measured
# too and left out: the workspace's own crates are hashed with their path, so a second checkout reused 0.56 GB of its
# 2.48 GB, and cargo locks the folder for the whole build, so two checkouts building at once ran one after the other.
# Nothing here starts an engine over the user's data, nor on ports 8765/8865: the real engines are the harness's.
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$desktop"

ALL_STEPS=(install texts guide text-catalog lockfiles selftest licenses agent-icons app-icons mobile-apps project-icons tests vite rust plugins tauri release real)

die() {
	echo "check: $*" >&2
	exit 2
}

passed=()
current=""
started=$SECONDS

step() {
	current="$1"
	printf '\n==> %s\n' "$current"
}
ok() {
	passed+=("$current")
}
summary() {
	local s
	for s in "${passed[@]+"${passed[@]}"}"; do printf '  ok      %s\n' "$s"; done
}
on_exit() {
	local code=$?
	if [[ "${KOE_CHECK_QUIET:-}" != 1 ]]; then
		printf '\n'
		summary
		if [[ $code -ne 0 && -n "$current" ]]; then
			printf '  FAILED  %s\n\ncheck: failed (%ss)\n' "$current" "$((SECONDS - started))"
		elif [[ $code -eq 0 ]]; then
			printf '\ncheck: ok (%ss)\n' "$((SECONDS - started))"
		fi
	fi
	# A failed step is exit code 1, whatever its command answered (cargo's is 101); 2 stays for a wrong argument.
	if [[ $code -ne 0 && $code -ne 2 ]]; then exit 1; fi
}

if [[ -n "${KOECODE_BUILD_DIR:-}" ]]; then
	mkdir -p "$KOECODE_BUILD_DIR"
	KOECODE_BUILD_DIR="$(cd "$KOECODE_BUILD_DIR" && pwd)"
	export KOECODE_BUILD_DIR
	export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$KOECODE_BUILD_DIR/cargo-target}"
	export CARGO_INCREMENTAL="${CARGO_INCREMENTAL:-0}"
	export CARGO_PROFILE_DEV_DEBUG="${CARGO_PROFILE_DEV_DEBUG:-line-tables-only}"
	export CARGO_PROFILE_TEST_DEBUG="${CARGO_PROFILE_TEST_DEBUG:-line-tables-only}"
	frontend="$KOECODE_BUILD_DIR/app-dist"
else
	frontend="$desktop/app/dist"
fi

# --- the steps ---------------------------------------------------------------------------------------------------

step_texts() {
	step "texts: no visible literal in the interface code"
	node scripts/check-texts.ts
	ok
}

step_guide() {
	step "guide: the generator's tests, the source and desktop/'s tree"
	local go="${KOE_GO:-go}"
	if ! command -v "$go" >/dev/null; then
		echo "check: the guide needs Go ('$go' not found): install it or set KOE_GO" >&2
		return 1
	fi
	# The generator is the standard library only, built with the Go at hand: nothing is downloaded.
	(cd ../assets/guide && GOTOOLCHAIN=local GOPROXY=off "$go" test ./... && GOTOOLCHAIN=local GOPROXY=off "$go" run ./cmd/guide check -target desktop)
	ok
}

# Set by the quick check: its text-catalog step also runs the tests of the texts' plugins and tables, which the full check's
# Vitest step runs with the rest.
quick_mode=0

step_text-catalog() {
	step "text catalog: assets/texts' tests and rules, the engine's texts and the desktop's keys"
	local go="${KOE_GO:-go}"
	if ! command -v "$go" >/dev/null; then
		echo "check: the catalog of texts needs Go ('$go' not found): install it or set KOE_GO" >&2
		return 1
	fi
	# The catalog is the standard library only, built with the Go at hand: nothing is downloaded.
	if ! (cd ../assets/texts && GOTOOLCHAIN=local GOPROXY=off "$go" test ./... && GOTOOLCHAIN=local GOPROXY=off "$go" run ./cmd/texts check -target desktop && GOTOOLCHAIN=local GOPROXY=off "$go" run ./cmd/texts typescript -check); then
		echo "check: the catalog of assets/texts breaks its rules (assets/texts/README.md)" >&2
		return 1
	fi
	if ((quick_mode)); then
		npx vitest run --project texts --project shell --project app virtualPlugins texts.test textsPlugin EngineTextCatalogTests engineTextsPlugin
	fi
	ok
}

npm_installed=0
step_lockfiles() {
	step "lockfiles: package-lock.json and Cargo.lock match the manifests"
	((npm_installed)) || npm ci --dry-run --ignore-scripts --no-audit --no-fund >/dev/null
	cargo metadata --locked --format-version 1 >/dev/null
	echo "lockfiles: in sync"
	ok
}

step_selftest() {
	step "the check's own test: an altered lockfile fails"
	# In a subshell: the self-test has its own EXIT trap and exits on failure.
	(self_test)
	ok
}

step_install() {
	step "install (npm ci, locked) and types (tsc --noEmit of every package)"
	npm ci --no-audit --no-fund
	npm_installed=1
	npm run typecheck
	ok
}

step_licenses() {
	step "licenses: the third-party license list is up to date and every license identified"
	node scripts/licenses.ts --check
	ok
}

step_agent-icons() {
	step "agent icons: the desktop's are the common source's (assets/agents)"
	command -v go >/dev/null || die "go is not installed (the generator in ../assets/agents is a Go program)"
	go -C "$desktop/../assets/agents" run ./cmd/generate -root "$desktop/.." -check desktop
	ok
}

step_app-icons() {
	step "app icons: src-tauri/icons are what the Mac's icon gives (scripts/app-icons.ts)"
	node scripts/app-icons.ts --check
	ok
}

step_mobile-apps() {
	step "mobile apps: «Vincula tu móvil»'s common source follows its rules (assets/mobile-apps)"
	command -v go >/dev/null || die "go is not installed (the check of ../assets/mobile-apps is a Go test)"
	# The standard library only, built with the Go at hand: nothing is downloaded.
	(cd ../assets/mobile-apps && GOTOOLCHAIN=local GOPROXY=off go test ./...)
	ok
}

step_project-icons() {
	step "project icons: their common source follows its rules (assets/project-icons)"
	command -v go >/dev/null || die "go is not installed (the check of ../assets/project-icons is a Go test)"
	# The standard library only, built with the Go at hand: nothing is downloaded.
	(cd ../assets/project-icons && GOTOOLCHAIN=local GOPROXY=off go test ./...)
	ok
}

# The tables of ../assets that several apps follow, each with the tests that read it. They read it from disk, so neither
# `vitest run --changed` nor the crates a change touches lead to them. The quick check's only: the full one runs every test.
COMMON_TABLES=(chat-thread connection-notice connections engine-paths loopback navigation panel-layout plan-table)
table_tests() {
	case "$1" in
	chat-thread) npx vitest run --project sessions ChatThreadCasesTest ;;
	connection-notice) npx vitest run --project engines --project state --project texts connectionNotice ConnectionPresentation connection.test ;;
	connections) npx vitest run --project koewire-client ConnectionTable ConnectionSignals ;;
	engine-paths) cargo test --locked -p koe-platform -p koe-engine-supervisor --lib ;;
	loopback)
		npx vitest run --project state --project sessions EngineUrlTest SessionLinksTest
		cargo test --locked -p koe-tunnel-proxy -p koe-project --lib
		;;
	navigation) npx vitest run --project shell navigationCases ;;
	panel-layout) npx vitest run --project shell panelLayout panelIsland ;;
	plan-table) npx vitest run --project organization planTableCases ;;
	esac
}
step_table() {
	step "common table: the desktop against assets/$1"
	table_tests "$1"
	ok
}

step_tests() {
	step "TS tests (Vitest)"
	npx vitest run
	ok
}

frontend_built=0
step_vite() {
	step "the window's Vite build"
	# Without the publisher's TelemetryDeck app id, as a build from source: the SDK's address and
	# the start of the telemetry must not be in the build at all, so it cannot send anything (the license list still
	# names the package).
	KOECODE_TELEMETRYDECK_APP_ID_DESKTOP= npm run build
	[[ -f "$frontend/index.html" ]] || die "the Vite build left no $frontend/index.html"
	local telemetry='nom\.telemetrydeck\.com|TelemetryDeck\.Session\.started'
	if grep -rqE "$telemetry" "$frontend"; then
		die "a build without KOECODE_TELEMETRYDECK_APP_ID_DESKTOP carries TelemetryDeck: $(grep -rlE "$telemetry" "$frontend" | head -3)"
	fi
	frontend_built=1
	ok
}

step_rust() {
	step "Rust: sidecar, fmt, clippy and cargo test --locked --workspace"
	scripts/build-engine.sh
	cargo fmt --all --check
	cargo clippy --locked --workspace --all-targets -- -D warnings
	cargo test --locked --workspace
	# The voice's development commands are only built with this feature: their code and tests are checked here.
	cargo clippy --locked -p koe-voice --all-targets --features dev -- -D warnings
	cargo test --locked -p koe-voice --features dev --lib dev_
	# The test builds' updater (scripts/package.sh with KOE_UPDATER_TEST_PUBKEY) is only built with this feature.
	cargo clippy --locked -p koe-distribution --all-targets --features tauri,test-updates -- -D warnings
	cargo test --locked -p koe-distribution --features test-updates --lib updates
	ok
}

step_plugins() {
	step "plugins of lib.rs against their permissions"
	node scripts/check-plugins.ts
	ok
}

step_tauri() {
	step "the Tauri app: tauri build --debug --no-bundle (unsigned)"
	local host
	host="$(rustc -vV | sed -n 's/^host: //p')"
	[[ -x "src-tauri/binaries/koecode-$host" ]] || scripts/build-engine.sh
	# tauri.conf.json's frontendDist is app/dist; with KOECODE_BUILD_DIR, Vite writes $KOECODE_BUILD_DIR/app-dist.
	# Keep Tauri's build hook for --only tauri. Otherwise bundle the exact output checked for telemetry.
	local override=""
	if ((frontend_built)); then override=',"beforeBuildCommand":null'; fi
	npx tauri build --debug --no-bundle --ci --config "{\"build\":{\"frontendDist\":\"$frontend\"$override}}"
	ok
}

step_release() {
	step "release: the app carries no development command of the voice"
	scripts/check-voice-release.sh
	ok
}

step_account() {
	step "account: signed requests against appsim"
	npm run test:real -- --project real-account
	ok
}

step_real() {
	step "real engines: the Vitest project real (two koecode serve)"
	# Build the tagged test engine and its helpers once per run. Each harness still owns its data and processes.
	(
		if [[ -z "${KOECODE_BUILD_DIR:-}" ]]; then
			scratch="$(mktemp -d "${TMPDIR:-/tmp}/koe-real-build-XXXXXX")"
			trap 'rm -rf "$scratch"' EXIT
			export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$desktop/target}"
			export KOECODE_BUILD_DIR="$scratch"
		fi
		bin="$(scripts/real-engines.sh build)"
		bridge="$(node --input-type=module -e 'import { bridgeBinary } from "./packages/testing/src/bridge/bridgeBinary.ts"; console.log(bridgeBinary())')"
		KOE_REAL_BUILT_BIN="$bin" KOE_CONN_BRIDGE="$bridge" npm run test:real
	)
	ok
}

# --- the quick check ---------------------------------------------------------------------------------------------

# rust_affected <changed files…>: the packages of the Cargo workspace that hold a changed file (the deepest
# manifest's folder above it) and every member that depends on one of them through a path, directly or not.
rust_affected() {
	cargo metadata --locked --no-deps --format-version 1 | node -e '
		const path = require("path");
		const meta = JSON.parse(require("fs").readFileSync(0, "utf8"));
		const repo = path.resolve(process.argv[1]);
		const files = process.argv.slice(2).map((f) => path.join(repo, f));
		const members = meta.packages.map((p) => ({ name: p.name, dir: path.dirname(p.manifest_path),
			deps: p.dependencies.filter((d) => d.path).map((d) => d.name) }));
		const hit = new Set();
		for (const f of files) {
			const owner = members.filter((m) => f.startsWith(m.dir + path.sep))
				.sort((a, b) => b.dir.length - a.dir.length)[0];
			if (owner) hit.add(owner.name);
		}
		for (let grew = true; grew; ) {
			grew = false;
			for (const m of members) {
				if (!hit.has(m.name) && m.deps.some((d) => hit.has(d))) { hit.add(m.name); grew = true; }
			}
		}
		console.log([...hit].sort().join(" "));
	' "$desktop/.." "$@"
}

quick() {
	local changed base file steps="texts" tables="" ts=0 rust=0 lock=0 crates p
	quick_mode=1
	changed="$(../scripts/changed-files.sh ${base_args[@]+"${base_args[@]}"})"
	base="$(../scripts/changed-files.sh ${base_args[@]+"${base_args[@]}"} --print-base)"
	while IFS= read -r file; do
		[[ -n "$file" ]] || continue
		case "$file" in
		assets/guide/* | desktop/*[Ww]hats[Nn]ew*) steps="$steps guide" ;;
		assets/texts/* | protocol/schema/koewire/texts.yaml) steps="$steps text-catalog" ;;
		assets/agents/* | desktop/packages/sessions/assets/agents/*) steps="$steps agent-icons" ;;
		# The window imports it where it is: its tests are TypeScript's too.
		assets/mobile-apps/*) steps="$steps mobile-apps" ts=1 ;;
		assets/project-icons/*) steps="$steps project-icons" ts=1 ;;
		assets/home/*) ts=1 ;;
		engine/tools/appsim/* | engine/internal/pushrelay/pushrelaytest/* | assets/signed/* | assets/pro/* | desktop/packages/account/*) steps="$steps account" ;;
		apple/Shared/AppIcon.icon/* | apple/macOS/Assets.xcassets/AppIcon.appiconset/* | desktop/src-tauri/icons/* | desktop/scripts/app-icons.ts)
			steps="$steps app-icons" ;;
		esac
		for p in "${COMMON_TABLES[@]}"; do
			[[ "$file" != "assets/$p/"* ]] || tables="$tables $p"
		done
		# The code may stop naming a key of the catalog: texts check finds the unused key.
		case "$file" in
		desktop/packages/*.ts | desktop/packages/*.tsx | desktop/app/*.ts | desktop/app/*.tsx) steps="$steps text-catalog" ;;
		esac
		case "$file" in
		desktop/package.json | desktop/package-lock.json | desktop/*/package.json | desktop/Cargo.toml | desktop/Cargo.lock | desktop/*/Cargo.toml)
			lock=1 ;;
		esac
		case "$file" in
		desktop/*.ts | desktop/*.tsx | desktop/*.json | desktop/*.css | desktop/*.html | protocol/clients/typescript/*) ts=1 ;;
		esac
		case "$file" in
		desktop/crates/* | desktop/src-tauri/* | desktop/Cargo.toml | desktop/Cargo.lock) rust=1 ;;
		esac
	done <<<"$changed"
	((lock)) && steps="$steps lockfiles licenses"
	echo "quick check against ${base:0:9}: $(grep -c '^desktop/' <<<"$changed" || true) files of desktop/ changed;" \
		"steps: $(tr ' ' '\n' <<<"$steps$tables" | awk 'NF && !seen[$0]++' | paste -sd ' ' -)$( ((ts)) && echo ' types vitest')$( ((rust)) && echo ' rust plugins')"
	# The texts' check and every TypeScript step need the packages.
	if ((lock)) || [[ ! -d node_modules ]]; then
		step "install (npm ci, locked)"
		npm ci --no-audit --no-fund
		ok
	fi
	for p in $(tr ' ' '\n' <<<"$steps" | awk 'NF && !seen[$0]++'); do "step_$p"; done
	for p in $(tr ' ' '\n' <<<"$tables" | awk 'NF && !seen[$0]++'); do step_table "$p"; done

	if ((ts)); then
		step "TypeScript: the types of every package, and the tests the change reaches"
		npm run typecheck
		npx vitest run --changed "$base"
		ok
	fi
	if ((rust)); then
		step "Rust: fmt, and clippy and the tests of the crates the change reaches"
		local host
		host="$(rustc -vV | sed -n 's/^host: //p')"
		[[ -x "src-tauri/binaries/koecode-$host" ]] || scripts/build-engine.sh
		cargo fmt --all --check
		# shellcheck disable=SC2046 # a list of words.
		crates="$(rust_affected $(grep -E '^desktop/(crates|src-tauri)/|^desktop/Cargo\.' <<<"$changed"))"
		if [[ -n "$crates" ]]; then
			echo "crates: $crates"
			local args=()
			for p in $crates; do args+=(-p "$p"); done
			cargo clippy --locked "${args[@]}" --all-targets -- -D warnings
			cargo test --locked "${args[@]}"
			# koe-voice's development code (feature dev: the feasibility check, the development commands) is only
			# built with its feature, as in the full check's Rust step.
			if [[ " $crates " == *" koe-voice "* ]]; then
				cargo clippy --locked -p koe-voice --all-targets --features dev -- -D warnings
				cargo test --locked -p koe-voice --features dev --lib dev_
			fi
		fi
		ok
		step_plugins
	fi
}

# --- the check's own test --------------------------------------------------------------------------------

self_test() {
	local failures=0 out tmp="${TMPDIR:-/tmp}"
	# Global, not local: the EXIT trap that removes it runs after this function has returned.
	root="$(mktemp -d "${tmp%/}/koe-check-self-XXXXXX")"
	trap 'rm -rf "$root"' EXIT
	echo "self-test: a copy of the tree in $root"
	# The tree without outputs, and koewire at the same relative path (the packages depend on it by file:).
	mkdir -p "$root/desktop" "$root/protocol/clients/typescript/koewire"
	tar -C "$desktop" --exclude ./node_modules --exclude '*/node_modules' --exclude ./target --exclude ./app/dist \
		--exclude ./src-tauri/binaries --exclude ./src-tauri/gen -cf - . | tar -C "$root/desktop" -xf -
	tar -C "$desktop/../protocol/clients/typescript/koewire" --exclude ./node_modules -cf - . |
		tar -C "$root/protocol/clients/typescript/koewire" -xf -
	cp "$root/desktop/package-lock.json" "$root/package-lock.json.orig"
	cp "$root/desktop/Cargo.lock" "$root/Cargo.lock.orig"

	run_lockfiles() {
		out="$(cd "$root/desktop" && env -u KOECODE_BUILD_DIR -u CARGO_TARGET_DIR KOE_CHECK_QUIET=1 \
			scripts/check.sh --only lockfiles 2>&1)"
	}
	expect() {
		local what="$1" want="$2" code=0
		run_lockfiles || code=$?
		if [[ "$want" == pass && $code -eq 0 ]] || [[ "$want" == fail && $code -eq 1 ]]; then
			printf '  ok      %s\n' "$what"
		else
			printf '  FAILED  %s (exit %s)\n%s\n' "$what" "$code" "$out"
			failures=$((failures + 1))
		fi
	}

	expect "the lockfiles as they are: passes" pass
	# package-lock.json says another vitest than package.json's 5.1.0.
	node -e '
		const fs = require("fs"), f = process.argv[1], lock = JSON.parse(fs.readFileSync(f, "utf8"));
		lock.packages["node_modules/vitest"].version = "5.0.0";
		fs.writeFileSync(f, JSON.stringify(lock, null, 2));' "$root/desktop/package-lock.json"
	expect "package-lock.json altered (vitest 5.0.0 against 5.1.0): fails" fail
	[[ "$out" == *"in sync"* ]] || { echo "  FAILED  npm did not say the lockfile is out of sync:"; echo "$out"; failures=$((failures + 1)); }
	cp "$root/package-lock.json.orig" "$root/desktop/package-lock.json"
	# Cargo.lock without the entry of one of the workspace's dependencies (rustls).
	awk 'BEGIN { RS = ""; ORS = "\n\n" } !/\nname = "rustls"\n/' "$root/Cargo.lock.orig" >"$root/desktop/Cargo.lock"
	cmp -s "$root/Cargo.lock.orig" "$root/desktop/Cargo.lock" && die "self-test: Cargo.lock has no rustls entry to remove"
	expect "Cargo.lock altered (no rustls entry): fails" fail
	[[ "$out" == *"--locked"* ]] || { echo "  FAILED  cargo did not refuse to update the lockfile:"; echo "$out"; failures=$((failures + 1)); }
	cp "$root/Cargo.lock.orig" "$root/desktop/Cargo.lock"
	expect "the lockfiles restored: passes again" pass

	if [[ $failures -ne 0 ]]; then
		echo "self-test: $failures failure(s)"
		exit 1
	fi
	echo "self-test: ok"
}

# --- arguments ---------------------------------------------------------------------------------------------------

# macOS's /bin/bash is 3.2: no mapfile, and an empty array is unset under `set -u`, so lists are plain strings.
selected="${ALL_STEPS[*]}"
known_steps() {
	local name
	for name in $1; do
		case " ${ALL_STEPS[*]} " in
		*" $name "*) ;;
		*) die "unknown step '$name' (steps: ${ALL_STEPS[*]})" ;;
		esac
	done
}

base_args=()
if [[ "${1:-}" == --quick ]]; then
	case "${2:-}" in
	"") ;;
	--base) [[ -n "${3:-}" && -z "${4:-}" ]] || die "--quick takes only --base <ref>"; base_args=(--base "$3") ;;
	--base=*) [[ -z "${3:-}" ]] || die "--quick takes only --base <ref>"; base_args=(--base "${2#*=}") ;;
	*) die "--quick takes only --base <ref>" ;;
	esac
	trap on_exit EXIT
	quick
	exit 0
fi

case "${1:-}" in
"") ;;
--self-test)
	self_test
	exit 0
	;;
--only)
	[[ -n "${2:-}" ]] || die "--only needs a list of steps"
	selected="${2//,/ }"
	known_steps "$selected"
	;;
--skip)
	[[ -n "${2:-}" ]] || die "--skip needs a list of steps"
	skipped=" ${2//,/ } "
	known_steps "$skipped"
	selected=""
	for name in "${ALL_STEPS[@]}"; do
		[[ "$skipped" == *" $name "* ]] || selected="$selected $name"
	done
	;;
-h | --help)
	sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
	exit 0
	;;
*) die "unknown argument '$1' (see scripts/check.sh --help)" ;;
esac

trap on_exit EXIT
for name in $selected; do "step_$name"; done
