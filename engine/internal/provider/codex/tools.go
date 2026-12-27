// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"encoding/json"
	"strings"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/wire/koewire"
)

// The translation of tool items and file changes, without state: the live
// chat (events.go) and the history (history.go) share it.

// isToolItem tells whether a thread item of type typ is a tool call: the
// ones toolOf and toolResult translate.
func isToolItem(typ string) bool {
	switch typ {
	case protocol.ThreadItemTypeCommandExecution, protocol.ThreadItemTypeFileChange, protocol.ThreadItemTypeMcpToolCall,
		protocol.ThreadItemTypeWebSearch, protocol.ThreadItemTypeDynamicToolCall:
		return true
	}
	return false
}

// mcpTool is the engine's name of an MCP tool.
func mcpTool(server, tool string) string { return mcpToolPrefix + server + "__" + tool }

// toolOf is a tool item's id, the engine's name of its tool and its input.
func toolOf(item protocol.ThreadItem, rel func(string) string) (id, name string, input json.RawMessage, ok bool) {
	switch item.Type {
	case protocol.ThreadItemTypeCommandExecution:
		c, ok := item.AsCommandExecutionThreadItem()
		if !ok {
			return "", "", nil, false
		}
		input, _ = json.Marshal(map[string]string{"command": c.Command, "cwd": string(c.Cwd)})
		return c.ID, ToolCommand, input, true
	case protocol.ThreadItemTypeFileChange:
		f, ok := item.AsFileChangeThreadItem()
		if !ok {
			return "", "", nil, false
		}
		type change struct {
			Path string `json:"path"`
			Kind string `json:"kind"`
		}
		changes := make([]change, 0, len(f.Changes))
		for _, c := range f.Changes {
			changes = append(changes, change{Path: rel(c.Path), Kind: c.Kind.Type})
		}
		input, _ = json.Marshal(map[string]any{"changes": changes})
		return f.ID, ToolFileChange, input, true
	case protocol.ThreadItemTypeMcpToolCall:
		c, ok := item.AsMcpToolCallThreadItem()
		if !ok {
			return "", "", nil, false
		}
		return c.ID, mcpTool(c.Server, c.Tool), rawOrNull(c.Arguments), true
	case protocol.ThreadItemTypeWebSearch:
		w, ok := item.AsWebSearchThreadItem()
		if !ok {
			return "", "", nil, false
		}
		input, _ = json.Marshal(map[string]string{"query": w.Query})
		return w.ID, ToolWebSearch, input, true
	case protocol.ThreadItemTypeDynamicToolCall:
		d, ok := item.AsDynamicToolCallThreadItem()
		if !ok {
			return "", "", nil, false
		}
		name := d.Tool
		if d.Namespace != nil && *d.Namespace != "" {
			name = *d.Namespace + "__" + d.Tool
		}
		return d.ID, name, rawOrNull(d.Arguments), true
	}
	return "", "", nil, false
}

func rawOrNull(r json.RawMessage) json.RawMessage {
	if len(r) == 0 {
		return json.RawMessage("null")
	}
	return r
}

// toolResult is a completed tool item's output and whether it succeeded.
func toolResult(item protocol.ThreadItem) (json.RawMessage, bool) {
	str := func(s string) json.RawMessage {
		b, _ := json.Marshal(s)
		return b
	}
	switch item.Type {
	case protocol.ThreadItemTypeCommandExecution:
		c, _ := item.AsCommandExecutionThreadItem()
		out := ""
		if c.AggregatedOutput != nil {
			out = *c.AggregatedOutput
		}
		ok := c.Status == protocol.CommandExecutionStatusCompleted && (c.ExitCode == nil || *c.ExitCode == 0)
		return str(out), ok
	case protocol.ThreadItemTypeFileChange:
		f, _ := item.AsFileChangeThreadItem()
		var b strings.Builder
		for _, c := range f.Changes {
			b.WriteString(c.Diff)
		}
		return str(b.String()), f.Status == protocol.PatchApplyStatusCompleted
	case protocol.ThreadItemTypeMcpToolCall:
		c, _ := item.AsMcpToolCallThreadItem()
		if c.Error != nil {
			return str(c.Error.Message), false
		}
		if c.Result != nil {
			b, _ := json.Marshal(c.Result.Content)
			return b, c.Status == protocol.McpToolCallStatusCompleted
		}
		return json.RawMessage("null"), c.Status == protocol.McpToolCallStatusCompleted
	case protocol.ThreadItemTypeWebSearch:
		w, _ := item.AsWebSearchThreadItem()
		b, _ := json.Marshal(w.Action)
		return rawOrNull(b), true
	case protocol.ThreadItemTypeDynamicToolCall:
		d, _ := item.AsDynamicToolCallThreadItem()
		b, _ := json.Marshal(d.ContentItems)
		ok := d.Status == protocol.DynamicToolCallStatusCompleted
		if d.Success != nil {
			ok = *d.Success
		}
		return rawOrNull(b), ok
	}
	return json.RawMessage("null"), false
}

// files is files_modified of a file change: each path (relative to the
// session's folder), its kind as git names it and its line counts.
func (m *mapper) files(changes []protocol.FileUpdateChange) []koewire.FileChange {
	out := make([]koewire.FileChange, 0, len(changes))
	for _, c := range changes {
		fc := koewire.FileChange{Path: m.rel(c.Path), Status: "modified"}
		lines := diffLines(c.Diff)
		switch c.Kind.Type {
		case protocol.PatchChangeKindTypeAdd:
			fc.Status, fc.Additions = "added", lines
		case protocol.PatchChangeKindTypeDelete:
			fc.Status, fc.Deletions = "deleted", lines
		default:
			if k, ok := c.Kind.AsUpdatePatchChangeKind(); ok && k.MovePath != nil && *k.MovePath != "" {
				fc.Status, fc.Path = "renamed", m.rel(*k.MovePath)
			}
			fc.Additions, fc.Deletions = unifiedCounts(c.Diff)
		}
		out = append(out, fc)
	}
	return out
}

// diffLines is the number of lines of a whole file's content (an added or
// deleted file's diff is its content).
func diffLines(s string) int64 {
	if s == "" {
		return 0
	}
	n := int64(strings.Count(s, "\n"))
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// unifiedCounts is the lines a unified diff adds and deletes.
func unifiedCounts(diff string) (add, del int64) {
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			add++
		case strings.HasPrefix(line, "-"):
			del++
		}
	}
	return add, del
}

// rel is path relative to the session's folder when it is inside it.
func (m *mapper) rel(path string) string { return provider.RelPath(m.cwd, path) }
