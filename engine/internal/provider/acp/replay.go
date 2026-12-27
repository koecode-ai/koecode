// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"strings"

	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// replaySink gets what a replay walk finds, numbered: each prompt (its
// key and its text, without the engine's context), each reply chunk (its
// reply's id and its text), each update of a tool call, each part of a
// stretch of thinking (the stretch's id and the part's text) and each plan
// (its id and its entries).
type replaySink interface {
	prompt(key, text string)
	reply(id, text string)
	tool(u protocol.ToolCallUpdate)
	thought(id, text string)
	plan(id string, entries []koewire.ChatPlanEntry)
}

// replayWalk walks the replay of session/load, the one translation of a
// replayed conversation into numbered prompts, replies, tool calls,
// thoughts and plans: the user's chunks are joined until something else
// comes, a prompt's text loses the engine's context (userText), an empty
// reply chunk is skipped (as live), a reply is named by numbering and a
// tool call splits the reply around it; a stretch of thinking and a plan
// are named as live. The live session's replay only counts (no sink), so
// its numbering goes on from it; the history reader builds its items from
// it.
type replayWalk struct {
	ids   numbering
	image bool
	user  strings.Builder
	sink  replaySink
}

// newReplayWalk walks the replay of conversation session into sink (nil:
// it only counts).
func newReplayWalk(session string, sink replaySink) *replayWalk {
	return &replayWalk{ids: newNumbering(session), sink: sink}
}

// update walks one replayed update. A stretch of thinking is numbered as
// live (endsThought ends it) and cuts no reply, as live.
func (w *replayWalk) update(u protocol.SessionUpdate) {
	if endsThought(u) {
		w.ids.endThought()
	}
	if c, ok := u.AsSessionUpdateUserMessageChunk(); ok {
		if _, ok := c.Content.AsContentBlockImage(); ok {
			w.image = true
		}
		w.user.WriteString(blockText(c.Content))
		return
	}
	w.endPrompt()
	if c, ok := u.AsSessionUpdateAgentMessageChunk(); ok {
		text := blockText(c.Content)
		if text == "" {
			return
		}
		id := w.ids.reply(messageID(c.MessageID))
		if w.sink != nil {
			w.sink.reply(id, text)
		}
		return
	}
	if tu, call, ok := toolCallUpdate(u); ok {
		if call {
			w.ids.tool()
		}
		if w.sink != nil {
			w.sink.tool(tu)
		}
		return
	}
	if c, ok := u.AsSessionUpdateAgentThoughtChunk(); ok {
		id := w.ids.thought()
		if w.sink != nil {
			w.sink.thought(id, blockText(c.Content))
		}
		return
	}
	if c, ok := u.AsSessionUpdatePlan(); ok && w.sink != nil {
		w.sink.plan(w.ids.plan(), planEntries(c.Entries))
	}
}

// end ends the walk (the prompt replayed last is numbered): the
// numbering as the replay left it.
func (w *replayWalk) end() numbering {
	w.endPrompt()
	return w.ids
}

// endPrompt numbers the prompt replayed so far, if any.
func (w *replayWalk) endPrompt() {
	text := userText(w.user.String())
	w.user.Reset()
	image := w.image
	w.image = false
	if text == "" && !image {
		return
	}
	key := w.ids.user(text)
	if w.sink != nil {
		w.sink.prompt(key, text)
	}
}
