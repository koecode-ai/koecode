// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
)

// A transcript line decoded once: the live watcher (ParseTranscriptLine),
// the history (ParseHistory) and a line as a turn (ParseTurn) all read the
// same transcriptLine, and the print runner reads its agents' stream-json
// messages with the same content types.

// transcriptLine is the part of a JSONL line the engine reads.
type transcriptLine struct {
	Type                  string         `json:"type"`
	UUID                  string         `json:"uuid"`
	ParentUUID            string         `json:"parentUuid"`
	PromptID              string         `json:"promptId"`
	Timestamp             string         `json:"timestamp"`
	AgentID               string         `json:"agentId"`
	IsSidechain           bool           `json:"isSidechain"`
	IsMeta                bool           `json:"isMeta"`
	IsCompactSummary      bool           `json:"isCompactSummary"`
	IsVisibleInTranscript bool           `json:"isVisibleInTranscriptOnly"`
	ContinuedInSessionID  string         `json:"continuedInSessionId"`
	Message               *transcriptMsg `json:"message"`
	Attachment            *transcriptAtt `json:"attachment"`
	// ToolUseResult is the structured result of the tool whose
	// tool_result a "user" line carries (the hook's tool_response: a
	// Bash call's stdout and stderr…), raw: its shape is the tool's.
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	// Origin is who put a "user" line in the conversation, when the CLI
	// says it (lineOrigin).
	Origin *lineOrigin `json:"origin"`
	// Operation and Reason identify queue deliveries. Content holds the queued message.
	Operation string `json:"operation"`
	Reason    string `json:"reason"`
	// Subtype, Content and CommandRun are a "system" line's: the CLI's own
	// records, such as a local command's (localCommandRecord). Content
	// stays raw: other lines carry a "content" of another shape.
	Subtype    string          `json:"subtype"`
	Content    json.RawMessage `json:"content"`
	CommandRun *struct {
		Command string `json:"command"`
	} `json:"commandRun"`
}

// decodeLine decodes one line, its invalid UTF-8 replaced first; false
// when it is not JSON.
func decodeLine(line []byte) (*transcriptLine, bool) {
	if !utf8.Valid(line) {
		line = bytes.ToValidUTF8(line, []byte("�"))
	}
	var l transcriptLine
	if json.Unmarshal(line, &l) != nil {
		return nil, false
	}
	return &l, true
}

// transcriptAtt is the attachment of an "attachment" line. A prompt the
// user writes while the agent works is one: a queued_command the CLI hands
// the running turn, with no "user" line and no UserPromptSubmit of its own.
type transcriptAtt struct {
	Type        string          `json:"type"`
	CommandMode string          `json:"commandMode"`
	Prompt      json.RawMessage `json:"prompt"`
	HumanTurn   bool            `json:"humanTurn"`
	Origin      *lineOrigin     `json:"origin"`
}

// lineOrigin is the CLI's record of who put a prompt in the conversation:
// the "origin" of a "user" line and of a queued_command attachment. Kind is
// "human" for the user, "peer" for a message from another session or from
// a subagent, "task-notification" for the end of a background task. A peer
// message also carries its body without the CLI's tags and, from a
// subagent, its task id; a subagent's final report (Handback) carries the
// report alone. These fields, not the text's tags, say what a line is.
type lineOrigin struct {
	Kind               string `json:"kind"`
	Name               string `json:"name"`
	Body               string `json:"body"`
	SenderTaskID       string `json:"senderTaskId"`
	Handback           bool   `json:"handback"`
	HandbackReportText string `json:"handbackReportText"`
}

// The kinds of lineOrigin the engine reads.
const (
	originHuman            = "human"
	originPeer             = "peer"
	originTaskNotification = "task-notification"
)

// peer is the message of a peer origin, false for any other. A message
// from a subagent (it has a task id) is the subagent's; one from another
// session keeps the session's name.
func (o *lineOrigin) peer() (PeerIncoming, bool) {
	if o == nil || o.Kind != originPeer {
		return PeerIncoming{}, false
	}
	if o.SenderTaskID != "" || o.Handback {
		body := strings.TrimSpace(o.HandbackReportText)
		if body == "" {
			body = subagentReport(o.Body)
		}
		return PeerIncoming{Body: body, Kind: koewire.ChatPeerKindSubagent}, true
	}
	return PeerIncoming{PeerName: strings.TrimSpace(o.Name), Body: strings.TrimSpace(o.Body), Kind: koewire.ChatPeerKindSession}, true
}

// peerless tells whether the origin leaves the line's prompt to its text:
// any origin but a peer's (an empty peer message is no prompt).
func (o *lineOrigin) peerless() bool {
	return o == nil || o.Kind != originPeer
}

// originPeer is the peer message the CLI's origin says the line is: a
// "user" line or a queued_command attachment of origin peer.
func (l *transcriptLine) originPeer() (PeerIncoming, bool) {
	switch {
	case l.Type == "user" && l.Message != nil:
		return l.Origin.peer()
	case l.Type == "attachment" && l.Attachment != nil && l.Attachment.Type == "queued_command":
		return l.Attachment.Origin.peer()
	}
	return PeerIncoming{}, false
}

// isQueuedPrompt tells whether the line is a prompt the user wrote while
// the agent worked: task notifications and other queued commands are not
// prompts.
func (l *transcriptLine) isQueuedPrompt() bool {
	a := l.Attachment
	if l.Type != "attachment" || a == nil || a.Type != "queued_command" || a.CommandMode != "prompt" || len(a.Prompt) == 0 {
		return false
	}
	return a.HumanTurn || (a.Origin != nil && a.Origin.Kind == originHuman)
}

// isCompactionSummary is the summary /compact (or an automatic compaction)
// writes as a "user" entry: never typed by the user.
func (l *transcriptLine) isCompactionSummary() bool {
	return l.IsCompactSummary || l.IsVisibleInTranscript
}

// transcriptMsg is the message of a "user" or "assistant" line.
type transcriptMsg struct {
	// ID is the API message's id: the CLI writes each content block of
	// one message on its own line, all with the message's usage.
	ID      string         `json:"id"`
	Role    string         `json:"role"`
	Model   string         `json:"model"`
	Content messageContent `json:"content"`
	Usage   *struct {
		Input         int `json:"input_tokens"`
		Output        int `json:"output_tokens"`
		CacheRead     int `json:"cache_read_input_tokens"`
		CacheCreation *struct {
			Ephemeral5m int `json:"ephemeral_5m_input_tokens"`
			Ephemeral1h int `json:"ephemeral_1h_input_tokens"`
		} `json:"cache_creation"`
	} `json:"usage"`
}

// messageContent is a message's (or a tool result's) content: a string, or
// blocks. Anything else, or blocks that do not decode, leave it empty
// without failing the line.
type messageContent struct {
	text   string
	isText bool
	// blocks is nil unless the content is an array of blocks.
	blocks []contentBlock
}

func (c *messageContent) UnmarshalJSON(raw []byte) error {
	*c = decodeContent(raw)
	return nil
}

func decodeContent(raw json.RawMessage) messageContent {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return messageContent{}
	}
	switch raw[0] {
	case '"':
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return messageContent{text: s, isText: true}
		}
	case '[':
		var blocks []contentBlock
		if json.Unmarshal(raw, &blocks) == nil {
			return messageContent{blocks: blocks}
		}
	}
	return messageContent{}
}

// blockTexts are the texts of the content's text blocks.
func (c messageContent) blockTexts() []string {
	var texts []string
	for _, b := range c.blocks {
		if b.Type == "text" {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

// joinedText is the content as one text: the string, or its text blocks
// joined by sep; false when it is neither.
func (c messageContent) joinedText(sep string) (string, bool) {
	switch {
	case c.isText:
		return c.text, true
	case c.blocks != nil:
		return strings.Join(c.blockTexts(), sep), true
	}
	return "", false
}

type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   messageContent  `json:"content"`
	IsError   bool            `json:"is_error"`
}

// peerMessages are the peer messages of a "user" entry: its string
// content, or its text blocks when the CLI attaches the message to other
// content.
func (c messageContent) peerMessages() []PeerIncoming {
	if c.isText {
		return deliveredPeerMessages(c.text)
	}
	var out []PeerIncoming
	for _, t := range c.blockTexts() {
		out = append(out, deliveredPeerMessages(t)...)
	}
	return out
}

// toolResult is a tool_result block of a "user" entry.
type toolResult struct {
	toolUseID string
	// text is the result's content: a string, or (MCP tools and some native
	// ones) the text of its text blocks; hasText is false when it has none.
	text    string
	hasText bool
	isError bool
}

// rejected tells whether the result is the CLI's record of the user
// refusing the tool (or interrupting it).
func (r toolResult) rejected() bool { return r.isError && IsToolRejection(r.text) }

// userPart is an interruption the CLI recorded in a "user" entry, or a
// tool's result (result not nil).
type userPart struct {
	interruption string
	result       *toolResult
}

// userParts are the interruptions and tool results of a "user" entry, in
// order.
func (c messageContent) userParts() []userPart {
	if c.isText {
		if !isChannelText(c.text) && IsUserInterruption(c.text) {
			return []userPart{{interruption: c.text}}
		}
		return nil
	}
	var out []userPart
	for _, b := range c.blocks {
		switch b.Type {
		case "text":
			if !isChannelText(b.Text) && IsUserInterruption(b.Text) {
				out = append(out, userPart{interruption: b.Text})
			}
		case "tool_result":
			r := &toolResult{toolUseID: b.ToolUseID, isError: b.IsError}
			if b.Content.isText {
				r.text, r.hasText = b.Content.text, true
			} else if texts := b.Content.blockTexts(); len(texts) > 0 {
				r.text, r.hasText = strings.Join(texts, "\n"), true
			}
			out = append(out, userPart{result: r})
		}
	}
	return out
}

// parseTimestamp reads the ISO 8601 timestamp of a line, with or without
// fractional seconds.
func parseTimestamp(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}
