// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"time"
)

// infoHooks are the shared hooks that open and close turns, or change one
// without a prompt (a compaction, a restart in place, a subagent, a
// permission), logged at Info so a session left «processing» can be traced
// from engine.log; the rest (PostToolUse, Notification…) go at Debug.
var infoHooks = map[string]bool{
	"Stop": true, "StopFailure": true, "UserPromptSubmit": true, "PreToolUse": true,
	"PreCompact": true, "PostCompact": true, "SessionStart": true, "SessionEnd": true,
	"SubagentStart": true, "SubagentStop": true, "PermissionRequest": true,
}

// HookLog is what an agent's own hooks say in the engine's log beyond the
// shared ones.
type HookLog struct {
	// Info are the agent's own hooks that end or change a turn, logged at
	// Info as the shared ones that do.
	Info []string
	// PromptKind tells who wrote a prompt, without logging it: "" when it
	// is none of the agent's own kinds (the user wrote it).
	PromptKind func(prompt string) string
}

// HookLogger is a session.Config.OnHook for the engine's log: one line per
// hook, with the session, its agent and the fields that tell a turn apart,
// read from the common body (HookEvent), with what the session's agent's
// own hooks say (its HookLog in agents, by the agent's catalogue id; an
// agent without one has the shared hooks only). Agents share one hook
// server, so each hook is read as the agent of its session's route.
func HookLogger(log *slog.Logger, agents map[string]HookLog) func(sessionID, agent, name string, raw json.RawMessage, t time.Time) {
	return func(sessionID, agent, name string, raw json.RawMessage, _ time.Time) {
		own := agents[agent]
		level := slog.LevelDebug
		if infoHooks[name] || slices.Contains(own.Info, name) {
			level = slog.LevelInfo
		}
		ctx := context.Background()
		if !log.Enabled(ctx, level) {
			return
		}
		// Only the fields that tell a turn apart are logged: never the
		// prompt or the tool's input (they are the user's), only the
		// prompt's size and what wrote it.
		var f HookEvent
		_ = json.Unmarshal(raw, &f)
		attrs := []any{"session", sessionID, "hook", name}
		add := func(k, v string) {
			if v != "" {
				attrs = append(attrs, k, v)
			}
		}
		add("agent_id", f.AgentID)
		add("tool", f.ToolName)
		add("tool_use_id", f.ToolUseID)
		add("tool_call_id", f.ToolCallID)
		add("agent_type", f.AgentType)
		add("source", f.Source)
		add("trigger", f.Trigger)
		add("reason", f.Reason)
		add("via", f.Via)
		if f.StopHookActive {
			attrs = append(attrs, "stop_hook_active", true)
		}
		if name == "UserPromptSubmit" {
			kind := "user"
			if own.PromptKind != nil {
				if k := own.PromptKind(f.Prompt); k != "" {
					kind = k
				}
			}
			attrs = append(attrs, "prompt_bytes", len(f.Prompt), "prompt_kind", kind)
		}
		if agent != "" {
			attrs = append(attrs, "agent", agent)
		}
		log.Log(ctx, level, "hook", attrs...)
	}
}
