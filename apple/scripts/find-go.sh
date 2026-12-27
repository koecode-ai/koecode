#!/bin/bash
# Sourced by the Xcode build phases that run Go (build-engine.sh, build-guide.sh): finds the go binary.
#
#   source "$PROJECT_DIR/scripts/find-go.sh"
#   go_bin="$(find_go)" || fail "…"
#
# Xcode runs phases with a minimal PATH, so Go is looked for in its usual places too. $KOE_GO, when set, is the
# go binary to use. find_go prints the binary's path and fails when there is none; the caller words the error.

# The places find_go looks at, for the callers' error messages.
FIND_GO_PLACES="PATH, /opt/homebrew/bin, /usr/local/go/bin, /usr/local/bin, /opt/local/bin, ~/go/bin, ~/.local/go/bin"

find_go() {
	local candidate
	if [[ -n "${KOE_GO:-}" ]]; then
		[[ -x "$KOE_GO" ]] || return 1
		printf '%s\n' "$KOE_GO"
		return 0
	fi
	for candidate in "$(command -v go 2>/dev/null || true)" \
		/opt/homebrew/bin/go /usr/local/go/bin/go /usr/local/bin/go \
		/opt/local/bin/go "$HOME/go/bin/go" "$HOME/.local/go/bin/go"; do
		if [[ -n "$candidate" && -x "$candidate" ]]; then
			printf '%s\n' "$candidate"
			return 0
		fi
	done
	return 1
}
