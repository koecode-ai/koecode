// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/wire/koewire"
)

// allOptions are the four options of a permission request.
const allOptions = `[{"optionId":"a1","name":"Allow","kind":"allow_once"},{"optionId":"a2","name":"Always","kind":"allow_always"},
	{"optionId":"r1","name":"Reject","kind":"reject_once"},{"optionId":"r2","name":"Never","kind":"reject_always"}]`

// permissionStep asks permission for tool call id, as the fake gives it
// (toolCall is the request's toolCall object).
func permissionStep(toolCall string, noWait bool) script.Step {
	return script.Step{Request: &script.Request{Method: "session/request_permission", NoWait: noWait,
		Params: json.RawMessage(`{"toolCall":` + toolCall + `,"options":` + allOptions + `}`)}}
}

// outcome is the optionId (or "cancelled") an answer to a permission
// request gave.
func outcome(t *testing.T, a script.AnswerGot) string {
	t.Helper()
	var r struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(a.Result, &r); err != nil {
		t.Fatalf("answer %+v: %v", a, err)
	}
	if r.Outcome.Outcome == "cancelled" {
		return "cancelled"
	}
	return r.Outcome.OptionID
}

// prompt sends text and reads the events up to the turn's end.
func prompt(t *testing.T, s *session, text string) []provider.Event {
	t.Helper()
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text}); err != nil {
		t.Fatal(err)
	}
	return until(t, s, provider.EvProcessingFinished)
}

// TestPermissionByMode: the KoeCode tools the list allows are answered
// with the once option and never shown, whatever the mode; the rest is
// a card (TestEveryRequestIsACard).
func TestPermissionByMode(t *testing.T) {
	for _, c := range []struct {
		name  string
		mode  koewire.PermissionMode
		steps []script.Step
		want  string
		koe   bool
	}{
		{name: "KoeCode tool", mode: koewire.PermissionModeDefault, steps: []script.Step{
			{ToolCall: &script.ToolCall{ID: "t1", Title: "mcp__koecode__list_tasks", Kind: "other"}},
			permissionStep(`{"toolCallId":"t1"}`, false),
		}, want: "a1"},
		{name: "post_decision to Koe", mode: koewire.PermissionModeBypassPermissions, koe: true, steps: []script.Step{
			permissionStep(`{"toolCallId":"t1","title":"mcp__koecode__post_decision"}`, false),
		}, want: "a1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			sc := script.Script{
				Modes: json.RawMessage(`{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"plan","name":"Plan"}]}`),
				Turns: []script.Turn{{Steps: append(c.steps, script.Step{Text: "done"})}},
			}
			r := newRig(t, sc)
			s := r.mustOpen(provider.SessionConfig{PermissionMode: c.mode, Orchestrator: c.koe})
			evs := prompt(t, s, "go")
			if asked := of(evs, provider.EvPermissionRequested); len(asked) != 0 {
				t.Errorf("shown: %+v", asked)
			}
			ans := script.Answers(t, r.log, "session/request_permission")
			if len(ans) != 1 || outcome(t, ans[0]) != c.want {
				t.Fatalf("answers %+v, want %s", ans, c.want)
			}
		})
	}
}

// TestPermissionAsked: a KoeCode tool not allowed is shown even in
// bypassPermissions, and a request with no allow option is shown in an
// automatic mode, where the user's allow is ErrInvalidAnswer.
func TestPermissionAsked(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		permissionStep(`{"toolCallId":"t1","title":"mcp__koecode__delete_session"}`, false),
		{Request: &script.Request{Method: "session/request_permission", Params: json.RawMessage(
			`{"toolCall":{"toolCallId":"t2","title":"Run","kind":"execute"},"options":[{"optionId":"r1","name":"Reject","kind":"reject_once"}]}`)}},
		{Text: "done"},
	}}}})
	s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModeBypassPermissions})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	ask := until(t, s, provider.EvPermissionRequested)
	ev := ask[len(ask)-1]
	if ev.ToolCallID != "t1" || ev.Tool != "mcp__koecode__delete_session" || !ev.AllowAlways {
		t.Fatalf("shown %+v", ev)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, Granted: true}); err != nil {
		t.Fatal(err)
	}
	ask = until(t, s, provider.EvPermissionRequested)
	ev = ask[len(ask)-1]
	if ev.ToolCallID != "t2" || ev.AllowAlways {
		t.Fatalf("shown %+v", ev)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID, Granted: true}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Fatalf("allow with no allow option: %v", err)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ev.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	ans := script.Answers(t, r.log, "session/request_permission")
	if len(ans) != 2 || outcome(t, ans[0]) != "a1" || outcome(t, ans[1]) != "r1" {
		t.Fatalf("answers %+v", ans)
	}
}

// TestPermissionQueue: requests open at once are each reported when they
// come, and an answer may name any open one; one naming none or a closed one
// sends nothing (ErrNotPending), and always is allow_always.
func TestPermissionQueue(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		permissionStep(`{"toolCallId":"t1","title":"First","kind":"edit"}`, true),
		permissionStep(`{"toolCallId":"t2","title":"Second","kind":"execute"}`, true),
		{WaitCancel: true},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	// Both are reported while neither is answered.
	asked := map[string]string{}
	ids := map[string]string{}
	for len(asked) < 2 {
		ask := until(t, s, provider.EvPermissionRequested)
		ev := ask[len(ask)-1]
		asked[ev.ToolCallID] = ev.Tool
		ids[ev.ToolCallID] = ev.ToolUseID
	}
	if asked["t1"] != "First" || asked["t2"] != "Second" {
		t.Fatalf("reported %v", asked)
	}
	ctx := context.Background()
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer naming none: %v", err)
	}
	one := 0
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: ids["t1"], Option: &one}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Fatalf("answer by option: %v", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: "t1", Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer naming the tool call, not the request: %v", err)
	}
	// The newer one first: it reaches the agent and closes only it.
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: ids["t2"]}); err != nil {
		t.Fatalf("answer to the newer request: %v", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: ids["t2"], Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer to one closed: %v", err)
	}
	if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: ids["t1"], Granted: true, Always: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvTurnInterrupted)
	if res := of(evs, provider.EvPermissionResolved); len(res) != 0 {
		t.Errorf("requests the engine answered reported resolved: %+v", res)
	}
	// By tool call: the fake logs the answers of requests it did not wait
	// for in any order.
	if got := answeredN(t, r, 2); len(got) != 2 || got["t1"] != "a2" || got["t2"] != "r1" {
		t.Fatalf("answers %v", got)
	}
}

// TestClosedPermissionsResolved: a request the turn's cancel or end answers
// cancelled is reported EvPermissionResolved, not granted, so the session
// stops showing it; one the engine answered is not.
func TestClosedPermissionsResolved(t *testing.T) {
	t.Run("cancel", func(t *testing.T) {
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
			permissionStep(`{"toolCallId":"t1","title":"First","kind":"edit"}`, true),
			permissionStep(`{"toolCallId":"t2","title":"Second","kind":"execute"}`, true),
			{WaitCancel: true},
		}}}})
		s := r.mustOpen(provider.SessionConfig{})
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		ids := map[string]string{}
		for range 2 {
			ask := until(t, s, provider.EvPermissionRequested)
			ids[ask[len(ask)-1].ToolUseID] = ask[len(ask)-1].ToolCallID
		}
		if err := s.Cancel(context.Background()); err != nil {
			t.Fatal(err)
		}
		resolved := map[string]provider.PermissionOutcome{}
		for _, ev := range of(until(t, s, provider.EvTurnInterrupted), provider.EvPermissionResolved) {
			resolved[ids[ev.ToolUseID]] = ev.Resolution
		}
		if g1, ok1 := resolved["t1"]; len(resolved) != 2 || !ok1 || g1 != provider.PermissionClosed || resolved["t2"] != provider.PermissionClosed {
			t.Fatalf("resolved %v", resolved)
		}
		if got := answeredN(t, r, 2); len(got) != 2 || got["t1"] != "cancelled" || got["t2"] != "cancelled" {
			t.Fatalf("answers %v", got)
		}
	})
	t.Run("turn end", func(t *testing.T) {
		// The agent waits for t2's answer, then ends the turn with t1
		// still open.
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
			permissionStep(`{"toolCallId":"t1","title":"First","kind":"edit"}`, true),
			permissionStep(`{"toolCallId":"t2","title":"Second","kind":"execute"}`, false),
			{Text: "done"},
		}}}})
		s := r.mustOpen(provider.SessionConfig{})
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		ids := map[string]string{}
		for range 2 {
			ask := until(t, s, provider.EvPermissionRequested)
			ids[ask[len(ask)-1].ToolCallID] = ask[len(ask)-1].ToolUseID
		}
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: ids["t2"], Granted: true}); err != nil {
			t.Fatal(err)
		}
		res := of(until(t, s, provider.EvProcessingFinished), provider.EvPermissionResolved)
		if len(res) != 1 || res[0].ToolUseID != ids["t1"] || res[0].Resolution != provider.PermissionClosed {
			t.Fatalf("resolved %+v", res)
		}
		if got := answeredN(t, r, 2); len(got) != 2 || got["t1"] != "cancelled" || got["t2"] != "a1" {
			t.Fatalf("answers %v", got)
		}
	})
}

// TestFiles: fs/read_text_file with line and limit, a missing file is an
// error and the turn goes on; fs/write_text_file makes the folder and the
// chat shows the file; plan mode turns writes down.
func TestFiles(t *testing.T) {
	steps := []script.Step{
		{Request: &script.Request{Method: "fs/read_text_file", Params: json.RawMessage(`{"path":"{{cwd}}/in.txt","line":2,"limit":2}`)}},
		{Request: &script.Request{Method: "fs/read_text_file", Params: json.RawMessage(`{"path":"{{cwd}}/missing.txt"}`)}},
		{Request: &script.Request{Method: "fs/write_text_file", Params: json.RawMessage(`{"path":"{{cwd}}/new/dir/out.txt","content":"hello\n"}`)}},
		{Text: "done"},
	}
	t.Run("default", func(t *testing.T) {
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: steps}}})
		if err := os.WriteFile(filepath.Join(r.Cwd, "in.txt"), []byte("1\n2\n3\n4\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		s := r.mustOpen(provider.SessionConfig{})
		evs := prompt(t, s, "files")
		reads := script.Answers(t, r.log, "fs/read_text_file")
		if len(reads) != 2 || string(reads[0].Result) != `{"content":"2\n3\n"}` {
			t.Fatalf("reads %+v", reads)
		}
		if reads[1].Error == nil || reads[1].Error.Code != codeResourceNotFound {
			t.Errorf("missing file %+v", reads[1])
		}
		data, err := os.ReadFile(filepath.Join(r.Cwd, "new", "dir", "out.txt"))
		if err != nil || string(data) != "hello\n" {
			t.Fatalf("written %q %v", data, err)
		}
		files := of(evs, provider.EvFilesModified)
		if len(files) != 1 || len(files[0].Files) != 1 || files[0].Files[0].Path != "new/dir/out.txt" || files[0].Files[0].Status != "added" {
			t.Errorf("files modified %+v", files)
		}
		if rep := of(evs, provider.EvResponse); len(rep) != 1 || rep[0].Text != "done" {
			t.Errorf("replies %+v", rep)
		}
	})
	t.Run("plan", func(t *testing.T) {
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: steps}}})
		s := r.mustOpen(provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
		evs := prompt(t, s, "files")
		if w := script.Answers(t, r.log, "fs/write_text_file"); len(w) != 1 || w[0].Error == nil {
			t.Fatalf("write in plan %+v", w)
		}
		if _, err := os.Stat(filepath.Join(r.Cwd, "new")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("written in plan: %v", err)
		}
		if f := of(evs, provider.EvFilesModified); len(f) != 0 {
			t.Errorf("files modified %+v", f)
		}
	})
}

// TestTerminal: terminal/create runs the command in the session's folder
// with the request's environment; its output keeps the end within
// outputByteLimit, marked truncated; wait_for_exit and output give the real
// exit status; kill ends it; release forgets it.
func TestTerminal(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Request: &script.Request{Method: "terminal/create", Params: programRequest(t, []string{"pwd"}, 4096, "KC_X=0123456789")}},
		{Request: &script.Request{Method: "terminal/wait_for_exit", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/output", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/release", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/create", Params: programRequest(t, []string{"flood"}, 3)}},
		{Sleep: "300ms"},
		{Request: &script.Request{Method: "terminal/output", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/kill", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/wait_for_exit", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/release", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Request: &script.Request{Method: "terminal/output", Params: json.RawMessage(`{"terminalId":"{{terminal}}"}`)}},
		{Text: "done"},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	prompt(t, s, "run")
	waits := script.Answers(t, r.log, "terminal/wait_for_exit")
	if len(waits) != 2 || string(waits[0].Result) != `{"exitCode":3}` || !strings.Contains(string(waits[1].Result), `"signal":"SIG`) {
		t.Fatalf("wait_for_exit %+v", waits)
	}
	outs := script.Answers(t, r.log, "terminal/output")
	if len(outs) != 3 {
		t.Fatalf("output %+v", outs)
	}
	var first struct {
		Output     string `json:"output"`
		Truncated  bool   `json:"truncated"`
		ExitStatus *struct {
			ExitCode *int `json:"exitCode"`
		} `json:"exitStatus"`
	}
	if err := json.Unmarshal(outs[0].Result, &first); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(r.Cwd)
	if first.Truncated || (first.Output != "0123456789:"+r.Cwd+"\n" && first.Output != "0123456789:"+real+"\n") ||
		first.ExitStatus == nil || first.ExitStatus.ExitCode == nil || *first.ExitStatus.ExitCode != 3 {
		t.Errorf("first output %s", outs[0].Result)
	}
	if string(outs[1].Result) != `{"output":"fgh","truncated":true}` {
		t.Errorf("running output %s", outs[1].Result)
	}
	if outs[2].Error == nil || outs[2].Error.Code != codeResourceNotFound {
		t.Errorf("output after release %+v", outs[2])
	}
}

// TestTerminalEndsWithSession: a command still running ends with the session.
func TestTerminalEndsWithSession(t *testing.T) {
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		{Request: &script.Request{Method: "terminal/create", Params: programRequest(t, []string{"sleep"}, 0)}},
		{WaitCancel: true},
	}}}})
	s := r.mustOpen(provider.SessionConfig{})
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "run"}); err != nil {
		t.Fatal(err)
	}
	var pid int
	deadline := time.Now().Add(5 * time.Second)
	for pid == 0 {
		s.terms.mu.Lock()
		if tm := s.terms.byID["term-1"]; tm != nil {
			pid = tm.proc.Pid()
		}
		s.terms.mu.Unlock()
		if pid == 0 {
			if time.Now().After(deadline) {
				t.Fatal("no terminal started")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !procs.Running(pid) {
		t.Fatal("the command is not running")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, 5*time.Second, pid)
}

// TestPermissionIDIsTheRequests: a tool call can ask twice, so each request
// has its own id (permissionID) and the tool call travels in ToolCallID.
// Under the tool call's id, a late answer to the first request would land on
// the second.
func TestPermissionIDIsTheRequests(t *testing.T) {
	ctx := context.Background()
	t.Run("one after the other", func(t *testing.T) {
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
			{ToolCall: &script.ToolCall{ID: "t1", Title: "Edit", Kind: "edit"}},
			permissionStep(`{"toolCallId":"t1"}`, false),
			permissionStep(`{"toolCallId":"t1"}`, false),
			{Text: "done"},
		}}}})
		s := r.mustOpen(provider.SessionConfig{})
		if err := s.SendPrompt(ctx, provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		ask := until(t, s, provider.EvPermissionRequested)
		first := ask[len(ask)-1]
		if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: first.ToolUseID, Granted: true}); err != nil {
			t.Fatal(err)
		}
		ask = until(t, s, provider.EvPermissionRequested)
		second := ask[len(ask)-1]
		if first.ToolCallID != "t1" || second.ToolCallID != "t1" || first.ToolUseID == "" || first.ToolUseID == second.ToolUseID {
			t.Fatalf("first %q (call %q), second %q (call %q)", first.ToolUseID, first.ToolCallID, second.ToolUseID, second.ToolCallID)
		}
		// A late answer to the first, with the second open, is refused.
		if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: first.ToolUseID, Granted: true}); !errors.Is(err, provider.ErrNotPending) {
			t.Fatalf("late answer to the first request: %v", err)
		}
		if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: second.ToolUseID}); err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvProcessingFinished)
		ans := script.Answers(t, r.log, "session/request_permission")
		if len(ans) != 2 || outcome(t, ans[0]) != "a1" || outcome(t, ans[1]) != "r1" {
			t.Fatalf("answers %+v", ans)
		}
	})
	t.Run("both open", func(t *testing.T) {
		r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
			{ToolCall: &script.ToolCall{ID: "t1", Title: "Edit", Kind: "edit"}},
			permissionStep(`{"toolCallId":"t1"}`, true),
			permissionStep(`{"toolCallId":"t1"}`, true),
			{WaitCancel: true},
		}}}})
		s := r.mustOpen(provider.SessionConfig{})
		if err := s.SendPrompt(ctx, provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for range 2 {
			ask := until(t, s, provider.EvPermissionRequested)
			ids = append(ids, ask[len(ask)-1].ToolUseID)
		}
		if ids[0] == ids[1] {
			t.Fatalf("both requests reported as %q", ids[0])
		}
		for _, id := range ids {
			if err := s.AnswerPermission(ctx, provider.PermissionAnswer{ToolUseID: id, Granted: true}); err != nil {
				t.Fatalf("answer to %s: %v", id, err)
			}
		}
		testutil.Eventually(t, "both answers logged", 10*time.Second, func() bool {
			return len(script.Answers(t, r.log, "session/request_permission")) == 2
		})
		for _, a := range script.Answers(t, r.log, "session/request_permission") {
			if got := outcome(t, a); got != "a1" {
				t.Errorf("answered %q, want a1", got)
			}
		}
		if err := s.Cancel(ctx); err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvTurnInterrupted)
	})
}

// TestPermissionIDUniqueOverRestarts: a restarted agent numbers its
// JSON-RPC requests from the start again, so the id carries the server's
// number: the same request id of another server is another request.
func TestPermissionIDUniqueOverRestarts(t *testing.T) {
	if a, b := permissionID("t1", 1, json.RawMessage(`3`)), permissionID("t1", 2, json.RawMessage(`3`)); a == b {
		t.Errorf("servers 1 and 2 give %q", a)
	}
	if a, b := permissionID("t1", 1, json.RawMessage(`3`)), permissionID("t1", 1, json.RawMessage(`"3"`)); a == b {
		t.Errorf("a number and a string id give %q", a)
	}
}
