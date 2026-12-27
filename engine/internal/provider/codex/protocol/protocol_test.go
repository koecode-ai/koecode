// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package protocol

import (
	"encoding/json"
	"testing"
)

// A tagged union keeps the value it decoded, tells its variant and wraps a
// variant with its tag set.
func TestTaggedUnion(t *testing.T) {
	var it ThreadItem
	if err := json.Unmarshal([]byte(`{"type":"agentMessage","id":"i1","text":"hola"}`), &it); err != nil {
		t.Fatal(err)
	}
	msg, ok := it.AsAgentMessageThreadItem()
	if !ok || msg.ID != "i1" || msg.Text != "hola" {
		t.Fatalf("%+v %v", msg, ok)
	}
	if _, ok := it.AsCommandExecutionThreadItem(); ok {
		t.Fatal("decoded as another variant")
	}
	in := TextUserInput{Text: "hola"}.UserInput()
	b, err := json.Marshal(TurnStartParams{ThreadID: "t1", Input: []UserInput{in}})
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	_ = json.Unmarshal(b, &back)
	first := back["input"].([]any)[0].(map[string]any)
	if first["type"] != "text" || first["text"] != "hola" || back["threadId"] != "t1" {
		t.Fatalf("%s", b)
	}
	if _, has := back["approvalPolicy"]; has {
		t.Fatalf("an unset union was sent: %s", b)
	}
}

// A union of a string and objects is raw JSON built from either.
func TestRawUnion(t *testing.T) {
	b, err := json.Marshal(ThreadStartParams{ApprovalPolicy: NewAskForApproval(AskForApprovalUntrusted)})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"approvalPolicy":"untrusted"}` {
		t.Fatalf("%s", b)
	}
	b, _ = json.Marshal(CommandExecutionRequestApprovalResponse{Decision: NewCommandExecutionApprovalDecision(CommandExecutionApprovalDecisionAcceptForSession)})
	if string(b) != `{"decision":"acceptForSession"}` {
		t.Fatalf("%s", b)
	}
}
