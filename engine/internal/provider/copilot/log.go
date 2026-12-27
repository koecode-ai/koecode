// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"encoding/json"
	"strings"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// record keeps the runtime's identifiers separate. RequestID names a
// decision, ToolCallID names the invocation it belongs to.
type record struct {
	Type, ID  string
	Timestamp time.Time
	Data      struct {
		Content, Delivery, Model, ChosenModel string
		ToolCallID, RequestID                 string
		Reason, Message                       string
		PermissionRequest                     struct{ ToolCallID string }
		Result                                struct{ Kind string }
		StatusCode                            int
		Usage                                 struct {
			Model                                                        string
			InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens *int
		}
	}
}

func parseRecord(line []byte, since time.Time) []record {
	var r record
	if json.Unmarshal(line, &r) != nil || (!r.Timestamp.IsZero() && r.Timestamp.Before(since)) {
		return nil
	}
	switch r.Type {
	case "assistant.turn_start", "assistant.turn_end", "user.message", "assistant.message", "session.auto_mode_resolved", "session.usage_record", "permission.requested", "permission.completed", "abort", "session.error", "session.compaction_complete":
		return []record{r}
	}
	return nil
}

func (r record) usage() *provider.TokenUsage {
	u := r.Data.Usage
	out := &provider.TokenUsage{Model: u.Model}
	count := func(n *int, bit provider.UsageCounts) int {
		if n == nil {
			out.Unknown |= bit
			return 0
		}
		return *n
	}
	out.Input = count(u.InputTokens, provider.CountInput)
	out.Output = count(u.OutputTokens, provider.CountOutput)
	out.CacheRead = count(u.CacheReadTokens, provider.CountCacheRead)
	out.CacheCreate5m = count(u.CacheWriteTokens, provider.CountCacheWrite)
	return out
}

func toolKind(name string) koewire.ChatToolKind {
	switch strings.ToLower(name) {
	case "bash", "powershell", "shell":
		return koewire.ChatToolKindExecute
	case "read", "view":
		return koewire.ChatToolKindRead
	case "edit", "write", "create":
		return koewire.ChatToolKindEdit
	case "grep", "glob":
		return koewire.ChatToolKindSearch
	}
	return koewire.ChatToolKindOther
}
