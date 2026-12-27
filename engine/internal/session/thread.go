// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The work thread of the chat (../protocol/schema/koewire/README.md, «Chat»): what the
// session adds to a tool call's item (its kind, locations, diff, output
// and duration), the agent's plan and its thinking. Every provider reports
// them with the same events (provider.EvToolUpdated, EvPlan, EvThought and
// the fields of the tool events); nothing here depends on which provider
// or agent the session runs.

// maxToolStarts is how many running calls the session times at once
// (liveSession.toolStarts): past it the oldest start goes, and that call's
// duration is 0 unless its agent gives one. The bounds of the items
// themselves are provider's (provider.MaxToolLocations and the rest), the
// same for a provider's history.
const maxToolStarts = 1024

// threadState is the part of the work thread that follows the session's
// turns, under liveSession.mu.
type threadState struct {
	// turns counts the turns the session opened (send): a plan belongs to
	// the turn it came in, or, between turns, to the last one.
	turns int64
	// planID is the item of the plan of turn planTurn, "" for none yet.
	planID   string
	planTurn int64
	// thought is the open stretch of thinking, nil when none is.
	thought *openThought
	// closedThought is the item of the stretch closed last, "" for none: a
	// part that would close it again tells nothing.
	closedThought string
}

// openThought is a stretch of the agent's thinking not closed yet.
type openThought struct {
	item  koewire.ChatItem
	text  strings.Builder
	start time.Time
}

// add appends a part to the stretch, within provider.MaxThoughtBytes (cut
// at a character's start).
func (t *openThought) add(part string) {
	room := provider.MaxThoughtBytes - t.text.Len()
	if room <= 0 {
		return
	}
	t.text.WriteString(provider.CutUTF8(part, room))
}

// startsThread reports whether ev is something the agent's main thread did
// that ends a stretch of thinking: a reply, a tool call, a plan, a request,
// a turn's start or end. The engine's own reports (usage, notifications,
// the launch, a dialog…) are not.
func startsThread(ev provider.Event) bool {
	if ev.SubagentID != "" {
		return false
	}
	switch ev.Kind {
	case provider.EvResponse, provider.EvToolStarted, provider.EvToolUpdated, provider.EvToolFinished,
		provider.EvPermissionRequested, provider.EvPermissionDenied, provider.EvPlan, provider.EvFilesModified,
		provider.EvSubagentStarted, provider.EvPeerMessage, provider.EvPromptSubmitted, provider.EvPromptAbsorbed,
		provider.EvProcessingStarted, provider.EvProcessingFinished, provider.EvBackgroundTurnStarted,
		provider.EvFailed, provider.EvStarted, provider.EvEnded, provider.EvTurnInterrupted,
		provider.EvToolRejected, provider.EvCompactingStarted:
		return true
	}
	return false
}

// thought takes a part of the main thread's thinking (EvThought): it opens
// a stretch, published at once, or joins the open one; a part that closes
// the stretch publishes it whole with its duration. A part that closes the
// stretch the session closed last (the session closed it first, with the
// main thread's next event) is late: nothing, the item keeps its text and
// duration.
func (l *liveSession) thought(ev provider.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.thread.thought
	opened := t == nil
	if opened && ev.ThoughtDone && ev.ID != "" && ev.ID == l.thread.closedThought {
		return
	}
	if opened {
		t = &openThought{item: l.item(ev.ID, koewire.ChatItemKindThought, ev.Time), start: l.m.cfg.Now()}
		l.thread.thought = t
	}
	t.add(ev.Text)
	if ev.ThoughtDone {
		it, _ := l.closeThoughtLocked(ev.Duration)
		l.m.publishChat(it)
		return
	}
	if opened {
		it := t.item
		it.Thought = &koewire.ChatThought{Text: t.text.String()}
		l.m.publishChat(it)
	}
}

// closeThought closes the open stretch of thinking, if any, and publishes
// its item with its duration.
func (l *liveSession) closeThought() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if it, ok := l.closeThoughtLocked(nil); ok {
		l.m.publishChat(it)
	}
}

// closeThoughtLocked closes the open stretch of thinking and returns its
// item, with the agent's duration when not nil, else the engine's time
// since its first part; false when none is open. Under l.mu.
func (l *liveSession) closeThoughtLocked(agent *time.Duration) (koewire.ChatItem, bool) {
	t := l.thread.thought
	if t == nil {
		return koewire.ChatItem{}, false
	}
	l.thread.thought = nil
	l.thread.closedThought = t.item.ID
	d := l.m.cfg.Now().Sub(t.start)
	if agent != nil {
		d = *agent
	}
	it := t.item
	it.Thought = &koewire.ChatThought{Text: t.text.String(), DurationMs: new(max(d.Milliseconds(), 0))}
	return it, true
}

// plan publishes the main thread's plan (EvPlan): the item of the turn's
// plan, opened by its first one, with the entries replaced.
func (l *liveSession) plan(ev provider.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	th := &l.thread
	if th.planID == "" || th.planTurn != th.turns {
		th.planID, th.planTurn = ev.ID, th.turns
		if th.planID == "" {
			th.planID = ids.UUID()
		}
	}
	it := l.item(th.planID, koewire.ChatItemKindPlan, ev.Time)
	it.Plan = &koewire.ChatPlan{Entries: provider.ThreadPlan(ev.Plan)}
	l.m.publishChat(it)
}

// threadTool gives a tool item what ev tells of the call: its kind, its
// locations (through provider.RelPath, against the session's folder) and
// its diff. A field ev leaves empty keeps what the item has.
func (l *liveSession) threadTool(tool *koewire.ChatTool, ev provider.Event) {
	if ev.ToolKind != "" {
		tool.Kind = new(ev.ToolKind)
	}
	if ev.Locations != nil {
		tool.Locations = l.locations(ev.Locations)
	}
	if ev.Diff != nil {
		tool.Diff = ev.Diff
	}
}

// locations are a call's locations as the chat shows them
// (provider.ThreadLocations): each path relative to the session's folder
// when inside it, by the path the app gave it or by its real one, and
// absolute and clean otherwise (provider.RelPath).
func (l *liveSession) locations(in []koewire.ToolLocation) []koewire.ToolLocation {
	return provider.ThreadLocations(in, func(path string) string {
		p := provider.RelPath(l.cwd, path)
		if filepath.IsAbs(p) && l.realCwd != "" && l.realCwd != l.cwd {
			// An agent that goes by the folder's real path names its
			// files by it.
			if r := provider.RelPath(l.realCwd, path); r != "" && !filepath.IsAbs(r) {
				p = r
			}
		}
		return p
	})
}

// toolSeen starts timing the call of item id, at its first event (pump
// only).
func (l *liveSession) toolSeen(id string) {
	if _, ok := l.toolStarts[id]; ok {
		return
	}
	if l.toolStarts == nil {
		l.toolStarts = map[string]time.Time{}
	}
	if len(l.toolStarts) >= maxToolStarts {
		oldest, at := "", time.Time{}
		for k, t := range l.toolStarts {
			if oldest == "" || t.Before(at) {
				oldest, at = k, t
			}
		}
		delete(l.toolStarts, oldest)
	}
	l.toolStarts[id] = l.m.cfg.Now()
}

// finishTool gives the finished call of ev (EvToolFinished or
// EvPermissionDenied) its duration and, for a command that ran, its
// output (pump only).
func (l *liveSession) finishTool(tool *koewire.ChatTool, id string, ev provider.Event) {
	start, timed := l.toolStarts[id]
	delete(l.toolStarts, id)
	switch {
	case ev.Duration != nil:
		tool.DurationMs = new(max(ev.Duration.Milliseconds(), 0))
	case timed:
		tool.DurationMs = new(max(l.m.cfg.Now().Sub(start).Milliseconds(), 0))
	case tool.DurationMs == nil:
		// A call the session saw only now, or another report of a call
		// already timed (which keeps its duration).
		tool.DurationMs = new(int64(0))
	}
	if ev.Kind == provider.EvToolFinished && tool.Kind != nil && *tool.Kind == koewire.ChatToolKindExecute {
		tool.Output = ev.CommandOutput.Shown()
	}
}
