#!/bin/bash
# Runs the iPhone client's scenario tests against a real engine, with apple/
# and the engine's source (../engine) side by side.
#
#   1. mac    scripts/engine-scenarios.sh, every step, with its binaries
#             (koecode_testapp and koecode_testkey engine, fake claude) kept for step 2;
#   2. ios    macOSTests/IOSClientScenarios and macOSTests/CutOverScenarios
#             on the Mac against engines of the harness on 127.0.0.1 with
#             TLS, with the binaries of step 1 (built first when step 1 was
#             not asked for). A skipped test fails the step;
#   3. simulator  iOSTests in the iOS app on the selected KoeCode simulator
#             (scripts/simulators.sh), erased first, waited for while another
#             run holds it, against an engine of its own (the binaries of
#             step 1, built first when there are none): its data, socket,
#             HOME and TMPDIR in a temporary folder, the fake claude first on
#             its PATH, TCP on 127.0.0.1:<free port> and never 8765. The step
#             opens the pairing window (`koecode pair --json`), prepares a
#             project and a session, and hands the address, port, PIN and ids
#             to the test as TEST_RUNNER_ variables. Pass or fail, the engine
#             and everything it started are stopped, the folder removed and
#             the simulator shut down (booted again if it was running before).
#             A skipped test fails the step.
#
# Usage: scripts/ios-scenarios.sh [step...]   e.g. `scripts/ios-scenarios.sh 3`
# With no argument it runs every step, in order. It runs the steps given in
# the order given and stops at the first failure, saying which; it exits 0
# only when every step it ran passed.
#
# iOSTests cannot run with a plain `xcodebuild test -scheme iOS`: it needs the
# build settings step 3 passes (see sim_run), so run it with step 3.
#
# Nothing it does touches the user's KoeCode, its engine, their data or their
# simulators (see scripts/engine-scenarios.sh): the binaries live in a
# temporary folder removed at the end, every engine runs in a folder of its
# own, and step 3 uses only the selected KoeCode simulator. Neither tree may change:
# a step that leaves a change in apple/ or ../engine fails. project.pbxproj is
# never edited: what iOSTests needs to build and launch is given to xcodebuild.
#
# Environment: that of scripts/engine-scenarios.sh (KOE_DAEMON_DIR, KOE_GO,
# KOE_ORACLE_DERIVED_DATA, also step 3's DerivedData, KOE_ORACLE_CI_STEPS),
# plus
#   KOE_IOS_DEVICE=ipad       iphone (default) or ipad
#   KOE_IOS_TEST=Suite[/test] comma-separated iOSTests suites or methods
#   KOE_ORACLE_KEEP=1         keep the binaries' folder and step 3's folder
#                             (engine log, test log, result bundle) and say
#                             where they are. The simulator is always shut down.
set -euo pipefail

app="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "$app"
# shellcheck source=simulators.sh
source scripts/simulators.sh

step_names=("" mac ios simulator)
usage() {
	echo "usage: scripts/ios-scenarios.sh [step...]  (steps: 1 mac, 2 ios, 3 simulator)" >&2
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
		echo "ios-scenarios: unknown step $arg" >&2
		usage
		exit 2
		;;
	esac
done
[[ ${#steps[@]} -eq 0 ]] && steps=(1 2 3)

bins="$(mktemp -d "${TMPDIR:-/tmp}/koecode-ios-oracle.XXXXXX")"
bins="$(cd "$bins" && pwd -P)"
cleanup() {
	sim_cleanup || true
	if [[ "${KOE_ORACLE_KEEP:-}" == 1 ]]; then
		echo "ios-scenarios: kept $bins"
	else
		rm -rf "$bins"
	fi
}
trap cleanup EXIT
started=$SECONDS

problem() { printf 'ios-scenarios: %s\n' "$*" >&2; }

tree_state() {
	git -C "$1" status --porcelain --untracked-files=all -- . 2>/dev/null || true
}

step_mac() {
	KOE_ORACLE_BIN_DIR="$bins" scripts/engine-scenarios.sh
}

step_ios() {
	local tests="macOSTests/IOSClientScenarios"
	# CutOverScenarios joins when it exists.
	if grep -rqsE '^[[:space:]]*(final[[:space:]]+)?class[[:space:]]+CutOverScenarios\b' macOSTests; then
		tests="$tests macOSTests/CutOverScenarios"
	fi
	printf 'tests: %s\n' "$tests"
	# Step 3 of scripts/engine-scenarios.sh with these tests: it builds the
	# binaries into $bins when step 1 did not, and fails on any skipped test.
	KOE_ORACLE_BIN_DIR="$bins" KOE_ORACLE_TESTS="$tests" scripts/engine-scenarios.sh 3
}

say() { printf '%s\n' "$*"; }

# inside <path> <dir>: whether path is dir or below it.
inside() {
	[[ "$1" == "$2" || "$1" == "$2"/* ]]
}

# What step 3 started, so that the EXIT trap cleans up after an interrupted
# run too: its folder, its engine, the engine's children seen when it was
# stopped ("pid start-time" lines) and its simulator.
sim_work="" sim_engine_pid="" sim_children="" sim_udid="" sim_was_booted=""

# descendants <pid>: every process below pid, as "pid start-time" lines (the
# start time tells a child from a later process given the same pid).
descendants() {
	local child
	for child in $(pgrep -P "$1" 2>/dev/null || true); do
		printf '%s %s\n' "$child" "$(ps -o lstart= -p "$child" 2>/dev/null | tr -s ' ')"
		descendants "$child"
	done
}

# stop_pids <pid...>: SIGTERM, and SIGKILL to those still alive after 10 s.
stop_pids() {
	local p alive=()
	[[ $# -eq 0 ]] && return 0
	kill -TERM "$@" 2>/dev/null || true
	for _ in $(seq 1 100); do
		alive=()
		for p in "$@"; do
			kill -0 "$p" 2>/dev/null && alive+=("$p")
		done
		[[ ${#alive[@]} -eq 0 ]] && return 0
		sleep 0.1
	done
	kill -KILL "${alive[@]}" 2>/dev/null || true
}

stop_sim_engine() {
	[[ -n "$sim_engine_pid" ]] || return 0
	sim_children="$sim_children
$(descendants "$sim_engine_pid")"
	stop_pids "$sim_engine_pid"
	wait "$sim_engine_pid" 2>/dev/null || true
	sim_engine_pid=""
}

# sim_cleanup: everything step 3 started goes, pass or fail. It fails when a
# process of the step outlived its engine (stopped then). Only this step's processes are touched: the engine's
# children it saw, with the same start time, and processes naming its folder.
sim_cleanup() {
	local rc=0 left=() pid start p
	stop_sim_engine
	while read -r pid start; do
		[[ -n "$pid" ]] || continue
		if [[ "$(ps -o lstart= -p "$pid" 2>/dev/null | tr -s ' ')" == "$start" ]]; then
			left+=("$pid")
		fi
	done <<<"$sim_children"
	if [[ -n "$sim_work" ]]; then
		for p in $(pgrep -f -- "$sim_work/" 2>/dev/null || true); do left+=("$p"); done
	fi
	sim_children=""
	if [[ ${#left[@]} -gt 0 ]]; then
		problem "processes of step 3 still alive after its engine stopped (stopped now):"
		ps -o pid=,args= -p "$(IFS=,; echo "${left[*]}")" >&2 || true
		stop_pids "${left[@]}"
		rc=1
	fi
	if [[ -n "$sim_udid" ]]; then
		# Shut down (xcodebuild booted it) and free for the next run.
		koe_sim_release
		if [[ "$sim_was_booted" == 1 ]]; then
			xcrun simctl boot "$sim_udid" >/dev/null 2>&1 || true
		fi
		sim_udid="" sim_was_booted=""
	fi
	if [[ -n "$sim_work" ]]; then
		if [[ "${KOE_ORACLE_KEEP:-}" == 1 ]]; then
			echo "ios-scenarios: kept $sim_work"
		else
			rm -rf "$sim_work"
		fi
		sim_work=""
	fi
	return $rc
}

# The user's simulators, without their state (booted or not is theirs to
# change meanwhile): step 3 must leave the same list it found.
sim_inventory() {
	xcrun simctl list devices | sed -E 's/ \([A-Za-z ]+\)[[:space:]]*$//'
}

# json_field <field>: the top-level string field of the JSON object on stdin.
json_field() {
	"$python" -I -c 'import json, sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"
}

step_simulator() {
	local engine="$bins/bin/koecode" fake="$bins/fakeclaude" derived daemon rc=0
	python="$(command -v python3 || true)"
	if [[ -z "$python" ]]; then
		problem "python3 not found"
		return 1
	fi
	if [[ ! -x "$engine" || ! -x "$fake/claude" ]]; then
		say "step 3 needs the binaries of step 1: building them first"
		KOE_ORACLE_BIN_DIR="$bins" scripts/engine-scenarios.sh 1 || return 1
	fi
	daemon="$(cd "${KOE_DAEMON_DIR:-$app/../engine}" 2>/dev/null && pwd -P || true)"
	derived="${KOE_ORACLE_DERIVED_DATA:-${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}/koecode-oracle-derived}}"
	mkdir -p "$derived"
	derived="$(cd "$derived" && pwd -P)"
	if inside "$derived" "$app" || { [[ -n "$daemon" ]] && inside "$derived" "$daemon"; }; then
		problem "the DerivedData $derived is inside apple/ or the engine source: set KOE_ORACLE_DERIVED_DATA outside both"
		return 1
	fi
	if [[ "$derived" == *" "* ]]; then
		# It goes into OTHER_SWIFT_FLAGS below, which splits on spaces.
		problem "the DerivedData $derived has a space in its path: set KOE_ORACLE_DERIVED_DATA to one without"
		return 1
	fi

	# The selected KoeCode simulator, created here the first time, before the inventory.
	local device="${KOE_IOS_DEVICE:-iphone}"
	sim_udid="$(koe_sim_udid "$device")" || {
		problem "no KoeCode $device simulator (scripts/simulators.sh)"
		return 1
	}
	local sims_before
	sims_before="$(sim_inventory)" || {
		problem "xcrun simctl does not answer"
		return 1
	}
	# Short, under /tmp: the engine's socket path must fit in sun_path.
	sim_work="$(mktemp -d /tmp/koe-iossim.XXXXXX)"
	sim_work="$(cd "$sim_work" && pwd -P)"
	sim_run "$engine" "$fake" "$derived" || rc=$?
	sim_cleanup || rc=1
	if [[ "$(sim_inventory)" != "$sims_before" ]]; then
		problem "the simulators are not those of before step 3:"
		diff <(printf '%s\n' "$sims_before") <(sim_inventory) >&2 || true
		rc=1
	fi
	return $rc
}

# sim_run <engine> <fakeclaude dir> <DerivedData>: step 3 proper, in
# $sim_work; sim_cleanup undoes what it started.
sim_run() {
	local engine="$1" fake="$2" derived="$3"
	local w="$sim_work" sock="$sim_work/engine.sock" data="$sim_work/data" me
	me="$(id -un)"
	mkdir -p "$w/data" "$w/home" "$w/tmp" "$w/app" "$w/client" "$w/project"
	# Pace the agent's output so the simulator can navigate during a turn.
	python3 - >"$w/fakeclaude-script.json" <<'PYTHON'
import json
stream = [{"say": "\n".join(f"History line {i}" for i in range(120))}]
for part in range(1, 17):
    stream.extend([{"sleep_ms": 400}, {"say": "\n".join(f"Part {part} line {i}" for i in range(10))}])
print(json.dumps({"turns": [[
    {"prompt_cases": {"Stream conversation": stream},
     "default": [{"print": "\r\n● ok\r\n"}, {"say": "Received: {{prompt}}"}]},
    {"hook": "Stop", "fields": {"stop_hook_active": False}}
]]}))
PYTHON
	# Built from scratch, as EngineHarness builds its engines': nothing of the
	# user's HOME, app data or client configuration reaches them.
	local engine_env=(env -i "HOME=$w/home" "TMPDIR=$w/tmp/" "PATH=$fake:/usr/bin:/bin:/usr/sbin:/sbin"
		"LANG=en_US.UTF-8" "USER=$me" "LOGNAME=$me" "SHELL=/bin/zsh" "KOECODE_APP_DIR=$w/app"
		"KOECODE_CLIENT_DIR=$w/client" "FAKECLAUDE_SCRIPT=$w/fakeclaude-script.json"
		"FAKECLAUDE_LOG=$w/fakeclaude.log")
	local client_env=(env -i "HOME=$w/home" "TMPDIR=$w/tmp/" "PATH=/usr/bin:/bin" "LANG=en_US.UTF-8"
		"USER=$me" "KOECODE_CLIENT_DIR=$w/client")

	# --embedded, as EngineHarness: no update or import of its own; with an
	# explicit --listen it opens TCP at once. A free port can be taken between
	# choosing it and the engine binding it: up to five tries.
	local port="" _try ready=0
	# Connections from the local network are off by default: the engine's
	# port opens only with the user's setting on, in its data folder.
	mkdir -p "$data"
	printf '{"enabled": true}\n' >"$data/local-network.json"
	printf '{"enabled": false}\n' >"$data/remote.json"
	for _try in 1 2 3 4 5; do
		port="$("$python" -I -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')" || {
			problem "no free port on 127.0.0.1"
			return 1
		}
		[[ "$port" == 8765 ]] && continue
		"${engine_env[@]}" "$engine" serve --embedded --data-dir "$data" --socket "$sock" \
			--listen "127.0.0.1:$port" >"$w/engine.log" 2>&1 &
		sim_engine_pid=$!
		for _ in $(seq 1 150); do
			kill -0 "$sim_engine_pid" 2>/dev/null || break
			if "${client_env[@]}" "$engine" client info --socket "$sock" --json >/dev/null 2>&1 &&
				/usr/bin/nc -z -G 1 127.0.0.1 "$port" >/dev/null 2>&1; then
				ready=1
				break
			fi
			sleep 0.2
		done
		[[ $ready -eq 1 ]] && break
		stop_sim_engine
		grep -q "address already in use" "$w/engine.log" && continue
		problem "the engine did not get ready (socket $sock, TCP 127.0.0.1:$port):"
		tail -20 "$w/engine.log" >&2
		return 1
	done
	if [[ $ready -ne 1 ]]; then
		problem "the engine found no free port in five tries:"
		tail -20 "$w/engine.log" >&2
		return 1
	fi
	local args
	args="$(ps -o args= -p "$sim_engine_pid")"
	if [[ "$args" == *8765* || "$args" != *"--listen 127.0.0.1:$port"* ]]; then
		problem "the engine must listen on 127.0.0.1:$port alone, never 8765: $args"
		return 1
	fi
	say "engine $engine (pid $sim_engine_pid) on 127.0.0.1:$port, socket $sock, fake claude $fake/claude"

	# The project and the session of the turn, by the engine's socket; session
	# create returns once the agent is ready.
	local out project_id project_name="ios-smoke" session_id session_name="agente"
	out="$("${client_env[@]}" "$engine" client project create "$project_name" "$w/project" --socket "$sock" --json)" || {
		problem "koecode client project create failed: $out"
		return 1
	}
	project_id="$(json_field id <<<"$out")" || return 1
	out="$("${client_env[@]}" "$engine" client session create "$project_id" --name "$session_name" --socket "$sock" --json)" || {
		problem "koecode client session create failed: $out"
		return 1
	}
	session_id="$(json_field id <<<"$out")" || return 1
	say "project $project_name $project_id, session $session_name $session_id"

	# pairing.open: the PIN of the window it opens. Its addresses are the
	# Mac's LAN ones; the test pairs on 127.0.0.1 and the engine's port.
	local pin link
	out="$("${client_env[@]}" "$engine" pair --json --socket "$sock" --data-dir "$data")" || {
		problem "koecode pair --json failed"
		return 1
	}
	link="$(json_field link <<<"$out")" || return 1
	pin="$(json_field pin <<<"$out")" || return 1
	[[ -n "$pin" ]] || {
		problem "koecode pair --json gave no PIN"
		return 1
	}

	# The selected KoeCode simulator, erased: its keychain and MacRegistry start empty.
	# xcodebuild boots it; it is shut down at the end, and booted again if it
	# was running before.
	koe_sim_lock "$sim_udid" || return 1
	if koe_sim_booted "$sim_udid"; then
		sim_was_booted=1
		xcrun simctl shutdown "$sim_udid" >/dev/null 2>&1 || true
	fi
	xcrun simctl erase "$sim_udid" || {
		problem "xcrun simctl erase $sim_udid failed"
		return 1
	}
	koe_sim_note_booted "$sim_udid"
	say "simulator $sim_udid ($(koe_sim_name "${KOE_IOS_DEVICE:-iphone}"), erased)"

	# What iOSTests needs, given to xcodebuild instead of project.pbxproj:
	# - TEST_HOST (and BUNDLE_LOADER, which is $(TEST_HOST) there) points to
	#   KoeCode.app, but the iOS product is iOS.app: set for iOSTests alone;
	# - the module maps of the app's C packages (yyjson, FluidAudio's
	#   wrappers), which @testable import iOS reaches but iOSTests does not link;
	# - ad-hoc signing: unsigned, the glasses SDK's setup traps in Debug;
	# - no parallel testing, which would run on a clone of the simulator.
	local log="$w/test.log" status=0 skipped
	# The link and PIN consume the same window. Run the link suite on its own.
	local selection=(-only-testing:iOSTests -skip-testing:iOSTests/SimulatorDirectTests)
	local expected=('SimulatorSmokeTests test[A-Za-z0-9_]+') tests test pattern
	if [[ -n "${KOE_IOS_TEST:-}" ]]; then
		# Run related suites in one boot, still requiring evidence for each selection.
		IFS=, read -ra tests <<< "$KOE_IOS_TEST"
		selection=()
		expected=()
		for test in "${tests[@]}"; do
			[[ "$test" =~ ^[A-Za-z0-9_]+(/test[A-Za-z0-9_]+)?$ ]] || return 1
			selection+=("-only-testing:iOSTests/$test")
			pattern="${test/\// }"
			[[ "$pattern" == *" "* ]] || pattern="$pattern test[A-Za-z0-9_]+"
			expected+=("$pattern")
		done
	fi
	# shellcheck disable=SC2016 # $(…) are build settings xcodebuild expands.
	TEST_RUNNER_KOE_SMOKE_SOCKET="$sock" \
	TEST_RUNNER_KOE_SMOKE_LINK="$link" \
		TEST_RUNNER_KOE_ORACLE=1 \
		TEST_RUNNER_KOE_SMOKE_HOST=127.0.0.1 \
		TEST_RUNNER_KOE_SMOKE_PORT="$port" \
		TEST_RUNNER_KOE_SMOKE_PIN="$pin" \
		TEST_RUNNER_KOE_SMOKE_PROJECT_ID="$project_id" \
		TEST_RUNNER_KOE_SMOKE_PROJECT_NAME="$project_name" \
		TEST_RUNNER_KOE_SMOKE_SESSION_ID="$session_id" \
		TEST_RUNNER_KOE_SMOKE_SESSION_NAME="$session_name" \
		TEST_RUNNER_KOE_SMOKE_PROMPT="Hola desde el simulador" \
		TEST_RUNNER_KOE_SMOKE_REPLY="Received: Hola desde el simulador" \
		xcodebuild test -project "$app/KoeCode.xcodeproj" -scheme iOS -configuration Debug \
		-destination "id=$sim_udid" -derivedDataPath "$derived" \
		-skipPackagePluginValidation -skipMacroValidation \
		"${selection[@]}" -parallel-testing-enabled NO \
		-test-timeouts-enabled YES -default-test-execution-time-allowance 120 \
		-maximum-test-execution-time-allowance 180 \
		-resultBundlePath "$w/result.xcresult" \
		CODE_SIGN_IDENTITY=- \
		'TEST_HOST=$(KOE_TEST_HOST_$(TARGET_NAME))' \
		'KOE_TEST_HOST_iOSTests=$(BUILT_PRODUCTS_DIR)/iOS.app/iOS' \
		'OTHER_SWIFT_FLAGS=$(inherited) $(KOE_EXTRA_SWIFT_FLAGS_$(TARGET_NAME))' \
		"KOE_EXTRA_SWIFT_FLAGS_iOSTests=-Xcc -fmodule-map-file=$derived/Build/Intermediates.noindex/GeneratedModuleMaps-iphonesimulator/yyjson.modulemap -Xcc -I$derived/SourcePackages/checkouts/FluidAudio/Sources/MachTaskSelfWrapper/include -Xcc -I$derived/SourcePackages/checkouts/FluidAudio/Sources/FastClusterWrapper/include" \
		2>&1 | tee "$log" || status=$?

	skipped="$(grep -E "^Test Case '.*' skipped|Executed [0-9]+ tests?, with [0-9]+ tests? skipped" "$log" || true)"
	if [[ -n "$skipped" ]]; then
		problem "skipped tests (under the oracle nothing may be skipped):"
		printf '%s\n' "$skipped" >&2
		return 1
	fi
	if [[ $status -ne 0 ]]; then
		problem "the tests failed (xcodebuild exit $status); KOE_ORACLE_KEEP=1 keeps the engine's data folder (its log) and the result bundle"
		return 1
	fi
	for pattern in "${expected[@]}"; do
		if ! grep -qE "^Test Case '-\[iOSTests\.$pattern\]' passed" "$log"; then
			problem "the selected simulator test did not run ($pattern)"
			return 1
		fi
	done
}

daemon_tree="${KOE_DAEMON_DIR:-$app/../engine}"
[[ -d "$daemon_tree" ]] || daemon_tree=""
for s in "${steps[@]}"; do
	name="${step_names[$s]}"
	printf '\n==> step %s/3: %s\n' "$s" "$name"
	app_before="$(tree_state "$app")"
	daemon_before="$([[ -n "$daemon_tree" ]] && tree_state "$daemon_tree" || true)"
	rc=0
	case "$s" in
	1) step_mac || rc=$? ;;
	2) step_ios || rc=$? ;;
	3) step_simulator || rc=$? ;;
	esac
	if [[ $rc -eq 0 ]]; then
		if [[ "$(tree_state "$app")" != "$app_before" ]]; then
			problem "step $s left changes in $app"
			rc=1
		fi
		if [[ -n "$daemon_tree" && "$(tree_state "$daemon_tree")" != "$daemon_before" ]]; then
			# ci.sh's own leftovers only warn (as in step 2 of scripts/engine-scenarios.sh).
			if [[ $s == 1 ]]; then
				problem "warning: step 1 left changes in $daemon_tree"
			else
				problem "step $s left changes in $daemon_tree"
				rc=1
			fi
		fi
	fi
	if [[ $rc -ne 0 ]]; then
		printf '\nFAILED: step %s/3 (%s)\n' "$s" "$name" >&2
		exit 1
	fi
done

printf '\nios-scenarios: passed (steps %s) in %ds\n' "${steps[*]}" "$((SECONDS - started))"
