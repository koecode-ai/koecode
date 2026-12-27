// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"math"
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Koe's view of the other sessions: get_sessions_overview and
// get_session_history.

// Chats is what the two tools read of the sessions' chats (session.Manager).
type Chats interface {
	// ChatHistory is a page of a session's chat: the agent's own record
	// (the transcript) and then what the engine holds in memory.
	ChatHistory(ctx context.Context, id, before, after string, limit int) (session.ChatPage, error)
	// RecentChat is the chat the engine holds in memory for a session.
	RecentChat(id string) []koewire.ChatItem
	// LastActivities are the sessions' last activity by id.
	LastActivities() map[string]time.Time
}

// How far the texts are cut, in characters.
const (
	overviewMessageChars = 300  // a pending permission's message
	overviewReplyChars   = 400  // the beginning of the last reply
	historyTextChars     = 1500 // each turn of a history
)

// The bounds of get_session_history's turns.
const (
	historyDefaultTurns = 10
	historyMaxTurns     = 40
)

// historyNotFound is the error for a session that is not there.
const historyNotFound = "session not found (use UUID or exact name from get_sessions_overview)"

func (t *Tools) addKoeSessionTools() {
	t.funcs["get_sessions_overview"] = jsonTool("get_sessions_overview", nil, unless("sessions are not available", t.sessionsReady),
		func(Call, Args) (map[string]any, error) { return t.sessionsOverview(), nil })
	t.funcs["get_session_history"] = jsonTool("get_session_history", []string{"session"},
		unless("sessions are not available", func() bool { return t.sessionsReady() && t.deps.Chats != nil }), t.sessionHistory)
}

// MARK: - get_sessions_overview

// sessionsOverview is get_sessions_overview's answer: every session but Koe,
// with its state and, while it runs, what it waits on, does and last said.
func (t *Tools) sessionsOverview() map[string]any {
	projects := t.projectsByID()
	var activity map[string]time.Time
	if t.deps.Chats != nil {
		activity = t.deps.Chats.LastActivities()
	}
	out := []map[string]any{}
	for _, s := range t.deps.Sessions.Sessions() {
		if session.IsKoe(s) {
			continue
		}
		running := isRunning(s)
		d := map[string]any{
			"id":   s.ID,
			"name": s.Name,
			"path": s.FullPath,
		}
		addState(d, s)
		addFootprint(d, s)
		if s.ProjectID != nil {
			if p, ok := projects.Project(*s.ProjectID); ok {
				d["project"] = p.Name
				if isMainOf(p, s.ID) {
					d["is_main"] = true
				}
			}
		}
		if last, ok := activity[strings.ToLower(s.ID)]; ok {
			d["last_activity"] = isoTime(last.UnixMilli())
		}
		if running {
			t.addLiveState(d, s)
		}
		out = append(out, d)
	}
	return map[string]any{"sessions": out}
}

// addLiveState adds what a running session waits on, does and last said.
func (t *Tools) addLiveState(d map[string]any, s koewire.Session) {
	// What it waits for is the classifier's (waiting_for, with a block's
	// reason, from addState); the question and the permission's tool and
	// message are its detail.
	switch w, _ := session.WaitOf(s); w {
	case session.WaitQuestion:
		d["waiting_for_answer"] = true
		// The question Koe's tools name, who has it, and what it asks.
		if pp := s.PendingPermission; pp != nil {
			d["question_id"] = pp.RequestID
			if pp.Route != nil {
				d["route"] = string(*pp.Route)
			}
			if pp.Question != nil {
				d["questions"] = sessionData(s.Name, autonomy.QuestionData(*pp.Question))
			}
		}
	case session.WaitPermission:
		pending := map[string]any{}
		if pp := s.PendingPermission; pp != nil {
			if pp.Tool != "" {
				pending["tool"] = pp.Tool
			}
			if pp.Message.Text != "" {
				pending["message"] = sessionData(s.Name, ids.Clip(pp.Message.Text, overviewMessageChars))
			}
		}
		d["pending_permission"] = pending
	}
	if s.CurrentTool != nil && session.StateName(s) == string(koewire.SessionStateWorking) {
		d["current_tool"] = *s.CurrentTool
	}
	if n := len(s.ActiveSubagentIDs); n > 0 {
		d["active_subagents"] = n
	}
	// The session's «Needs you»: the agent finished and the user has not
	// replied.
	if s.AwaitingReplySince != nil {
		d["finished_unseen"] = true
	}
	if t.deps.Chats == nil {
		return
	}
	var subagents []map[string]any
	lastReply, hasReply := "", false
	for _, it := range t.deps.Chats.RecentChat(s.ID) {
		switch {
		case it.Subagent != nil && it.Subagent.Running:
			e := map[string]any{"type": it.Subagent.SubagentType, "tool_count": it.Subagent.ToolCount}
			if it.Subagent.Description != nil {
				e["description"] = sessionData(s.Name, *it.Subagent.Description)
			}
			if it.Subagent.CurrentTool != nil {
				e["current_tool"] = *it.Subagent.CurrentTool
			}
			subagents = append(subagents, e)
		case it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil:
			lastReply, hasReply = it.Assistant.Text, true
		}
	}
	if len(subagents) > 0 {
		d["subagents"] = subagents
	}
	if hasReply {
		d["last_reply"] = sessionData(s.Name, ids.Clip(lastReply, overviewReplyChars))
	}
}

// sessionData is text of the session named name inside the data mark: the
// session's agent wrote it, or the session holds it as its conversation.
func sessionData(name, text string) string {
	return provenance.SessionData(name, text)
}

// MARK: - get_session_history

// sessionHistory is get_session_history's answer: the last turns of the
// session's conversation — prompts, replies and the messages exchanged with
// other sessions — each truncated. The chat holds both sources: the
// transcript's tail for a stopped session, and for a running one the
// transcript followed by what arrived live.
func (t *Tools) sessionHistory(c Call, args Args) (map[string]any, error) {
	s, ok := t.findSessionStrict(args.str("session"))
	if !ok {
		return nil, toolFailure(historyNotFound)
	}
	limit := historyTurns(args["turns"])
	page, err := t.deps.Chats.ChatHistory(c.Ctx, s.ID, "", "", math.MaxInt32)
	if err != nil {
		return nil, err
	}
	var turns []map[string]string
	for _, it := range page.Items {
		if turn, ok := historyTurn(s.Name, it); ok {
			turns = append(turns, turn)
		}
	}
	turns = turns[max(0, len(turns)-limit):]
	if turns == nil {
		turns = []map[string]string{}
	}
	return map[string]any{"session": s.Name, "turns": turns}, nil
}

// historyTurns is `turns` within its bounds, the default when absent; a value
// that is not a whole number is absent, as the shim's intValue reads it.
func historyTurns(v any) int {
	n := historyDefaultTurns
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) < 1e9 {
		n = int(f)
	}
	return min(max(n, 1), historyMaxTurns)
}

// historyTurn is a chat item of the session named name as a turn of the
// history: the user's prompts, the agent's replies and the messages with
// other sessions; nothing else. Each text goes inside the data mark: it is
// that session's conversation, not words for Koe to follow.
func historyTurn(name string, it koewire.ChatItem) (map[string]string, bool) {
	text := func(s string) string { return sessionData(name, ids.Clip(s, historyTextChars)) }
	switch {
	case it.Kind == koewire.ChatItemKindUser && it.User != nil:
		return map[string]string{"role": "user", "text": text(it.User.Text)}, true
	case it.Kind == koewire.ChatItemKindAssistant && it.Assistant != nil:
		return map[string]string{"role": "assistant", "text": text(it.Assistant.Text)}, true
	case it.Kind == koewire.ChatItemKindPeer && it.Peer != nil:
		role := "message_from_session"
		if it.Peer.Outgoing {
			role = "message_to_session"
		}
		// The other session's name; for a message the user did not write,
		// who sent it (koe, app, background_task).
		peer := ""
		switch {
		case it.Peer.SessionName != nil:
			peer = *it.Peer.SessionName
		case it.Peer.PeerKind != koewire.ChatPeerKindSession:
			peer = string(it.Peer.PeerKind)
		}
		return map[string]string{"role": role, "session": peer, "text": text(it.Peer.Text)}, true
	}
	return nil, false
}

// MARK: - Native addresses
