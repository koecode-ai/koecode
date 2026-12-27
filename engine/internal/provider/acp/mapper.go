// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/wire/koewire"
)

// repliesKept is how many reply ids the session remembers as handed.
const repliesKept = 256

// mapper translates the agent's session/update notifications into the
// session's events, and keeps the turn and the permission requests open.
type mapper struct {
	mu  sync.Mutex
	cwd string
	// session is the ACP session followed; updates of another are late.
	session string
	ids     numbering
	// turn is the record of the turn: open while a session/prompt waits
	// for its answer, its replies not handed yet and its tool calls not
	// finished, in the order they started (the record's Name is a tool's
	// title). ACP tells no turn id and has no subagents.
	turn *agentkit.Turn[tool]
	// cancelled: the client cancelled the turn.
	cancelled bool
	// call is the session/prompt call of the turn opened last (beginTurn):
	// a Cancel sends session/cancel once its request is written, so the
	// agent never gets the cancel before the prompt it cancels, and arms
	// the cancel bound of that call only.
	call *promptCall
	// restarting: the agent is being restarted (session.restart), from
	// before its turn ends until the conversation is open again; no turn
	// begins and none can be cancelled meanwhile.
	restarting bool
	// approvals are how the engine approved, on its own, the tool calls of
	// the conversation it answered (by id).
	approvals map[string]provider.Approval
	perms     agentkit.Queue[permission]
	// replay walks the conversation session/load replays at open, only
	// counted (its numbering becomes ids); nil when none is replayed.
	replay *replayWalk
	// terms are the session's engine terminals, whose output a command's
	// call shows (nil when the mapper has no session).
	terms *terminals
	// outputs are the outputs translate left to read, taken by update.
	outputs []pendingOutput
}

// tool is what ACP knows of a tool call besides its title and input (the
// turn record's Name and Input).
type tool struct {
	name string
	kind protocol.ToolKind
	// paths are the files it touches (its locations and diffs), as the
	// agent gave them, for the permission decision.
	paths []string
	// files are the files its diffs changed, one per path.
	files []koewire.FileChange
	// terminal is the engine terminal its content embedded last ("" when
	// none): a command's output is read from it.
	terminal string
	// text is the text of its content as the agent gave it last.
	text string
}

// learn keeps what update tells of tool call t: its title, name, kind and
// paths.
func learn(t *agentkit.Tool[tool], u protocol.ToolCallUpdate) {
	if u.Title != nil && *u.Title != "" {
		t.Name = *u.Title
	}
	if u.Name != nil && *u.Name != "" {
		t.Data.name = *u.Name
	}
	if u.Kind != nil {
		t.Data.kind = *u.Kind
	}
	for _, l := range u.Locations {
		t.Data.addPath(l.Path)
	}
	for _, c := range u.Content {
		if d, ok := c.AsToolCallContentDiff(); ok {
			t.Data.addPath(d.Path)
		}
	}
}

func (t *tool) addPath(p string) {
	if p != "" && !slices.Contains(t.paths, p) {
		t.paths = append(t.paths, p)
	}
}

func newMapper(cwd string) *mapper {
	return &mapper{cwd: cwd, turn: agentkit.NewTurn[tool](repliesKept), approvals: map[string]provider.Approval{}}
}

// reset follows conversation id from its start. A turn still open (the
// old conversation's, cancelled by /clear) stays in the record: it ends
// when its session/prompt is answered.
func (m *mapper) reset(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session != id {
		m.session = id
		if !m.ids.counted(id) {
			m.ids = newNumbering(id)
		}
	}
	m.approvals = map[string]provider.Approval{}
}

// startReplay counts the replay of conversation id that session/load
// sends before its answer.
func (m *mapper) startReplay(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.session, m.replay = id, newReplayWalk(id, nil)
}

// endReplay ends the replay's count: the numbering goes on from it.
func (m *mapper) endReplay() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.replay != nil {
		m.ids, m.replay = m.replay.end(), nil
	}
}

// beginTurn opens the turn of a prompt with text: its key, the provider's
// id of the prompt, and the turn's session/prompt call, whose context
// lives within parent. While a turn runs, or the agent restarts, it
// changes nothing and is false: the check and the start are one step, so
// two prompts at once start one turn, and none starts once a restart
// began.
func (m *mapper) beginTurn(parent context.Context, text string) (key string, call *promptCall, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.turn.IsOpen() || m.restarting {
		return "", nil, false
	}
	m.turn.Open("")
	m.cancelled = false
	m.call = newPromptCall(parent)
	return m.ids.user(text), m.call, true
}

// endTurn ends the turn through the one end of a turn (agentkit.Turn.End):
// the replies still open handed with what was received, closing (the
// error the turn failed with), the tool calls left open finished as
// failed in the order they started, then end, the turn's end with its
// stop reason. Nothing when no turn is open.
func (m *mapper) endTurn(closing []provider.Event, end provider.Event) []provider.Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	// The session ends the stretch of thinking open with the turn.
	m.ids.endThought()
	return m.turn.End(func() []provider.Event { return closing }, end)
}

// lastCall is the session/prompt call of the turn opened last, nil before
// the first.
func (m *mapper) lastCall() *promptCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.call
}

// inTurn tells whether a turn runs.
func (m *mapper) inTurn() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.turn.IsOpen()
}

// setRestarting marks the agent as restarting, or no longer.
func (m *mapper) setRestarting(on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.restarting = on
}

// isRestarting tells whether the agent is restarting.
func (m *mapper) isRestarting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.restarting
}

// update translates one session/update of session sid. The output of a
// command that ran in an engine terminal is read once the mapper's lock is
// let go: reading it waits for the terminals' lock.
func (m *mapper) update(sid string, u protocol.SessionUpdate) []provider.Event {
	m.mu.Lock()
	out := m.translate(sid, u)
	pending := m.outputs
	m.outputs = nil
	terms := m.terms
	m.mu.Unlock()
	for _, p := range pending {
		if c := terms.commandOutput(p.terminal); c != nil {
			out[p.at].CommandOutput = c
		}
	}
	return out
}

// translate is update, under the mapper's lock.
func (m *mapper) translate(sid string, u protocol.SessionUpdate) []provider.Event {
	if sid != m.session {
		return nil
	}
	if m.replay != nil {
		m.replay.update(u)
		return nil
	}
	var out []provider.Event
	if endsThought(u) {
		out = m.endThought()
	}
	if c, ok := u.AsSessionUpdateAgentThoughtChunk(); ok {
		// The parts of a stretch go as they come, the session joins them;
		// the stretch ends with the next update that ends one (endsThought) or with
		// the turn. A thought cuts no reply, and takes no number from the replies,
		// live and in a replay.
		return []provider.Event{{Kind: provider.EvThought, ID: m.ids.thought(), Text: blockText(c.Content)}}
	}
	if c, ok := u.AsSessionUpdatePlan(); ok {
		return append(out, provider.Event{Kind: provider.EvPlan, ID: m.ids.plan(), Plan: planEntries(c.Entries)})
	}
	if c, ok := u.AsSessionUpdateAgentMessageChunk(); ok {
		text := blockText(c.Content)
		if text == "" {
			return out
		}
		id := m.ids.reply(messageID(c.MessageID))
		out = append(out, m.turn.Replies.Begin(id)...)
		m.turn.Replies.Append(id, text)
		return out
	}
	if tu, _, ok := toolCallUpdate(u); ok {
		return append(out, m.toolCall(tu, len(out))...)
	}
	if c, ok := u.AsSessionUpdateUsageUpdate(); ok {
		return []provider.Event{usageEvent(c)}
	}
	// Modes, commands and the kinds not known are not shown.
	return out
}

// endThought ends the stretch of thinking open, if any: the part that
// closes it, with no text.
func (m *mapper) endThought() []provider.Event {
	if id, ok := m.ids.endThought(); ok {
		return []provider.Event{{Kind: provider.EvThought, ID: id, ThoughtDone: true}}
	}
	return nil
}

// usageEvent is EvUsage of a usage_update: what the agent says of its
// whole conversation (the tokens in context, the cost so far), with no
// counts of a message. Its size is not passed on: the share of the window
// says nothing of when the agent compacts, which ACP does not tell.
func usageEvent(c protocol.SessionUpdateUsageUpdate) provider.Event {
	u := &provider.TokenUsage{Unknown: provider.CountsAll, Context: &c.Used}
	if c.Cost != nil {
		u.Cost = &provider.UsageCost{Amount: c.Cost.Amount, Unit: c.Cost.Currency}
	}
	return provider.Event{Kind: provider.EvUsage, Usage: u}
}

// toolCall is a tool_call or a tool_call_update: the tool started when
// first seen (the replies before it are over), then finished at completed
// or failed, with the files its diffs changed. What the chat shows of it
// (toolFields: its kind, locations and diff) goes with each of its
// events, and an update that tells more of a call still running is
// EvToolUpdated, so a diff shows while its permission is asked. A command
// finished gives its output: the engine terminal's that the call embeds
// (read by update, at index at plus the event's in the result), else the
// text of its content. An update of a tool call over (finished, or failed
// by the turn's end) is late: nothing.
func (m *mapper) toolCall(u protocol.ToolCallUpdate, at int) []provider.Event {
	id := string(u.ToolCallID)
	if id == "" || m.turn.Finished(id) {
		return nil
	}
	var out []provider.Event
	t := m.turn.Tool(id)
	begin := t == nil
	if begin {
		t, _ = m.turn.StartTool(id, id, nil, "", m.approvals[id], tool{})
	}
	learn(t, u)
	if len(u.RawInput) > 0 {
		t.Input = u.RawInput
	}
	v := toolFields(m.cwd, u)
	t.Data.files = mergeFiles(t.Data.files, v.files)
	if v.content {
		t.Data.text = v.text
		if v.terminal != "" {
			t.Data.terminal = v.terminal
		}
	}
	shown := func(kind provider.EventKind) provider.Event {
		// The kind is the call's, as its updates left it.
		return provider.Event{Kind: kind, Tool: t.Name, ToolUseID: id, Input: t.Input, Approval: t.Approval,
			ToolKind: toolKind(&t.Data.kind), Locations: v.locations, Diff: v.diff}
	}
	if begin {
		out = append(out, m.turn.Replies.CloseAll()...)
		m.ids.tool()
		out = append(out, shown(provider.EvToolStarted))
	}
	if !toolFinished(u) {
		if !begin && (u.Title != nil || u.Kind != nil || u.Locations != nil || v.diff != nil || len(u.RawInput) > 0) {
			out = append(out, shown(provider.EvToolUpdated))
		}
		return out
	}
	m.turn.FinishTool(id)
	output := u.RawOutput
	if len(output) == 0 {
		if text := contentText(u.Content); text != "" {
			output, _ = json.Marshal(text)
		}
	}
	ev := shown(provider.EvToolFinished)
	ev.Output, ev.Success = output, *u.Status == protocol.ToolCallStatusCompleted
	if t.Data.kind == protocol.ToolKindExecute {
		// The terminal's output when there is one (read by update, out of
		// the lock), else the content's text.
		ev.CommandOutput = &provider.CommandOutput{Text: t.Data.text}
		if t.Data.terminal != "" {
			m.outputs = append(m.outputs, pendingOutput{at: at + len(out), terminal: t.Data.terminal})
		}
	}
	out = append(out, ev)
	if len(t.Data.files) > 0 {
		out = append(out, provider.Event{Kind: provider.EvFilesModified, ToolUseID: id, Files: t.Data.files})
	}
	return out
}

// pendingOutput is a command's output to read from engine terminal
// terminal into the event at index at of update's result.
type pendingOutput struct {
	at       int
	terminal string
}

// blockText is a content block's text ("" for another kind).
func blockText(b protocol.ContentBlock) string {
	if t, ok := b.AsContentBlockText(); ok {
		return t.Text
	}
	return ""
}

// contentText is the text of a tool call's content blocks, joined.
func contentText(cs []protocol.ToolCallContent) string {
	var parts []string
	for _, c := range cs {
		if cc, ok := c.AsToolCallContentContent(); ok {
			if t := blockText(cc.Content); t != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

func messageID(id *protocol.MessageId) string {
	if id == nil {
		return ""
	}
	return string(*id)
}

// numbering names a conversation's prompts and replies the same way live
// and in its history (session/load), with no record of its own: a prompt
// by the conversation, its text and how many times that text came before
// (promptKey); a reply by the agent's messageId, else by its prompt's key
// and its place in the turn (a tool call in between starts another). A
// stretch of thinking is named by its prompt's key and its place among the
// prompt's stretches, and the prompt's plan by the key.
type numbering struct {
	session string
	occ     map[string]int
	key     string
	n       int
	cur     string
	split   bool
	// thoughts are the prompt's stretches of thinking so far; thinking: one
	// is open.
	thoughts int
	thinking bool
}

func newNumbering(session string) numbering {
	return numbering{session: session, occ: map[string]int{}, key: session + "-0"}
}

// counted tells whether the numbering is conversation session's already.
func (c *numbering) counted(session string) bool { return c.session == session && c.occ != nil }

// user is a prompt with text: its key.
func (c *numbering) user(text string) string {
	c.occ[text]++
	c.key = promptKey(c.session, text, c.occ[text])
	c.n, c.cur, c.split = 0, "", false
	c.thoughts, c.thinking = 0, false
	return c.key
}

// reply is the id of a reply chunk: msgID, the agent's, when it gives one.
func (c *numbering) reply(msgID string) string {
	if msgID != "" {
		return msgID
	}
	if c.cur == "" || c.split {
		c.n++
		c.cur, c.split = c.key+"-r"+strconv.Itoa(c.n), false
	}
	return c.cur
}

// tool is a tool call: the next chunk begins another reply.
func (c *numbering) tool() { c.split = true }

// thought is the id of a part of the agent's thinking: the open stretch's,
// or a new one's.
func (c *numbering) thought() string {
	if !c.thinking {
		c.thoughts++
		c.thinking = true
	}
	return c.key + "-t" + strconv.Itoa(c.thoughts)
}

// endThought ends the open stretch of thinking: its id, false when none
// was open.
func (c *numbering) endThought() (string, bool) {
	if !c.thinking {
		return "", false
	}
	c.thinking = false
	return c.key + "-t" + strconv.Itoa(c.thoughts), true
}

// plan is the id of the prompt's plan.
func (c *numbering) plan() string { return c.key + "-plan" }

// promptKey names the occ-th prompt with text of conversation session.
func promptKey(session, text string, occ int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d", session, text, occ)))
	return "acp-" + hex.EncodeToString(sum[:8])
}

// sortedKeys are m's keys, sorted.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
