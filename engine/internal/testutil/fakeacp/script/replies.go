// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package script

import (
	"encoding/json"
	"fmt"

	"koecode.ai/engine/internal/provider/providertest"
)

// CutText is the part of a reply the agent of providertest.ScriptCut
// sends before it waits for the cancel.
const CutText = "I will start by reading"

// Replies is the script of the fake for a turn of providertest.CheckReplies,
// played on the session's next prompt. With ids, every chunk carries its
// reply's messageId (an agent of ACP v1 after June 2026); without, none
// does, and the replies are told apart by what comes between them.
func Replies(s providertest.Script, ids bool) (Script, error) {
	id := func(n int) string {
		if !ids {
			return ""
		}
		return fmt.Sprintf("msg-%s-%d", s, n)
	}
	var steps []Step
	switch s {
	case providertest.ScriptChunked:
		for _, c := range providertest.Chunks(providertest.ChunkedReply, providertest.MinChunks) {
			steps = append(steps, Step{Text: c, MessageID: id(1)})
		}
	case providertest.ScriptToolBetween:
		steps = []Step{
			{Text: providertest.ToolBetween[0], MessageID: id(1)},
			{ToolCall: &ToolCall{ID: "tool-1", Title: "List files", Kind: "read", Status: "in_progress", Paths: []string{"{{cwd}}"}}},
			{ToolUpdate: &ToolCall{ID: "tool-1", Status: "completed", Text: "main.go"}},
			{Text: providertest.ToolBetween[1], MessageID: id(2)},
		}
	case providertest.ScriptCut:
		steps = []Step{{Text: CutText, MessageID: id(1)}, {WaitCancel: true}}
	default:
		return Script{}, fmt.Errorf("fakeacp: no script for %q", s)
	}
	return Script{Turns: []Turn{{Steps: steps}}}, nil
}

// TurnEnd is the script of the fake for the turn of
// providertest.CheckTurnEnd, played on the session's next prompt. A tool
// call hands the replies before it (the agent went on), so the reply left
// open comes after the tool calls; ACP has no subagents. The late end of
// the first tool left open, and a usage_update, come once the session
// handled the answer to session/prompt (AfterMethod).
func TurnEnd() Script {
	run := func(id string) Step {
		return Step{ToolCall: &ToolCall{ID: id, Title: "Run " + id, Kind: "execute", Status: "in_progress", RawInput: json.RawMessage(`{"command":"ls"}`)}}
	}
	return Script{Turns: []Turn{{
		Steps: []Step{
			run("tool-5"),
			{ToolUpdate: &ToolCall{ID: "tool-5", Status: "completed", Text: "main.go"}},
			run("tool-9"),
			run("tool-1"),
			{Text: providertest.TurnEndReply, MessageID: "msg-turn-end"},
		},
		After: []Step{
			{ToolUpdate: &ToolCall{ID: "tool-9", Status: "completed", Text: "main.go"}},
			{Update: json.RawMessage(`{"sessionUpdate":"usage_update","used":1200,"size":200000}`)},
		},
	}}}
}
