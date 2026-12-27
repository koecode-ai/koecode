#!/bin/bash
# Runs the Mac app's scenario tests against a real engine: the test
# "oracle". It needs the engine's source next to apple/ (../engine) and Go.
#
#   1. build  koecode with the koecode_testapp and koecode_testkey tags
#             (the test keys, faults and push relay), and the engine's fake
#             claude (named `claude`), into a temporary folder; besides, for
#             the push scenarios, the simulated push relay (tools/pushrelaysim)
#             and `koecode-push`, the same engine with the address the
#             simulation will listen on stamped in (pushrelay.testRelayURL),
#             so no test reaches KoeCode's relay nor Apple;
#   2. ci     ../engine/scripts/ci.sh;
#   3. tests  macOSTests/EngineScenarios, macOSTests/EngineHarnessTests,
#             macOSTests/EngineTextCatalogTests (the engine's texts table the
#             build generates from ../assets/texts/source/engine.es.arb and
#             texts.yaml), and the push tests
#             (WebPushDecrypterTests, PushMessageTests, PushAlertContentTests,
#             PushNotificationsTests, PushRegistrarTests), these without an
#             engine, and macOSTests/TailcatClientScenarios (the iPhone's Tailcat
#             against a harness engine and the engine's test DERP relay on
#             127.0.0.1, built in step 1 as `testrelay`: no Internet; one of
#             them against `koecode-idle`, the same engine with a short Tailcat
#             idle time, engine/internal/testutil/shortidle),
#             and the loopback preview scenarios
#             (macOSTests/IOSClientScenarios/testLoopbackPreview_*: the
#             iPhone's port mirror against a harness engine and the engine's
#             development server, built in step 1 as `devserver`, on ::1), and
#             the Mac's Web tab for a remote engine's session
#             (macOSTests/IOSClientScenarios/testMacEngines_aRemotePageLoadsThroughTheProxy
#             and testMacEngines_aRemoteSessionsDeviceToolsReachTheMac: the
#             loopback proxy against a harness engine and that server; its
#             Tailcat case is in TailcatClientScenarios), and the Files panel's
#             preview copy of a file far above files.read's limit
#             (macOSTests/IOSClientScenarios/testMacFilePreview_aLargeFileDownloadsWhole),
#             on the test host of
#             scripts/run-mac-tests.sh, against the binaries of step 1 (built
#             first when step 1 was not asked for). A skipped test fails the
#             step: under the oracle nothing may be skipped.
#
# Usage: scripts/engine-scenarios.sh [step...]   e.g. `scripts/engine-scenarios.sh 1 3`
# With no argument it runs every step, in order. It runs the steps given in
# the order given and stops at the first failure, saying which; it exits 0
# only when every step it ran passed.
#
# Nothing it does touches the user's KoeCode, its engine or their data: the
# binaries and the tests' outputs live in a temporary folder removed at the
# end, the DerivedData outside both trees, and every engine of step 3 runs in
# a harness folder of its own (macOSTests/EngineScenarios/EngineHarness.swift).
# Neither tree may change: a step that leaves a change in apple/ or ../engine
# fails (step 2 only warns: what ci.sh leaves is ci.sh's own).
#
# Environment:
#   KOE_DAEMON_DIR            the engine's source (default: ../engine next to apple/).
#   KOE_GO                    the go binary (default: searched for as
#                             scripts/build-engine.sh does).
#   KOE_ORACLE_DERIVED_DATA   DerivedData of step 3 (default:
#                             koecode-oracle-derived in $KOECODE_BUILD_DIR,
#                             else in $TMPDIR, kept between runs so builds
#                             are incremental). Never inside apple/ or
#                             ../engine.
#   KOE_ORACLE_CI_STEPS       steps of ci.sh for step 2, e.g. "1 2 3 4 5 6"
#                             to work without the network (step 7 needs it).
#                             Default: all of them.
#   KOE_ORACLE_KEEP=1         keep the temporary folder (binaries, test log,
#                             result bundle) and say where it is.
#   KOE_ORACLE_BIN_DIR        a folder for the binaries of step 1 instead of
#                             the temporary one, left in place after the run;
#                             step 3 uses the binaries it finds there instead
#                             of building them (scripts/ios-scenarios.sh).
#   KOE_ORACLE_BONJOUR        1 to allow native DNS-SD in the pairing sheet scenario.
#   KOE_ORACLE_TESTS          the tests of step 3, as -only-testing targets
#                             separated by spaces (e.g.
#                             "macOSTests/IOSClientScenarios"); default: the
#                             list above.
set -euo pipefail
# KOE_BUILD_DIR is an older name of KOECODE_BUILD_DIR, still read.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

app="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "$app"

step_names=("" build ci tests)
usage() {
	echo "usage: scripts/engine-scenarios.sh [step...]  (steps: 1 build, 2 ci, 3 tests)" >&2
}

steps=()
for arg in "$@"; do
	case "$arg" in
	[1-3]) steps+=("$arg") ;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "engine-scenarios: unknown step $arg" >&2
		usage
		exit 2
		;;
	esac
done
[[ ${#steps[@]} -eq 0 ]] && steps=(1 2 3)

work="$(mktemp -d "${TMPDIR:-/tmp}/koecode-oracle.XXXXXX")"
work="$(cd "$work" && pwd -P)"
# ci_tmp: a short TMPDIR for ci.sh (see step_ci), removed with the run.
ci_tmp=""
cleanup() {
	[[ -n "$ci_tmp" ]] && rm -rf "$ci_tmp"
	if [[ "${KOE_ORACLE_KEEP:-}" == 1 ]]; then
		echo "engine-scenarios: kept $work"
	else
		rm -rf "$work"
	fi
}
trap cleanup EXIT

# Every engine and fake claude of this run carries it (EngineHarness), so the
# harness can tell this run's leftovers from anything else.
run_token="oracle-$$-$(date +%s)"
built=0
started=$SECONDS

say() { printf '%s\n' "$*"; }
problem() { printf 'engine-scenarios: %s\n' "$*" >&2; }

# inside <path> <dir>: whether path is dir or below it.
inside() {
	[[ "$1" == "$2" || "$1" == "$2"/* ]]
}

daemon_dir() {
	local d="${KOE_DAEMON_DIR:-$app/../engine}"
	if [[ ! -f "$d/go.mod" || ! -d "$d/cmd/koecode" ]]; then
		problem "no engine source at $d: check out the repository with engine/ next to apple/, or set KOE_DAEMON_DIR to it"
		return 1
	fi
	(cd "$d" && pwd -P)
}

# The same search as scripts/build-engine.sh, so this script finds the Go the
# app's build phase finds.
find_go() {
	local go_bin="${KOE_GO:-}" candidate
	if [[ -z "$go_bin" ]]; then
		for candidate in "$(command -v go 2>/dev/null || true)" \
			/opt/homebrew/bin/go /usr/local/go/bin/go /usr/local/bin/go \
			/opt/local/bin/go "$HOME/go/bin/go" "$HOME/.local/go/bin/go"; do
			if [[ -n "$candidate" && -x "$candidate" ]]; then
				go_bin="$candidate"
				break
			fi
		done
	fi
	if [[ -z "$go_bin" || ! -x "$go_bin" ]]; then
		problem "Go not found (looked in PATH, /opt/homebrew/bin, /usr/local/go/bin, /usr/local/bin): install it (brew install go) or set KOE_GO to the go binary"
		return 1
	fi
	echo "$go_bin"
}

# use_go puts Go first on the PATH (ci.sh and go itself call go and clang).
use_go() {
	local go_bin go_dir
	go_bin="$(find_go)" || return 1
	go_dir="$(dirname "$go_bin")"
	export PATH="$go_dir:/usr/bin:/bin:/usr/sbin:/sbin:$PATH"
}

tree_state() {
	git -C "$1" status --porcelain --untracked-files=all -- . 2>/dev/null || true
}

bin_root="$work"
if [[ -n "${KOE_ORACLE_BIN_DIR:-}" ]]; then
	mkdir -p "$KOE_ORACLE_BIN_DIR"
	bin_root="$(cd "$KOE_ORACLE_BIN_DIR" && pwd -P)"
fi
engine_bin="$bin_root/bin/koecode"
fake_dir="$bin_root/fakeclaude"
push_engine_bin="$bin_root/bin/koecode-push"
pushrelaysim_bin="$bin_root/bin/pushrelaysim"
relay_bin="$bin_root/bin/testrelay"
idle_engine_bin="$bin_root/bin/koecode-idle"
devserver_bin="$bin_root/bin/devserver"
pushrelaysim_port_file="$bin_root/bin/pushrelaysim.port"
if [[ "$bin_root" != "$work" && -x "$engine_bin" && -x "$fake_dir/claude" && -x "$push_engine_bin" &&
	-x "$pushrelaysim_bin" && -x "$relay_bin" && -x "$idle_engine_bin" && -x "$devserver_bin" && -s "$pushrelaysim_port_file" ]]; then
	built=1
fi

# free_loopback_port <pushrelaysim>: a port of 127.0.0.1 nobody listens on now,
# as the simulation itself picks it (-addr 127.0.0.1:0); the simulation is
# stopped at once and the tests start it on that port again.
free_loopback_port() {
	local sim="$1" log="$work/pushrelaysim-port.log" pid port="" i
	"$sim" -addr 127.0.0.1:0 -secrets "$work/pushrelaysim-port.json" >"$log" 2>&1 &
	pid=$!
	for i in $(seq 1 100); do
		port="$(sed -n 's#^serving on http://127\.0\.0\.1:\([0-9]*\)$#\1#p' "$log" | head -1)"
		[[ -n "$port" ]] && break
		sleep 0.05
	done
	kill "$pid" 2>/dev/null || true
	wait "$pid" 2>/dev/null || true
	rm -f "$work/pushrelaysim-port.json"
	[[ -n "$port" ]] || return 1
	echo "$port"
}

step_build() {
	local daemon version
	daemon="$(daemon_dir)" || return 1
	use_go || return 1
	version="$("$daemon/scripts/version.sh" 2>/dev/null || echo dev)-testapp"
	mkdir -p "$bin_root/bin" "$fake_dir"
	# koecode_testkey: the updater's test key, the test faults and the test
	# push relay, so no production service is reached.
	say "koecode $version (koecode_testapp, koecode_testkey) -> $engine_bin"
	# Xcode's or the shell's compiler settings would leak into cgo's clang.
	(cd "$daemon" && env -u CFLAGS -u CPPFLAGS -u LDFLAGS -u CC -u CXX -u LD CGO_ENABLED=1 \
		go build -trimpath -tags koecode_testapp,koecode_testkey -ldflags "-X main.version=$version" \
		-o "$engine_bin" ./cmd/koecode) || {
		problem "go build of koecode failed"
		return 1
	}
	say "fakeclaude -> $fake_dir/claude"
	(cd "$daemon" && go build -o "$fake_dir/claude" ./internal/testutil/fakeclaude) || {
		problem "go build of fakeclaude failed"
		return 1
	}
	say "testrelay -> $relay_bin"
	(cd "$daemon" && go build -o "$relay_bin" ./internal/testutil/testrelay) || {
		problem "go build of the test relay failed"
		return 1
	}
	say "koecode $version (koecode_testapp, koecode_testkey, short Tailcat idle time) -> $idle_engine_bin"
	local idle_dir idle_mod
	idle_dir="$(mktemp -d "$work/idle.XXXXXX")"
	idle_mod="$(cd "$daemon" && go run ./internal/testutil/shortidle "$idle_dir")" || {
		problem "preparing the short idle build failed"
		return 1
	}
	(cd "$daemon" && env -u CFLAGS -u CPPFLAGS -u LDFLAGS -u CC -u CXX -u LD CGO_ENABLED=1 \
		go build -trimpath -modfile "$idle_mod" -tags koecode_testapp,koecode_testkey -ldflags "-X main.version=$version" \
		-o "$idle_engine_bin" ./cmd/koecode) || {
		problem "go build of koecode-idle failed"
		return 1
	}
	say "devserver -> $devserver_bin"
	(cd "$daemon" && go build -o "$devserver_bin" ./internal/testutil/devserver) || {
		problem "go build of the development server failed"
		return 1
	}
	say "pushrelaysim -> $pushrelaysim_bin"
	(cd "$daemon" && go build -o "$pushrelaysim_bin" ./tools/pushrelaysim) || {
		problem "go build of tools/pushrelaysim failed"
		return 1
	}
	local pr_port
	pr_port="$(free_loopback_port "$pushrelaysim_bin")" || {
		problem "pushrelaysim did not start: $(cat "$work/pushrelaysim-port.log" 2>/dev/null)"
		return 1
	}
	say "koecode $version (koecode_testapp, koecode_testkey, push relay at 127.0.0.1:$pr_port) -> $push_engine_bin"
	(cd "$daemon" && env -u CFLAGS -u CPPFLAGS -u LDFLAGS -u CC -u CXX -u LD CGO_ENABLED=1 \
		go build -trimpath -tags koecode_testapp,koecode_testkey \
		-ldflags "-X main.version=$version -X koecode.ai/engine/internal/pushrelay.testRelayURL=http://127.0.0.1:$pr_port -X koecode.ai/engine/internal/pushrelay.testRelayAudience=push.test" \
		-o "$push_engine_bin" ./cmd/koecode) || {
		problem "go build of koecode-push failed"
		return 1
	}
	echo "$pr_port" >"$pushrelaysim_port_file"
	built=1
}

step_ci() {
	local daemon ci_steps=()
	daemon="$(daemon_dir)" || return 1
	use_go || return 1
	# shellcheck disable=SC2206 # a list of step numbers.
	[[ -n "${KOE_ORACLE_CI_STEPS:-}" ]] && ci_steps=($KOE_ORACLE_CI_STEPS)
	if [[ ${#ci_steps[@]} -gt 0 ]]; then
		say "ci.sh steps ${ci_steps[*]} (KOE_ORACLE_CI_STEPS; by default all of them run)"
	fi
	# The engine's tests put Unix sockets under t.TempDir(), in $TMPDIR, and
	# a socket's path has at most 103 bytes on macOS. The system's own
	# TMPDIR leaves room for the test's name; a longer one (an agent's or a
	# sandbox's folder inside it) does not, so ci.sh gets a short one of its
	# own, removed with the run.
	local tmp="${TMPDIR:-/tmp}"
	if [[ ${#tmp} -gt 50 ]]; then
		ci_tmp="$(mktemp -d /tmp/koe-ci.XXXXXX)"
		tmp="$ci_tmp"
		say "ci.sh with TMPDIR=$tmp (\$TMPDIR is too long for the tests' Unix sockets)"
	fi
	# Its release binaries and build outputs go to the run's folder, not to
	# the engine's dist/ or tools' folders.
	TMPDIR="$tmp" KOE_DIST_DIR="$work/ci-dist" KOECODE_BUILD_DIR="$work/ci-build" \
		"$daemon/scripts/ci.sh" ${ci_steps[@]+"${ci_steps[@]}"}
}

step_tests() {
	local daemon derived log="$work/tests.log" status=0 executed skipped
	daemon="$(daemon_dir)" || return 1
	if [[ $built -eq 0 ]]; then
		say "step 3 needs the binaries of step 1: building them first"
		step_build || return 1
	fi
	derived="${KOE_ORACLE_DERIVED_DATA:-${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}/koecode-oracle-derived}}"
	mkdir -p "$derived"
	derived="$(cd "$derived" && pwd -P)"
	if inside "$derived" "$app" || inside "$derived" "$daemon"; then
		problem "the DerivedData $derived is inside apple/ or the engine source: set KOE_ORACLE_DERIVED_DATA outside both"
		return 1
	fi
	say "engine $engine_bin, fake claude $fake_dir/claude, push engine $push_engine_bin, DerivedData $derived"
	local tests=(macOSTests/EngineScenarios macOSTests/EngineHarnessTests
		macOSTests/EngineTextCatalogTests macOSTests/WebPushDecrypterTests
		macOSTests/PushMessageTests macOSTests/PushAlertContentTests
		macOSTests/PushNotificationsTests macOSTests/PushRegistrarTests
		macOSTests/TailcatClientScenarios
		macOSTests/IOSClientScenarios/testLoopbackPreview_loadsThroughTheMirror
		macOSTests/IOSClientScenarios/testLoopbackPreview_aPortThatAppearsLaterAndTheRevocation
		macOSTests/IOSClientScenarios/testMacEngines_aRemotePageLoadsThroughTheProxy
		macOSTests/IOSClientScenarios/testMacEngines_aRemoteSessionsDeviceToolsReachTheMac
		macOSTests/IOSClientScenarios/testMacFilePreview_aLargeFileDownloadsWhole)
	# shellcheck disable=SC2206 # a list of test targets.
	[[ -n "${KOE_ORACLE_TESTS:-}" ]] && tests=($KOE_ORACLE_TESTS)
	local only=() t
	for t in "${tests[@]}"; do only+=("-only-testing:$t"); done
	# xcodebuild hands TEST_RUNNER_<NAME> to the test process as <NAME>
	# (EngineHarness.Configuration reads them).
	TEST_RUNNER_KOE_ORACLE=1 \
		TEST_RUNNER_KOE_ORACLE_BONJOUR="${KOE_ORACLE_BONJOUR:-0}" \
		TEST_RUNNER_KOE_ENGINE_BIN="$engine_bin" \
		TEST_RUNNER_KOE_ENGINE_TESTAPP=1 \
		TEST_RUNNER_KOE_FAKECLAUDE_DIR="$fake_dir" \
		TEST_RUNNER_KOE_ORACLE_RUN="$run_token" \
		TEST_RUNNER_KOE_PUSH_ENGINE_BIN="$push_engine_bin" \
		TEST_RUNNER_KOE_PUSHRELAYSIM_BIN="$pushrelaysim_bin" \
		TEST_RUNNER_KOE_TESTRELAY_BIN="$relay_bin" \
		TEST_RUNNER_KOE_IDLE_ENGINE_BIN="$idle_engine_bin" \
		TEST_RUNNER_KOE_DEVSERVER_BIN="$devserver_bin" \
		TEST_RUNNER_KOE_PUSHRELAYSIM_PORT="$(cat "$pushrelaysim_port_file")" \
		scripts/run-mac-tests.sh "$derived" "${only[@]}" \
		-resultBundlePath "$work/tests.xcresult" 2>&1 | tee "$log" || status=$?

	# A test the oracle skips would hide a gap: it fails the step even when
	# xcodebuild calls the run a success.
	skipped="$(grep -E "^Test Case '.*' skipped|Executed [0-9]+ tests?, with [0-9]+ tests? skipped" "$log" || true)"
	if [[ -n "$skipped" ]]; then
		problem "skipped tests (under the oracle nothing may be skipped):"
		printf '%s\n' "$skipped" >&2
		return 1
	fi
	if [[ $status -ne 0 ]]; then
		problem "the tests failed (xcodebuild exit $status)"
		return 1
	fi
	executed="$(grep -Eo 'Executed [0-9]+ tests?' "$log" | tail -1 | grep -Eo '[0-9]+' || echo 0)"
	if [[ "$executed" -eq 0 ]]; then
		problem "no test ran"
		return 1
	fi
	# The harness kills what it starts; nothing started from this run's
	# binaries may outlive the tests. Only checked, never killed: these paths
	# belong to this run alone.
	local left
	left="$( (pgrep -fl -- "$work/" || true; [[ "$bin_root" != "$work" ]] && pgrep -fl -- "$bin_root/" || true) | sort -u)"
	if [[ -n "$left" ]]; then
		problem "processes of this run still alive after the tests:"
		printf '%s\n' "$left" >&2
		return 1
	fi
}

daemon_tree="$(daemon_dir 2>/dev/null || true)"
for s in "${steps[@]}"; do
	name="${step_names[$s]}"
	printf '\n==> step %s/3: %s\n' "$s" "$name"
	app_before="$(tree_state "$app")"
	daemon_before="$([[ -n "$daemon_tree" ]] && tree_state "$daemon_tree" || true)"
	rc=0
	case "$s" in
	1) step_build || rc=$? ;;
	2) step_ci || rc=$? ;;
	3) step_tests || rc=$? ;;
	esac
	if [[ $rc -eq 0 ]]; then
		for tree in app daemon; do
			[[ $tree == daemon && -z "$daemon_tree" ]] && continue
			if [[ $tree == app ]]; then
				dir="$app" before="$app_before"
			else
				dir="$daemon_tree" before="$daemon_before"
			fi
			after="$(tree_state "$dir")"
			[[ "$after" == "$before" ]] && continue
			if [[ $s == 2 ]]; then
				problem "warning: ci.sh left changes in $dir:"
				diff <(printf '%s\n' "$before") <(printf '%s\n' "$after") >&2 || true
			else
				problem "step $s left changes in $dir:"
				diff <(printf '%s\n' "$before") <(printf '%s\n' "$after") >&2 || true
				rc=1
			fi
		done
	fi
	if [[ $rc -ne 0 ]]; then
		printf '\nFAILED: step %s/3 (%s)\n' "$s" "$name" >&2
		exit 1
	fi
done

printf '\nengine-scenarios: passed (steps %s) in %ds\n' "${steps[*]}" "$((SECONDS - started))"
