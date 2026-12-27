// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"koecode.ai/engine/internal/linediff"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// toolView is what the chat shows of one tool_call or tool_call_update:
// the one translation of ACP's structured fields, which the live session
// and the history share (toolFields).
type toolView struct {
	// kind is the call's kind; "" when the update gives none (the earlier
	// one stays).
	kind koewire.ChatToolKind
	// locations are the files it works on, each path through
	// provider.RelPath (a file outside the folder absolute and clean); nil
	// when the update gives none (the earlier ones stay).
	locations []koewire.ToolLocation
	// diff is the update's first diff, bounded (linediff); nil when it has
	// none.
	diff *koewire.Diff
	// files are the files the update's diffs change, one per path, its
	// lines added and removed those of its hunks; nil when it has none.
	files []koewire.FileChange
	// content: the update gives the call's content (ACP replaces it whole
	// with every update that has it).
	content bool
	// terminal is the engine terminal the content embeds ("" when none).
	terminal string
	// text is the text of the content's text blocks, joined.
	text string
}

// toolFields translates update u of a call, for the session's folder cwd.
func toolFields(cwd string, u protocol.ToolCallUpdate) toolView {
	v := toolView{kind: toolKind(u.Kind), locations: toolLocations(cwd, u.Locations), content: u.Content != nil}
	for _, c := range u.Content {
		if d, ok := c.AsToolCallContentDiff(); ok {
			v.addDiff(cwd, d)
		}
		if t, ok := c.AsToolCallContentTerminal(); ok && t.TerminalID != "" {
			v.terminal = string(t.TerminalID)
		}
	}
	v.text = contentText(u.Content)
	return v
}

// toolCallUpdate is update u, a tool_call (call is true) or a
// tool_call_update, as one ToolCallUpdate: the one reading of a tool call's
// updates, live and in a replay. false when u is neither.
func toolCallUpdate(u protocol.SessionUpdate) (tu protocol.ToolCallUpdate, call, ok bool) {
	if c, ok := u.AsSessionUpdateToolCall(); ok {
		return protocol.ToolCallUpdate{
			ToolCallID: c.ToolCallID, Title: &c.Title, Kind: c.Kind, Status: c.Status,
			Content: c.Content, Locations: c.Locations, RawInput: c.RawInput, RawOutput: c.RawOutput, Name: c.Name,
		}, true, true
	}
	if c, ok := u.AsSessionUpdateToolCallUpdate(); ok {
		return protocol.ToolCallUpdate{
			ToolCallID: c.ToolCallID, Title: c.Title, Kind: c.Kind, Status: c.Status,
			Content: c.Content, Locations: c.Locations, RawInput: c.RawInput, RawOutput: c.RawOutput, Name: c.Name,
		}, false, true
	}
	return protocol.ToolCallUpdate{}, false, false
}

// toolFinished tells whether update u finishes its call: completed or
// failed.
func toolFinished(u protocol.ToolCallUpdate) bool {
	return u.Status != nil && (*u.Status == protocol.ToolCallStatusCompleted || *u.Status == protocol.ToolCallStatusFailed)
}

// addDiff adds diff block d: the first one is the view's diff; each one
// counts towards its file (a call may send several blocks of one file).
func (v *toolView) addDiff(cwd string, d protocol.ToolCallContentDiff) {
	path := provider.RelPath(cwd, d.Path)
	if path == "" {
		return
	}
	r := linediff.Compute(d.OldText, d.NewText)
	if v.diff == nil {
		v.diff = r.Diff(path)
	}
	for i := range v.files {
		if v.files[i].Path == path {
			v.files[i].Additions += int64(r.Additions)
			v.files[i].Deletions += int64(r.Deletions)
			return
		}
	}
	status := "modified"
	if r.IsNewFile {
		status = "added"
	}
	v.files = append(v.files, koewire.FileChange{Path: path, Status: status, Additions: int64(r.Additions), Deletions: int64(r.Deletions)})
}

// toolKind is the chat's kind of ACP kind k, the same set: a kind the
// engine does not know is other; none is "".
func toolKind(k *protocol.ToolKind) koewire.ChatToolKind {
	if k == nil || *k == "" {
		return ""
	}
	switch kind := koewire.ChatToolKind(*k); kind {
	case koewire.ChatToolKindRead, koewire.ChatToolKindEdit, koewire.ChatToolKindDelete, koewire.ChatToolKindMove, koewire.ChatToolKindSearch,
		koewire.ChatToolKindExecute, koewire.ChatToolKindThink, koewire.ChatToolKindFetch, koewire.ChatToolKindSwitchMode, koewire.ChatToolKindOther:
		return kind
	}
	return koewire.ChatToolKindOther
}

// toolLocations are ACP locations ls as the chat's, each path through
// provider.RelPath for cwd; a path it cannot place is left out. nil when ls
// is (the update gives none); empty, not nil, when ls is empty.
func toolLocations(cwd string, ls []protocol.ToolCallLocation) []koewire.ToolLocation {
	if ls == nil {
		return nil
	}
	out := make([]koewire.ToolLocation, 0, len(ls))
	for _, l := range ls {
		p := provider.RelPath(cwd, l.Path)
		if p == "" {
			continue
		}
		loc := koewire.ToolLocation{Path: p}
		if l.Line != nil {
			loc.Line = new(*l.Line)
		}
		out = append(out, loc)
	}
	return out
}

// mergeFiles is files with the ones changed replacing those of the same
// path (a later update of a call gives its diffs again, whole), the new
// ones added in order.
func mergeFiles(files, changed []koewire.FileChange) []koewire.FileChange {
	for _, c := range changed {
		replaced := false
		for i := range files {
			if files[i].Path == c.Path {
				files[i], replaced = c, true
				break
			}
		}
		if !replaced {
			files = append(files, c)
		}
	}
	return files
}

// planEntries are the chat's entries of ACP plan entries es, in order,
// with their content, status and priority as the agent gave them.
func planEntries(es []protocol.PlanEntry) []koewire.ChatPlanEntry {
	out := make([]koewire.ChatPlanEntry, 0, len(es))
	for _, e := range es {
		entry := koewire.ChatPlanEntry{Content: e.Content, Status: koewire.ChatPlanEntryStatus(e.Status)}
		if e.Priority != "" {
			entry.Priority = new(koewire.ChatPlanEntryPriority(e.Priority))
		}
		out = append(out, entry)
	}
	return out
}

// endsThought tells whether update u ends a stretch of the agent's
// thinking: a message (the agent's or the user's), a tool call or its
// update, or a plan. The rest (usage, modes, commands…) comes at any time
// and ends none. The live mapper and the replay walk both go by it, so a
// conversation's thoughts are numbered the same in both.
func endsThought(u protocol.SessionUpdate) bool {
	switch u.SessionUpdate {
	case protocol.SessionUpdateSessionUpdateAgentMessageChunk, protocol.SessionUpdateSessionUpdateUserMessageChunk,
		protocol.SessionUpdateSessionUpdateToolCall, protocol.SessionUpdateSessionUpdateToolCallUpdate,
		protocol.SessionUpdateSessionUpdatePlan:
		return true
	}
	return false
}
