// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// historySlot is the session's slot of the agent process that reads the
// history of a running session, so its own conversation is not touched.
const historySlot = "acp-history"

// History implements provider.Session: the conversation as the agent
// replays it with session/load, read by a process of its own (the
// session's when it was opened only to read it), without a turn. The
// prompts are named as the live chat names them and lose the engine's
// enveloped context; the replies, thoughts and plans keep their ids
// (numbering) and the tool calls theirs (toolCallId), each shown as live
// (historyReader.tool). An agent
// without loadSession has no history: the engine's chat record is it. A
// conversation the agent does not know (conversationUnknown) has an empty
// history; every other failure is returned.
func (s *session) History(ctx context.Context) ([]koewire.ChatItem, error) {
	id := s.AgentSessionID()
	if id == "" {
		id = s.Cfg.AgentSessionID
	}
	srv := s.agentServer()
	if id == "" || srv == nil {
		return nil, nil
	}
	s.HistoryMu.Lock()
	defer s.HistoryMu.Unlock()
	if s.Cfg.HistoryOnly {
		s.mu.Lock()
		load := s.caps.load
		s.mu.Unlock()
		if !load {
			return nil, nil
		}
		return s.load(ctx, srv.Conn, nil, id)
	}
	cfg := s.Cfg
	hsrv, err := s.p.start(ctx, cfg, s.agent, historySlot)
	if err != nil {
		return nil, err
	}
	defer func() { _ = cfg.Spawner.Close(historySlot) }()
	r := newHistoryReader(id, s.Cfg.Cwd, agentkit.NewHistory(s.Cfg.SessionID, s.Prompts.Get))
	c := hsrv.Connect(jsonrpc.Options{Handler: r, Logger: s.log, Name: "acp history", Version: "2.0"})
	caps, err := initialize(ctx, c, s.agent, s.p)
	if err != nil {
		return nil, err
	}
	if !caps.load {
		return nil, nil
	}
	return s.load(ctx, c, r, id)
}

// load is session/load of conversation id on c, its replay read by r
// (nil: the session's own reader).
func (s *session) load(ctx context.Context, c *jsonrpc.Conn, r *historyReader, id string) ([]koewire.ChatItem, error) {
	if r == nil {
		r = newHistoryReader(id, s.Cfg.Cwd, agentkit.NewHistory(s.Cfg.SessionID, s.Prompts.Get))
		s.mu.Lock()
		s.reader = r
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.reader = nil
			s.mu.Unlock()
		}()
	}
	// Decode the announcement as well as the replay. An answer
	// that is not a LoadSessionResponse is an error, not a history.
	var res struct {
		protocol.LoadSessionResponse
		modelAnnouncement
	}
	err := c.Call(ctx, protocol.MethodSessionLoad, protocol.LoadSessionRequest{
		SessionID: protocol.SessionId(id), Cwd: s.Cfg.Cwd, McpServers: s.mcpServers(), Meta: s.permissionMeta(),
	}, &res)
	if err == nil {
		s.reportModels(res.ConfigOptions, res.Models)
	}
	// The answer comes after the replay (jsonrpc.Conn hands it in order),
	// so r has every replayed update.
	if conversationUnknown(err) {
		s.log.Info("acp: the agent does not know the conversation: empty history", "session", id)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return r.items(), nil
}

// conversationUnknown tells whether err is the agent's answer to
// session/load or session/resume for a conversation it does not know:
// ACP's «Resource not found» (codeResourceNotFound, -32002: "a given
// resource, such as a session or file, was not found", ErrorCode in the
// ACP schema, protocol/schema/schema.json). It is the only failure read as
// an empty history, or as a saved conversation to start again
// (openConversation).
func conversationUnknown(err error) bool {
	var rpcErr *jsonrpc.Error
	return errors.As(err, &rpcErr) && rpcErr.Code == codeResourceNotFound
}

// historyReader builds a history from the replay of session/load, walked
// by its replayWalk. An agent may send updates after its answer to
// session/load (Qwen Code sends its commands and hook updates), on the
// connection's goroutine while items reads the history: mu orders them,
// and an update after items is not part of the replay.
type historyReader struct {
	session string
	// cwd is the session's folder, which the tool calls' paths are shown
	// against (toolFields).
	cwd string
	h   *agentkit.History
	// walk is under mu: Notification and items both use it.
	walk *replayWalk
	// replies, tools, thoughts and plans are the items by their id (their
	// index in h).
	replies  map[string]int
	tools    map[string]int
	thoughts map[string]int
	plans    map[string]int
	// calls are what the replay told of each tool call besides its item.
	calls map[string]*replayedCall

	mu sync.Mutex
	// done is set by items: the replay is over.
	done bool
}

// replayedCall is what the history keeps of a replayed tool call besides
// its item, as the live mapper keeps it (tool): its kind and its content's
// text as its updates left them, and whether it finished.
type replayedCall struct {
	kind     koewire.ChatToolKind
	text     string
	finished bool
}

var (
	_ jsonrpc.Handler = (*historyReader)(nil)
	_ replaySink      = (*historyReader)(nil)
)

func newHistoryReader(session, cwd string, h *agentkit.History) *historyReader {
	r := &historyReader{session: session, cwd: cwd, h: h, replies: map[string]int{}, tools: map[string]int{},
		thoughts: map[string]int{}, plans: map[string]int{}, calls: map[string]*replayedCall{}}
	r.walk = newReplayWalk(session, r)
	return r
}

// Notification implements jsonrpc.Handler: the replayed updates.
func (r *historyReader) Notification(_ context.Context, method string, params json.RawMessage) {
	if method != protocol.MethodSessionUpdate {
		return
	}
	var n protocol.SessionNotification
	if json.Unmarshal(params, &n) != nil || string(n.SessionID) != r.session {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return
	}
	r.walk.update(n.Update)
}

// Request implements jsonrpc.Handler: a reader serves nothing.
func (r *historyReader) Request(_ context.Context, req *jsonrpc.Request) {
	if req.Method == protocol.MethodSessionRequestPermission {
		answerCancelled(req)
		return
	}
	_ = req.Fail(jsonrpc.CodeMethodNotFound, "Method not found: "+req.Method)
}

// prompt implements replaySink: a user item, without the engine's context.
func (r *historyReader) prompt(key, text string) { r.h.User(key, key, 0, text) }

// reply implements replaySink: the chunk goes to its reply's assistant
// item, added at its first chunk.
func (r *historyReader) reply(id, text string) {
	i, ok := r.replies[id]
	if !ok {
		i = r.h.Len()
		r.replies[id] = i
		r.h.Add(id, 0, koewire.ChatItemKindAssistant).Assistant = &koewire.ChatAssistant{}
	}
	r.h.At(i).Assistant.Text += text
}

// tool implements replaySink: an update of a tool call goes to the call's
// item, named by its toolCallId and added at its first update, and is read
// as live (toolFields): its title, kind, locations and diff (a field the
// update leaves out keeps what the item has), its state, and, for a
// command finished, its output when the replay gives its content's text (a
// replay has no engine terminal). The paths are bounded as the live chat's
// (provider.ThreadLocations). The replay tells no times, so the call has
// no duration. An update of a call already finished is late, as live.
func (r *historyReader) tool(u protocol.ToolCallUpdate) {
	id := string(u.ToolCallID)
	if id == "" {
		return
	}
	c := r.calls[id]
	if c == nil {
		c = &replayedCall{}
		r.calls[id] = c
		r.tools[id] = r.h.Len()
		r.h.Add(id, 0, koewire.ChatItemKindTool).Tool = &koewire.ChatTool{ToolUseID: id, Name: id, State: koewire.ChatToolStateRunning}
	}
	if c.finished {
		return
	}
	t := r.h.At(r.tools[id]).Tool
	if u.Title != nil && *u.Title != "" {
		t.Name = *u.Title
	}
	if t.Input == nil && len(u.RawInput) > 0 {
		t.Input = provider.JSONObject(u.RawInput)
	}
	v := toolFields(r.cwd, u)
	if v.kind != "" {
		c.kind = v.kind
		t.Kind = new(v.kind)
	}
	if v.locations != nil {
		t.Locations = provider.ThreadLocations(v.locations, func(p string) string { return p })
	}
	if v.diff != nil {
		t.Diff = v.diff
	}
	if v.content {
		c.text = v.text
	}
	if !toolFinished(u) {
		return
	}
	c.finished = true
	t.State = koewire.ChatToolStateFailed
	if *u.Status == protocol.ToolCallStatusCompleted {
		t.State = koewire.ChatToolStateSucceeded
	}
	if c.kind == koewire.ChatToolKindExecute && c.text != "" {
		out := provider.OutputTail(c.text)
		t.Output = &out
	}
}

// thought implements replaySink: the part goes to its stretch's item,
// added at its first part (its text may be empty: the agent hid it),
// within provider.MaxThoughtBytes. The replay tells no times, so the
// stretch has no duration.
func (r *historyReader) thought(id, text string) {
	i, ok := r.thoughts[id]
	if !ok {
		i = r.h.Len()
		r.thoughts[id] = i
		r.h.Add(id, 0, koewire.ChatItemKindThought).Thought = &koewire.ChatThought{}
	}
	th := r.h.At(i).Thought
	th.Text = provider.CutUTF8(th.Text+text, provider.MaxThoughtBytes)
}

// plan implements replaySink: the prompt's plan item, added at its first
// plan, its entries replaced whole by each one (provider.ThreadPlan), as
// live.
func (r *historyReader) plan(id string, entries []koewire.ChatPlanEntry) {
	i, ok := r.plans[id]
	if !ok {
		i = r.h.Len()
		r.plans[id] = i
		r.h.Add(id, 0, koewire.ChatItemKindPlan)
	}
	r.h.At(i).Plan = &koewire.ChatPlan{Entries: provider.ThreadPlan(entries)}
}

// items ends the replay: the history it built. Later updates are dropped.
func (r *historyReader) items() []koewire.ChatItem {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.done = true
	r.walk.end()
	return r.h.Items()
}
