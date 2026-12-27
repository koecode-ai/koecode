// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recordings

import (
	"bytes"
	"encoding/json"

	"koecode.ai/engine/internal/testutil/recfile"
)

// Accepted are the differences between two recordings of a scenario that
// a comparison leaves out (besides recfile.Platform).
var Accepted = []recfile.Accepted{
	{
		Name: "Codex's mcpServer/startupStatus/updated",
		Why:  "Codex starts its MCP servers in the background: their status (starting, ready) comes before or after the answers around it, and the engine only logs it.",
		Edit: func(_ string, line any) bool {
			return !recfile.FieldIs(line, "mcpServer/startupStatus/updated", "method")
		},
	},
	{
		Name: "Codex's turn/diff/updated",
		Why:  "Codex sends the turn's diff after a file edit on macOS and not on Linux (measured with 0.175.0); the engine does not read it.",
		Edit: func(_ string, line any) bool {
			return !recfile.FieldIs(line, "turn/diff/updated", "method")
		},
	},
}

// Canonical is the text a recording compares by (recfile.Canonical): its
// meta, the client's messages with the lookups, the server's messages of
// no thread (answers, the account's and the server's notices), and each
// thread's messages, each in its order: between threads the order
// changes with the pipe's timing (README.md).
func Canonical(b []byte) ([]byte, error) {
	rec, err := Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	meta, err := recfile.MetaLine(rec.Meta)
	if err != nil {
		return nil, err
	}
	streams := append([]recfile.Stream{{Name: KindMeta, Lines: []json.RawMessage{meta}}},
		recfile.RPCStreams(rec.Steps, KindClient, func(m Message) string {
			if t := threadOf(m); t != "" {
				return "thread " + t
			}
			return KindServer
		}, nil)...)
	return recfile.Canonical(streams, rec.Meta.Version, Accepted)
}

// threadOf is the thread a server message is about ("" for none).
func threadOf(m Message) string {
	var p struct {
		ThreadID string `json:"threadId"`
		Thread   struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(m.Params, &p) != nil {
		return ""
	}
	if p.ThreadID != "" {
		return p.ThreadID
	}
	return p.Thread.ID
}
