// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"

	"koecode.ai/engine/internal/provider/tuihooks"
)

// HookLog is what Claude Code's own hooks say in the engine's log
// (tuihooks.HookLogger): its Interrupt ends a turn, and its prompts are
// told apart by its tags.
var HookLog = tuihooks.HookLog{Info: []string{"Interrupt"}, PromptKind: promptKind}

// promptKind tells who wrote a prompt without logging it: the engine
// ([KoeCode] notices and delegations), another session, or "" for the
// user.
func promptKind(p string) string {
	t := strings.TrimSpace(p)
	switch {
	case strings.HasPrefix(t, "[KoeCode"):
		return "koecode"
	case strings.Contains(t, peerTagOpen), strings.Contains(t, subagentTagOpen), strings.Contains(t, "<channel"):
		return "peer"
	}
	return ""
}
