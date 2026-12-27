// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// historyPage is how many thread items one thread/items/list asks for.
const historyPage int64 = 200

// historyEntryMax bounds the thread items a history reads: past it the
// older ones are left out even when few of them are chat items.
const historyEntryMax = 20 * provider.HistoryItemLimit

// History implements provider.Session: the thread's items, read
// from the server newest first (thread/items/list, the paginated list
// 0.167.2 points to: thread/read with includeTurns is deprecated), as the
// chat items the live chat makes, with the same ids. A session opened only
// to read (HistoryOnly) reads its saved thread without resuming it; its
// server is closed with the session. A thread the server does not know
// has an empty history (threadUnknown), and a session without a thread
// (never started) starts nothing; every other failure is returned. Reads
// of a session go one at a time.
func (s *session) History(ctx context.Context) ([]koewire.ChatItem, error) {
	thread := s.AgentSessionID()
	if s.Cfg.HistoryOnly {
		thread = s.Cfg.AgentSessionID
	}
	if thread == "" || s.srv == nil {
		return nil, nil
	}
	s.HistoryMu.Lock()
	defer s.HistoryMu.Unlock()
	entries, err := s.threadItems(ctx, thread)
	if threadUnknown(err) {
		s.log.Info("codex: the server does not know the thread: empty history", "thread", thread)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return historyItems(entries, s.Cfg.SessionID, s.mapper.rel, s.Prompts.Get), nil
}

// Codex's answer to thread/items/list of a thread it does not know,
// recorded from the real server (0.167.2, and 0.171.0 answers the same):
// fakecodex/recordings/unknown_thread.jsonl. It is not the -32600 «no
// rollout found» thread/resume answers.
const (
	unknownThreadCode    = -32601
	unknownThreadMessage = "thread/items/list is not supported yet"
)

// threadUnknown tells whether err is the server's answer to
// thread/items/list for a thread it does not know (unknownThreadCode with
// unknownThreadMessage), the only failure read as an empty history.
func threadUnknown(err error) bool {
	var rpcErr *jsonrpc.Error
	return errors.As(err, &rpcErr) && rpcErr.Code == unknownThreadCode && rpcErr.Message == unknownThreadMessage
}

// threadItems are the thread's items, oldest first, from its newest back
// until the history has provider.HistoryItemLimit chat items or the thread
// has no more.
func (s *session) threadItems(ctx context.Context, thread string) ([]protocol.ThreadItemEntry, error) {
	var entries []protocol.ThreadItemEntry
	chat := 0
	limit, desc := historyPage, protocol.SortDirectionDesc
	params := protocol.ThreadItemsListParams{ThreadID: thread, Limit: &limit, SortDirection: &desc}
	for {
		var res protocol.ThreadItemsListResponse
		if err := s.srv.Conn.Call(ctx, protocol.MethodThreadItemsList, params, &res); err != nil {
			return nil, err
		}
		for _, e := range res.Data {
			entries = append(entries, e)
			if isChatItem(e.Item) {
				chat++
			}
		}
		if chat >= provider.HistoryItemLimit || len(entries) >= historyEntryMax || res.NextCursor == nil || *res.NextCursor == "" || len(res.Data) == 0 {
			break
		}
		params.Cursor = protocol.NewThreadItemsListCursor(*res.NextCursor)
	}
	slices.Reverse(entries)
	return entries, nil
}

// isChatItem tells whether a thread item may become a chat item.
func isChatItem(item protocol.ThreadItem) bool {
	if isToolItem(item.Type) {
		return true
	}
	switch item.Type {
	case protocol.ThreadItemTypeUserMessage, protocol.ThreadItemTypeAgentMessage, protocol.ThreadItemTypeReasoning,
		protocol.ThreadItemTypeCollabAgentToolCall, protocol.ThreadItemTypeSubAgentActivity:
		return true
	}
	return false
}

// historyItems are the chat items of a thread's items (oldest first), the
// way the live chat makes them from the events (mapper), the last
// provider.HistoryItemLimit:
//   - a user message is a user item named by the client's message id when
//     the engine sent it (promptID of its clientId), else by its item id;
//   - an agent message is an assistant item named by its item id;
//   - a tool item is a tool item named by its id (its tool_use_id),
//     running, succeeded or failed (one the user declined is failed), with
//     the kind, locations, output and duration the live chat gives it
//     (historyTool);
//   - a reasoning item is a thought item named by its id, with its summary
//     and the time between its start and its end (reasoningText,
//     thoughtDuration);
//   - a subagent the thread started is a subagent item named by its thread,
//     not running.
//
// Compactions and the developer messages the engine injects are left out,
// as live, and so are plans (turn/plan/updated is no thread item); a subagent's own items live in its thread
// and are not part of it.
func historyItems(entries []protocol.ThreadItemEntry, sessionID string, rel func(string) string, promptID func(string) (string, bool)) []koewire.ChatItem {
	h := agentkit.NewHistory(sessionID, promptID)
	subagents := map[string]int{}
	// ts is an item's time: when it started, else when it completed, else
	// the item's before it.
	ts := int64(0)
	subagent := func(thread, typ string) {
		if thread == "" {
			return
		}
		if i, seen := subagents[thread]; seen {
			if sub := h.At(i).Subagent; typ != "" && sub.SubagentType == "unknown" {
				sub.SubagentType = typ
			}
			return
		}
		if typ == "" {
			typ = "unknown"
		}
		subagents[thread] = h.Len()
		h.Add(thread, ts, koewire.ChatItemKindSubagent).Subagent = &koewire.ChatSubagent{AgentID: thread, SubagentType: typ}
	}
	for _, e := range entries {
		switch {
		case e.StartedAtMs != nil:
			ts = *e.StartedAtMs
		case e.CompletedAtMs != nil:
			ts = *e.CompletedAtMs
		}
		item := e.Item
		if isToolItem(item.Type) {
			id, name, input, ok := toolOf(item, rel)
			if !ok {
				continue
			}
			h.Add(id, ts, koewire.ChatItemKindTool).Tool = historyTool(e, id, name, input, rel)
			continue
		}
		switch item.Type {
		case protocol.ThreadItemTypeUserMessage:
			u, ok := item.AsUserMessageThreadItem()
			text := userText(u.Content)
			if !ok || (text == "" && u.ClientID == nil) {
				continue
			}
			promptID := ""
			if u.ClientID != nil {
				promptID = *u.ClientID
			}
			id := u.ID
			if promptID != "" {
				// A prompt the engine sent: named by the id it sent it with
				// (PromptItem) when the live chat's id is gone.
				id = promptID
			}
			h.User(id, promptID, ts, text)
		case protocol.ThreadItemTypeAgentMessage:
			a, ok := item.AsAgentMessageThreadItem()
			if !ok || a.Text == "" {
				continue
			}
			h.Add(a.ID, ts, koewire.ChatItemKindAssistant).Assistant = &koewire.ChatAssistant{Text: a.Text}
		case protocol.ThreadItemTypeReasoning:
			if r, ok := item.AsReasoningThreadItem(); ok {
				th := &koewire.ChatThought{Text: reasoningText(r)}
				if e.StartedAtMs != nil && e.CompletedAtMs != nil {
					if d := thoughtDuration(*e.StartedAtMs, *e.CompletedAtMs); d != nil {
						th.DurationMs = new(d.Milliseconds())
					}
				}
				h.Add(r.ID, ts, koewire.ChatItemKindThought).Thought = th
			}
		case protocol.ThreadItemTypeSubAgentActivity:
			if a, ok := item.AsSubAgentActivityThreadItem(); ok {
				subagent(a.AgentThreadID, subagentType(a.AgentPath))
			}
		case protocol.ThreadItemTypeCollabAgentToolCall:
			if c, ok := item.AsCollabAgentToolCallThreadItem(); ok && c.Tool == protocol.CollabAgentToolSpawnAgent {
				for _, id := range c.ReceiverThreadIDs {
					subagent(id, "")
				}
			}
		}
	}
	return h.Items()
}

// toolState is a tool item's state in the chat: running while Codex runs
// it, else succeeded or failed as its tool_finished says (a declined one
// is failed).
func toolState(item protocol.ThreadItem) koewire.ChatToolState {
	running := false
	switch item.Type {
	case protocol.ThreadItemTypeCommandExecution:
		c, _ := item.AsCommandExecutionThreadItem()
		running = c.Status == protocol.CommandExecutionStatusInProgress
	case protocol.ThreadItemTypeFileChange:
		f, _ := item.AsFileChangeThreadItem()
		running = f.Status == protocol.PatchApplyStatusInProgress
	case protocol.ThreadItemTypeMcpToolCall:
		c, _ := item.AsMcpToolCallThreadItem()
		running = c.Status == protocol.McpToolCallStatusInProgress
	case protocol.ThreadItemTypeDynamicToolCall:
		d, _ := item.AsDynamicToolCallThreadItem()
		running = d.Status == protocol.DynamicToolCallStatusInProgress
	}
	if running {
		return koewire.ChatToolStateRunning
	}
	if _, ok := toolResult(item); ok {
		return koewire.ChatToolStateSucceeded
	}
	return koewire.ChatToolStateFailed
}

// historyTool is the chat's tool of a tool item's entry (id, name and
// input as toolOf gives them), read as the live chat reads its events: its
// state, its kind (toolKind) and its locations (toolLocations), shown as
// the session shows them (provider.ThreadLocations, through rel). Once it
// is over, a command shows its output as the session shows it
// (provider.CommandOutput.Shown; one the user declined never ran, and has
// none), and the call its duration: Codex's (toolDuration), else the time
// between the entry's start and its end when Codex recorded both.
func historyTool(e protocol.ThreadItemEntry, id, name string, input json.RawMessage, rel func(string) string) *koewire.ChatTool {
	item := e.Item
	tool := &koewire.ChatTool{ToolUseID: id, Name: name, Input: provider.JSONObject(input), State: toolState(item), Kind: new(toolKind(item.Type))}
	if locs := toolLocations(item, rel); len(locs) > 0 {
		tool.Locations = provider.ThreadLocations(locs, rel)
	}
	if tool.State == koewire.ChatToolStateRunning {
		return tool
	}
	if c, ok := item.AsCommandExecutionThreadItem(); ok && c.Status != protocol.CommandExecutionStatusDeclined {
		tool.Output = commandOutput(item).Shown()
	}
	if d := toolDuration(item); d != nil {
		tool.DurationMs = new(d.Milliseconds())
	} else if e.StartedAtMs != nil && e.CompletedAtMs != nil && *e.CompletedAtMs >= *e.StartedAtMs {
		tool.DurationMs = new(*e.CompletedAtMs - *e.StartedAtMs)
	}
	return tool
}
