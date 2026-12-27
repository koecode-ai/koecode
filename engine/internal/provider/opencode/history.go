// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"net/http"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
)

// History implements provider.Session: GET /api/session/:id/message as
// chat items, with the ids the live chat gives them. A session the server
// does not know (sessionUnknown) has an empty history; every other failure
// is returned.
func (s *session) History(ctx context.Context) ([]koewire.ChatItem, error) {
	if s.AgentSessionID() == "" {
		// Opened only to read a conversation the server does not have.
		return nil, nil
	}
	items, err := readHistory(ctx, s.srv.client, s.AgentSessionID(), s.Cfg.SessionID, s.Prompts.Get)
	if sessionUnknown(err) {
		return nil, nil
	}
	return items, err
}

// sessionUnknown tells whether err is the server's answer to GET
// /api/session/:id/message, or GET /api/session/:id (getSession, when a
// session reopens its saved one: connect), for a session it does not
// know: HTTP 404 (SessionNotFoundError), as OpenCode 2.5.1 answers it. It
// is the only failure read as an empty history, or as a saved session to
// start again.
func sessionUnknown(err error) bool { return isStatus(err, http.StatusNotFound) }

// readHistory reads the chat items of OpenCode session agentID as its
// messages arrive, keeping the last provider.HistoryItemLimit.
func readHistory(ctx context.Context, c *client, agentID, sessionID string, promptID func(string) (string, bool)) ([]koewire.ChatItem, error) {
	h := agentkit.NewHistory(sessionID, promptID)
	err := c.messages(ctx, agentID, func(m apiMessage) {
		appendHistory(h, m)
		h.Bound()
	})
	if err != nil {
		return nil, err
	}
	return h.Items(), nil
}

// appendHistory adds one OpenCode message's chat items to h, the way the
// live chat makes them from the events (mapper):
//   - a user message is a user item named by the client's message id when
//     the engine sent it, else by OpenCode's message id;
//   - each text of an assistant message is an assistant item named by the
//     message and its ordinal (replyKey);
//   - each tool call is a tool item named by its message and call
//     (toolKey), running, succeeded or failed.
//
// The other messages (synthetic ones, compactions, skills, agent and model
// changes, idles) are left out, as live. Subagents' messages live in their
// own sessions and are not part of it.
func appendHistory(h *agentkit.History, m apiMessage) {
	if m.ID == "" {
		return
	}
	ts := m.Time.Created
	switch m.Type {
	case messageUser:
		h.User(m.ID, m.ID, ts, m.Text)
	case messageAssistant:
		// A content's ordinal is its place among the message's contents
		// (texts, reasonings, tools: the parts OpenCode stores by message
		// and ordinal), the one its live events carry.
		for ordinal, c := range m.Content {
			switch c.Type {
			case contentKindText:
				id := replyKey(m.ID, ordinal)
				if strings.TrimSpace(c.Text) != "" {
					h.Add(id, ts, koewire.ChatItemKindAssistant).Assistant = &koewire.ChatAssistant{Text: c.Text}
				}
			case contentTool:
				state := koewire.ChatToolStateRunning
				switch c.State.Status {
				case toolCompleted:
					state = koewire.ChatToolStateSucceeded
				case toolError:
					state = koewire.ChatToolStateFailed
				}
				id := toolKey(m.ID, c.ID)
				h.Add(id, ts, koewire.ChatItemKindTool).Tool = &koewire.ChatTool{ToolUseID: id, Name: c.Name,
					Input: provider.JSONObject(c.State.Input), State: state}
			}
		}
	}
}
