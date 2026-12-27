#!/usr/bin/env bash
# The app does not carry the voice's development commands (like Android's
# verifyReleaseWithoutVoiceDebug). The step `release` of scripts/check.sh runs it after the step `tauri`. It fails
# (exit 1) when:
#   1. the app's dependency graph enables koe-voice's feature `dev` (the commands, the feasibility check, the test
#      bridge) or `testing` (the test doubles). Cargo's features do not depend on the profile, so this holds for the
#      release build as for the debug one. Without dev-dependencies, as a release build resolves them;
#   2. an app binary that exists (target/debug/koecode-desktop, target/release/koecode-desktop) holds the commands'
#      marker (koe_voice::dev::DEV_COMMANDS_MARKER) or a symbol of the module koe_voice::dev;
#   3. there is no app binary to read (run the step `tauri` first);
#   4. the same searches do not find the feature, the marker and the symbol where they must be (koe-voice with `dev`,
#      and the binary koe-voice-dev, built here): then they would be reading the wrong thing.
#
#   scripts/check-voice-release.sh
#
# With KOECODE_BUILD_DIR or CARGO_TARGET_DIR, the binaries are read there, as scripts/check.sh builds them.
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$desktop"

if [[ -z "${CARGO_TARGET_DIR:-}" && -n "${KOECODE_BUILD_DIR:-}" ]]; then
	CARGO_TARGET_DIR="$KOECODE_BUILD_DIR/cargo-target"
fi
target="${CARGO_TARGET_DIR:-$desktop/target}"
marker="$(sed -n 's/^pub const DEV_COMMANDS_MARKER: &str = "\(.*\)";$/\1/p' crates/koe-voice/src/dev/mod.rs)"
# The legacy mangling of the module koe_voice::dev (`_ZN9koe_voice3dev…`).
symbol="koe_voice3dev"
failures=0

fail() {
	echo "  FAILED  $*"
	failures=$((failures + 1))
}
holds() { LC_ALL=C grep -a -q -F "$1" "$2"; }

[[ -n "$marker" ]] || { echo "check-voice-release: no DEV_COMMANDS_MARKER in crates/koe-voice/src/dev/mod.rs" >&2; exit 1; }

# 1. The features of koe-voice in the app's graph.
features() { cargo tree --locked "$@" -e normal,build,features -i koe-voice --target all; }
app_features="$(features -p koecode-desktop)"
for feature in dev testing; do
	if grep -q "koe-voice feature \"$feature\"" <<<"$app_features"; then
		fail "the app enables koe-voice's feature $feature:"
		echo "$app_features"
	else
		echo "  ok      the app does not enable koe-voice's feature $feature"
	fi
done
grep -q 'koe-voice feature "dev"' <<<"$(features -p koe-voice --features dev)" ||
	fail "cargo tree does not show the feature dev even where it is on: the search reads the wrong thing"

# 2 and 3. The app's binaries.
binaries=()
for profile in debug release; do
	[[ -f "$target/$profile/koecode-desktop" ]] && binaries+=("$target/$profile/koecode-desktop")
done
if [[ ${#binaries[@]} -eq 0 ]]; then
	fail "no app binary in $target/{debug,release}/koecode-desktop: run scripts/check.sh --only tauri first"
fi
for binary in "${binaries[@]+"${binaries[@]}"}"; do
	if holds "$marker" "$binary" || holds "$symbol" "$binary"; then
		fail "$binary carries the development commands"
	else
		echo "  ok      $binary carries no development command"
	fi
done

# 4. The searches find them where they are.
cargo build --locked --quiet -p koe-voice --features dev --bin koe-voice-dev
dev_binary="$target/debug/koe-voice-dev"
if holds "$marker" "$dev_binary" && holds "$symbol" "$dev_binary"; then
	echo "  ok      the searches find the commands in koe-voice-dev"
else
	fail "the marker or the symbol is not in $dev_binary: the search reads the wrong thing"
fi

if [[ $failures -ne 0 ]]; then
	echo "check-voice-release: $failures failure(s)"
	exit 1
fi
echo "check-voice-release: the app carries no development command"
