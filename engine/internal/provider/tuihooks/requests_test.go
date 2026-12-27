// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
)

func hookCall(name, id, tool, agentID, input string) HookEvent {
	return HookEvent{HookEventName: name, ToolUseID: id, ToolName: tool, AgentID: agentID, ToolInput: json.RawMessage(input)}
}

// The working report closes only the request the CLI shows when nobody
// answered it through the engine: an answer the engine typed is the
// engine's to close, and a subagent's request waits for its call's end.
func TestWentOnClosesOnlyAnUnansweredMainRequest(t *testing.T) {
	r := NewRequests(RequestsConfig{})
	r.Started(hookCall("PreToolUse", "a", "Bash", "", `{"command":"ls"}`))
	r.Asked(hookCall("PermissionRequest", "", "Bash", "", `{"command":"ls"}`))
	r.Typing("a")
	if got := r.WentOn(); got != nil {
		t.Fatalf("closed %v, which the engine answered", got)
	}
	r.Answered("a")

	r.Started(hookCall("PreToolUse", "s", "Bash", "sub", `{"command":"ls"}`))
	r.Asked(hookCall("PermissionRequest", "", "Bash", "sub", `{"command":"ls"}`))
	if got := r.WentOn(); got != nil {
		t.Fatalf("closed %v, a subagent's", got)
	}
	r.AgentEnded("sub")

	r.Started(hookCall("PreToolUse", "b", "Bash", "", `{"command":"pwd"}`))
	r.Asked(hookCall("PermissionRequest", "", "Bash", "", `{"command":"pwd"}`))
	r.Shown()
	if got := r.WentOn(); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("closed %v, want b", got)
	}
	if got := r.Ended("b"); got != nil {
		t.Fatalf("its PostToolUse closed %v again", got)
	}
}

// A question the report opened: its later PermissionRequest is the same
// request (known), not an unpaired one; a call that settled before, or
// that already asked, opens nothing.
func TestQuestionShownPairsItsLaterRequest(t *testing.T) {
	r := NewRequests(RequestsConfig{QuestionTool: provider.QuestionTool})
	in := `{"questions":[{"question":"Q?","options":[{"label":"A"},{"label":"B"}]}]}`
	r.Started(hookCall("PreToolUse", "old", provider.QuestionTool, "", in))
	r.Settle()
	r.Started(hookCall("PreToolUse", "q", provider.QuestionTool, "", in))
	a, raw, ok := r.QuestionShown()
	if !ok || a.ID != "q" || string(raw) != in {
		t.Fatalf("opened %+v %s %v, want q", a, raw, ok)
	}
	if _, _, ok := r.QuestionShown(); ok {
		t.Fatal("a second report opened another question")
	}
	got := r.Asked(hookCall("PermissionRequest", "", provider.QuestionTool, "", in))
	if !got.Known || got.ID != "q" || r.unpaired != 0 || r.open.Len() != 1 {
		t.Fatalf("the hook gave %+v (unpaired %d, open %d), want q known", got, r.unpaired, r.open.Len())
	}
}

// Two parallel calls of the main thread ask: the CLI shows the first.
// The engine answers it, and the CLI going on is that answer, also once
// the answer closed it: the second, not on the screen yet, stays open
// until the CLI reports it shown, and only its own going on closes it.
func TestWentOnAfterAnAnswerSparesTheNextRequest(t *testing.T) {
	r := NewRequests(RequestsConfig{})
	r.Started(hookCall("PreToolUse", "a", "Bash", "", `{"command":"ls"}`))
	r.Started(hookCall("PreToolUse", "b", "Bash", "", `{"command":"pwd"}`))
	r.Asked(hookCall("PermissionRequest", "", "Bash", "", `{"command":"ls"}`))
	r.Shown()
	r.Asked(hookCall("PermissionRequest", "", "Bash", "", `{"command":"pwd"}`))
	r.Typing("a")
	r.Answered("a")
	if got := r.WentOn(); got != nil {
		t.Fatalf("closed %v after the engine's answer to a, want none", got)
	}
	if r.open.Len() != 1 || r.open.Head().Key != "b" {
		t.Fatalf("open %d, want b alone", r.open.Len())
	}
	r.Shown()
	if got := r.WentOn(); !slices.Equal(got, []string{"b"}) {
		t.Fatalf("closed %v, want b once shown", got)
	}
}

// Hook bodies of an agent whose request names its call by id, as Qwen
// Code 0.29.9 sent them (internal/testutil/fakeqwen/recordings:
// permission, permission_refused and subagent), with the recordings'
// placeholders filled in. PreToolUse carries two ids: tool_use_id, the
// CLI's own, and tool_call_id, the id the model gave the call, which its
// control_request names. PostToolBatch names the call by the model's id
// in both fields.
const (
	recordedPreToolUse           = `{"session_id":"3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10","transcript_path":"/home/u/.qwen/projects/p/chats/3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10.jsonl","cwd":"/work","hook_event_name":"PreToolUse","timestamp":"2026-12-12T10:00:00.000Z","permission_mode":"default","prompt_id":"3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10########0","tool_name":"run_shell_command","tool_input":{"command":"touch koe-marker.txt","description":"Create the marker file."},"tool_use_id":"8d2e5a77-1b0c-4f3e-a6d9-5c4b3a2f1e00","tool_call_id":"call_1_0"}`
	recordedPostToolUse          = `{"session_id":"3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10","transcript_path":"/home/u/.qwen/projects/p/chats/3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10.jsonl","cwd":"/work","hook_event_name":"PostToolUse","timestamp":"2026-12-12T10:00:01.000Z","permission_mode":"default","tool_name":"run_shell_command","tool_input":{"command":"touch koe-marker.txt","description":"Create the marker file."},"tool_response":{"llmContent":"Exit Code: 0"},"tool_use_id":"8d2e5a77-1b0c-4f3e-a6d9-5c4b3a2f1e00","tool_call_id":"call_1_0","duration_ms":0}`
	recordedPostToolBatchRefused = `{"session_id":"3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10","transcript_path":"/home/u/.qwen/projects/p/chats/3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10.jsonl","cwd":"/work","hook_event_name":"PostToolBatch","timestamp":"2026-12-12T10:00:01.000Z","permission_mode":"default","tool_calls":[{"tool_name":"run_shell_command","tool_input":{"command":"touch koe-marker.txt","description":"Create the marker file."},"tool_use_id":"call_1_0","tool_call_id":"call_1_0","status":"cancelled","tool_response":{"response_parts":[{"functionResponse":{"id":"call_1_0","name":"run_shell_command","response":{"error":"[Operation Cancelled] Reason: User did not allow tool call"}}}],"execution_status":"not_started","content_length":58}}]}`
	recordedSubagentPreToolUse   = `{"session_id":"3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10","transcript_path":"/home/u/.qwen/projects/p/chats/3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10.jsonl","cwd":"/work","hook_event_name":"PreToolUse","timestamp":"2026-12-12T10:00:02.000Z","permission_mode":"auto-edit","agent_id":"general-purpose-call_2_0","prompt_id":"3c1f0b9e-6a51-4d6e-9d0a-2f7b8c1e4a10########0","tool_name":"run_shell_command","tool_input":{"command":"touch koe-marker.txt","description":"Create the marker file."},"tool_use_id":"0e9f8d7c-6b5a-4c3d-8e2f-1a0b9c8d7e6f","tool_call_id":"call_3_0"}`
	// recordedRequestID is the control_request's request_id: the agent's
	// own id of the request.
	recordedRequestID = "5f4e3d2c-1b0a-4987-a6b5-c4d3e2f1a0b9"
)

// byID are requests paired by the id in tool_call_id, logging to log.
func byID(log *bytes.Buffer) *Requests {
	cfg := RequestsConfig{UnpairedPrefix: "agent-request-", Pairing: PairByCallID}
	if log != nil {
		cfg.Log = slog.New(slog.NewTextHandler(log, nil))
	}
	return NewRequests(cfg)
}

// By id, a call is known by the id the request names, from its start to
// its end: the request opened by that id is the call's, with the agent's
// own id of the request kept for the answer, and the call's end closes
// it. The CLI's own tool_use_id names nothing here.
func TestRequestPairedByID(t *testing.T) {
	r := byID(nil)
	pre := parsedHook(t, recordedPreToolUse)
	if got := PairByCallID.CallID(pre); got != "call_1_0" {
		t.Fatalf("CallID = %q, want the model's call_1_0", got)
	}
	r.Started(pre)
	if !r.Prompting() {
		t.Fatal("a call that has not asked yet is not prompting")
	}
	a := r.AskedByID("call_1_0", recordedRequestID, true)
	if a != (AskedRequest{ID: "call_1_0", Call: "call_1_0"}) {
		t.Fatalf("asked %+v, want call_1_0 of the main thread", a)
	}
	key, req, err := r.Answering("call_1_0")
	if err != nil || key != "call_1_0" || req != (Request{Suggested: true, Ref: recordedRequestID}) {
		t.Fatalf("answering %q %+v %v", key, req, err)
	}
	if got := r.Ended(pre.ToolUseID); got != nil {
		t.Fatalf("the CLI's own id closed %v", got)
	}
	post := parsedHook(t, recordedPostToolUse)
	if got := r.Ended(PairByCallID.CallID(post)); !slices.Equal(got, []string{"call_1_0"}) {
		t.Fatalf("PostToolUse closed %v, want call_1_0", got)
	}
	if _, _, err := r.Answering(""); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer after the call ended: %v", err)
	}
}

// A refused call has no PostToolUse: its PostToolBatch, which names the
// call by the model's id, closes the request.
func TestRequestByIDClosedByItsBatch(t *testing.T) {
	r := byID(nil)
	r.Started(parsedHook(t, recordedPreToolUse))
	r.AskedByID("call_1_0", recordedRequestID, true)
	batch := parsedHook(t, recordedPostToolBatchRefused)
	var closed []string
	for _, c := range batch.ToolCalls {
		closed = append(closed, r.Ended(PairByCallID.BatchCallID(c))...)
	}
	if !slices.Equal(closed, []string{"call_1_0"}) {
		t.Fatalf("the batch closed %v, want call_1_0", closed)
	}
}

// Two identical calls: by id, each request goes to the call it names, in
// whatever order they ask, where by content the first to ask would take
// the oldest call.
func TestIdenticalCallsPairByTheirIDs(t *testing.T) {
	r := byID(nil)
	in := `{"command":"ls"}`
	for _, id := range []string{"call_1_0", "call_1_1"} {
		r.Started(parsedHook(t, `{"session_id":"s","hook_event_name":"PreToolUse","tool_name":"run_shell_command","tool_input":`+in+`,"tool_use_id":"cli-`+id+`","tool_call_id":"`+id+`"}`))
	}
	if a := r.AskedByID("call_1_1", "r2", false); a.ID != "call_1_1" {
		t.Fatalf("the second call's request is %+v", a)
	}
	if a := r.AskedByID("call_1_0", "r1", false); a.ID != "call_1_0" {
		t.Fatalf("the first call's request is %+v", a)
	}
	// The agent shows its oldest open request: the one asked first.
	if key, req, _ := r.Answering(""); key != "call_1_1" || req.Ref != "r2" {
		t.Fatalf("shown %q (%q), want call_1_1", key, req.Ref)
	}
}

// A request that names no open call, or a call that asked already, is
// still opened, since the agent waits on it: with an id of the provider's
// and a warning naming the call.
func TestRequestByIDUnpaired(t *testing.T) {
	var log bytes.Buffer
	r := byID(&log)
	r.Started(parsedHook(t, recordedPreToolUse))
	r.AskedByID("call_1_0", "r1", false)
	again := r.AskedByID("call_1_0", "r2", false)
	none := r.AskedByID("call_9_9", "r3", false)
	if again.ID != "agent-request-1" || none.ID != "agent-request-2" || again.Call != "" || none.Call != "" {
		t.Fatalf("unpaired requests %+v %+v", again, none)
	}
	if l := log.String(); !strings.Contains(l, "level=WARN") || !strings.Contains(l, "call=call_1_0") || !strings.Contains(l, "call=call_9_9") {
		t.Fatalf("log = %q, want a warning naming each call", l)
	}
	if got := r.CloseAll(false); !slices.Equal(got, []string{"call_1_0", "agent-request-1", "agent-request-2"}) {
		t.Fatalf("the turn's end closed %v", got)
	}
}

// A subagent's call keeps its agent_id in the request opened by id: the
// main thread's end leaves it open, and the subagent's end closes it.
func TestRequestByIDOfASubagent(t *testing.T) {
	r := byID(nil)
	r.Started(parsedHook(t, recordedSubagentPreToolUse))
	a := r.AskedByID("call_3_0", "r1", false)
	if a.ID != "call_3_0" || a.AgentID != "general-purpose-call_2_0" {
		t.Fatalf("asked %+v, want call_3_0 of the subagent", a)
	}
	if got := r.CloseAll(false); got != nil {
		t.Fatalf("the main thread's end closed %v", got)
	}
	if got := r.AgentEnded("general-purpose-call_2_0"); !slices.Equal(got, []string{"call_3_0"}) {
		t.Fatalf("the subagent's end closed %v", got)
	}
}

// By content a call is known by its tool_use_id; by id, a hook without
// the field (or no body) names no call, and its PreToolUse starts none.
func TestCallIDByPairing(t *testing.T) {
	pre := parsedHook(t, recordedPreToolUse)
	if got := PairByContent.CallID(pre); got != pre.ToolUseID {
		t.Fatalf("by content CallID = %q, want tool_use_id %q", got, pre.ToolUseID)
	}
	r := byID(nil)
	bare := HookEvent{HookEventName: "PreToolUse", ToolName: "Bash", ToolUseID: "toolu_1"}
	if got := PairByCallID.CallID(bare); got != "" {
		t.Fatalf("by id CallID of a body without the field = %q", got)
	}
	r.Started(bare)
	if r.Prompting() {
		t.Fatal("a call with no id started")
	}
}

// An agent that pairs by id reports each request answered by the request's
// own id (Responded): only that request closes, its call stays open until
// its end, and an id no open request has (the engine's answer closed it
// first) closes nothing.
func TestRequestRespondedByItsOwnID(t *testing.T) {
	r := NewRequests(RequestsConfig{Pairing: PairByCallID})
	for _, id := range []string{"call_1", "call_2"} {
		r.Started(HookEvent{HookEventName: "PreToolUse", ToolCallID: id, ToolName: "run_shell_command", ToolInput: json.RawMessage(`{}`)})
		r.AskedByID(id, "ref-"+id, false)
	}
	if _, _, ok := r.Responded(""); ok {
		t.Fatal("an empty id closed a request")
	}
	key, req, ok := r.Responded("ref-call_2")
	if !ok || key != "call_2" || req.Ref != "ref-call_2" {
		t.Fatalf("Responded(ref-call_2) = %q %+v %v", key, req, ok)
	}
	if _, _, ok := r.Responded("ref-call_2"); ok {
		t.Fatal("a request closed twice")
	}
	if tool, _ := r.Call("call_2"); tool != "run_shell_command" {
		t.Fatalf("the call closed with its request: %q", tool)
	}
	key, req, err := r.Claim("")
	if err != nil || key != "call_1" {
		t.Fatalf("the other request: %q %+v %v", key, req, err)
	}
	r.Answered(key)
	if _, _, ok := r.Responded("ref-call_1"); ok {
		t.Fatal("a request the engine answered closed again")
	}
}

// An answer that names no request is for the only one open; with several
// open it cannot tell which, and claims none (provider.ErrNotPending).
func TestRequestClaimNamingNone(t *testing.T) {
	r := NewRequests(RequestsConfig{Pairing: PairByCallID})
	for _, id := range []string{"call_1", "call_2"} {
		r.Started(HookEvent{HookEventName: "PreToolUse", ToolCallID: id, ToolName: "run_shell_command", ToolInput: json.RawMessage(`{}`)})
		r.AskedByID(id, "ref-"+id, false)
	}
	if _, _, err := r.Claim(""); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("an answer naming none of two: %v", err)
	}
	key, _, err := r.Claim("call_2")
	if err != nil {
		t.Fatal(err)
	}
	r.Answered(key)
	if key, _, err := r.Claim(""); err != nil || key != "call_1" {
		t.Fatalf("an answer naming none of one: %q %v", key, err)
	}
}
