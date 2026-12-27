// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakecodex/recordings"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The Codex sessions of the engine as KoeWire clients see them, with the real
// Codex provider over fakecodex replaying the recordings of the real codex
// app-server. A Codex session
// shows the same session state and chat items a Claude Code or OpenCode
// session shows: these mirror TestOpenCodeOverKoeWirePermission and
// TestOpenCodeOverKoeWireCancel.

// newCodexFixture is a dispatch fixture with the Codex provider over
// fakecodex replaying recording ("" for its default echo turns), and the
// fake's message log.
func newCodexFixture(t *testing.T, recording string) (*dispatchFixture, string) {
	t.Helper()
	cx, log := fakeprovider.New(t, recording)
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = append(cfg.Providers, cx)
	})
	return f, log
}

// createProviderSession creates a session of provider with model over
// session.create, in a new project, and waits until it runs, idle, with
// its agent's session.
func (f *dispatchFixture) createProviderSession(t *testing.T, w *koewireWatch, kind koewire.AgentProvider, model string) string {
	t.Helper()
	proj := koewireCreateProject(t, w.KoeWire, f.cwd)
	name := "agente"
	created, err := koewire.RPCSessionCreate.ParseResult(w.mustCall(t, koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Name: &name, Provider: &kind, Model: &model}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	w.sessionIs(t, id, "the session ready", func(s koewire.Session) bool {
		return s.Status == koewire.SessionStatusRunning && s.Activity == koewire.SessionActivityIdle && s.AgentSessionID != nil
	})
	return id
}

// TestCodexOverKoeWirePermission: the recorded turn whose koecode-test MCP
// server, command and file change ask shows what a Claude Code turn shows (the prompt, the tool, the
// pending permission, its outcome before the tool ends, the files, the
// reply); a question's answer is refused and the permission stays; allow
// and allow_always answer the two approvals and the turn ends with its
// reply.
func TestCodexOverKoeWirePermission(t *testing.T) {
	f, log := newCodexFixture(t, "command_edit")
	c := f.watchKoeWire(t)
	other := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderCodex, "gpt-6-luna")

	c.send(t, id, "M1", "Do the three steps.")
	// First the recording's koecode-test MCP server (not the engine's, as
	// the user's are) asks for its echo tool: a permission card, allowed.
	if p := c.pending(t, id, nil); p.Tool != "mcp__koecode-test__echo" || !p.AllowAlways {
		t.Fatalf("other server's pending_permission %+v", p)
	}
	c.answer(t, id, koewire.PermissionAnswerParamsDecisionAllow)
	p := c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Tool == "commandExecution" })
	if p.Tool != "commandExecution" || p.Message.Text != "touch koe-marker.txt" || !p.AllowAlways || p.Question != nil {
		t.Fatalf("pending_permission %+v", p)
	}
	c.item(t, id, "the prompt", func(it koewire.ChatItem) bool {
		return it.Kind == koewire.ChatItemKindUser && it.User != nil && it.User.Text == "Do the three steps."
	})

	// A question's answer while a permission is pending: refused, and
	// nothing is lost.
	if res := other.call(t, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: p.RequestID}); res.Error == nil || res.Error.Message == "" {
		t.Errorf("question.answer during a permission: %+v", res)
	}
	if s := waitSessionRunning(t, other.KoeWire, id); s.PendingPermission == nil || s.PendingPermission.Tool != "commandExecution" {
		t.Fatalf("the permission was lost: %+v", s.PendingPermission)
	}

	// Another client allows the command: every client sees the outcome
	// before the command ends, and the file change asks next.
	other.answer(t, id, koewire.PermissionAnswerParamsDecisionAllow)
	file := c.pending(t, id, func(p *koewire.PendingPermission) bool { return p.Tool == "fileChange" })
	if file.Message.Text != "notes.txt" {
		t.Errorf("file permission %+v", file)
	}
	if o := c.outcome(t, id, "commandExecution"); o != koewire.ChatPermissionOutcomeAllowed {
		t.Fatalf("command outcome %s", o)
	}
	outcomeAt, endedAt := -1, -1
	for i, fr := range c.seen {
		m, ok := fr.Msg.(*koewire.ChatUpsert)
		if !ok || m.Item.SessionID != id {
			continue
		}
		switch it := m.Item; {
		case outcomeAt < 0 && it.Permission != nil && it.Permission.Tool == "commandExecution" && it.Permission.Outcome != nil:
			outcomeAt = i
		case endedAt < 0 && it.Tool != nil && it.Tool.Name == "commandExecution" && it.Tool.State != koewire.ChatToolStateRunning:
			endedAt = i
		}
	}
	if endedAt >= 0 && endedAt < outcomeAt {
		t.Errorf("the command ended before its permission's outcome: %s", frameTypes(c.seen))
	}

	// Always for the file change: accepted for the session, and the turn
	// ends with the recorded answer.
	c.answer(t, id, koewire.PermissionAnswerParamsDecisionAllowAlways)
	if o := c.outcome(t, id, "fileChange"); o != koewire.ChatPermissionOutcomeAllowedAlways {
		t.Errorf("file outcome %s", o)
	}
	c.reply(t, id, "Done.")
	c.idle(t, id)
	for _, kind := range []koewire.ChatItemKind{koewire.ChatItemKindUser, koewire.ChatItemKindTool, koewire.ChatItemKindPermission, koewire.ChatItemKindFiles, koewire.ChatItemKindAssistant} {
		if len(c.chat(id, kind)) == 0 {
			t.Errorf("no %s item in the turn", kind)
		}
	}

	// What the server got: accept for the command, acceptForSession for
	// the file change.
	decisions := map[string]bool{}
	for _, r := range readAnswers(t, log) {
		decisions[r] = true
	}
	if !decisions[`{"decision":"accept"}`] || !decisions[`{"decision":"acceptForSession"}`] {
		t.Errorf("answers sent to the server: %v", decisions)
	}
}

// TestCodexOverKoeWireCancel: session.cancel interrupts the recorded long
// answer as with Claude Code (turn/interrupt): the session goes back to
// idle and takes another prompt. The prompt sent during the turn is
// steered into it.
func TestCodexOverKoeWireCancel(t *testing.T) {
	f, log := newCodexFixture(t, "steer_interrupt")
	c := f.watchKoeWire(t)
	id := f.createProviderSession(t, c, koewire.AgentProviderCodex, "gpt-6-luna")
	c.send(t, id, "C1", "Count slowly.")
	// The turn is in progress once the recorded turn/started came: a
	// prompt now is steered into it.
	testutil.Eventually(t, "the turn started", 10*time.Second, func() bool {
		return len(cxRequests(t, log, "turn/start")) > 0
	})
	c.sessionIs(t, id, "the session working", func(s koewire.Session) bool { return s.Activity == koewire.SessionActivityWorking })
	c.send(t, id, "C2", "Also say KOE.")
	testutil.Eventually(t, "the prompt steered into the turn", 10*time.Second, func() bool {
		return len(cxRequests(t, log, "turn/steer")) > 0
	})
	c.mustCall(t, koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: id})
	c.idle(t, id)
	if n := len(cxRequests(t, log, "turn/interrupt")); n != 1 {
		t.Fatalf("turn/interrupt sent %d times", n)
	}

	// Another prompt: answered. (The interrupted turn's own end may still
	// be on its way: the prompt is steered or, refused, a new turn.)
	c.send(t, id, "C3", "pong")
	c.reply(t, id, "echo: pong")
	c.idle(t, id)
}

// cxRequests are the requests of method the fake read.
func cxRequests(t *testing.T, log, method string) []recordings.Message {
	t.Helper()
	return cxscript.Requests(t, log, method)
}

// readAnswers are the results, compacted, of the engine's answers to the
// fake's requests (its approvals).
func readAnswers(t *testing.T, log string) []string {
	t.Helper()
	var out []string
	for _, r := range cxscript.ReadLog(t, log) {
		m := r.Decode()
		if !m.IsResponse() || len(m.Result) == 0 {
			continue
		}
		var b bytes.Buffer
		if err := json.Compact(&b, m.Result); err == nil {
			out = append(out, b.String())
		}
	}
	return out
}

// waitKoeWireRunning is the session as session.list gives it once it runs.
func waitKoeWireRunning(t *testing.T, c *testclient.KoeWire, id string) koewire.Session {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		list, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list.Sessions, func(s koewire.Session) bool { return s.ID == id })
		if i < 0 {
			t.Fatalf("session.list without the session: %+v", list.Sessions)
		}
		if s := list.Sessions[i]; s.Status == koewire.SessionStatusRunning && s.AgentSessionID != nil {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("session never ran: %+v", list.Sessions[i])
		}
		time.Sleep(20 * time.Millisecond)
	}
}
