// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// answers is what the session answered the server's request id (its
// responses in the fake's log).
func answers(t *testing.T, log, id string) []recordings.Message {
	t.Helper()
	var out []recordings.Message
	for _, r := range script.ReadLog(t, log) {
		if m := r.Decode(); m.IsResponse() && string(m.ID) == id {
			out = append(out, m)
		}
	}
	return out
}

// answer waits for the session's only answer to the server's request id.
func answer(t *testing.T, log, id string) recordings.Message {
	t.Helper()
	testutil.Eventually(t, "the answer to request "+id, 5*time.Second, func() bool {
		return len(answers(t, log, id)) > 0
	})
	got := answers(t, log, id)
	if len(got) != 1 {
		t.Fatalf("request %s answered %d times", id, len(got))
	}
	return got[0]
}

// result is an answer's result, compacted.
func result(t *testing.T, m recordings.Message) string {
	t.Helper()
	if len(m.Error) > 0 {
		return "error " + string(m.Error)
	}
	var b bytes.Buffer
	if err := json.Compact(&b, m.Result); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// writeRecording writes a recording of the given lines (after the meta
// line) and returns its path.
func writeRecording(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rec.jsonl")
	body := `{"kind":"meta","name":"test","version":"0.167.2"}` + "\n" + strings.Join(lines, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// permissions are the EvPermissionRequested of evs.
func permissions(evs []provider.Event) []provider.Event {
	return ofKind(evs, provider.EvPermissionRequested)
}

// The recorded command and file approvals
// are shown with their tool, own id, message and «always»; a per-option
// answer is refused without sending anything; allow and always answer
// accept and acceptForSession and the turn goes on. The MCP approval of
// a server that is not the engine's is shown as a permission of its tool
// too (here declined by the person).
func TestApprovalsCommandAndFile(t *testing.T) {
	r := newRig(t, "command_edit")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "do the three steps", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	declineOtherServer(t, r, s)
	cmd := until(t, s, provider.EvPermissionRequested)
	perm := cmd[len(cmd)-1]
	if perm.Tool != ToolCommand || perm.ToolUseID != "call_2_0/n:1" || perm.ToolCallID != "call_2_0" ||
		perm.Permission.Text != "touch koe-marker.txt" || !perm.AllowAlways || len(perm.Raw) == 0 {
		t.Fatalf("command approval %+v", perm)
	}
	one := 1
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Option: &one, ToolUseID: perm.ToolUseID}); !errors.Is(err, provider.ErrInvalidAnswer) {
		t.Fatalf("option answer: %v", err)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: perm.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "1")); got != `{"decision":"accept"}` {
		t.Fatalf("command answered %s", got)
	}
	file := until(t, s, provider.EvPermissionRequested)
	perm = file[len(file)-1]
	if perm.Tool != ToolFileChange || perm.ToolUseID != "call_3_0/n:2" || perm.ToolCallID != "call_3_0" ||
		perm.Permission.Text != "notes.txt" || !perm.AllowAlways {
		t.Fatalf("file approval %+v", perm)
	}
	if n := len(ofKind(file, provider.EvProcessingStarted)); n != 0 {
		t.Fatalf("an allowed approval restarted processing: %v", kinds(file))
	}
	if len(ofKind(file, provider.EvToolFinished)) == 0 {
		t.Fatalf("the command did not finish after its approval: %v", kinds(file))
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, Always: true, ToolUseID: perm.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "2")); got != `{"decision":"acceptForSession"}` {
		t.Fatalf("file change answered %s", got)
	}
	rest := until(t, s, provider.EvProcessingFinished)
	if len(ofKind(rest, provider.EvFilesModified)) != 1 || len(permissions(rest)) != 0 {
		t.Fatalf("after the approvals: %v", kinds(rest))
	}
	// A late answer for an approval already resolved sends nothing.
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: "call_2_0"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("late answer: %v", err)
	}
	if n := len(answers(t, r.log, "1")); n != 1 {
		t.Fatalf("command answered %d times", n)
	}
}

// declineOtherServer waits for the recording's elicitation of the
// koecode-test server (a server that is not the engine's, as the user's
// are): a permission card of its tool, with «always», which the person
// declines; the server gets decline.
func declineOtherServer(t *testing.T, r *rig, s *session) {
	t.Helper()
	evs := until(t, s, provider.EvPermissionRequested)
	perm := evs[len(evs)-1]
	if perm.Tool != "mcp__koecode-test__echo" || perm.Permission.Text != `{"text":"hi"}` || !perm.AllowAlways {
		t.Fatalf("elicitation of koecode-test %+v", perm)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: perm.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "0")); got != `{"action":"decline"}` {
		t.Fatalf("elicitation of koecode-test answered %s", got)
	}
}

// Deny answers decline, and the turn goes on: the server's resolution
// of a request the engine answered reports nothing (no turn event, no
// EvPermissionResolved), and the next approval is reported.
func TestApprovalsDecline(t *testing.T) {
	r := newRig(t, "command_edit")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "do the three steps"}); err != nil {
		t.Fatal(err)
	}
	declineOtherServer(t, r, s)
	evs := until(t, s, provider.EvPermissionRequested)
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: evs[len(evs)-1].ToolUseID}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "1")); got != `{"decision":"decline"}` {
		t.Fatalf("command answered %s", got)
	}
	evs = until(t, s, provider.EvPermissionRequested)
	if evs[len(evs)-1].Tool != ToolFileChange || len(ofKind(evs, provider.EvProcessingStarted)) != 0 ||
		len(ofKind(evs, provider.EvPermissionResolved)) != 0 {
		t.Fatalf("after the refusal: %v", kinds(evs))
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: false, Always: true, ToolUseID: evs[len(evs)-1].ToolUseID}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "2")); got != `{"decision":"decline"}` {
		t.Fatalf("file change answered %s", got)
	}
	until(t, s, provider.EvProcessingFinished)
}

// Approvals open at once are each reported when the server asks them, before
// any closes; an answer goes to the approval it names, any open one, and only
// once (one without an id, or a second one, grants nothing). The server's
// serverRequest/resolved of an approval the engine did not answer (the turn
// interrupted) reports EvPermissionResolved for it, not granted, and no
// processing_started nor the next approval again; one the engine answered
// reports nothing. A later answer for a resolved approval sends nothing
// (ErrNotPending).
func TestApprovalsAnsweredByIDAndResolved(t *testing.T) {
	const (
		started  = `{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`
		cmdItem  = `{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"commandExecution","id":"c1","command":"ls","cwd":"{{dir}}","status":"inProgress","commandActions":[]}}}}`
		fileItem = `{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"fileChange","id":"f1","changes":[{"path":"{{dir}}/a.txt","kind":{"type":"add"},"diff":"a\n"},{"path":"{{dir}}/b.txt","kind":{"type":"add"},"diff":"b\n"}],"status":"inProgress"}}}}`
	)
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		started, cmdItem, fileItem,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":5,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c1","startedAtMs":1,"command":"/bin/zsh -lc ls","cwd":"{{dir}}","commandActions":[{"type":"listFiles","command":"ls","path":null}]}}}`,
		`{"kind":"server","message":{"method":"item/fileChange/requestApproval","id":6,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"f1","startedAtMs":2,"reason":null,"grantRoot":null}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":7,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c2","approvalId":"cb","startedAtMs":3,"command":"rm x","cwd":"{{dir}}"}}}`,
		`{"kind":"client","message":{"id":6,"result":{"decision":"accept"}}}`,
		`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":6}}}`,
		`{"kind":"client","message":{"id":10,"method":"turn/interrupt","params":{"threadId":"{{thread}}","turnId":"t1"}}}`,
		`{"kind":"server","message":{"id":10,"result":{}}}`,
		`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":5}}}`,
		`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":7}}}`,
		`{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"interrupted","error":null}}}}`,
	)
	r := newRig(t, rec)
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	// The three approvals are reported with nothing answered yet.
	var asked []provider.Event
	for range 3 {
		evs := until(t, s, provider.EvPermissionRequested)
		asked = append(asked, evs[len(evs)-1])
	}
	if asked[0].ToolUseID != "c1/n:5" || asked[0].ToolCallID != "c1" || asked[0].Permission.Text != "ls" ||
		asked[1].ToolUseID != "f1/n:6" || asked[1].Tool != ToolFileChange || asked[1].Permission.Text != "a.txt, b.txt" ||
		asked[2].ToolUseID != "c2/n:7" || asked[2].ToolCallID != "c2" || asked[2].Permission.Text != "rm x" {
		t.Fatalf("approvals %+v", asked)
	}
	testutil.Eventually(t, "the turn in progress", 5*time.Second, func() bool {
		_, turn := s.mapper.activeTurn()
		return turn == "t1"
	})
	// An answer that names no approval goes nowhere.
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("answer without an id: %v", err)
	}
	// The second approval is answered while the first is still open.
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: "f1/n:6"}); err != nil {
		t.Fatal(err)
	}
	// Answered once: a second answer (another device's) sends nothing.
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: "f1/n:6"}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("second answer: %v", err)
	}
	if got := result(t, answer(t, r.log, "6")); got != `{"decision":"accept"}` {
		t.Fatalf("second approval answered %s", got)
	}
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvTurnInterrupted)
	var resolved []string
	for _, ev := range ofKind(evs, provider.EvPermissionResolved) {
		if ev.Resolution != provider.PermissionClosed {
			t.Fatalf("an interrupted approval reported an outcome the server never gave: %+v", ev)
		}
		resolved = append(resolved, ev.ToolUseID)
	}
	if !slices.Equal(resolved, []string{"c1/n:5", "c2/n:7"}) {
		t.Fatalf("resolved %v, events %v", resolved, kinds(evs))
	}
	if len(ofKind(evs, provider.EvProcessingStarted)) != 0 || len(permissions(evs)) != 0 {
		t.Fatalf("after the interrupt: %v", kinds(evs))
	}
	for _, id := range []string{"c1/n:5", "f1/n:6", "c2/n:7"} {
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: id}); !errors.Is(err, provider.ErrNotPending) {
			t.Fatalf("late answer %q: %v", id, err)
		}
	}
	if n := len(answers(t, r.log, "6")); n != 1 {
		t.Fatalf("second approval answered %d times", n)
	}
	for _, id := range []string{"5", "7"} {
		if n := len(answers(t, r.log, id)); n != 0 {
			t.Fatalf("resolved approval %s answered", id)
		}
	}
}

// Edge case: /clear and /compact close the open approvals: the ones not
// answered are declined and each is reported resolved, not granted
// (no processing_started: the session closes them by id), and a later
// answer sends nothing (ErrNotPending).
func TestCloseApprovals(t *testing.T) {
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":5,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c1","startedAtMs":1,"command":"ls"}}}`,
		`{"kind":"server","message":{"method":"item/fileChange/requestApproval","id":6,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"f1","startedAtMs":2}}}`,
	)
	r := newRig(t, rec)
	s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvPermissionRequested)
	until(t, s, provider.EvPermissionRequested)
	s.closeApprovals()
	for _, id := range []string{"5", "6"} {
		if got := result(t, answer(t, r.log, id)); got != `{"decision":"decline"}` {
			t.Fatalf("closed approval %s answered %s", id, got)
		}
	}
	for _, id := range []string{"c1/n:5", "f1/n:6"} {
		if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvPermissionResolved || ev.ToolUseID != id || ev.Resolution != provider.PermissionDenied {
			t.Fatalf("after closing the approvals: %+v", ev)
		}
	}
	for _, id := range []string{"c1/n:5", "f1/n:6", ""} {
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: id}); !errors.Is(err, provider.ErrNotPending) {
			t.Fatalf("answer %q after closing: %v", id, err)
		}
	}
	if err := s.Cancel(context.Background()); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the interrupt", 5*time.Second, func() bool {
		return len(script.Requests(t, r.log, "turn/interrupt")) == 1
	})
	for _, id := range []string{"5", "6"} {
		if n := len(answers(t, r.log, id)); n != 1 {
			t.Fatalf("approval %s answered %d times", id, n)
		}
	}
}

// The recorded approval of wider permissions is a
// permission; allow grants the profile asked for the turn, always for the
// session, deny none.
func TestApprovalPermissions(t *testing.T) {
	for _, c := range []struct {
		name string
		ans  provider.PermissionAnswer
		want string
	}{
		{"allow", provider.PermissionAnswer{Granted: true}, `{"permissions":{"network":{"enabled":true},"fileSystem":null},"scope":"turn"}`},
		{"always", provider.PermissionAnswer{Granted: true, Always: true}, `{"permissions":{"network":{"enabled":true},"fileSystem":null},"scope":"session"}`},
		{"deny", provider.PermissionAnswer{}, `{"permissions":{}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, "permissions")
			s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModeAcceptEdits})
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "ask for the network"}); err != nil {
				t.Fatal(err)
			}
			evs := until(t, s, provider.EvPermissionRequested)
			p := evs[len(evs)-1]
			if p.Tool != ToolPermissions || p.ToolUseID != "call_1_0/n:0" || p.ToolCallID != "call_1_0" || !p.AllowAlways ||
				p.Permission.Text != "The prompt asks for network access. (network)" {
				t.Fatalf("permissions approval %+v", p)
			}
			c.ans.ToolUseID = p.ToolUseID
			if err := s.AnswerPermission(context.Background(), c.ans); err != nil {
				t.Fatal(err)
			}
			if got := result(t, answer(t, r.log, "0")); got != c.want {
				t.Fatalf("answered %s, want %s", got, c.want)
			}
			evs = until(t, s, provider.EvProcessingFinished)
			if last := ofKind(evs, provider.EvResponse); len(last) == 0 || last[len(last)-1].Text != "Done." {
				t.Fatalf("the turn did not go on: %v", kinds(evs))
			}
		})
	}
}

// In plan mode the approvals of commands, files and permissions
// are declined at once and never shown (recordings of the real server).
func TestPlanModeDeclinesApprovals(t *testing.T) {
	for _, c := range []struct {
		recording string
		want      map[string]string
	}{
		{"command_edit", map[string]string{"1": `{"decision":"decline"}`, "2": `{"decision":"decline"}`}},
		{"permissions", map[string]string{"0": `{"permissions":{}}`}},
	} {
		t.Run(c.recording, func(t *testing.T) {
			r := newRig(t, c.recording)
			s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan})
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "write"}); err != nil {
				t.Fatal(err)
			}
			evs := until(t, s, provider.EvProcessingFinished)
			if n := len(permissions(evs)); n != 0 {
				t.Fatalf("%d approvals shown in plan mode: %v", n, kinds(evs))
			}
			for id, want := range c.want {
				if got := result(t, answer(t, r.log, id)); got != want {
					t.Fatalf("request %s answered %s, want %s", id, got, want)
				}
			}
		})
	}
}

// syncBuffer is a log the server's handler and the test share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *syncBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *syncBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// Every other request of the server is answered at once
// with its schema's refusal or a JSON-RPC error and a line in the log, and
// the turn does not wait; the engine's own MCP tool calls are accepted;
// an approval of another thread is declined; there are no questions.
func TestOtherServerRequests(t *testing.T) {
	req := func(id int, method, params string) string {
		b, _ := json.Marshal(map[string]any{"kind": "server", "message": map[string]any{"id": id, "method": method, "params": json.RawMessage(params)}})
		return string(b)
	}
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		req(20, "item/tool/requestUserInput", `{"threadId":"{{thread}}","turnId":"t1","itemId":"q1","questions":[]}`),
		req(21, "mcpServer/elicitation/request", `{"threadId":"{{thread}}","turnId":"t1","serverName":"github","mode":"form","message":"Allow?","requestedSchema":{"type":"object","properties":{}},"_meta":{"codex_approval_kind":"mcp_tool_call"}}`),
		req(22, "item/tool/call", `{"threadId":"{{thread}}","turnId":"t1","callId":"d1","tool":"x","arguments":{}}`),
		req(23, "account/chatgptAuthTokens/refresh", `{"reason":"unauthorized"}`),
		req(24, "attestation/generate", `{}`),
		req(25, "execCommandApproval", `{"conversationId":"{{thread}}","callId":"e1","command":["ls"],"cwd":"{{dir}}","parsedCmd":[]}`),
		req(26, "applyPatchApproval", `{"conversationId":"{{thread}}","callId":"p1","fileChanges":{}}`),
		req(27, "some/new/request", `{}`),
		req(28, "mcpServer/elicitation/request", `{"threadId":"{{thread}}","turnId":"t1","serverName":"koecode","mode":"form","message":"Allow the koecode MCP server to run tool \"list_tasks\"?","requestedSchema":{"type":"object","properties":{}},"_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"list_tasks"}}`),
		req(29, "item/commandExecution/requestApproval", `{"threadId":"other-thread","turnId":"x","itemId":"c9","startedAtMs":1,"command":"ls"}`),
		`{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed","error":null}}}}`,
	)
	r := newRig(t, rec)
	var logs syncBuffer
	r.p = New(Options{Executable: script.Build(t), Shell: "/bin/sh", Env: r.env, StartTimeout: 10 * time.Second,
		Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvPermissionRequested)
	if perm := evs[len(evs)-1]; perm.Tool != "mcp__github__elicitation" || perm.Permission.Text != "Allow?" {
		t.Fatalf("elicitation of github %+v", perm)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: evs[len(evs)-1].ToolUseID}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, provider.EvProcessingFinished)
	if n := len(permissions(evs)); n != 0 {
		t.Fatalf("%d more requests shown: %v", n, kinds(evs))
	}
	notFound := `error {"code":-32601,"message":"koecode does not handle `
	for id, want := range map[string]string{
		"20": notFound + `item/tool/requestUserInput"}`,
		"21": `{"action":"accept","content":{}}`,
		"22": `{"contentItems":[],"success":false}`,
		"23": notFound + `account/chatgptAuthTokens/refresh"}`,
		"24": notFound + `attestation/generate"}`,
		"25": `{"decision":{"denied":{"rejection":"koecode answers the v2 approvals only"}}}`,
		"26": `{"decision":{"denied":{"rejection":"koecode answers the v2 approvals only"}}}`,
		"27": notFound + `some/new/request"}`,
		"28": `{"action":"accept","content":{}}`,
		"29": `{"decision":"decline"}`,
	} {
		if got := result(t, answer(t, r.log, id)); got != want {
			t.Errorf("request %s answered %s, want %s", id, got, want)
		}
	}
	out := logs.String()
	for _, method := range []string{"item/tool/requestUserInput", "mcpServer/elicitation/request", "item/tool/call",
		"account/chatgptAuthTokens/refresh", "attestation/generate", "execCommandApproval", "applyPatchApproval", "some/new/request",
		"item/commandExecution/requestApproval"} {
		if !strings.Contains(out, "method="+method) {
			t.Errorf("no log line for %s", method)
		}
	}
	if err := s.AnswerQuestion(context.Background(), provider.QuestionAnswer{}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("AnswerQuestion: %v", err)
	}
}

// A subagent's approval open while the session's thread goes on writing. The
// thread's reply reaches the session when it completes, not held back until
// the approval closes; the turn's end ends the turn and does not report the
// approval again (it stays open); serverRequest/resolved reports
// EvPermissionResolved for it, with no processing_started or
// processing_finished.
func TestSubagentApprovalLetsTheAnswerThrough(t *testing.T) {
	th := recordings.Thread
	open := func(t *testing.T) *mapper {
		m := newRecMapper()
		notify(t, m, "turn/started", `{"threadId":"`+th+`","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}`)
		notify(t, m, "item/started", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"subAgentActivity","id":"a1","kind":"started","agentThreadId":"kid","agentPath":"/root/helper"}}`)
		ev := provider.Event{Kind: provider.EvPermissionRequested, Tool: ToolCommand, ToolUseID: "c9", SubagentID: "kid"}
		if got := m.ask("n:5", &approval{toolUseID: "c9"}, ev); len(got) != 1 || got[0].ToolUseID != "c9" {
			t.Fatalf("ask %+v", got)
		}
		for _, d := range []string{"Still ", "writing."} {
			// A reply is handed whole, when it completes.
			if evs := notify(t, m, "item/agentMessage/delta", `{"threadId":"`+th+`","turnId":"t1","itemId":"r1","delta":"`+d+`"}`); len(evs) != 0 {
				t.Fatalf("delta: %v", kinds(evs))
			}
		}
		return m
	}
	resolvedOnly := func(t *testing.T, evs []provider.Event) {
		t.Helper()
		if len(evs) != 1 || evs[0].Kind != provider.EvPermissionResolved || evs[0].ToolUseID != "c9" || evs[0].Resolution != provider.PermissionClosed {
			t.Fatalf("resolved: %v %+v", kinds(evs), evs)
		}
	}
	t.Run("resolved", func(t *testing.T) {
		m := open(t)
		resolvedOnly(t, notify(t, m, "serverRequest/resolved", `{"threadId":"kid","requestId":5}`))
		if evs := notify(t, m, "item/completed", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"agentMessage","id":"r1","text":"Still writing. Done."}}`); len(evs) != 1 || evs[0].Text != "Still writing. Done." {
			t.Fatalf("completed %+v", evs)
		}
		if m.turn.Replies.IsOpen("r1") {
			t.Fatal("the answer is still open")
		}
	})
	t.Run("completed while open", func(t *testing.T) {
		m := open(t)
		evs := notify(t, m, "item/completed", `{"threadId":"`+th+`","turnId":"t1","item":{"type":"agentMessage","id":"r1","text":"Still writing. Done."}}`)
		if len(evs) != 1 || evs[0].Kind != provider.EvResponse || evs[0].Text != "Still writing. Done." {
			t.Fatalf("answer while the approval is open: %v %+v", kinds(evs), evs)
		}
		if m.approvals.Len() == 0 {
			t.Fatal("the reply closed the approval")
		}
		resolvedOnly(t, notify(t, m, "serverRequest/resolved", `{"threadId":"kid","requestId":5}`))
		evs = notify(t, m, "turn/completed", `{"threadId":"`+th+`","turn":{"id":"t1","items":[],"status":"completed","error":null}}`)
		for _, ev := range evs {
			if ev.Kind == provider.EvResponse {
				t.Fatalf("the answer was handed twice: %+v", evs)
			}
		}
	})
	t.Run("turn ends first", func(t *testing.T) {
		m := open(t)
		evs := notify(t, m, "turn/completed", `{"threadId":"`+th+`","turn":{"id":"t1","items":[],"status":"completed","error":null}}`)
		got := kinds(evs)
		if len(got) < 2 || got[0] != provider.EvResponse || got[len(got)-1] != provider.EvProcessingFinished ||
			slices.Contains(got, provider.EvPermissionRequested) {
			t.Fatalf("turn end with the approval open: %v", got)
		}
		if m.approvals.Len() == 0 {
			t.Fatal("the turn's end closed the approval")
		}
		resolvedOnly(t, notify(t, m, "serverRequest/resolved", `{"threadId":"kid","requestId":5}`))
	})
	t.Run("answered by the engine", func(t *testing.T) {
		m := open(t)
		if a := m.answer("c9"); a == nil {
			t.Fatal("the approval is not open")
		}
		if a := m.answer("c9"); a != nil {
			t.Fatal("answered twice")
		}
		if evs := notify(t, m, "serverRequest/resolved", `{"threadId":"kid","requestId":5}`); len(evs) != 0 {
			t.Fatalf("resolved after the engine's answer: %v", kinds(evs))
		}
	})
}

// A second approval is reported when it is asked, while the first is open,
// and can be answered first, by its id.
func TestApprovalsReportedWhenAsked(t *testing.T) {
	m := newRecMapper()
	for i, id := range []string{"c1", "c2"} {
		ev := provider.Event{Kind: provider.EvPermissionRequested, Tool: ToolCommand, ToolUseID: id}
		if got := m.ask("n:"+strconv.Itoa(i), &approval{toolUseID: id}, ev); len(got) != 1 || got[0].ToolUseID != id {
			t.Fatalf("ask %s: %+v", id, got)
		}
	}
	if a := m.answer("c2"); a == nil || a.toolUseID != "c2" {
		t.Fatalf("answer c2: %+v", a)
	}
	if a := m.answer(""); a != nil {
		t.Fatal("an answer without an id was taken")
	}
	if a := m.answer("c1"); a == nil || a.toolUseID != "c1" {
		t.Fatalf("answer c1: %+v", a)
	}
}

// An approval of a tool of the engine's own MCP server follows
// provider.KoeCodeToolAllowed, as Claude Code's settings do: list_tasks runs,
// a tool out of the allow list (delete_session, start_process) is shown as a
// permission (no «always») and runs only once allowed; Koe runs the
// orchestrator's tools without asking but is asked about those with effect
// (send_message, delete_session); plan mode declines them all.
func TestKoeCodeToolApprovals(t *testing.T) {
	elicit := func(id int, tool string) string {
		return `{"kind":"server","message":{"id":` + strconv.Itoa(id) + `,"method":"mcpServer/elicitation/request","params":{"threadId":"{{thread}}","turnId":"t1","serverName":"koecode","mode":"form","message":"Allow the koecode MCP server to run tool \"` + tool + `\"?","requestedSchema":{"type":"object","properties":{}},"_meta":{"codex_approval_kind":"mcp_tool_call","tool_name":"` + tool + `","tool_params":{"session":"web"}}}}}`
	}
	head := []string{
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
	}
	end := `{"kind":"server","message":{"method":"turn/completed","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"completed","error":null}}}}`
	accept, decline := `{"action":"accept","content":{}}`, `{"action":"decline"}`

	t.Run("asks", func(t *testing.T) {
		rec := writeRecording(t, append(head, elicit(30, "list_tasks"), elicit(31, "delete_session"),
			`{"kind":"client","message":{"id":31,"result":{"action":"accept"}}}`,
			`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":31}}}`,
			elicit(32, "start_process"),
			`{"kind":"client","message":{"id":32,"result":{"action":"decline"}}}`,
			`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":32}}}`,
			end)...)
		r := newRig(t, rec)
		s := r.mustOpen("s1", provider.SessionConfig{})
		providertest.NextEvent(t, s)
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
			t.Fatal(err)
		}
		evs := until(t, s, provider.EvPermissionRequested)
		p := evs[len(evs)-1]
		if p.Tool != "mcp__koecode__delete_session" || !p.AllowAlways || p.Permission.Text != `{"session":"web"}` || string(p.Input) != `{"session":"web"}` || p.ToolUseID == "" {
			t.Fatalf("delete_session approval %+v", p)
		}
		if got := result(t, answer(t, r.log, "30")); got != accept {
			t.Fatalf("list_tasks answered %s", got)
		}
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, Always: true, ToolUseID: p.ToolUseID}); err != nil {
			t.Fatal(err)
		}
		if got := result(t, answer(t, r.log, "31")); got != accept {
			t.Fatalf("delete_session answered %s", got)
		}
		evs = until(t, s, provider.EvPermissionRequested)
		p = evs[len(evs)-1]
		if p.Tool != "mcp__koecode__start_process" {
			t.Fatalf("start_process approval %+v", p)
		}
		if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: p.ToolUseID}); err != nil {
			t.Fatal(err)
		}
		if got := result(t, answer(t, r.log, "32")); got != decline {
			t.Fatalf("start_process answered %s", got)
		}
		until(t, s, provider.EvProcessingFinished)
	})
	for _, c := range []struct {
		name string
		cfg  provider.SessionConfig
		tool string
		want string
	}{
		{"koe", provider.SessionConfig{Orchestrator: true}, "post_decision", accept},
		{"standard send", provider.SessionConfig{}, "send_message", accept},
		{"plan", provider.SessionConfig{PermissionMode: koewire.PermissionModePlan}, "delete_session", decline},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, writeRecording(t, append(head, elicit(31, c.tool), end)...))
			s := r.mustOpen("s1", c.cfg)
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
				t.Fatal(err)
			}
			if evs := until(t, s, provider.EvProcessingFinished); len(permissions(evs)) != 0 {
				t.Fatalf("shown: %v", kinds(evs))
			}
			if got := result(t, answer(t, r.log, "31")); got != c.want {
				t.Fatalf("%s answered %s, want %s", c.tool, got, c.want)
			}
		})
	}
	// Koe runs no tool with effect beyond its conversation without asking
	// (provider.KoeCodeEffectTools): send_message, delete_session and
	// define_mcp_server are shown as permissions and run only once
	// answered (the session layer withholds «always» for
	// provider.KoeAskTools, not the provider).
	for _, tool := range []string{"send_message", "delete_session", "define_mcp_server"} {
		t.Run("koe asks "+tool, func(t *testing.T) {
			rec := writeRecording(t, append(head, elicit(31, tool),
				`{"kind":"client","message":{"id":31,"result":{"action":"accept"}}}`,
				`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":31}}}`,
				end)...)
			r := newRig(t, rec)
			s := r.mustOpen("s1", provider.SessionConfig{Orchestrator: true, PermissionMode: koewire.PermissionModeAutoMode})
			providertest.NextEvent(t, s)
			if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
				t.Fatal(err)
			}
			evs := until(t, s, provider.EvPermissionRequested)
			p := evs[len(evs)-1]
			if p.Tool != "mcp__koecode__"+tool || !p.AllowAlways {
				t.Fatalf("approval %+v", p)
			}
			if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: p.ToolUseID}); err != nil {
				t.Fatal(err)
			}
			if got := result(t, answer(t, r.log, "31")); got != accept {
				t.Fatalf("%s answered %s", tool, got)
			}
			until(t, s, provider.EvProcessingFinished)
		})
	}
}

// One item can ask twice, so each approval goes by its item and its JSON-RPC
// request id, the item kept as its ToolCallID: with the first answered and
// the second open, a late answer naming the first is refused and sends
// nothing.
func TestTwoApprovalsOfOneItem(t *testing.T) {
	rec := writeRecording(t,
		`{"kind":"client","message":{"id":9,"method":"turn/start","params":{"threadId":"{{thread}}"}}}`,
		`{"kind":"server","message":{"id":9,"result":{"turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"turn/started","params":{"threadId":"{{thread}}","turn":{"id":"t1","items":[],"status":"inProgress","error":null}}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":5,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c1","startedAtMs":1,"command":"curl x"}}}`,
		`{"kind":"client","message":{"id":5,"result":{"decision":"accept"}}}`,
		`{"kind":"server","message":{"method":"serverRequest/resolved","params":{"threadId":"{{thread}}","requestId":5}}}`,
		`{"kind":"server","message":{"method":"item/commandExecution/requestApproval","id":6,"params":{"threadId":"{{thread}}","turnId":"t1","itemId":"c1","startedAtMs":2,"command":"curl x"}}}`,
		`{"kind":"client","message":{"id":6,"result":{"decision":"decline"}}}`,
	)
	r := newRig(t, rec)
	s := r.mustOpen("s1", provider.SessionConfig{PermissionMode: koewire.PermissionModeDefault})
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "go"}); err != nil {
		t.Fatal(err)
	}
	evs := until(t, s, provider.EvPermissionRequested)
	first := evs[len(evs)-1]
	if first.ToolUseID != "c1/n:5" || first.ToolCallID != "c1" {
		t.Fatalf("first approval %+v", first)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: first.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	evs = until(t, s, provider.EvPermissionRequested)
	second := evs[len(evs)-1]
	if second.ToolUseID != "c1/n:6" || second.ToolCallID != "c1" {
		t.Fatalf("second approval %+v", second)
	}
	// A second client's late answer to the first.
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{Granted: true, ToolUseID: first.ToolUseID}); !errors.Is(err, provider.ErrNotPending) {
		t.Fatalf("late answer to the first approval: %v, want ErrNotPending", err)
	}
	if err := s.AnswerPermission(context.Background(), provider.PermissionAnswer{ToolUseID: second.ToolUseID}); err != nil {
		t.Fatal(err)
	}
	if got := result(t, answer(t, r.log, "6")); got != `{"decision":"decline"}` {
		t.Fatalf("second approval answered %s", got)
	}
	if n := len(answers(t, r.log, "5")); n != 1 {
		t.Fatalf("first approval answered %d times", n)
	}
}
