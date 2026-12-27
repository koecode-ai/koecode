// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"encoding/json"

	"koecode.ai/engine/internal/provider"
)

// Turn is the one record of a session's turn in progress, for a provider
// that runs an agent server of its own: whether a turn is open (and the
// agent's id for it, when the agent gives one), the replies not handed yet,
// the tools started and not finished, in the order they started, and the
// subagents running. The provider keeps nothing of that state anywhere
// else, so the chat's events and the end of the turn read the same record.
//
// End and EndMain share one sequence: the replies still open
// are handed with what came, the provider's own closing events follow, the
// tools still open finish as failed in the order they started, the
// children stop only on a full end, and then the turn's end is reported once.
//
// D is the provider's own data about each tool (its kind, the files it
// touches): it travels with the tool so that the provider keeps no second
// record of open or finished tools.
//
// It has no lock: it is used under its mapper's.
type Turn[D any] struct {
	// Replies are the replies not handed yet.
	Replies *Replies
	// Subagents are the session's subagents.
	Subagents Subagents

	open bool
	id   string
	// tools are the tools open, in the order they started.
	tools []*Tool[D]
	// finished are the ids of the tools over: a late or repeated end of
	// one reports nothing.
	finished *Recent[string, bool]
	max      int
}

// Tool is one tool started and not finished. The provider may update its
// name, input and approval while it runs (an agent that tells them in
// pieces); its id and subagent are fixed.
type Tool[D any] struct {
	ID    string
	Name  string
	Input json.RawMessage
	// Sub is the subagent that runs it, "" for the session's own.
	Sub string
	// Approval is how the engine approved it on its own ("" when it did
	// not).
	Approval provider.Approval
	// Data is the provider's own about the tool.
	Data D
}

// NewTurn is an empty record (no turn open) that remembers the last max
// ids of replies handed and of tools finished.
func NewTurn[D any](max int) *Turn[D] {
	t := &Turn[D]{max: max}
	t.Reset()
	return t
}

// Reset forgets everything (the session follows another conversation):
// no turn is open, and no reply, tool or subagent is known.
func (t *Turn[D]) Reset() {
	t.open, t.id = false, ""
	t.Replies = NewReplies(t.max)
	t.Subagents.Reset()
	t.tools = nil
	t.finished = NewRecent[string, bool](t.max)
}

// Open opens the turn: the agent began one, id the agent's id for it (""
// when the agent gives none, or keeps the one known). It tells whether the
// turn began now (it was not open): processing_started is the provider's
// to send then.
func (t *Turn[D]) Open(id string) (began bool) {
	if id != "" {
		t.id = id
	}
	if t.open {
		return false
	}
	t.open = true
	return true
}

// IsOpen tells whether a turn is open.
func (t *Turn[D]) IsOpen() bool { return t.open }

// ID is the open turn's id, "" when none is open or the agent gave none.
func (t *Turn[D]) ID() string { return t.id }

// StartTool records tool id as started, in the last place of the order.
// It returns the tool, and false (with nil) when id is "", already open or
// already finished: the agent told its start again or late.
func (t *Turn[D]) StartTool(id, name string, input json.RawMessage, sub string, approval provider.Approval, data D) (*Tool[D], bool) {
	if id == "" || t.Tool(id) != nil || t.finished.Has(id) {
		return nil, false
	}
	x := &Tool[D]{ID: id, Name: name, Input: input, Sub: sub, Approval: approval, Data: data}
	t.tools = append(t.tools, x)
	return x, true
}

// Tool is open tool id, nil when it is not open.
func (t *Turn[D]) Tool(id string) *Tool[D] {
	for _, x := range t.tools {
		if x.ID == id {
			return x
		}
	}
	return nil
}

// Tools are the open tools, in the order they started.
func (t *Turn[D]) Tools() []*Tool[D] { return append([]*Tool[D](nil), t.tools...) }

// HasTools tells whether a tool is open.
func (t *Turn[D]) HasTools() bool { return len(t.tools) > 0 }

// Finished tells whether tool id is over: its events are late.
func (t *Turn[D]) Finished(id string) bool { return t.finished.Has(id) }

// FinishTool records that tool id is over, and returns it as it was open;
// nil when it was not (finished before, or never started). The provider
// reports its end.
func (t *Turn[D]) FinishTool(id string) *Tool[D] {
	if id == "" {
		return nil
	}
	var x *Tool[D]
	for i, o := range t.tools {
		if o.ID == id {
			x = o
			t.tools = append(t.tools[:i:i], t.tools[i+1:]...)
			break
		}
	}
	t.finished.Set(id, true)
	return x
}

// FailTools finishes as failed the open tools of subagent sub, in the
// order they started: the subagent's own turn ended with them open.
func (t *Turn[D]) FailTools(sub string) []provider.Event {
	return t.failTools(func(x *Tool[D]) bool { return x.Sub == sub })
}

// failTools finishes as failed, in the order they started, the open tools
// that match.
func (t *Turn[D]) failTools(match func(*Tool[D]) bool) []provider.Event {
	var out []provider.Event
	for _, x := range t.Tools() {
		if !match(x) {
			continue
		}
		t.FinishTool(x.ID)
		out = append(out, provider.Event{Kind: provider.EvToolFinished, Tool: x.Name, ToolUseID: x.ID, Input: x.Input,
			SubagentID: x.Sub, Success: false, Approval: x.Approval})
	}
	return out
}

// End is the end of the open turn, the one sequence every provider ends
// a turn with:
//
//  1. the replies still open, handed with what came;
//  2. closing (when not nil): the provider's own events of the end (the
//     files a turn modified, the error it ended with);
//  3. every tool still open, finished as failed, in the order they started;
//  4. every subagent still running, stopped;
//  5. end, the turn's end (processing_finished, or turn_interrupted), with
//     the fields the provider gives it.
//
// When no turn is open it returns nothing and closing is not called: an
// agent that tells the end of its turn twice ends it once.
func (t *Turn[D]) End(closing func() []provider.Event, end provider.Event) []provider.Event {
	return t.end(closing, end, false)
}

// EndMain ends only the parent execution. A child thread or session has
// its own end event and can keep running tools between parent turns.
func (t *Turn[D]) EndMain(closing func() []provider.Event, end provider.Event) []provider.Event {
	return t.end(closing, end, true)
}

func (t *Turn[D]) end(closing func() []provider.Event, end provider.Event, mainOnly bool) []provider.Event {
	if !t.open {
		return nil
	}
	t.open, t.id = false, ""
	out := t.Replies.CloseAll()
	if closing != nil {
		out = append(out, closing()...)
	}
	if mainOnly {
		out = append(out, t.FailTools("")...)
	} else {
		out = append(out, t.CloseChildrenAndTools()...)
	}
	return append(out, end)
}

// CloseChildrenAndTools also covers a server lost between parent turns.
func (t *Turn[D]) CloseChildrenAndTools() []provider.Event {
	out := t.failTools(func(*Tool[D]) bool { return true })
	return append(out, t.Subagents.StopAll()...)
}
