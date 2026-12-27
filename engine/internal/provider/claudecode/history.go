// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// History from a transcript: the last items of a conversation (prompts,
// replies, tool calls and messages from other sessions) as chat items with
// the ids the live chat gives them, so a client that holds one copy
// recognises the other. A history holds the last provider.HistoryItemLimit
// items.

// TailWindowBytes is how much of the end of the file is read: transcripts
// grow to tens of MB.
const TailWindowBytes = 2_000_000

// TurnRole is who a turn is from.
type TurnRole string

const (
	TurnUser      TurnRole = "user"
	TurnAssistant TurnRole = "assistant"
	// TurnPeer is a message from another session, or a prompt the user did
	// not write (an old one with Koe's header, a [KoeCode] message, a background task's
	// notification), shown as from its source.
	TurnPeer TurnRole = "peer"
)

// Turn is a user or assistant text turn of a transcript.
type Turn struct {
	Role TurnRole
	Text string
	// Timestamp is the line's, zero when absent or unreadable.
	Timestamp time.Time
	UUID      string
	// PeerKind is who sent a peer turn.
	PeerKind koewire.ChatPeerKind
	// PeerName is the sending session's name, when PeerKind is session
	// and it is known.
	PeerName string
}

// ItemID is the chat item id of the n-th text (from 0) of the transcript
// line uuid: the uuid itself for the first, `<uuid>#<n>` for the rest. The
// live chat and the history both name replies and peer messages this way.
func ItemID(uuid string, n int) string {
	if n == 0 {
		return uuid
	}
	return uuid + "#" + strconv.Itoa(n)
}

// readTail is the last window bytes of the file at path (all of it when
// window is not positive), without the first line of the window (it is
// partial); nil when the file cannot be read.
func readTail(path string, window int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil
	}
	size, start := info.Size(), int64(0)
	if window > 0 && size > window {
		start = size - window
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	if start > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		} else {
			data = nil
		}
	}
	return data
}

// LoadHistory is the last limit chat items of the transcript at path,
// oldest first, for the engine's session sessionID in folder cwd; none
// when the file does not exist. Only the last window bytes are read. liveID, when not
// nil, gives the live chat's id of a prompt's line (by its uuid) or of a
// reply (by its item id), or "" when it has none.
func LoadHistory(path, sessionID, cwd string, limit int, window int64, liveID func(id string) string) []koewire.ChatItem {
	return ParseHistory(readTail(path, window), sessionID, cwd, limit, liveID)
}

// promptLine is the user item of a prompt's line.
type promptLine struct {
	uuid  string
	index int
}

// ParseHistory parses JSONL into chat items, keeping the last limit:
//   - a prompt is a user item, with the client's message id when liveID
//     knows its line and the line's uuid otherwise;
//   - each text of a reply is an assistant item (ItemID), with the live
//     chat's id when liveID knows it (a reply emitted from the Stop hook);
//   - each message from another session is a peer item (ItemID), and a
//     prompt the user did not write (a [KoeCode] message…) one from its source;
//   - a tool call is a tool item with its tool_use_id, finished by its
//     result (succeeded, failed or denied) or still running, with the kind
//     and the locations the live chat gives it (thread.go), placed against
//     the session's folder cwd;
//   - each thinking block is a thought item (ThoughtID) with its text,
//     maybe empty, and the duration its lines tell (thoughtClock);
//   - the TodoWrite calls of a turn are its plan item (todoPlan), under the
//     id of the turn's first one, with the entries of its last one, as the
//     live chat shows them; a turn is the lines of one promptId (or, from
//     a CLI that names none, from one prompt to the next);
//   - a prompt whose turn the user cancelled before any output is
//     discarded: the CLI dropped it, and the conversation goes on from
//     the line before it (a later line has the same parentUuid).
//
// Lines without a timestamp take the previous line's.
func ParseHistory(jsonl []byte, sessionID, cwd string, limit int, liveID func(id string) string) []koewire.ChatItem {
	if limit <= 0 {
		return nil
	}
	var (
		items    []koewire.ChatItem
		children = map[string]int{} // launched agent id → card index
		tools    = map[string]int{} // tool_use_id → index in items
		ts       int64
		// prompts: the user item of a prompt line, by the line's parent.
		prompts = map[string]promptLine{}
		// lineTurn names the turn of the lines read; planTurn is the turn
		// whose plan items[planIndex] is (-1: none yet).
		lineTurn, planTurn string
		planIndex          = -1
		clock              thoughtClock
	)
	add := func(id string, kind koewire.ChatItemKind) *koewire.ChatItem {
		items = append(items, koewire.ChatItem{ID: id, SessionID: sessionID, Ts: ts, Kind: kind})
		return &items[len(items)-1]
	}
	// addTurn adds the line's prompt, the user's or one the user did not
	// write, under the live chat's id when liveID knows it.
	addTurn := func(l *transcriptLine, parent string) {
		turn, ok := l.turn()
		if !ok {
			return
		}
		if l.PromptID == "" && l.Type == "user" {
			// A CLI that names no turns: a prompt opens one.
			lineTurn = "line:" + l.UUID
		}
		if turn.Role == TurnUser && parent != "" {
			defer func() { prompts[parent] = promptLine{uuid: l.UUID, index: len(items) - 1} }()
		}
		id := l.UUID
		if liveID != nil {
			if mid := liveID(l.UUID); mid != "" {
				id = mid
			}
		}
		if turn.Role == TurnPeer {
			// A digest or a send of Koe, under the live item's id.
			add(id, koewire.ChatItemKindPeer).Peer = &koewire.ChatPeer{MessageID: id, Text: turn.Text, PeerKind: turn.PeerKind,
				SessionName: koewire.OptString(turn.PeerName)}
			return
		}
		add(id, koewire.ChatItemKindUser).User = &koewire.ChatUser{Text: turn.Text, Delivery: koewire.ChatUserDeliveryDelivered}
	}
	for _, raw := range bytes.Split(jsonl, []byte("\n")) {
		line := bytes.TrimSpace(raw)
		if len(line) == 0 {
			continue
		}
		l, ok := decodeLine(line)
		if !ok {
			continue
		}
		// Child transcripts are independent, even when a line lacks the
		// sidechain flag. Never replay a child call as a parent call.
		if l.IsSidechain || l.AgentID != "" {
			continue
		}
		if len(children) != 0 {
			for _, id := range l.endedTasks() {
				if i, ok := children[id]; ok {
					items[i].Subagent.Running = false
				}
			}
		}
		took := clock.next(l)
		if p, ok := prompts[l.ParentUUID]; ok && l.UUID != p.uuid && (l.Type == "user" || l.Type == "assistant") {
			// The conversation went on without that prompt.
			if u := items[p.index].User; u != nil {
				d := *u
				d.Delivery = koewire.ChatUserDeliveryDiscarded
				items[p.index].User = &d
			}
			delete(prompts, l.ParentUUID)
		}
		if l.isCompactionSummary() || l.UUID == "" {
			continue
		}
		if l.PromptID != "" {
			lineTurn = l.PromptID
		}
		if p, ok := l.originPeer(); ok {
			// The CLI's origin says it, whatever the text's tags; it marks
			// these lines isMeta, so before the meta lines are skipped.
			if p.Body != "" {
				if t, ok := parseTimestamp(l.Timestamp); ok {
					ts = t.UnixMilli()
				}
				id := l.UUID
				if l.Type == "user" {
					id = ItemID(l.UUID, 0)
				}
				add(id, koewire.ChatItemKindPeer).Peer = &koewire.ChatPeer{MessageID: id, Text: p.Body, PeerKind: p.peerKind(),
					SessionName: koewire.OptString(p.PeerName)}
			}
			continue
		}
		if l.IsMeta {
			continue
		}
		if l.Message == nil && !l.isQueuedPrompt() {
			continue
		}
		if t, ok := parseTimestamp(l.Timestamp); ok {
			ts = t.UnixMilli()
		}
		switch l.Type {
		case "assistant":
			for _, e := range parseAssistant(l.Message, l.UUID) {
				switch e.Kind {
				case TranscriptAssistantText:
					id := e.ID
					if liveID != nil {
						if mid := liveID(e.ID); mid != "" {
							id = mid
						}
					}
					add(id, koewire.ChatItemKindAssistant).Assistant = &koewire.ChatAssistant{Text: e.Text}
				case TranscriptThought:
					th := &koewire.ChatThought{Text: provider.CutUTF8(e.Text, provider.MaxThoughtBytes)}
					if took != nil {
						th.DurationMs = new(took.Milliseconds())
					}
					add(e.ID, koewire.ChatItemKindThought).Thought = th
				case TranscriptToolUse:
					if e.ToolUseID == "" {
						continue
					}
					if entries, ok := todoPlan(e.Tool, e.Input); ok {
						if entries == nil {
							continue
						}
						if planIndex < 0 || planTurn != lineTurn {
							add(e.ToolUseID, koewire.ChatItemKindPlan)
							planTurn, planIndex = lineTurn, len(items)-1
						}
						items[planIndex].Plan = &koewire.ChatPlan{Entries: provider.ThreadPlan(entries)}
						continue
					}
					tools[e.ToolUseID] = len(items)
					add(e.ToolUseID, koewire.ChatItemKindTool).Tool = historyTool(e, cwd)
				}
			}
		case "user":
			parts := l.Message.Content.userParts()
			for _, p := range parts {
				if p.result == nil {
					continue
				}
				if i, ok := tools[p.result.toolUseID]; ok {
					tool := *items[i].Tool
					tool.State = toolState(p.result)
					tool.Output = historyOutput(&tool, l.ToolUseResult, parts)
					items[i].Tool = &tool
					// An asynchronous launch result names the child. Its
					// own task notification, not this result, ends it.
					if child := childLaunch(l.ToolUseResult); child != nil {
						if index, seen := children[child.ID]; seen {
							items[index].Subagent.Running = true
						} else {
							typ, _ := tool.Input["subagent_type"].(string)
							if typ == "" {
								typ = "unknown"
							}
							children[child.ID] = len(items)
							add(child.ID, koewire.ChatItemKindSubagent).Subagent = &koewire.ChatSubagent{
								AgentID: child.ID, ToolUseID: tool.ToolUseID, SubagentType: typ, Description: koewire.OptString(child.Description), Running: true,
							}
						}
					}
				}
			}
			if peers := l.Message.Content.peerMessages(); len(peers) > 0 {
				for i, p := range peers {
					if p.Body == "" {
						continue
					}
					id := ItemID(l.UUID, i)
					add(id, koewire.ChatItemKindPeer).Peer = &koewire.ChatPeer{MessageID: id, Text: p.Body, PeerKind: p.peerKind(),
						SessionName: koewire.OptString(p.PeerName)}
				}
				continue
			}
			addTurn(l, l.ParentUUID)
		case "attachment":
			// A prompt written while the agent worked (isQueuedPrompt).
			addTurn(l, "")
		}
	}
	if len(items) > limit {
		items = items[len(items)-limit:]
	}
	return items
}

// historyTool is the tool item of a call, running until its result comes:
// its kind and its locations as the live chat shows them (thread.go, and
// the bounds and places of the session's).
func historyTool(e TranscriptEvent, cwd string) *koewire.ChatTool {
	tool := &koewire.ChatTool{ToolUseID: e.ToolUseID, Name: e.Tool, Input: provider.JSONObject(e.Input),
		State: koewire.ChatToolStateRunning, Kind: new(toolKind(e.Tool))}
	if locs := toolLocations(e.Tool, e.Input); len(locs) > 0 {
		tool.Locations = provider.ThreadLocations(locs, func(path string) string { return provider.RelPath(cwd, path) })
	}
	return tool
}

// historyOutput is the output a finished command shows, as the live chat
// shows it (provider.CommandOutput.Shown): what the line's toolUseResult
// says it printed (commandOutput), when the line is the result of that
// call alone; none for a call that is no command or that did not run.
func historyOutput(tool *koewire.ChatTool, result json.RawMessage, parts []userPart) *koewire.ToolOutput {
	if tool.Kind == nil || *tool.Kind != koewire.ChatToolKindExecute || tool.State == koewire.ChatToolStateDenied {
		return nil
	}
	results := 0
	for _, p := range parts {
		if p.result != nil {
			results++
		}
	}
	if results != 1 {
		result = nil
	}
	return commandOutput(tool.Name, result).Shown()
}

// toolState is the state a tool's result leaves its call in.
func toolState(r *toolResult) koewire.ChatToolState {
	switch {
	case r.rejected():
		return koewire.ChatToolStateDenied
	case r.isError:
		return koewire.ChatToolStateFailed
	}
	return koewire.ChatToolStateSucceeded
}

// ParseTurn is one line as a turn, or false for anything that is not a
// visible user/assistant text: meta lines, subagent sidechains, the summary
// /compact writes, tool calls and results, thinking blocks, slash-command
// wrappers and interruptions.
func ParseTurn(line []byte) (Turn, bool) {
	l, ok := decodeLine(line)
	if !ok {
		return Turn{}, false
	}
	return l.turn()
}

// turn is the line as a turn (ParseTurn).
func (l *transcriptLine) turn() (Turn, bool) {
	role := TurnRole(l.Type)
	queued := l.isQueuedPrompt()
	var content messageContent
	if queued {
		// Written while the agent worked: a prompt like any other.
		role, content = TurnUser, decodeContent(l.Attachment.Prompt)
	} else if l.Message != nil {
		content = l.Message.Content
	}
	if (role != TurnUser && role != TurnAssistant) || l.IsMeta || l.IsSidechain || l.isCompactionSummary() || (l.Message == nil && !queued) {
		return Turn{}, false
	}
	body, ok := content.joinedText("\n")
	if !ok {
		return Turn{}, false
	}
	turn := Turn{Role: role, UUID: l.UUID}
	if ts, ok := parseTimestamp(l.Timestamp); ok {
		turn.Timestamp = ts
	}
	if role == TurnUser {
		body = UnwrapPasted(body)
		// Before the CLI's tags are dropped: the wording before the tag
		// may go away.
		if peers := deliveredPeerMessages(body); len(peers) > 0 {
			var texts []string
			for _, p := range peers {
				if p.Body != "" {
					texts = append(texts, p.Body)
				}
			}
			if len(texts) == 0 {
				return Turn{}, false
			}
			turn.Role, turn.Text, turn.PeerKind, turn.PeerName = TurnPeer, strings.Join(texts, "\n\n"), peers[0].peerKind(), peers[0].PeerName
			return turn, true
		}
		if isChannelText(body) {
			return Turn{}, false
		}
		if kind, text, from := injectedPrompt(body); kind != injectedNone {
			turn.Role, turn.Text, turn.PeerKind, turn.PeerName = TurnPeer, text, injectedSender(kind), from
			return turn, true
		}
	}
	trimmed := strings.TrimSpace(body)
	if trimmed == "" || cliTagged(trimmed) || strings.HasPrefix(trimmed, "[Request interrupted") {
		return Turn{}, false
	}
	turn.Text = trimmed
	return turn, true
}

// cliTag is one of the tags the CLI writes its own lines in
// (<command-name>, <local-command-stdout>, <system-reminder>, <bash-input>,
// <task-notification>…): lower case, with a '-' or '_' in its name.
var cliTag = regexp.MustCompile(`^<([a-z][a-z0-9]*(?:[-_][a-z0-9]+)+)(/?)>`)

// cliTagged tells whether a line is the CLI's own, not a prompt: it opens
// with one of its tags, closed in it. A prompt the user wrote that starts
// with "<" («<div> no se pinta») is not.
func cliTagged(text string) bool {
	m := cliTag.FindStringSubmatch(text)
	return m != nil && (m[2] == "/" || strings.Contains(text, "</"+m[1]+">"))
}

// injectedSender is who a prompt the user did not write is shown from; the
// client names it.
func injectedSender(kind injectedKind) koewire.ChatPeerKind {
	switch kind {
	case injectedLegacyKoe:
		return koewire.ChatPeerKindKoe
	case injectedApp:
		return koewire.ChatPeerKindApp
	case injectedTaskNotification:
		return koewire.ChatPeerKindBackgroundTask
	case injectedSession:
		return koewire.ChatPeerKindSession
	}
	return ""
}

// childLaunch reads the same result from PostToolUse and the transcript.
func childLaunch(raw json.RawMessage) *provider.BackgroundTask {
	var result struct {
		AgentID     string `json:"agentId"`
		Status      string `json:"status"`
		Description string `json:"description"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Status != "async_launched" || result.AgentID == "" {
		return nil
	}
	return &provider.BackgroundTask{ID: result.AgentID, Kind: "subagent", Description: result.Description}
}
