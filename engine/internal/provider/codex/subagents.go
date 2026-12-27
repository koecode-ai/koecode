// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"slices"
	"strings"

	"koecode.ai/engine/internal/provider/codex/protocol"
)

// The subagents of the session: their threads, the collab tool
// that starts them and the activity items that tell their progress.

// owner tells whether thread is the session's or a subagent's of it, and
// the subagent's id (its thread) when it is a child.
func (m *mapper) owner(thread string) (sub string, ok bool) {
	if thread == "" {
		return "", false
	}
	return m.turn.Subagents.Owner(thread, m.thread)
}

// childStarted follows a subagent's thread: EvSubagentStarted the first
// time it is named. source is its type, as far as Codex tells it.
func (m *mapper) childStarted(thread, source string) []mapped {
	if thread == "" || thread == m.thread {
		return nil
	}
	return wrap(m.turn.Subagents.Start(thread, source))
}

// childStopped is EvSubagentStopped of a subagent seen running.
func (m *mapper) childStopped(thread string) []mapped {
	if !m.turn.Subagents.Running(thread) {
		return nil
	}
	return wrap(append(m.turn.FailTools(thread), m.turn.Subagents.Stop(thread)...))
}

// subagentDone tells whether a collab agent's status is final.
func subagentDone(s protocol.CollabAgentStatus) bool {
	switch s {
	case protocol.CollabAgentStatusCompleted, protocol.CollabAgentStatusErrored, protocol.CollabAgentStatusInterrupted,
		protocol.CollabAgentStatusShutdown, protocol.CollabAgentStatusNotFound:
		return true
	}
	return false
}

// collab is the subagents a collabAgentToolCall item starts (spawnAgent:
// its receivers) and those whose state it reports as over.
func (m *mapper) collab(c protocol.CollabAgentToolCallThreadItem) []mapped {
	var out []mapped
	if c.Tool == protocol.CollabAgentToolSpawnAgent {
		for _, id := range c.ReceiverThreadIDs {
			out = append(out, m.childStarted(id, "")...)
		}
	}
	ids := make([]string, 0, len(c.AgentsStates))
	for id := range c.AgentsStates {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if subagentDone(c.AgentsStates[id].Status) {
			out = append(out, m.childStopped(id)...)
		}
	}
	return out
}

// subAgentActivity is what Codex 0.167.2 sends for spawn_agent (measured):
// kind started names the child thread, completed or interrupted ends it.
func (m *mapper) subAgentActivity(a protocol.SubAgentActivityThreadItem) []mapped {
	switch a.Kind {
	case protocol.SubAgentActivityKindStarted:
		return m.childStarted(a.AgentThreadID, subagentType(a.AgentPath))
	case protocol.SubAgentActivityKindCompleted, protocol.SubAgentActivityKindInterrupted:
		// Its start, when it was missed, then its end.
		out := m.childStarted(a.AgentThreadID, subagentType(a.AgentPath))
		return append(out, m.childStopped(a.AgentThreadID)...)
	}
	return nil
}

// subagentType is a subagent's type from its agent path (the last part of
// "/root/<task name>"), "" when there is none.
func subagentType(path string) string {
	path = strings.TrimRight(path, "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		path = path[i+1:]
	}
	return path
}
