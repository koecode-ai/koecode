// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// Claude Code's extension: the hooks only it has, which the shared
// translation (tuihooks.Translator) does not map. Interrupt is its end of
// an interrupted main turn (interrupt.go); Elicitation and
// ElicitationResult, an MCP server asking the user in its own dialog.

// claudeHooks translates them (tuihooks.Translation.OwnHooks).
func claudeHooks(ev tuihooks.HookEvent, mk tuihooks.MakeEvent) []provider.Event {
	switch ev.HookEventName {
	case "Interrupt":
		// The CLI's own end of an interrupted main turn, which has no
		// Stop; only one that ends the running turn gets here
		// (interruptEnds).
		return []provider.Event{mk(provider.EvTurnInterrupted)}
	case "Elicitation", "ElicitationResult":
		// An MCP server asks the user in the CLI's own dialog; the hook is
		// only observed (the hook's answer gives no decision).
		e := mk(provider.EvElicitation)
		e.Held = ev.HookEventName == "Elicitation"
		e.Signal = provider.SignalHook
		e.Source = ev.MCPServerName
		return []provider.Event{e}
	}
	return nil
}

// onClaudeHook is what the session does on one of them before its events
// (claudeHooks), and reports false for an Interrupt that is only logged.
// An open elicitation is what a blocked report is about (blockedBy). An
// Interrupt that ends the main thread's turn ends it as a Stop does, and
// closes the requests the CLI showed: denied when the user refused it.
func (s *session) onClaudeHook(ev tuihooks.HookEvent) bool {
	switch ev.HookEventName {
	case "Elicitation":
		// The CLI waits for this hook's answer before it asks.
		s.kb.AwaitTyped()
		s.elicitation.Store(true)
	case "ElicitationResult":
		s.elicitation.Store(false)
	case "Interrupt":
		if !s.interruptEnds(ev) {
			// Not the main thread's running turn: only logged.
			s.Queue.Push(provider.Event{Time: time.Now(), AgentSessionID: ev.SessionID, HookName: ev.HookEventName, Raw: ev.Raw})
			return false
		}
		s.interrupted(ev)
	}
	return true
}
