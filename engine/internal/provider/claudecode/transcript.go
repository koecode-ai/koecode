// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
)

// TranscriptKind says what a TranscriptEvent carries.
type TranscriptKind int

const (
	// TranscriptAssistantText: Text is a text block of the agent's reply
	// (every message, intermediate and final); ID is its chat item id
	// (ItemID of the line).
	TranscriptAssistantText TranscriptKind = iota + 1
	// TranscriptToolUse: Tool, ToolUseID, Input.
	TranscriptToolUse
	// TranscriptToolResult: Text is a tool result, ToolUseID its call.
	TranscriptToolResult
	// TranscriptToolRejected: Text is a tool's result in a subagent's
	// transcript that records the user refusing it (ToolUseID its call,
	// ParseSubagentLine).
	TranscriptToolRejected
	// TranscriptUsage: Usage of an assistant message.
	TranscriptUsage
	// TranscriptPeerMessage: Peer is a message from another session; ID is
	// stable per transcript entry.
	TranscriptPeerMessage
	// TranscriptContinuedIn: the conversation moved to SessionID
	// (`/background`).
	TranscriptContinuedIn
	// TranscriptUserPrompt: Text is a prompt the user wrote (ParseTurn), ID
	// the uuid of its line; Queued when the user wrote it while the agent
	// worked and the running turn took it (no hook reports it).
	TranscriptUserPrompt
	// TranscriptTaskEnded: the CLI's <task-notification> says a background
	// task of the session stopped (a subagent, or a background command);
	// ID is its task id, the agent id for a subagent. Every Agent call of
	// the CLI runs in the background: the call's result comes at launch,
	// and this notification is the subagent's own end, whatever its
	// SubagentStop hooks did.
	TranscriptTaskEnded
	// TranscriptThought: Text is a thinking block of the agent's (empty
	// when the CLI keeps only its signature, or for a redacted block), ID
	// its chat item id (ThoughtID of the line); Took is how long it
	// thought, when the transcript's timestamps tell (thoughtClock).
	TranscriptThought
	// TranscriptLocalCommand: the CLI is done with a slash command that
	// opened no turn (localCommandRecord): a local command it ran (/usage,
	// /context, /model…; a panel's once the user closed it), or one it
	// does not know. Text is the command as the CLI names it. No hook
	// reports either.
	TranscriptLocalCommand
)

// TranscriptEvent is one event read from a transcript.
type TranscriptEvent struct {
	Kind      TranscriptKind
	Text      string
	Tool      string
	ToolUseID string
	Input     json.RawMessage
	Usage     Usage
	Peer      PeerIncoming
	ID        string
	SessionID string
	// Injected: a TranscriptUserPrompt the app typed (a digest, a
	// delegation): Text is its body, without the tag; the live chat shows
	// it as a peer item (from its prompt hook).
	Injected bool
	// Queued: a prompt (TranscriptUserPrompt) or an injected message
	// (TranscriptPeerMessage, with PeerKind) the running turn took.
	Queued   bool
	PeerKind koewire.ChatPeerKind
	// PromptID is the CLI's prompt_id of the turn the line is of, when the
	// line names it (a main-thread user line: a prompt, a tool's result,
	// an interruption record). An assistant line names none: it is of the
	// turn of the line that named one last.
	PromptID string
	// Took (TranscriptThought) is how long the agent thought, nil when
	// unknown.
	Took *time.Duration
}

// Usage is the token use of one assistant message; MessageID is the API
// message's id, "" when the line has none.
type Usage struct {
	Input, Output, CacheRead, CacheCreate5m, CacheCreate1h int
	Model, MessageID                                       string
}

// The CLI's own records of a refusal or an interruption. The app took any
// user text with «interrupted» or «rejected» for one, so a message from
// another session or a failed `git push` ("! [rejected]") read as the user
// refusing a tool; the engine only takes the CLI's exact texts. They end
// no turn (the Interrupt hook does, interrupt.go): the history reads them
// to leave the records out of the chat, the parser to give no result nor
// prompt for them, and a subagent's transcript for the refusal of its
// request, which no hook gives (ParseSubagentLine).
var (
	interruptMarkers = []string{
		"[Request interrupted by user", // "…]" and "… for tool use]"
	}
	rejectionPrefixes = []string{
		"The user doesn't want to proceed with this tool use",
		"The user doesn't want to take this action right now",
	}
)

// IsUserInterruption tells whether text is the CLI's record of the user
// interrupting the turn.
func IsUserInterruption(text string) bool {
	t := strings.TrimSpace(text)
	for _, m := range interruptMarkers {
		if strings.HasPrefix(t, m) {
			return true
		}
	}
	return false
}

// IsToolRejection tells whether a tool result is the CLI's record of the
// user refusing the tool (or interrupting it).
func IsToolRejection(text string) bool {
	t := strings.TrimSpace(text)
	for _, p := range rejectionPrefixes {
		if strings.HasPrefix(t, p) {
			return true
		}
	}
	return IsUserInterruption(t)
}

// ParseTranscriptLine turns one JSONL line into events: lines older than
// since are skipped, and so are subagent turns, compaction summaries and
// anything that is not a conversation entry (api-request-blob copies,
// progress, snapshots). A thought read alone has no duration: a
// transcriptReader, which reads the lines in order, gives it one.
func ParseTranscriptLine(line []byte, since time.Time) []TranscriptEvent {
	var r transcriptReader
	return r.parse(line, since)
}

// transcriptReader reads a conversation's transcript line by line, in file
// order, as ParseTranscriptLine does, with each thought's duration from the
// lines before it (thoughtClock).
type transcriptReader struct {
	clock thoughtClock
}

func (r *transcriptReader) parse(line []byte, since time.Time) []TranscriptEvent {
	l, ok := decodeLine(line)
	if !ok {
		return nil
	}
	took := r.clock.next(l)
	out := parseLine(l, since)
	for i := range out {
		if out[i].Kind == TranscriptThought {
			out[i].Took = took
		}
	}
	return out
}

// thoughtClock times the agent's thinking by the transcript's timestamps.
// The CLI writes each block of a reply on its own line once the block is
// done, so a thinking block's line closes its stretch, which opened with
// the conversation's line before it: the prompt, a tool's result, or the
// agent's previous block. Only the main thread's user and assistant lines
// count: the CLI's own records (attachments, system lines) are written
// around them while the agent works. The live watcher and the history
// time a thought the same way.
type thoughtClock struct {
	last time.Time
}

// next is how long the thoughts of line l took (nil when no earlier line
// tells), and moves the clock to l.
func (c *thoughtClock) next(l *transcriptLine) *time.Duration {
	if l.IsSidechain || (l.Type != "user" && l.Type != "assistant") {
		return nil
	}
	ts, ok := parseTimestamp(l.Timestamp)
	if !ok {
		return nil
	}
	var took *time.Duration
	if !c.last.IsZero() && !ts.Before(c.last) {
		took = new(ts.Sub(c.last))
	}
	c.last = ts
	return took
}

// parseLine is ParseTranscriptLine of a decoded line.
func parseLine(l *transcriptLine, since time.Time) []TranscriptEvent {
	if ts, ok := parseTimestamp(l.Timestamp); ok && ts.Before(since) {
		return nil
	}
	if l.Type == "continued-in" {
		if ids.IsUUID(l.ContinuedInSessionID) {
			return []TranscriptEvent{{Kind: TranscriptContinuedIn, SessionID: strings.ToLower(l.ContinuedInSessionID)}}
		}
		return nil
	}
	if l.IsSidechain || l.AgentID != "" || l.isCompactionSummary() {
		return nil
	}
	if name, ok := l.localCommandRecord(); ok {
		return []TranscriptEvent{{Kind: TranscriptLocalCommand, Text: name}}
	}
	out := lineEvents(l)
	for _, id := range l.endedTasks() {
		out = append(out, TranscriptEvent{Kind: TranscriptTaskEnded, ID: id})
	}
	for i := range out {
		out[i].PromptID = l.PromptID
	}
	return out
}

// ParseSubagentLine reads one line of a subagent's own transcript
// (SubagentTranscriptPath): only the subagent's refusals
// (TranscriptToolRejected), which the CLI writes there and in no hook and
// not in the conversation's transcript. Lines older than since are skipped.
// The rest of the subagent's work comes from its hooks.
func ParseSubagentLine(line []byte, since time.Time) []TranscriptEvent {
	l, ok := decodeLine(line)
	if !ok || !l.IsSidechain || l.Type != "user" || l.Message == nil {
		return nil
	}
	if ts, ok := parseTimestamp(l.Timestamp); ok && ts.Before(since) {
		return nil
	}
	var out []TranscriptEvent
	for _, p := range l.Message.Content.userParts() {
		if r := p.result; r != nil && r.hasText && r.rejected() {
			out = append(out, TranscriptEvent{Kind: TranscriptToolRejected, Text: r.text, ToolUseID: r.toolUseID})
		}
	}
	return out
}

// SubagentTranscriptPath is the transcript subagent agentID of the
// conversation whose transcript is conversation writes: agent-<id>.jsonl in
// the subagents folder of a folder named as the conversation's transcript
// without its extension. It is the path the CLI's SubagentStop hook gives
// (agent_transcript_path), known here from the subagent's start; "" when
// agentID could not name a file.
func SubagentTranscriptPath(conversation, agentID string) string {
	if conversation == "" || agentID == "" || strings.ContainsAny(agentID, `/\.`) {
		return ""
	}
	return filepath.Join(strings.TrimSuffix(conversation, ".jsonl"), "subagents", "agent-"+agentID+".jsonl")
}

// endedTasks are the task ids a <task-notification> names: written as a
// main-thread user line when the session is idle, or queued for the
// running turn (commandMode task-notification). For a nested task the
// parent gets the user line in its own transcript. The conversation
// records that same notification when the CLI delivers it to the parent.
func (l *transcriptLine) endedTasks() []string {
	var content messageContent
	switch {
	case l.Type == "queue-operation" && l.Operation == "remove" && l.Reason == "delivered_to_agent":
		content = decodeContent(l.Content)
	case l.Type == "attachment" && l.Attachment != nil && l.Attachment.Type == "queued_command":
		content = decodeContent(l.Attachment.Prompt)
	case l.Type == "user" && l.Message != nil:
		content = l.Message.Content
	default:
		return nil
	}
	text, ok := content.joinedText("\n")
	if text = strings.TrimSpace(text); !ok || !strings.HasPrefix(text, taskNotificationOpen) {
		return nil
	}
	return tagContents("task-id", text)
}

// lineEvents are the events of a main-thread conversation line.
func lineEvents(l *transcriptLine) []TranscriptEvent {
	if l.isQueuedPrompt() {
		return queuedPromptEvents(l)
	}
	if l.Type == "attachment" && l.UUID != "" {
		// A message of another session or of a subagent the running turn
		// took: no hook reports it.
		if p, ok := l.originPeer(); ok && p.Body != "" {
			return []TranscriptEvent{{Kind: TranscriptPeerMessage, Peer: p, PeerKind: p.Kind, ID: l.UUID, Queued: true}}
		}
		return nil
	}
	if (l.Type != "assistant" && l.Type != "user") || l.Message == nil || l.Message.Role == "" {
		return nil
	}
	id := l.UUID
	if id == "" {
		id = ids.UUID()
	}
	switch l.Message.Role {
	case "assistant":
		return parseAssistant(l.Message, id)
	case "user":
		return userEvents(l, id)
	}
	return nil
}

// queuedPromptEvents are the events of a prompt written while the agent
// worked (isQueuedPrompt): the user's, or one the user did not write.
func queuedPromptEvents(l *transcriptLine) []TranscriptEvent {
	turn, ok := l.turn()
	if !ok || l.UUID == "" {
		return nil
	}
	switch turn.Role {
	case TurnUser:
		return []TranscriptEvent{{Kind: TranscriptUserPrompt, Text: turn.Text, ID: l.UUID, Queued: true}}
	case TurnPeer:
		return []TranscriptEvent{{Kind: TranscriptPeerMessage, Peer: PeerIncoming{Body: turn.Text, PeerName: turn.PeerName},
			PeerKind: turn.PeerKind, ID: l.UUID, Queued: true}}
	}
	return nil
}

// userEvents are the events of a "user" entry; id names its peer messages
// (ItemID): the messages from other sessions or else its prompt, then its
// tool results, without the CLI's records of an interruption or a refusal
// (exact markers). A subagent's lines (isSidechain) never get here.
func userEvents(l *transcriptLine, id string) []TranscriptEvent {
	var out []TranscriptEvent
	peers := l.Message.Content.peerMessages()
	if p, ok := l.originPeer(); ok {
		// The CLI's origin says it, whatever the text's tags.
		peers = nil
		if p.Body != "" {
			peers = []PeerIncoming{p}
		}
	}
	for i, p := range peers {
		out = append(out, TranscriptEvent{Kind: TranscriptPeerMessage, Peer: p, ID: ItemID(id, i)})
	}
	if len(peers) == 0 && l.UUID != "" && l.Origin.peerless() {
		if turn, ok := l.turn(); ok && (turn.Role == TurnUser || turn.Role == TurnPeer) {
			out = append(out, TranscriptEvent{Kind: TranscriptUserPrompt, Text: turn.Text, ID: l.UUID, Injected: turn.Role == TurnPeer})
		}
	}
	for _, p := range l.Message.Content.userParts() {
		// The CLI's records of an interruption and of a refused tool are
		// no results: its Interrupt hook ends such a turn (interrupt.go).
		if r := p.result; r != nil && r.hasText && !r.rejected() {
			out = append(out, TranscriptEvent{Kind: TranscriptToolResult, Text: r.text, ToolUseID: r.toolUseID})
		}
	}
	return out
}

// parseAssistant reads an assistant entry; uuid names its texts (ItemID).
func parseAssistant(m *transcriptMsg, uuid string) []TranscriptEvent {
	blocks := m.Content.blocks
	if blocks == nil {
		return nil
	}
	var out []TranscriptEvent
	texts, thoughts := 0, 0
	if u := m.Usage; u != nil {
		usage := Usage{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, Model: m.Model, MessageID: m.ID}
		if c := u.CacheCreation; c != nil {
			usage.CacheCreate5m, usage.CacheCreate1h = c.Ephemeral5m, c.Ephemeral1h
		}
		out = append(out, TranscriptEvent{Kind: TranscriptUsage, Usage: usage})
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			t := strings.TrimSpace(b.Text)
			if t == "" {
				continue
			}
			out = append(out, TranscriptEvent{Kind: TranscriptAssistantText, Text: CleanAPIErrorMessage(t), ID: ItemID(uuid, texts)})
			texts++
		case "thinking", "redacted_thinking":
			// A redacted block's text is encrypted: it shows as a thought
			// with no text, as one the CLI kept only the signature of.
			text := ""
			if b.Type == "thinking" {
				text = b.Thinking
			}
			out = append(out, TranscriptEvent{Kind: TranscriptThought, Text: text, ID: ThoughtID(uuid, thoughts)})
			thoughts++
		case "tool_use":
			name := b.Name
			if name == "" {
				name = "unknown"
			}
			out = append(out, TranscriptEvent{Kind: TranscriptToolUse, Tool: name, ToolUseID: b.ID, Input: b.Input})
		}
	}
	return out
}

// ThoughtID is the chat item id of the n-th thinking block (from 0) of
// the transcript line uuid, which the live chat and the history both give
// it: `<uuid>#thought<n>`, never an ItemID.
func ThoughtID(uuid string, n int) string {
	return uuid + "#thought" + strconv.Itoa(n)
}

// CleanAPIErrorMessage turns the CLI's "API Error: 500 {json}" into
// "API Error: <message> (<type>)"; other text is returned as is.
func CleanAPIErrorMessage(text string) string {
	if !strings.HasPrefix(text, "API Error:") {
		return text
	}
	i := strings.IndexByte(text, '{')
	if i < 0 {
		return text
	}
	var body struct {
		Error *struct {
			Message *string `json:"message"`
			Type    string  `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(text[i:]), &body) != nil || body.Error == nil || body.Error.Message == nil {
		return text
	}
	kind := body.Error.Type
	if kind == "" {
		kind = "error"
	}
	return "API Error: " + *body.Error.Message + " (" + kind + ")"
}
