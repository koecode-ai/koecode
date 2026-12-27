// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"koecode.ai/engine/internal/testutil/recfile"
)

// The streams of an ACP recording (recfile.Canonical): the engine's
// messages ("client"), the agent's ("agent"), and the agent's messages
// that come from work it does in parallel with the turn ("agent, parallel
// work"), whose place among the others changes from run to run.
const (
	streamAgent    = "agent"
	streamParallel = "agent, parallel work"
)

// parallel reports whether an agent's message comes from work it does in
// parallel with the rest (measured with two passes in a row and with a
// pass on macOS against one on Linux, README.md): Copilot's commands and
// options, sent as its session's setup ends; Grok's connection to the MCP
// servers (`_x.ai/mcp…`), which ends before or after the prompt, and its
// commands, which it sends again as the connection goes.
var parallel = map[string]func(m recfile.RPCMessage) bool{
	"copilot": func(m recfile.RPCMessage) bool {
		u := sessionUpdate(m)
		return u == "available_commands_update" || u == "config_option_update"
	},
	"grok": func(m recfile.RPCMessage) bool {
		return strings.HasPrefix(m.Method, "_x.ai/mcp") || sessionUpdate(m) == "available_commands_update"
	},
}

// sessionUpdate is the kind of a session/update notification ("" for any
// other message).
func sessionUpdate(m recfile.RPCMessage) string {
	if m.Method != "session/update" {
		return ""
	}
	var p struct {
		Update struct {
			SessionUpdate string `json:"sessionUpdate"`
		} `json:"update"`
	}
	_ = json.Unmarshal(m.Params, &p)
	return p.Update.SessionUpdate
}

// Accepted are the differences between two recordings of a scenario by
// one ACP agent that a comparison leaves out (besides recfile.Platform).
var Accepted = []recfile.Accepted{
	{
		Name: "Copilot's rubber-duck command",
		Why:  "Copilot CLI lists its `rubber-duck` command in available_commands_update in some runs and not in others, with the same version.",
		Edit: func(_ string, line any) bool {
			if !recfile.FieldIs(line, "available_commands_update", "params", "update", "sessionUpdate") {
				return true
			}
			update := line.(map[string]any)["params"].(map[string]any)["update"].(map[string]any)
			if cmds, ok := update["availableCommands"].([]any); ok {
				update["availableCommands"] = slices.DeleteFunc(cmds, func(c any) bool { return recfile.FieldIs(c, "rubber-duck", "name") })
			}
			return true
		},
	},
}

// Canonical is the text a recording compares by (recfile.Canonical): its
// meta, the engine's messages, the agent's, and the agent's messages of
// parallel work as a set.
func Canonical(b []byte) ([]byte, error) {
	rec, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	meta, err := recfile.MetaLine(rec.Meta)
	if err != nil {
		return nil, err
	}
	isParallel := parallel[rec.Meta.Agent]
	streams := append([]recfile.Stream{{Name: KindMeta, Lines: []json.RawMessage{meta}}},
		recfile.RPCStreams(rec.Steps, KindClient, func(m recfile.RPCMessage) string {
			if isParallel != nil && isParallel(m) {
				return streamParallel
			}
			return streamAgent
		}, func(name string) bool { return name == streamParallel })...)
	return recfile.Canonical(streams, rec.Meta.Version, Accepted)
}
