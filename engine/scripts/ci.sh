#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# The engine's CI, run locally in the same order as the monorepo's
# .github/workflows/engine-ci.yml:
#   1. gofmt -l is empty, go vet ./... (and enginetest, the e2e harness, a
#      module of its own; and the e2e package, also with the
#      opencode and codex tags of the real OpenCode and Codex e2e, which CI
#      compiles but never runs: they need the CLIs and credentials, see
#      e2e/opencode_real_test.go and e2e/codex_real_test.go),
#      GOOS=windows go build ./... and go vet ./... (what depends on the
#      system has a _unix.go and a _windows.go file, and the tests of Unix
#      mechanisms carry `//go:build unix`; engine-windows.yml runs the
#      tests on Windows), every
#      test compiled for Windows (windows_tests), the
#      installers up to date with packaging/install.sh.in, docs/release.md
#      in step with the release's secrets and variables
#      (scripts/release-docs-check.sh), every source file with its SPDX
#      licence line, THIRD_PARTY_LICENSES up to date with go.mod
#      (scripts/third-party-licenses.sh), the public documents' links,
#      commands and lack of internal data, and no plan, requirement or task
#      id, local path or personal name in any file of engine/ or the root
#      (scripts/docs-check.sh), and the packaging scripts and the shell
#      tests (scripts/test-*.sh, the library in scripts/lib and
#      scripts/docker-engine.sh) through shellcheck, when it is installed;
#   2. staticcheck ./... (and the e2e package, with and without opencode
#      and codex);
#   3. go test -race ./... with a 25 minute timeout (and no build folder
#      of the tests is left in $TMPDIR, scripts/lib/left-builds.sh), then
#      the guide's own checks in ../assets/guide, the module app_guide
#      serves (go test ./... and `go run ./cmd/guide check -target motor`:
#      every rule of the source, and the engine's target generates), so a
#      broken source fails the engine's check;
#   4. scripts/check-schema.sh (schema, generated code, Swift, Kotlin and
#      TypeScript: the koewire clients with their contract fixtures);
#   5. go test -tags e2e ./e2e/... (the real binary with the fake claude;
#      no build folder left either);
#   6. scripts/build.sh (release binaries and sizes in dist/), then no
#      release binary was built with a test tag (koecode_test*,
#      `releasetool buildtags`), and the koecode_testapp tag
#      (scripts/testapp-check.sh): no release binary
#      contains the Mac app's test host requirement, and on macOS an ad hoc
#      client signed as the test host is mac_app to a koecode_testapp build
#      and cli to the release binary;
#   7. security: govulncheck ./... (fails on a known vulnerability the code
#      can reach, in a module or in the Go release that builds it) and
#      golangci-lint with gosec and errcheck (.golangci.yml says what is
#      excluded and why). Both for this machine's GOOS; CI runs it on Linux
#      and on macOS. They need the network: the vulnerability database is
#      vuln.go.dev.
#
# Usage: scripts/ci.sh [step...]   e.g. `scripts/ci.sh 1 2 3 5`
# With no argument it runs every step. It stops at the first failure.
#
# The quick check: scripts/ci.sh --quick [--base <ref>]
# The level for a contained change. It reads the change from the repository's
# scripts/changed-files.sh (what this branch committed since it left
# origin/main, or <ref>, with what is staged, modified and new) and checks
# only what that change reaches:
#   - gofmt of the Go files changed and the SPDX line of the source files
#     changed; then, by what changed: the installers (packaging/),
#     docs/release.md, THIRD_PARTY_LICENSES (go.mod, go.sum) and shellcheck
#     of the shell scripts changed, when it is installed;
#   - scripts/docs-check.sh, always: no file of engine/ nor of the root
#     carries process data, and the public documents stay true;
#   - the affected packages: those the change touches (a file belongs to
#     the nearest folder with Go files above it, so testdata and embedded
#     files count, and so do those of the folders of ../assets that go.mod
#     replaces: agents, guide and project-icons)
#     and every package of the engine whose build or tests import one of
#     them: go vet, GOOS=windows go build of those that build on Windows,
#     staticcheck of the touched ones, and go test of all of them;
#   - ./internal, always, whatever the change touched: its tests are
#     source checks over the whole engine (the agent token rule, the texts
#     for the agents, the dependency rules), which a change to any package
#     can break while ./internal imports none of it;
#   - every test of the engine compiled for Windows (windows_tests), not
#     only the affected ones: about 7 s once Go's cache has them;
#   - go vet -tags e2e and the e2e tests when a file of e2e/ or of
#     enginetest/ (their harness, a module of its own) changed; the
#     guide's checks of step 3 when ../assets/guide changed;
#     scripts/check-schema.sh when ../protocol/schema/ or ../protocol/clients/ changed, and the
#     tests and `check` of the text catalog (../assets/texts) when
#     ../protocol/schema/koewire/texts.yaml changed: every code needs its Spanish there.
# It never runs the race detector, the e2e tests for a change outside e2e/,
# the release binaries nor the security step: they are the full check's.
#
# Environment:
#   KOECODE_BUILD_DIR  build outputs of step 4 (npm's and vitest's caches
#                      included; default: the tools' own gitignored
#                      folders). A plan's agents get it from the engine.
#
# Caches. Everything Go compiles here is built with -trimpath (added to
# GOFLAGS below): without it Go's build cache keys what it compiles with
# the source's absolute path, so every checkout at another path compiled
# everything again into the same shared cache, which Go only trims of
# entries unused for five days (with a worktree per change and per plan
# lane, ~/Library/Caches/go-build went from 0 to 23 GB in three hours).
# Measured on 22 Nov 2026 (go 1.26.3, two worktrees of the same commit,
# one shared cache): go vet ./... and the test binaries of go test -race
# fill 2.4 GB from the first and 1 MB more from the second, where they
# added 1.7 GB without -trimpath; staticcheck's and golangci-lint's caches
# add nothing from the second. So every checkout shares the tools' default
# caches; no test may depend on where the source tree is (the App fixture
# is embedded: internal/testutil/appfixture). A build folder
# (KOECODE_BUILD_DIR) does not take these caches either: a copy in each
# plan lane's folder cost about 10 GB and a cold compile, where the shared
# cache gains about 1 MB from another checkout. The pinned tools go to the
# Go bin dir. Downloaded modules (GOMODCACHE) stay shared.
#   KOE_BUILD_TARGETS  targets of step 6, passed to build.sh (default: linux,
#                      plus darwin on macOS).
#   KOE_E2E_RUN        a go test -run pattern for step 5, to run only some
#                      of the end-to-end tests (default: all of them).
#   STATICCHECK_VERSION  honnef.co/go/tools version of step 2 (default
#                      below). A tool on the PATH is used only at the
#                      pinned version and built with this Go's release;
#                      otherwise ci.sh installs it with this Go and says
#                      why.
#   GOVULNCHECK_VERSION, GOLANGCI_LINT_VERSION  the same for step 7.
set -euo pipefail
# KOE_BUILD_DIR is the build folder's old name, still read for the plans launched before the rename.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

# No source path in what Go compiles, so a cache entry does not depend on
# the checkout (see «Caches»); after the caller's own flags.
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-trimpath"

staticcheck_version="${STATICCHECK_VERSION:-v0.8.2}" # staticcheck 2026.2.2
govulncheck_version="${GOVULNCHECK_VERSION:-v1.9.0}"
golangci_lint_version="${GOLANGCI_LINT_VERSION:-v2.15.0}"

quick=0
base_args=()
steps=()
while (($# > 0)); do
	case "$1" in
	--quick) quick=1; shift ;;
	--base)
		(($# > 1)) || { echo "ci.sh: --base needs a ref" >&2; exit 2; }
		base_args=(--base "$2")
		shift 2
		;;
	--base=*) base_args=(--base "${1#*=}"); shift ;;
	*) steps+=("$1"); shift ;;
	esac
done
if ((quick)) && [[ ${#steps[@]} -gt 0 ]]; then
	echo "ci.sh: --quick takes no steps" >&2
	exit 2
fi
if ((!quick)) && [[ ${#base_args[@]} -gt 0 ]]; then
	echo "ci.sh: --base goes with --quick" >&2
	exit 2
fi
[[ ${#steps[@]} -eq 0 ]] && steps=(1 2 3 4 5 6 7)
for s in "${steps[@]}"; do
	case "$s" in
	[1-7]) ;;
	*)
		echo "ci.sh: unknown step $s (steps are 1 to 7)" >&2
		exit 2
		;;
	esac
done

# check_builds, and the build folders already left when this run starts.
# shellcheck source=scripts/lib/left-builds.sh
source scripts/lib/left-builds.sh

step() { printf '\n==> %s\n' "$*"; }

started=$SECONDS
# spdx_check fails when a tracked Go, shell, Swift, Kotlin or TypeScript
# file of the engine carries no SPDX-License-Identifier line in its first
# lines (test data and dependencies aside).
spdx_check() {
	local missing f
	missing="$(git ls-files -- '*.go' '*.sh' '*.sh.in' '*.ps1' '*.ps1.in' '*.swift' '*.kt' '*.kts' '*.ts' '*Dockerfile' \
		'scripts/docker-engine/engine-ctl' |
		grep -v -e '/testdata/' -e '/node_modules/' |
		while IFS= read -r f; do
			head -n 6 "$f" | grep -q 'SPDX-License-Identifier: ' || echo "$f"
		done)"
	if [[ -n "$missing" ]]; then
		echo "these files carry no SPDX-License-Identifier line:" >&2
		echo "$missing" >&2
		return 1
	fi
}

step_gofmt_vet() {
	step "1/7 gofmt and go vet"
	local unformatted
	unformatted="$(gofmt -l .)"
	if [[ -n "$unformatted" ]]; then
		echo "gofmt: these files need formatting:" >&2
		echo "$unformatted" >&2
		return 1
	fi
	go vet ./...
	GOOS=windows go build ./...
	GOOS=windows go vet ./...
	windows_tests
	go -C enginetest vet ./...
	go vet -tags e2e ./e2e/...
	go vet -tags e2e,opencode ./e2e/...
	go vet -tags e2e,codex ./e2e/...
	go vet -tags e2e,opencode,codex ./e2e/...
	# Tests against the real OpenCode binary: vetted, run by hand.
	go vet -tags opencode_real ./internal/provider/opencode/
	go vet -tags opencode_record ./internal/testutil/fakeopencode/recordings/
	# The recorder of the real Codex (internal/testutil/fakecodex/recordings):
	# vetted, run by hand.
	go vet -tags codex_record ./internal/testutil/fakecodex/recordings/
	# The recorder of the real Claude Code against the scripted model
	# (internal/testutil/fakeclaude/recordings): vetted, run by hand.
	go vet -tags claude_record ./internal/testutil/fakeclaude/recordings/
	# The recorder of the real Gemini CLI, Copilot CLI and Grok Build against
	# the scripted model (internal/testutil/fakeacp/recordings): vetted, run
	# by hand.
	go vet -tags acp_record ./internal/testutil/fakeacp/recordings/
	# The recorder of the real Qwen Code's terminal interface against the
	# scripted model (internal/testutil/fakeqwen/recordings): vetted, run by
	# hand.
	go vet -tags qwen_record ./internal/testutil/fakeqwen/recordings/
	# The free battery against the real Codex and the scripted model
	# (internal/testutil/fakecodex/scriptedmodel): vetted, run by hand.
	go vet -tags codex_real ./internal/provider/codex/
	# Binaries built for the updater's tests trust a test key stamped at
	# build time (internal/updater/key_testkey.go) and play the test faults
	# (cmd/koecode/serve_fault_testkey.go), and take the push relay's URL
	# and audience stamped at build time
	# (internal/pushrelay/config_testkey.go): vetted with their tag.
	go vet -tags koecode_testkey ./internal/updater/ ./internal/pushrelay/ ./cmd/koecode/
	# The Mac app's test host is the Mac app in a koecode_testapp build
	# (internal/platform/codesign_testapp.go): vetted with its tag.
	go vet -tags koecode_testapp ./internal/platform/ ./cmd/koecode/
	# The installers are generated from packaging/install.sh.in, and the
	# packaging scripts and their integration test pass shellcheck when it
	# is installed.
	packaging/gen-installers.sh --check
	python3 ../scripts/relay-map.py --check
	# docs/release.md documents exactly the secrets and variables the
	# release workflow and packaging/publish.sh read.
	scripts/release-docs-check.sh
	# Every source file names its licence (SPDX), the generated ones too.
	spdx_check
	# THIRD_PARTY_LICENSES lists the modules the binary links, each under a
	# licence the GPLv3 accepts.
	scripts/third-party-licenses.sh --check
	# The README and the public documents: links, the README's koecode
	# commands against the binary, no internal data; every file of engine/
	# and the root files: no process data.
	scripts/docs-check.sh
	scripts/test-left-builds.sh
	if command -v shellcheck >/dev/null 2>&1; then
		shellcheck -s sh packaging/install.sh.in packaging/install.sh \
			packaging/gen-installers.sh
		# -x follows what the test scripts source from scripts/lib.
		shellcheck -x scripts/test-installer.sh scripts/lib/check.sh scripts/lib/docker-koe.sh \
			scripts/lib/engine.sh scripts/test-left-builds.sh
		shellcheck -x packaging/publish.sh packaging/sign-darwin.sh packaging/notarize.sh ../scripts/apple-signing.sh scripts/test-publish.sh \
			scripts/release-docs-check.sh scripts/docs-check.sh \
			scripts/test-linux-e2e.sh scripts/testapp-check.sh scripts/third-party-licenses.sh
		shellcheck -x scripts/docker-engine.sh scripts/docker-engine/engine-ctl
	fi
}

step_staticcheck() {
	step "2/7 staticcheck"
	local sc
	sc="$(tool staticcheck honnef.co/go/tools/cmd/staticcheck "$staticcheck_version" -version "(${staticcheck_version#v})")"
	"$sc" -version
	"$sc" ./...
	"$sc" -tags e2e ./e2e/...
	"$sc" -tags e2e,opencode ./e2e/...
	"$sc" -tags e2e,codex ./e2e/...
	"$sc" -tags opencode_real ./internal/provider/opencode/
	"$sc" -tags opencode_record ./internal/testutil/fakeopencode/recordings/
	"$sc" -tags codex_record ./internal/testutil/fakecodex/recordings/
	"$sc" -tags claude_record ./internal/testutil/fakeclaude/recordings/
	"$sc" -tags acp_record ./internal/testutil/fakeacp/recordings/
	"$sc" -tags qwen_record ./internal/testutil/fakeqwen/recordings/
	"$sc" -tags codex_real ./internal/provider/codex/
	"$sc" -tags koecode_testapp ./internal/platform/ ./cmd/koecode/
}

# windows_tests compiles every test binary of the engine for Windows and
# runs none (-exec true), so that a new test cannot break the Windows
# build unseen: the engine's tests do not run there yet. It prints only
# what failed.
windows_tests() {
	GOOS=windows go test -exec true ./... | { grep -v -e '^ok ' -e 'no test files' || true; }
}

step_test() {
	step "3/7 go test -race"
	# cmd/koecode takes over go test's default 10 minutes under the race
	# detector: its Tailcat tests run real tunnels through a local relay
	# and wait on WireGuard handshakes, and they cannot run in parallel
	# (the serve tests set the environment).
	go test -race -timeout 25m ./...
	# The test host's role with the koecode_testapp tag (without it, the
	# run above checks it is cli).
	go test -race -tags koecode_testapp -run 'TestCodeSigning' ./internal/platform/
	# ...and its plans' load guard reads an idle machine.
	go test -race -tags koecode_testapp -run 'TestTestAppBuild' ./cmd/koecode/
	# A koecode_testkey build (the e2e binary, the App's push scenarios)
	# has no push relay without a stamped one.
	go test -race -tags koecode_testkey -run 'TestRelayConfig' ./internal/pushrelay/
	check_builds
	# The guide's source and generator (koecode.ai/guide, which go.mod
	# replaces with ../assets/guide): app_guide renders its motor target.
	(cd ../assets/guide && go test ./... && go run ./cmd/guide check -target motor)
}

# texts_catalog checks the engine's texts against the text catalog
# (../assets/texts): every code of ../protocol/schema/koewire/texts.yaml has its Spanish in
# ../assets/texts/source/engine.es.arb, with the code's arguments.
texts_catalog() {
	echo "texts: the engine's codes in the catalog of ../assets/texts"
	(cd ../assets/texts && go test -count=1 ./... && go run ./cmd/texts check && go run ./cmd/texts cli -check)
}

step_schema() {
	step "4/7 schema checks"
	scripts/check-schema.sh
	texts_catalog
}

step_e2e() {
	step "5/7 end-to-end tests"
	if [[ -n "${KOE_E2E_RUN:-}" ]]; then
		go test -tags e2e -count=1 -v -run "$KOE_E2E_RUN" ./e2e/...
	else
		go test -tags e2e -count=1 ./e2e/...
	fi
	check_builds
}

step_build() {
	step "6/7 release binaries"
	# shellcheck disable=SC2086 # KOE_BUILD_TARGETS is a list of words.
	scripts/build.sh ${KOE_BUILD_TARGETS:-}
	# The koecode_testapp tag never reaches a release binary.
	local dist="${KOE_DIST_DIR:-$root/dist}" bins=() b
	for b in "$dist"/koecode-linux-amd64 "$dist"/koecode-linux-arm64 "$dist"/koecode-darwin-arm64 \
		"$dist"/koecode-darwin-amd64 "$dist"/koecode-darwin-universal; do
		[[ -f "$b" ]] && bins+=("$b")
	done
	if [[ ${#bins[@]} -gt 0 ]]; then
		scripts/testapp-check.sh --absent "${bins[@]}"
		# Nor any other test tag (koecode_test*), in every architecture.
		go run ./tools/releasetool buildtags "${bins[@]}"
	fi
	# On macOS, the roles an ad hoc test host gets from a koecode_testapp
	# build and from the release binary just built (or one built by the
	# check itself, when this run built no darwin binary).
	if [[ "$(uname -s)" == Darwin ]]; then
		if [[ -z "${KOE_BUILD_TARGETS:-}" || " $KOE_BUILD_TARGETS " == *" darwin "* ]]; then
			scripts/testapp-check.sh "$dist/koecode-darwin-universal"
		else
			scripts/testapp-check.sh
		fi
	fi
}

# tool installs a pinned tool (go install pkg@version) when the one on the
# PATH or in the tools folder is not that version, and prints its path.
# version_arg is the argument that makes the tool print its version, and
# want what that output must contain.
# tool prints the path of a Go tool at version (its version_arg output
# contains want), built with this Go's release (go1.27 for go1.27.4): a
# tool built with an older Go cannot load packages that need a newer one.
# The one on the PATH is used when it fits; otherwise the one in the Go
# bin dir, installed (again) when missing, at another version or built
# with another Go.
tool() {
	local name="$1" pkg="$2" version="$3" version_arg="$4" want="$5" bin path
	if path="$(command -v "$name" 2>/dev/null)" && tool_fits "$path" "$version_arg" "$want"; then
		echo "$path"
		return
	fi
	bin="$(go env GOPATH | cut -d: -f1)/bin"
	if ! tool_fits "$bin/$name" "$version_arg" "$want"; then
		echo "installing $name $version with $(go env GOVERSION) into $bin" >&2
		GOBIN="$bin" go install "$pkg@$version" >&2
	fi
	echo "$bin/$name"
}

# tool_fits says whether the tool at path is the wanted version and was
# built with this Go's release; when it is not, it says why on stderr.
tool_fits() {
	local path="$1" version_arg="$2" want="$3" built current
	[[ -x "$path" ]] || return 1
	if ! "$path" "$version_arg" 2>&1 | grep -qF "$want"; then
		echo "$path is not the version ci.sh pins (want \"$want\")" >&2
		return 1
	fi
	built="$(go version "$path" 2>/dev/null | awk '{print $2}')"
	current="$(go env GOVERSION)"
	if [[ "${built%.*}" != "${current%.*}" ]]; then
		echo "$path was built with ${built:-an unknown Go}, not with ${current%.*} (this Go is $current)" >&2
		return 1
	fi
}

step_security() {
	step "7/7 security: govulncheck and golangci-lint"
	local vc gl
	vc="$(tool govulncheck golang.org/x/vuln/cmd/govulncheck "$govulncheck_version" -version "govulncheck@$govulncheck_version")"
	gl="$(tool golangci-lint github.com/golangci/golangci-lint/v2/cmd/golangci-lint "$golangci_lint_version" version "version ${golangci_lint_version#v} ")"
	go version
	"$vc" ./...
	"$gl" version
	"$gl" run ./...
}

# affected_packages reads the paths of the files changed, relative to the
# repository's root, on stdin, and prints two lists of folders of the engine's
# packages, relative to engine/ ("./internal/server"): with -touched, the
# packages that hold a changed file; otherwise those and every package of
# the engine whose build or tests import one of them, directly or not.
# go list -test -deps gives each package its folder and every package it
# depends on; a test binary (p.test) depends on what its tests import, and
# a dependency recompiled for tests ("q [p.test]") splits at the space into
# its plain path.
affected_packages() {
	local mode="${1:-}" changed
	changed="$(cat)"
	go list -e -test -deps -f '{{.ImportPath}}	{{.Dir}}	{{with .Module}}{{.Main}}{{end}}	{{join .Deps " "}}' ./... |
		KOE_CHANGED="$changed" awk -F'\t' -v root="$root" -v repo="$(cd .. && pwd)" -v mode="$mode" '
			BEGIN {
				# Through the environment: a -v value may not hold a newline in every awk.
				n = split(ENVIRON["KOE_CHANGED"], files, "\n")
				for (i = 1; i <= n; i++) if (files[i] != "") want[files[i]] = 1
			}
			{
				# The package of a folder is its plain entry, not a test variant ("p [p.test]"),
				# a test binary (p.test) or the external tests (p_test).
				if ($1 !~ / / && $1 !~ /\.test$/ && $1 !~ /_test$/) dirs[$2] = $1
				if ($3 == "true") own[NR] = $0
			}
			END {
				# A changed file belongs to the nearest folder above it that holds a package.
				for (f in want) {
					d = repo "/" f
					while (1) {
						sub(/\/[^\/]*$/, "", d)
						if (d in dirs) { hit[dirs[d]] = 1; touchedDir[d] = 1; break }
						if (length(d) <= 1) break
					}
				}
				for (i in own) {
					split(own[i], c, "\t")
					if (index(c[2], root "/") != 1) continue
					rel = "." substr(c[2], length(root) + 1)
					if (c[2] in touchedDir) { out[rel] = 1; continue }
					if (mode == "-touched") continue
					m = split(c[4], deps, " ")
					for (j = 1; j <= m; j++) if (deps[j] in hit) { out[rel] = 1; break }
				}
				for (r in out) print r
			}' | sort
}

# quick is the quick check (see the top of this file).
quick() {
	(cd ../assets/texts && go run ./cmd/texts cli -check)
	python3 ../scripts/relay-map.py --check
	local base changed daemon_changed=() assets_changed=() guide_changed=0 e2e_changed=0 schema_changed=0 texts_changed=0 f rel
	local go_files=() src_files=() sh_files=() packaging=0 release_doc=0 gomod=0
	base="$(../scripts/changed-files.sh "${base_args[@]+"${base_args[@]}"}" --print-base)"
	changed="$(../scripts/changed-files.sh "${base_args[@]+"${base_args[@]}"}")"
	while IFS= read -r f; do
		[[ -n "$f" ]] || continue
		case "$f" in
		# The folders of ../assets that go.mod replaces: modules of the engine.
		assets/agents/* | assets/guide/* | assets/project-icons/* | assets/signed/*)
			rel="${f#assets/}"
			rel="${rel%%/*}"
			[[ " ${assets_changed[*]-} " == *" $rel "* ]] || assets_changed+=("$rel")
			if [[ "$rel" == guide ]]; then guide_changed=1; fi
			;;
		engine/* | protocol/*)
			rel="${f#engine/}"
			if [[ "$f" == protocol/* ]]; then rel="../$f"; fi
			daemon_changed+=("$rel")
			[[ -e "$rel" ]] || continue
			case "$rel" in
			e2e/* | enginetest/*) e2e_changed=1 ;;
			esac
			case "$rel" in
			../protocol/schema/koewire/texts.yaml) schema_changed=1 texts_changed=1 ;;
			../protocol/schema/* | ../protocol/clients/*) schema_changed=1 ;;
			packaging/*) packaging=1 ;;
			docs/release.md | .github/*) release_doc=1 ;;
			go.mod | go.sum) gomod=1 ;;
			esac
			case "$rel" in
			*/testdata/* | */node_modules/*) ;;
			*.go) go_files+=("$rel"); src_files+=("$rel") ;;
			*.sh | *.sh.in) sh_files+=("$rel"); src_files+=("$rel") ;;
			*.swift | *.kt | *.kts | *.ts | *.ps1 | *.ps1.in) src_files+=("$rel") ;;
			esac
			;;
		esac
	done <<<"$changed"
	echo "quick check against $(git rev-parse --short "$base"): ${#daemon_changed[@]} files of engine/ changed$( ((${#assets_changed[@]})) && echo ", and ../assets: ${assets_changed[*]}")"
	if [[ ${#daemon_changed[@]} -eq 0 && ${#assets_changed[@]} -eq 0 ]]; then
		echo "nothing of the engine changed"
		return
	fi

	step "quick 1/4 format, licence lines and what the change names"
	if [[ ${#go_files[@]} -gt 0 ]]; then
		local unformatted
		unformatted="$(gofmt -l "${go_files[@]}")"
		if [[ -n "$unformatted" ]]; then
			echo "gofmt: these files need formatting:" >&2
			echo "$unformatted" >&2
			return 1
		fi
	fi
	local missing=""
	for f in "${src_files[@]+"${src_files[@]}"}"; do
		head -n 6 "$f" | grep -q 'SPDX-License-Identifier: ' || missing+="$f"$'\n'
	done
	if [[ -n "$missing" ]]; then
		printf 'these files carry no SPDX-License-Identifier line:\n%s' "$missing" >&2
		return 1
	fi
	((packaging)) && packaging/gen-installers.sh --check
	((packaging || release_doc)) && scripts/release-docs-check.sh
	((gomod)) && scripts/third-party-licenses.sh --check
	if [[ ${#sh_files[@]} -gt 0 ]] && command -v shellcheck >/dev/null 2>&1; then
		shellcheck -x "${sh_files[@]}"
	fi
	scripts/docs-check.sh

	step "quick 2/4 go vet, the Windows build and staticcheck of the affected packages, every test compiled for Windows"
	local pkgs=() touched=() windows=() p
	while IFS= read -r p; do [[ -n "$p" ]] && pkgs+=("$p"); done < <(affected_packages <<<"$changed")
	while IFS= read -r p; do [[ -n "$p" ]] && touched+=("$p"); done < <(affected_packages -touched <<<"$changed")
	# The source checks of the whole engine (./internal) import none of the
	# code they read: no change makes them affected, so they always run.
	[[ " ${pkgs[*]-} " == *" ./internal "* ]] || pkgs+=(./internal)
	echo "affected packages (${#pkgs[@]}): ${pkgs[*]}"
	go vet "${pkgs[@]}"
	# A package with only Unix files has nothing to build on Windows.
	while IFS= read -r p; do [[ -n "$p" ]] && windows+=("$p"); done < <(GOOS=windows go list -e -f '{{if .GoFiles}}{{.Dir}}{{end}}' "${pkgs[@]}" | sed "s|^$root|.|")
	[[ ${#windows[@]} -gt 0 ]] && GOOS=windows go build "${windows[@]}"
	if [[ ${#touched[@]} -gt 0 ]]; then
		local sc
		sc="$(tool staticcheck honnef.co/go/tools/cmd/staticcheck "$staticcheck_version" -version "(${staticcheck_version#v})")"
		"$sc" "${touched[@]}"
	fi
	windows_tests
	if ((e2e_changed)); then
		go -C enginetest vet ./...
		go vet -tags e2e ./e2e/...
	fi

	step "quick 3/4 go test of the affected packages"
	go test -timeout 15m "${pkgs[@]}"
	check_builds
	if ((guide_changed)); then
		(cd ../assets/guide && go test ./... && go run ./cmd/guide check -target motor)
	fi

	step "quick 4/4 schema and end-to-end tests, when the change reaches them"
	((schema_changed)) && scripts/check-schema.sh
	((texts_changed)) && texts_catalog
	if ((e2e_changed)); then
		go test -tags e2e -count=1 ./e2e/...
		check_builds
	fi
	((schema_changed || e2e_changed)) || echo "neither ../protocol/schema/, ../protocol/clients/ nor e2e/ changed"
	return 0
}

if ((quick)); then
	quick
	printf '\nquick check passed in %ds\n' "$((SECONDS - started))"
	exit 0
fi

for s in "${steps[@]}"; do
	case "$s" in
	1) step_gofmt_vet ;;
	2) step_staticcheck ;;
	3) step_test ;;
	4) step_schema ;;
	5) step_e2e ;;
	6) step_build ;;
	7) step_security ;;
	esac
done

printf '\nci passed (steps %s) in %ds\n' "${steps[*]}" "$((SECONDS - started))"
