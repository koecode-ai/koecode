// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// The work thread of Codex's chat: what a call does, the files it works
// on, what a command printed, how long a call took, what the agent
// thought and its plan, read from the structured fields of Codex's thread
// items and turn/plan/updated. The live chat (events.go) and the history
// (history.go) read an item with these same functions, so a call is the
// same in both.

// toolKind is Codex's one table of what its tool items do: a command
// executes, a file change edits, a web search fetches; any other tool item
// (an MCP tool, a dynamic tool) is other.
func toolKind(typ string) koewire.ChatToolKind {
	switch typ {
	case protocol.ThreadItemTypeCommandExecution:
		return koewire.ChatToolKindExecute
	case protocol.ThreadItemTypeFileChange:
		return koewire.ChatToolKindEdit
	case protocol.ThreadItemTypeWebSearch:
		return koewire.ChatToolKindFetch
	}
	return koewire.ChatToolKindOther
}

// toolLocations are the paths a tool item works on, as Codex gave them:
// each file a file change touches (a moved file's new path too), and a
// command's working folder when it is not the session's own (rel, the
// path as the chat shows it, gives "." for that one: naming it would tell
// nothing). Every other item names none. nil when there is none.
func toolLocations(item protocol.ThreadItem, rel func(string) string) []koewire.ToolLocation {
	var out []koewire.ToolLocation
	add := func(path string) {
		if path != "" {
			out = append(out, koewire.ToolLocation{Path: path})
		}
	}
	switch item.Type {
	case protocol.ThreadItemTypeCommandExecution:
		if c, ok := item.AsCommandExecutionThreadItem(); ok {
			if cwd := string(c.Cwd); cwd != "" && rel(cwd) != "." {
				add(cwd)
			}
		}
	case protocol.ThreadItemTypeFileChange:
		if f, ok := item.AsFileChangeThreadItem(); ok {
			for _, c := range f.Changes {
				add(c.Path)
				if k, ok := c.Kind.AsUpdatePatchChangeKind(); ok && k.MovePath != nil {
					add(*k.MovePath)
				}
			}
		}
	}
	return out
}

// commandOutput is what a finished command printed: its aggregatedOutput
// (stdout and stderr, as Codex joined them), whole, and its exitCode, when
// Codex gave it. The session cuts its tail (provider.OutputTail); nothing
// is read from the text. nil for any other item.
func commandOutput(item protocol.ThreadItem) *provider.CommandOutput {
	c, ok := item.AsCommandExecutionThreadItem()
	if !ok {
		return nil
	}
	out := &provider.CommandOutput{ExitCode: c.ExitCode}
	if c.AggregatedOutput != nil {
		out.Text = *c.AggregatedOutput
	}
	return out
}

// toolDuration is how long a tool item ran as Codex measured it: the
// durationMs of a command, an MCP tool or a dynamic tool. nil when Codex
// gave none (the session then measures the call with its own clock), and
// for a negative one.
func toolDuration(item protocol.ThreadItem) *time.Duration {
	var ms *int64
	switch item.Type {
	case protocol.ThreadItemTypeCommandExecution:
		c, _ := item.AsCommandExecutionThreadItem()
		ms = c.DurationMs
	case protocol.ThreadItemTypeMcpToolCall:
		c, _ := item.AsMcpToolCallThreadItem()
		ms = c.DurationMs
	case protocol.ThreadItemTypeDynamicToolCall:
		d, _ := item.AsDynamicToolCallThreadItem()
		ms = d.DurationMs
	}
	if ms == nil || *ms < 0 {
		return nil
	}
	return new(time.Duration(*ms) * time.Millisecond)
}

// reasoningText is what a reasoning item shows of the agent's thinking:
// its summary, its parts as paragraphs. Codex's raw reasoning (content) is
// not shown; with no summary (Codex keeps it, or the model gave none) the
// text is empty.
func reasoningText(r protocol.ReasoningThreadItem) string {
	return provider.CutUTF8(strings.Join(r.Summary, "\n\n"), provider.MaxThoughtBytes)
}

// thoughtDuration is how long a reasoning item took by Codex's times of
// its start and its end (ms); nil when they make no span.
func thoughtDuration(start, end int64) *time.Duration {
	if end < start {
		return nil
	}
	return new(time.Duration(end-start) * time.Millisecond)
}

// planID is the id of the plan item of turn: one per turn, the same for
// every update of its plan, another in the next turn. "" when the turn is
// not named (the session then names the item).
func planID(turn string) string {
	if turn == "" {
		return ""
	}
	return turn + "#plan"
}

// turnPlan is the plan of turn/plan/updated as the chat shows it: each
// step's text and status (an unknown status is pending); Codex gives no
// priority, and a step with no text is left out. The session bounds it.
func turnPlan(steps []protocol.TurnPlanStep) []koewire.ChatPlanEntry {
	out := make([]koewire.ChatPlanEntry, 0, len(steps))
	for _, st := range steps {
		if strings.TrimSpace(st.Step) == "" {
			continue
		}
		e := koewire.ChatPlanEntry{Content: st.Step, Status: koewire.ChatPlanEntryStatusPending}
		switch st.Status {
		case protocol.TurnPlanStepStatusInProgress:
			e.Status = koewire.ChatPlanEntryStatusInProgress
		case protocol.TurnPlanStepStatusCompleted:
			e.Status = koewire.ChatPlanEntryStatusCompleted
		}
		out = append(out, e)
	}
	return out
}
