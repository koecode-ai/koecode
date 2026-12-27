// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"encoding/json"
	"strings"
	"testing"
)

const rpcRecording = `{"kind":"meta","name":"x"}
{"kind":"client","message":{"jsonrpc":"2.0","id":0,"method":"initialize"}}
{"kind":"agent","message":{"jsonrpc":"2.0","id":0,"result":{}}}
{"kind":"client","message":{"jsonrpc":"2.0","method":"note"}}
{"kind":"client","message":{"jsonrpc":"2.0","id":1,"method":"session/prompt"}}
{"kind":"agent","message":{"jsonrpc":"2.0","id":7,"method":"session/request_permission"}}
{"kind":"client","message":{"jsonrpc":"2.0","id":9,"method":"read"},"lookup":{"jsonrpc":"2.0","id":9,"result":[]}}
{"kind":"client","message":{"jsonrpc":"2.0","id":7,"result":{}}}
{"kind":"agent","message":{"jsonrpc":"2.0","id":1,"error":{"code":1,"message":"no"}}}
`

func TestParseRPC(t *testing.T) {
	var meta struct{ Name string }
	steps, err := ParseRPC(strings.NewReader(rpcRecording), &meta, "client", "agent")
	if err != nil || meta.Name != "x" || len(steps) != 4 {
		t.Fatalf("%v %+v %d steps", err, meta, len(steps))
	}
	if len(steps[2].Server) != 1 || len(steps[2].Lookups) != 1 || len(steps[3].Server) != 1 {
		t.Fatalf("steps %+v", steps)
	}
	if n := len(RPCServerMessages(steps)); n != 3 {
		t.Fatalf("%d messages of the agent", n)
	}
	if _, err := ParseRPC(strings.NewReader(`{"kind":"agent","message":{}}`), &meta, "client", "agent"); err == nil {
		t.Fatal("an agent message before any step was read")
	}

	decode := func(raw json.RawMessage) RPCMessage { return DecodeRPC(raw) }
	skipNotes := func(c RPCMessage, _ RPCStep) bool { return c.IsNotification() }
	prompt := DecodeRPC([]byte(`{"id":5,"method":"session/prompt"}`))
	if i, c := NextRPCStep(steps, 1, prompt, decode, SameRPC, skipNotes); i != 2 || c.Method != "session/prompt" {
		t.Fatalf("prompt matched step %d", i)
	}
	if i, _ := NextRPCStep(steps, 0, prompt, decode, SameRPC, skipNotes); i != -1 {
		t.Fatalf("prompt matched step %d past initialize", i)
	}
	if i, _ := NextRPCStep(steps, 3, DecodeRPC([]byte(`{"id":8,"result":{}}`)), decode, SameRPC, skipNotes); i != -1 {
		t.Fatal("an answer to another request matched")
	}
	// The prompt's answer comes in the step of the permission's answer.
	c := DecodeRPC(steps[2].Client)
	if _, ok := RecordedAnswer(steps[2], c); ok {
		t.Fatal("an answer found where there is none")
	}
	if r, ok := RecordedAnswer(steps[3], c); !ok || len(r.Error) == 0 {
		t.Fatalf("answer %+v %v", r, ok)
	}
	if got := string(WithID([]byte(`{"id":1,"result":{}}`), json.RawMessage(`"a"`))); got != `{"id":"a","result":{}}` {
		t.Fatalf("WithID %s", got)
	}
}
