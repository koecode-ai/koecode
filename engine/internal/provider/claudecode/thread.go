// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The work thread of Claude Code's chat: what a call does, the files it
// works on, what a command printed and the agent's plan, read from the
// CLI's tool names and the structured fields of their input and result.
// The live chat (the hooks, through tuihooks.Translation) and the history
// (ParseHistory) read a call with these same functions, so a call is the
// same in both.

// toolKinds is Claude Code's one table of what its tools do; any other
// tool (an MCP server's, a subagent's Agent call, …) is other.
var toolKinds = map[string]koewire.ChatToolKind{
	"Read":         koewire.ChatToolKindRead,
	"Edit":         koewire.ChatToolKindEdit,
	"Write":        koewire.ChatToolKindEdit,
	"MultiEdit":    koewire.ChatToolKindEdit,
	"NotebookEdit": koewire.ChatToolKindEdit,
	"Grep":         koewire.ChatToolKindSearch,
	"Glob":         koewire.ChatToolKindSearch,
	"Bash":         koewire.ChatToolKindExecute,
	"WebFetch":     koewire.ChatToolKindFetch,
	"WebSearch":    koewire.ChatToolKindFetch,
}

// toolKind is what a call of tool does (toolKinds).
func toolKind(tool string) koewire.ChatToolKind {
	if k, ok := toolKinds[tool]; ok {
		return k
	}
	return koewire.ChatToolKindOther
}

// toolLocations are the files a call of one of the CLI's file tools (a
// read, an edit or a search) works on: the file_path, notebook_path or path
// of its input, as the CLI gave it. Bash, the web tools and any other tool
// name none: their input says nothing structured of a file.
func toolLocations(tool string, input json.RawMessage) []koewire.ToolLocation {
	switch toolKind(tool) {
	case koewire.ChatToolKindRead, koewire.ChatToolKindEdit, koewire.ChatToolKindSearch:
	default:
		return nil
	}
	var in struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Path         string `json:"path"`
	}
	if len(input) == 0 || json.Unmarshal(input, &in) != nil {
		return nil
	}
	var out []koewire.ToolLocation
	for _, p := range []string{in.FilePath, in.NotebookPath, in.Path} {
		if p != "" {
			out = append(out, koewire.ToolLocation{Path: p})
		}
	}
	return out
}

// commandOutput is what a finished Bash call printed: the stdout and the
// stderr of its result (the hook's tool_response, the transcript's
// toolUseResult), whole, stdout first. The CLI gives no exit status in a
// structured field, so there is none, and nothing is read from the text.
// nil for any other tool, or a result without either field (a failed
// call's, which is the CLI's error text).
func commandOutput(tool string, result json.RawMessage) *provider.CommandOutput {
	if toolKind(tool) != koewire.ChatToolKindExecute || len(result) == 0 {
		return nil
	}
	var r struct {
		Stdout *string `json:"stdout"`
		Stderr *string `json:"stderr"`
	}
	if json.Unmarshal(result, &r) != nil || (r.Stdout == nil && r.Stderr == nil) {
		return nil
	}
	var text strings.Builder
	if r.Stdout != nil {
		text.WriteString(*r.Stdout)
	}
	if r.Stderr != nil && *r.Stderr != "" {
		if text.Len() > 0 && !strings.HasSuffix(text.String(), "\n") {
			text.WriteByte('\n')
		}
		text.WriteString(*r.Stderr)
	}
	return &provider.CommandOutput{Text: text.String()}
}

// todoWriteTool is the CLI's to-do list, which is the agent's plan.
const todoWriteTool = "TodoWrite"

// todoPlan reads a TodoWrite call as the turn's plan (ok for that tool
// alone): its input's todos, each one's content, status and, when it has
// one, priority (activeForm, the form shown while it runs, is not the
// plan's). An unknown status is pending, an unknown priority none, and a
// todo without content is left out. nil entries when the input does not
// read as a list of todos.
func todoPlan(tool string, input json.RawMessage) ([]koewire.ChatPlanEntry, bool) {
	if tool != todoWriteTool {
		return nil, false
	}
	var in struct {
		Todos []struct {
			Content  string `json:"content"`
			Status   string `json:"status"`
			Priority string `json:"priority"`
		} `json:"todos"`
	}
	if json.Unmarshal(input, &in) != nil || in.Todos == nil {
		return nil, true
	}
	entries := make([]koewire.ChatPlanEntry, 0, len(in.Todos))
	for _, td := range in.Todos {
		if strings.TrimSpace(td.Content) == "" {
			continue
		}
		e := koewire.ChatPlanEntry{Content: td.Content, Status: koewire.ChatPlanEntryStatusPending}
		switch s := koewire.ChatPlanEntryStatus(td.Status); s {
		case koewire.ChatPlanEntryStatusInProgress, koewire.ChatPlanEntryStatusCompleted:
			e.Status = s
		}
		switch p := koewire.ChatPlanEntryPriority(td.Priority); p {
		case koewire.ChatPlanEntryPriorityHigh, koewire.ChatPlanEntryPriorityMedium, koewire.ChatPlanEntryPriorityLow:
			e.Priority = new(p)
		}
		entries = append(entries, e)
	}
	return entries, true
}
