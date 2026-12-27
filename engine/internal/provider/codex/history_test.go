// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// gone waits until none of pids runs.
func gone(t *testing.T, what string, pids ...int) {
	t.Helper()
	testutil.Eventually(t, what+": no process left", 5*time.Second, func() bool {
		for _, pid := range pids {
			if platform.ProcessExists(pid) {
				return false
			}
		}
		return true
	})
}

// historyOnly opens session id only to read the history of thread, as the
// engine does for a session that is not running.
func (r *rig) historyOnly(id, thread string) *session {
	r.T.Helper()
	return r.mustOpen(id, provider.SessionConfig{AgentSessionID: thread, HistoryOnly: true})
}

// The history of a stopped session, read by a
// server opened only for it, has both prompts and answers with the ids of
// the live chat (the client's message ids while the engine runs, the
// item's after a restart); the read starts, resumes and runs nothing, and
// no server is left once the session is closed.
func TestHistoryAfterRestart(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	thread := providertest.NextEvent(t, s).AgentSessionID
	var answers []string
	for i, text := range []string{"one", "two"} {
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: text, MessageID: fmt.Sprintf("m-%d", i+1)}); err != nil {
			t.Fatal(err)
		}
		evs := until(t, s, provider.EvProcessingFinished)
		resp := ofKind(evs, provider.EvResponse)
		answers = append(answers, resp[len(resp)-1].ID)
	}
	live, err := s.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	_ = os.Remove(r.log)

	check := func(items []koewire.ChatItem, users ...string) {
		t.Helper()
		if len(items) != 4 {
			t.Fatalf("history %+v", items)
		}
		for i, it := range items {
			if it.SessionID != "s1" {
				t.Fatalf("item %+v", it)
			}
			switch i % 2 {
			case 0:
				if it.Kind != koewire.ChatItemKindUser || it.User.Text != []string{"one", "two"}[i/2] || it.ID != users[i/2] {
					t.Fatalf("item %d %+v", i, it)
				}
			case 1:
				if it.Kind != koewire.ChatItemKindAssistant || it.ID != answers[i/2] || it.Assistant.Text != "echo: "+[]string{"one", "two"}[i/2] {
					t.Fatalf("item %d %+v", i, it)
				}
			}
		}
	}
	check(live, "m-1", "m-2")

	h := r.historyOnly("s1", thread)
	pid := h.srv.Proc.Pid()
	items, err := h.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	check(items, "m-1", "m-2")
	_ = h.Close()
	gone(t, "history read", pid)
	methods := script.Methods(t, r.log)
	for _, m := range []string{"thread/start", "thread/resume", "turn/start", "thread/read"} {
		if slices.Contains(methods, m) {
			t.Fatalf("the read sent %s: %v", m, methods)
		}
	}
	if !slices.Contains(methods, "thread/items/list") {
		t.Fatalf("methods %v", methods)
	}

	// The engine restarted: the client's ids are gone, the items' stay.
	r.p = New(r.p.opts)
	h = r.historyOnly("s1-again", thread)
	items, err = h.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 4 || items[0].ID == "m-1" || items[0].ID == "" || items[2].ID == items[0].ID ||
		items[1].ID != answers[0] || items[3].ID != answers[1] {
		t.Fatalf("history after a restart %+v", items)
	}
}

// Edge case: a session never started (no thread) has an empty history and
// starts no server; a thread the server does not know (its recorded
// answer) has an empty history too.
func TestHistoryWithoutThread(t *testing.T) {
	r := newRig(t, "")
	h := r.historyOnly("s1", "")
	if h.srv != nil {
		t.Fatal("a server was started")
	}
	items, err := h.History(context.Background())
	if err != nil || items != nil {
		t.Fatalf("history %+v %v", items, err)
	}
	if _, err := os.Stat(r.log); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the fake ran: %v", err)
	}

	h = r.historyOnly("s2", "no-such-thread")
	items, err = h.History(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatalf("history %+v %v", items, err)
	}
}

// The not-found answer History reads as empty is the one the real
// server gave for a thread it does not know (recordings/unknown_thread).
func TestUnknownThreadAnswerRecorded(t *testing.T) {
	rec, err := recordings.Load("unknown_thread")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, st := range rec.Steps {
		for _, l := range st.Lookups {
			if !strings.Contains(string(l.Request), recordings.UnknownThreadPlace) {
				continue
			}
			var res struct {
				Error *jsonrpc.Error `json:"error"`
			}
			if err := json.Unmarshal(l.Response, &res); err != nil || res.Error == nil {
				t.Fatalf("lookup %s: %v", l.Response, err)
			}
			if !threadUnknown(res.Error) {
				t.Fatalf("the recorded answer %+v is not read as an unknown thread", res.Error)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no thread/items/list of an unknown thread in the recording")
	}
	// The same code with another message, or the message with another
	// code, is a failure.
	for _, e := range []*jsonrpc.Error{{Code: unknownThreadCode, Message: "method not found: thread/items/list"}, {Code: -32600, Message: unknownThreadMessage}} {
		if threadUnknown(fmt.Errorf("wrapped: %w", e)) {
			t.Errorf("%+v read as an unknown thread", e)
		}
	}
}

// Any other failure of thread/items/list (an error answer, a
// result that cannot be read, the server's end) is History's error, not
// an empty history.
func TestHistoryErrors(t *testing.T) {
	for _, tc := range []struct {
		mode  string
		check func(error) bool
	}{
		{script.ModeItemsFail, func(err error) bool {
			var rpcErr *jsonrpc.Error
			return errors.As(err, &rpcErr) && rpcErr.Code == -32603
		}},
		{script.ModeItemsMalformed, func(err error) bool {
			var typeErr *json.UnmarshalTypeError
			return errors.As(err, &typeErr)
		}},
		{script.ModeItemsDie, func(err error) bool { return errors.Is(err, jsonrpc.ErrClosed) }},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			r := newRig(t, "", script.EnvMode+"="+tc.mode)
			h := r.historyOnly("s1", "th-1")
			items, err := h.History(context.Background())
			if err == nil || items != nil || !tc.check(err) {
				t.Fatalf("history %+v, err %v (%T)", items, err, err)
			}
		})
	}
}

// Recordings command_edit and subagent: the history's items have
// the ids the live events give them (tools by their item id, the answer
// by its item id), tools succeeded with their input, and a subagent as
// its thread, not running; reasoning stays out.
func TestHistoryRecorded(t *testing.T) {
	m := newRecMapper()
	evs := replayInto(t, m, "command_edit", nil)
	var liveIDs []string
	for _, ev := range evs {
		switch ev.Kind {
		case provider.EvToolStarted:
			liveIDs = append(liveIDs, ev.ToolUseID)
		case provider.EvResponse:
			if !slices.Contains(liveIDs, ev.ID) {
				liveIDs = append(liveIDs, ev.ID)
			}
		}
	}

	r := newRig(t, "command_edit")
	h := r.historyOnly("s1", recordings.Thread)
	items, err := h.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items[1:] {
		got = append(got, it.ID)
	}
	if items[0].Kind != koewire.ChatItemKindUser || !slices.Equal(got, liveIDs) {
		t.Fatalf("history ids %v, live %v", got, liveIDs)
	}
	for _, it := range items {
		if it.Kind == koewire.ChatItemKindTool && (it.Tool.State != koewire.ChatToolStateSucceeded || it.Tool.ToolUseID != it.ID || it.Tool.Input == nil) {
			t.Fatalf("tool %+v", it.Tool)
		}
	}
	if it := items[2]; it.Tool.Name != ToolCommand || it.Tool.Input["command"] == nil {
		t.Fatalf("command %+v", it.Tool)
	}

	r = newRig(t, "subagent")
	h = r.historyOnly("s1", recordings.Thread)
	items, err = h.History(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var kindsOf []koewire.ChatItemKind
	for _, it := range items {
		kindsOf = append(kindsOf, it.Kind)
	}
	if !slices.Equal(kindsOf, []koewire.ChatItemKind{koewire.ChatItemKindUser, koewire.ChatItemKindSubagent, koewire.ChatItemKindAssistant}) {
		t.Fatalf("kinds %v", kindsOf)
	}
	if sa := items[1]; sa.ID == "" || sa.Subagent.AgentID != sa.ID || sa.Subagent.SubagentType != "child" || sa.Subagent.Running {
		t.Fatalf("subagent %+v", sa.Subagent)
	}
}

// entry is a thread item of the history, as thread/items/list gives it.
func entry(t *testing.T, ms int64, item string) protocol.ThreadItemEntry {
	t.Helper()
	var e protocol.ThreadItemEntry
	if err := json.Unmarshal([]byte(`{"turnId":"t","startedAtMs":`+strconv.FormatInt(ms, 10)+`,"item":`+item+`}`), &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// A tool the user declined is failed, one still running is
// running, a reasoning item is a thought; the history keeps the last 500
// items.
func TestHistoryItems(t *testing.T) {
	rel := func(p string) string { return p }
	items := historyItems([]protocol.ThreadItemEntry{
		entry(t, 1, `{"type":"commandExecution","id":"c1","command":"rm x","cwd":"/p","status":"declined","commandActions":[]}`),
		entry(t, 2, `{"type":"fileChange","id":"f1","changes":[{"path":"a","kind":{"type":"add"},"diff":"x"}],"status":"declined"}`),
		entry(t, 3, `{"type":"commandExecution","id":"c2","command":"sleep 9","cwd":"/p","status":"inProgress","commandActions":[]}`),
		entry(t, 4, `{"type":"commandExecution","id":"c3","command":"false","cwd":"/p","status":"completed","exitCode":1,"commandActions":[]}`),
		entry(t, 5, `{"type":"reasoning","id":"r1","summary":[],"content":[]}`),
		entry(t, 6, `{"type":"contextCompaction","id":"k1"}`),
	}, "s1", rel, nil)
	want := []koewire.ChatToolState{koewire.ChatToolStateFailed, koewire.ChatToolStateFailed, koewire.ChatToolStateRunning, koewire.ChatToolStateFailed}
	if len(items) != len(want)+1 {
		t.Fatalf("items %+v", items)
	}
	for i, it := range items[:len(want)] {
		if it.Tool.State != want[i] || it.Ts != int64(i+1) {
			t.Fatalf("item %d %+v %+v", i, it, it.Tool)
		}
	}
	// The reasoning is a thought, empty when it has no summary.
	if th := items[len(want)]; th.ID != "r1" || th.Kind != koewire.ChatItemKindThought || th.Thought == nil || th.Thought.Text != "" {
		t.Fatalf("thought %+v", th)
	}

	var many []protocol.ThreadItemEntry
	for i := range 600 {
		many = append(many, entry(t, int64(i), fmt.Sprintf(`{"type":"agentMessage","id":"a%d","text":"t%d"}`, i, i)))
	}
	items = historyItems(many, "s1", rel, nil)
	if len(items) != provider.HistoryItemLimit || items[0].ID != "a100" || items[len(items)-1].ID != "a599" {
		t.Fatalf("%d items, %s..%s", len(items), items[0].ID, items[len(items)-1].ID)
	}
}

// Edge case: closing a session, or deleting it (the host closes
// its owner), leaves no process of the server nor of what it started (its
// MCP server).
func TestNoProcessLeft(t *testing.T) {
	r := newRig(t, "")
	// An MCP server of each session, that runs until it is ended and
	// writes its pid.
	mcp := func() (*provider.MCPServer, string) {
		dir := t.TempDir()
		pidFile := filepath.Join(dir, "mcp.pid")
		return &provider.MCPServer{Command: fakecli.Write(t, filepath.Join(dir, "mcp"), fakecli.Spec{Pid: pidFile, SleepMS: 300_000})}, pidFile
	}
	pids := func(s *session, pidFile string) []int {
		t.Helper()
		return []int{testutil.ReadPid(t, pidFile, 5*time.Second), s.srv.Proc.Pid()}
	}

	m, pidFile := mcp()
	s := r.mustOpen("s1", provider.SessionConfig{KoeCodeMCP: m})
	providertest.NextEvent(t, s)
	closed := pids(s, pidFile)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	gone(t, "closed session", closed...)

	m, pidFile = mcp()
	s = r.mustOpen("s2", provider.SessionConfig{KoeCodeMCP: m})
	providertest.NextEvent(t, s)
	deleted := pids(s, pidFile)
	if err := r.Procs.CloseOwner(context.Background(), host.SessionOwner("s2")); err != nil {
		t.Fatal(err)
	}
	gone(t, "deleted session", deleted...)
	_ = s.Close()
}
