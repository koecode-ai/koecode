// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"log/slog"
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/codex/protocol"
)

// Tool names of the engine's events, one per kind of Codex item: each is its
// item's type. An MCP tool is named as Claude
// Code names one, mcp__<server>__<tool>; a dynamic tool by its namespace
// and name.
const (
	ToolCommand    = "commandExecution"
	ToolFileChange = "fileChange"
	ToolWebSearch  = "webSearch"
	mcpToolPrefix  = "mcp__"
)

// mapped is one translated event; ours marks a prompt the engine sent (its
// MessageID is already the client's).
type mapped struct {
	provider.Event
	ours bool
}

// wrap is evs as mapped events not of a prompt.
func wrap(evs []provider.Event) []mapped {
	out := make([]mapped, len(evs))
	for i, ev := range evs {
		out[i] = mapped{Event: ev}
	}
	return out
}

// recentMax is how many ids of each kind (turns, prompts, finished tools,
// compactions, threads' usage) a session remembers: a session open for
// days forgets the oldest, so its memory stays bounded.
const recentMax = 256

// mapper turns the server's notifications for the session's thread, and
// for its subagents' threads, into the engine's events. Notifications of
// other threads are ignored. It is safe for concurrent use: the
// connection's handler calls handle, the session's calls (SendPrompt,
// Cancel) the rest.
type mapper struct {
	mu      sync.Mutex
	cwd     string
	prompts *agentkit.PromptIDs

	thread string
	model  string
	// turn is the thread's turn in progress (agentkit.Turn): its id, the
	// answers by item, handed once whole (when their item completes, or
	// with what came when the turn ends), the tool items started and not
	// finished, and the subagents' threads, running until their end is
	// seen.
	turn *agentkit.Turn[struct{}]
	// turns are the turns seen started (the subagents' too).
	turns *agentkit.Recent[string, bool]
	// failed are the turns the provider stopped and told why (markStopped).
	failed *agentkit.Recent[string, bool]
	// usage is each thread's total tokens last reported.
	usage *agentkit.Recent[string, int64]
	// compactions are the contextCompaction items seen started; true once
	// completed. They outlive the turn: a late or repeated start or end of
	// one reports nothing.
	compactions *agentkit.Recent[string, bool]
	// reasoning are the reasoning items of the session's thread seen
	// (thought): when each started and whether its thought is over.
	reasoning *agentkit.Recent[string, reasoningSeen]
	// early are the engine's approvals of tool calls whose item has not
	// started yet: by item id, or by "tool:" and the tool's name (an MCP
	// tool's approval names no item).
	early map[string]provider.Approval

	// pending are the prompts sent with turn/start whose user message has
	// not come yet, oldest first; submitted the ids of the prompts already
	// reported.
	pending   []pendingPrompt
	submitted *agentkit.Recent[string, bool]
	// stop is the turn a Cancel asked to stop before it was known, named
	// by its prompt's user message (userMessage), until the handler takes
	// it (takeStop).
	stop string

	// approvals are the server's open approval requests, in the order
	// they came (keyed by requestKey), each reported when it came. They
	// outlive a reset and the turn's end: they end when the server
	// resolves them or closeApprovals.
	approvals agentkit.Queue[*approval]
	// always are the KoeCode tools the person allowed «always» in the
	// session (allowAlways); they outlive a reset and /clear.
	always map[string]bool

	// asked are the tool items an approval of reached the engine (a card,
	// or the engine's own answer): their "declined" end is an answer, not
	// a block of the reviewer (reached). They outlive a reset, as the
	// approvals do.
	asked *agentkit.Recent[string, bool]
	// calls are the finished tool calls of the thread, by item id, each
	// with the last event it ended with (EvToolFinished or
	// EvPermissionDenied): a reviewer's denial after the item's end
	// becomes or updates its denial (reviewCompleted).
	calls *agentkit.Recent[string, provider.Event]

	// limits are the account's rate limit windows, for a usage limit's
	// reset. They outlive a reset: they are the account's, not the
	// thread's.
	limits limitWindows

	// log hears what the mapper drops or cannot place; nil for nobody.
	log *slog.Logger
}

func newMapper(cwd string, prompts *agentkit.PromptIDs) *mapper {
	m := &mapper{cwd: cwd, prompts: prompts, asked: agentkit.NewRecent[string, bool](recentMax)}
	m.reset("", "")
	return m
}

// reset follows thread (a new or resumed one) from scratch.
func (m *mapper) reset(thread, model string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.thread = thread
	if model != "" {
		m.model = model
	}
	recent := agentkit.NewRecent[string, bool]
	m.turn, m.usage = agentkit.NewTurn[struct{}](recentMax), agentkit.NewRecent[string, int64](recentMax)
	m.compactions = recent(recentMax)
	m.reasoning = agentkit.NewRecent[string, reasoningSeen](recentMax)
	m.turns, m.failed = recent(recentMax), recent(recentMax)
	m.early = map[string]provider.Approval{}
	m.calls = agentkit.NewRecent[string, provider.Event](recentMax)
	m.pending, m.submitted, m.stop = nil, recent(recentMax), ""
}

// activeTurn is the thread and its turn in progress ("" when none).
func (m *mapper) activeTurn() (thread, turn string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.thread, m.turn.ID()
}

// inTurn tells whether a turn runs or a turn/start waits for its turn: a
// NewTurn prompt is not sent then.
func (m *mapper) inTurn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.turn.IsOpen() || len(m.pending) > 0
}

// cancel is the turn a Cancel stops: the one in progress; when there is
// none yet but turn/start was sent (asked), the prompts whose user
// message has not come are marked: each one's turn is stopped once its
// user message names it (userMessage, then the handler's takeStop), not
// whatever turn starts next (one typed in Codex's terminal may).
func (m *mapper) cancel() (thread, turn string, asked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.turn.ID() == "" && len(m.pending) > 0 {
		for i := range m.pending {
			m.pending[i].cancel = true
		}
		return m.thread, "", true
	}
	return m.thread, m.turn.ID(), false
}

// takeStop is the turn a Cancel asked to stop before it was known, once
// its prompt's user message named it; "" when none. The handler takes it
// after each notification and interrupts it.
func (m *mapper) takeStop() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	turn := m.stop
	m.stop = ""
	return turn
}

// handle translates one notification.
func (m *mapper) handle(method string, params json.RawMessage) []mapped {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch method {
	case protocol.MethodTurnStarted:
		var n protocol.TurnStartedNotification
		if json.Unmarshal(params, &n) != nil {
			return nil
		}
		sub, ok := m.owner(n.ThreadID)
		switch {
		case !ok:
			return nil
		case sub != "":
			// A subagent's turn: its usage counts, it is not the session's.
			if n.Turn.ID != "" {
				if m.turns.Has(n.Turn.ID) {
					return nil
				}
				m.turns.Set(n.Turn.ID, true)
				return wrap(m.turn.Subagents.Resume(sub, ""))
			}
			return nil
		}
		return m.turnBegan(n.Turn.ID)
	case protocol.MethodTurnCompleted:
		var n protocol.TurnCompletedNotification
		if json.Unmarshal(params, &n) != nil {
			return nil
		}
		sub, ok := m.owner(n.ThreadID)
		switch {
		case !ok:
			return nil
		case sub != "":
			// What it left open never completes.
			return m.childStopped(sub)
		}
		return m.turnEnded(n.Turn)
	case protocol.MethodItemAgentMessageDelta:
		var n protocol.AgentMessageDeltaNotification
		if json.Unmarshal(params, &n) != nil || n.ThreadID != m.thread || n.ThreadID == "" || n.Delta == "" {
			// A subagent's answer goes to its parent, not to the chat.
			return nil
		}
		m.turn.Replies.Append(n.ItemID, n.Delta)
		return nil
	case protocol.MethodItemStarted:
		var n protocol.ItemStartedNotification
		if json.Unmarshal(params, &n) != nil {
			return nil
		}
		sub, ok := m.owner(n.ThreadID)
		if !ok {
			return nil
		}
		return m.itemStarted(sub, n.TurnID, n.Item, n.StartedAtMs)
	case protocol.MethodItemCompleted:
		var n protocol.ItemCompletedNotification
		if json.Unmarshal(params, &n) != nil {
			return nil
		}
		sub, ok := m.owner(n.ThreadID)
		if !ok {
			return nil
		}
		return m.itemCompleted(sub, n.Item, n.CompletedAtMs)
	case protocol.MethodTurnPlanUpdated:
		var n protocol.TurnPlanUpdatedNotification
		if json.Unmarshal(params, &n) != nil {
			return nil
		}
		if sub, ok := m.owner(n.ThreadID); !ok || sub != "" {
			// A subagent plans for its parent, not for the chat.
			return nil
		}
		return []mapped{{Event: provider.Event{Kind: provider.EvPlan, ID: planID(n.TurnID), Plan: turnPlan(n.Plan)}}}
	case protocol.MethodItemAutoApprovalReviewCompleted:
		return m.reviewCompleted(params)
	case protocol.MethodAccountRateLimitsUpdated:
		return m.rateLimitsUpdated(params)
	case protocol.MethodThreadTokenUsageUpdated:
		var n protocol.ThreadTokenUsageUpdatedNotification
		if json.Unmarshal(params, &n) != nil {
			return nil
		}
		if _, ok := m.owner(n.ThreadID); !ok {
			return nil
		}
		return m.tokenUsage(n)
	case protocol.MethodServerRequestResolved:
		var n protocol.ServerRequestResolvedNotification
		if json.Unmarshal(params, &n) != nil || len(n.RequestID.RawMessage) == 0 {
			return nil
		}
		return m.resolved(requestKey(n.RequestID.RawMessage))
	case protocol.MethodError:
		var n protocol.ErrorNotification
		if json.Unmarshal(params, &n) != nil || n.ThreadID != m.thread || n.ThreadID == "" {
			// A subagent's error reaches its parent as the subagent's
			// result: the session's turn goes on.
			return nil
		}
		if n.WillRetry {
			// Codex retries on its own: after its usage limit, its
			// service's failure or no answer from it, known by its
			// codexErrorInfo (never its words), the session is blocked
			// while it waits; any other cause is a notice, and the turn
			// goes on.
			return []mapped{{Event: m.retryEvent(n.Error)}}
		}
		m.failed.Set(n.TurnID, true)
		return []mapped{{Event: m.failedEvent(n.Error, n.Error.Message)}}
	}
	return nil
}

// turnBegan is a turn of the thread starting: processing_started. Its
// prompt is its user message (userMessage): a turn started in Codex's
// terminal may start while the engine's turn/start waits, so the order
// of the turns tells nothing of whose prompt each one is.
func (m *mapper) turnBegan(id string) []mapped {
	if id != "" {
		m.turns.Set(id, true)
	}
	if !m.turn.Open(id) {
		return nil
	}
	return []mapped{{Event: provider.Event{Kind: provider.EvProcessingStarted}}}
}

// turnEnded is the thread's turn in progress over (completed, interrupted
// or failed): a failure's error when the error notification did not bring
// it, the answer cut short with what came, the tools left open as failed,
// then the end of the turn. An interrupted turn (a cancel, or the user's
// interrupt in another client) ends as interrupted (EvTurnInterrupted),
// while a turn failed after repeated retries ends as finished. A different
// turn's end leaves the session's turn open.
func (m *mapper) turnEnded(t protocol.Turn) []mapped {
	var out []mapped
	if t.ID == "" || t.ID != m.turn.ID() {
		return nil
	}
	if t.Status == protocol.TurnStatusFailed && !m.failed.Has(t.ID) {
		msg := "Codex: the turn failed"
		var e protocol.TurnError
		if t.Error != nil {
			e = *t.Error
			if e.Message != "" {
				msg = e.Message
			}
		}
		m.failed.Set(t.ID, true)
		out = append(out, mapped{Event: m.failedEvent(e, msg)})
	}
	end := provider.EvProcessingFinished
	if t.Status == protocol.TurnStatusInterrupted && !m.failed.Has(t.ID) {
		end = provider.EvTurnInterrupted
	}
	return append(out, wrap(m.turn.EndMain(nil, provider.Event{Kind: end}))...)
}

// endTurn ends the session's turn for the session, through the one end of
// a turn (agentkit.Turn.End): the answers not handed yet (cut short, whole
// as far as they came), the tools left open (as failed), the subagents
// still running, then the end of the turn, of kind end
// (EvProcessingFinished or EvTurnInterrupted).
// An approval still open (a subagent's, whose
// thread goes on) stays open: the server resolves it.
func (m *mapper) endTurn(end provider.EventKind) []mapped {
	evs := m.turn.End(nil, provider.Event{Kind: end})
	return wrap(evs)
}

// serverEnded ends the turn when the server is gone
// (agentkit.ServerWatch.End), through the one end of a turn: the answers
// not handed yet, with what came, then the approvals the engine did not
// answer, reported resolved (resolvedEvent: nobody can answer them any
// more), then failure, then the tools left open, the subagents still
// running and the turn's end.
func (m *mapper) serverEnded(failure provider.Event) []provider.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	var closing []provider.Event
	_, closed := m.dropApprovals(provider.PermissionClosed)
	for _, ev := range closed {
		closing = append(closing, ev.Event)
	}
	out := m.turn.ServerEnded(closing, failure, provider.Event{Kind: provider.EvProcessingFinished})
	return out
}

// approved records that the engine approved, on its own (how), the call
// of tool item id, or when id is "" the latest call of tool not approved
// yet: its tool events carry it. A call not started yet gets it when it
// starts.
func (m *mapper) approved(id, tool string, how provider.Approval) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id != "" {
		if tc := m.turn.Tool(id); tc != nil {
			tc.Approval = how
		} else if !m.turn.Finished(id) {
			m.early[id] = how
		}
		return
	}
	tools := m.turn.Tools()
	for i := len(tools) - 1; i >= 0; i-- {
		if tc := tools[i]; tc.Name == tool && tc.Approval == "" {
			tc.Approval = how
			return
		}
	}
	m.early["tool:"+tool] = how
}

// takeEarly is the engine's approval of tool item id (named name) given
// before it started, now taken.
func (m *mapper) takeEarly(id, name string) provider.Approval {
	for _, k := range []string{id, "tool:" + name} {
		if how, ok := m.early[k]; ok {
			delete(m.early, k)
			return how
		}
	}
	return ""
}

// markStopped records that the provider already reported the failure.
func (m *mapper) markStopped(turn string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failed.Set(turn, true)
}

// endThread is the end of the thread the session leaves (/clear): its
// turn, if one was in progress, is over for the session.
func (m *mapper) endThread() []mapped {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.turn.IsOpen() {
		return wrap(m.turn.CloseChildrenAndTools())
	}
	return m.endTurn(provider.EvProcessingFinished)
}

// tokenUsage is EvUsage of a thread's last model call, once per call, of
// the session's thread and of its subagents' (each with its own total):
// Codex counts cached and cache-written tokens inside inputTokens, the
// engine (as Claude Code) apart. The usage a resume replays (no turn of
// ours yet) is not reported.
func (m *mapper) tokenUsage(n protocol.ThreadTokenUsageUpdatedNotification) []mapped {
	total := n.TokenUsage.Total.TotalTokens
	if !m.turns.Has(n.TurnID) || total <= m.usage.Value(n.ThreadID) {
		if total > m.usage.Value(n.ThreadID) {
			m.usage.Set(n.ThreadID, total)
		}
		return nil
	}
	m.usage.Set(n.ThreadID, total)
	last := n.TokenUsage.Last
	var write int64
	var unknown provider.UsageCounts
	if last.CacheWriteInputTokens != nil {
		write = *last.CacheWriteInputTokens
	} else {
		unknown = provider.CountCacheWrite
	}
	input := last.InputTokens - last.CachedInputTokens - write
	if input < 0 {
		input = 0
	}
	u := &provider.TokenUsage{
		Input:         int(input),
		Output:        int(last.OutputTokens),
		CacheRead:     int(last.CachedInputTokens),
		CacheCreate5m: int(write),
		Model:         m.model,
		Unknown:       unknown,
	}
	// What the last call put in the context. Codex's window is not passed
	// on: its share says nothing of when Codex compacts, which it does not
	// tell.
	ctx := last.TotalTokens
	u.Context = &ctx
	return []mapped{{Event: provider.Event{Kind: provider.EvUsage, Usage: u, Model: u.Model}}}
}

// userText is the text of a user message's inputs.
func userText(content []protocol.UserInput) string {
	var b strings.Builder
	for _, in := range content {
		if t, ok := in.AsTextUserInput(); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String()
}

// itemStarted is an item of the session's thread (sub "") or of a
// subagent's starting, at Codex's time at (ms).
func (m *mapper) itemStarted(sub, turn string, item protocol.ThreadItem, at int64) []mapped {
	if isToolItem(item.Type) {
		id, name, input, ok := toolOf(item, m.rel)
		if !ok || m.turn.Tool(id) != nil || m.turn.Finished(id) {
			return nil
		}
		tc, _ := m.turn.StartTool(id, name, input, sub, m.takeEarly(id, name), struct{}{})
		return []mapped{{Event: m.toolEvent(provider.EvToolStarted, item, name, id, input, sub, tc.Approval)}}
	}
	switch item.Type {
	case protocol.ThreadItemTypeUserMessage:
		u, ok := item.AsUserMessageThreadItem()
		if !ok || sub != "" {
			// A subagent's task is its parent's message, not the user's.
			return nil
		}
		return m.userMessage(turn, u)
	case protocol.ThreadItemTypeContextCompaction:
		c, ok := item.AsContextCompactionThreadItem()
		if !ok || sub != "" {
			return nil
		}
		if m.compactions.Has(c.ID) {
			return nil
		}
		m.compactions.Set(c.ID, false)
		return []mapped{{Event: provider.Event{Kind: provider.EvCompactingStarted}}}
	case protocol.ThreadItemTypeReasoning:
		if r, ok := item.AsReasoningThreadItem(); ok && sub == "" {
			return m.thought(r, at, false)
		}
		return nil
	}
	return m.subagentItem(item)
}

// subagentItem is the subagents' start and end an item reports, of the
// session's thread or of a subagent's (one may start others).
func (m *mapper) subagentItem(item protocol.ThreadItem) []mapped {
	switch item.Type {
	case protocol.ThreadItemTypeCollabAgentToolCall:
		if c, ok := item.AsCollabAgentToolCallThreadItem(); ok {
			return m.collab(c)
		}
	case protocol.ThreadItemTypeSubAgentActivity:
		if a, ok := item.AsSubAgentActivityThreadItem(); ok {
			return m.subAgentActivity(a)
		}
	}
	// The rest has no event.
	return nil
}

// itemCompleted is an item of the session's thread (sub "") or of a
// subagent's completed, at Codex's time at (ms).
func (m *mapper) itemCompleted(sub string, item protocol.ThreadItem, at int64) []mapped {
	if isToolItem(item.Type) {
		return m.toolCompleted(sub, item)
	}
	switch item.Type {
	case protocol.ThreadItemTypeAgentMessage:
		a, ok := item.AsAgentMessageThreadItem()
		if !ok || sub != "" {
			// A subagent's answer goes to its parent, not to the chat.
			return nil
		}
		// Its text is the answer whole: it wins over the deltas.
		return wrap(m.turn.Replies.Complete(a.ID, a.Text))
	case protocol.ThreadItemTypeContextCompaction:
		c, ok := item.AsContextCompactionThreadItem()
		if !ok || sub != "" || m.compactions.Value(c.ID) {
			return nil
		}
		var out []mapped
		if !m.compactions.Has(c.ID) {
			out = append(out, mapped{Event: provider.Event{Kind: provider.EvCompactingStarted}})
		}
		m.compactions.Set(c.ID, true)
		return append(out, mapped{Event: provider.Event{Kind: provider.EvCompactingFinished}})
	case protocol.ThreadItemTypeReasoning:
		if r, ok := item.AsReasoningThreadItem(); ok && sub == "" {
			return m.thought(r, at, true)
		}
		return nil
	}
	return m.subagentItem(item)
}

// toolCompleted is tool_finished (with tool_started first when its start
// was not seen), with a command's output and the duration Codex measured
// (commandOutput, toolDuration), and files_modified for a file change that was applied; a
// command or file change the reviewer declined (declined) is its denial
// instead.
func (m *mapper) toolCompleted(sub string, item protocol.ThreadItem) []mapped {
	id, name, input, ok := toolOf(item, m.rel)
	if !ok || m.turn.Finished(id) {
		return nil
	}
	var out []mapped
	var approval provider.Approval
	if tc := m.turn.FinishTool(id); tc != nil {
		approval = tc.Approval
	} else {
		approval = m.takeEarly(id, name)
		out = append(out, mapped{Event: m.toolEvent(provider.EvToolStarted, item, name, id, input, sub, approval)})
	}
	if m.declined(id, item) {
		// Declined with no approval the engine saw: the reviewer's block,
		// with no reason until its notification brings one.
		ev := m.toolEvent(provider.EvPermissionDenied, item, name, id, input, sub, approval)
		m.calls.Set(id, ev)
		return append(out, mapped{Event: ev})
	}
	output, success := toolResult(item)
	ev := m.toolEvent(provider.EvToolFinished, item, name, id, input, sub, approval)
	ev.Output, ev.Success = output, success
	ev.CommandOutput, ev.Duration = commandOutput(item), toolDuration(item)
	m.calls.Set(id, ev)
	out = append(out, mapped{Event: ev})
	if fc, ok := item.AsFileChangeThreadItem(); ok && success {
		if files := m.files(fc.Changes); len(files) > 0 {
			out = append(out, mapped{Event: provider.Event{Kind: provider.EvFilesModified, Files: files}})
		}
	}
	return out
}

// toolEvent is the event of kind k of tool item item (named name, with id
// and input as toolOf gives them) of thread sub, with what the chat shows of
// the call: its kind and locations (toolKind, toolLocations).
func (m *mapper) toolEvent(k provider.EventKind, item protocol.ThreadItem, name, id string, input json.RawMessage, sub string, approval provider.Approval) provider.Event {
	return provider.Event{Kind: k, Tool: name, ToolUseID: id, Input: input, SubagentID: sub, Approval: approval,
		ToolKind: toolKind(item.Type), Locations: toolLocations(item, m.rel)}
}

// reasoningSeen is what the mapper keeps of a reasoning item: Codex's time
// it started at (ms, when its start was seen) and whether it completed.
type reasoningSeen struct {
	start   int64
	started bool
	done    bool
}

// thought is EvThought of a reasoning item of the session's thread (a
// subagent's thinks for its parent, not for the chat), at Codex's time at
// (ms): its start opens the stretch of thinking, with no text yet, so the
// chat shows the agent thinking; its completion closes it with its summary
// (reasoningText) and the time Codex took, from the item's start to its
// end when its start was seen. A repeated start or end tells nothing.
func (m *mapper) thought(r protocol.ReasoningThreadItem, at int64, completed bool) []mapped {
	seen, known := m.reasoning.Get(r.ID)
	if seen.done || (known && !completed) {
		return nil
	}
	ev := provider.Event{Kind: provider.EvThought, ID: r.ID}
	if !completed {
		m.reasoning.Set(r.ID, reasoningSeen{start: at, started: true})
		return []mapped{{Event: ev}}
	}
	m.reasoning.Set(r.ID, reasoningSeen{start: seen.start, started: seen.started, done: true})
	ev.Text, ev.ThoughtDone = reasoningText(r), true
	if seen.started {
		ev.Duration = thoughtDuration(seen.start, at)
	}
	return []mapped{{Event: ev}}
}
