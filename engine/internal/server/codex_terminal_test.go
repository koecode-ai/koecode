// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	cxscript "koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The agent terminal of a Codex session over KoeWire (TerminalOnDemand), as
// TestOpenCodeAgentTerminalOverKoeWire: nothing runs in the agent slot and
// input alone starts nothing; a viewer, before the thread's first turn,
// starts the TUI (the fake's, `resume --remote ws://127.0.0.1:…
// --remote-auth-token-env … -- <thread>`), which joins the session's own
// server with its token; the first turn, from the chat, runs with the TUI
// open; a second viewer gets its
// dump; once both left the TUI stops and the server and the session go
// on, on the same thread. Nothing is made in the temporary folder.
func TestCodexAgentTerminalOverKoeWire(t *testing.T) {
	opts, log := fakeprovider.Options(t, "")
	cx := codex.New(opts)
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.UnwatchedGrace = 200 * time.Millisecond
		cfg.Providers = append(cfg.Providers, cx)
	})
	// After the fixture: its socket's path stays short.
	temp := fakeprovider.TempDir(t)
	c1, _ := f.koewireWelcome(t)
	proj := koewireCreateProject(t, c1, f.cwd)
	kind := koewire.AgentProviderCodex
	created, err := koewire.RPCSessionCreate.ParseResult(c1.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	owner := host.SessionOwner(id)
	idle := func() bool {
		s, ok := f.m.Session(id)
		return ok && s.Status == koewire.SessionStatusRunning && s.Activity == koewire.SessionActivityIdle && s.AgentSessionID != nil
	}
	testutil.Eventually(t, "the Codex session running and idle", 15*time.Second, idle)
	was, _ := f.m.Session(id)
	thread := *was.AgentSessionID
	if got, err := os.ReadDir(temp); err != nil || len(got) != 0 {
		t.Fatalf("the session made %v in the temporary folder (%v)", got, err)
	}

	c1.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "agent", Data: []byte("hello\r")})
	if r := c1.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); r.Error != nil {
		t.Fatalf("engine.ping: %+v", r.Error)
	}
	time.Sleep(300 * time.Millisecond)
	if f.m.Host().Get(owner, string(term.SlotAgent)) != nil {
		t.Fatal("input with nobody subscribed started the agent terminal")
	}

	// The TUI can print before the RPC returns. Consume those frames first.
	read := func(c *testclient.KoeWire, out, want string, kept []koewire.Frame) string {
		t.Helper()
		appendOutput := func(fr koewire.Frame) {
			if m, ok := fr.Msg.(*koewire.TerminalOut); ok && m.Slot == "agent" {
				out += string(m.Data)
			}
		}
		for _, fr := range kept {
			appendOutput(fr)
		}
		for !strings.Contains(out, want) {
			fr, _, err := c.Frame(ctxT(t))
			if err != nil {
				t.Fatalf("waiting for %q in the agent terminal (%q): %v", want, out, err)
			}
			appendOutput(fr)
		}
		return out
	}

	// Before the first turn: the TUI joins the thread.
	r, kept := c1.CallKeep(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{
		SessionID: id, Slot: "agent", Cols: ptr(int64(100)), Rows: ptr(int64(30)), Drive: ptr(true)})
	res, err := koewire.RPCTerminalSubscribe.ParseResult(r)
	if err != nil {
		t.Fatalf("terminal.subscribe: %v", err)
	}
	out := read(c1, string(res.Buffer), "fakecodex tui: resumed "+thread, kept)
	if !strings.Contains(out, "check_for_update_on_startup=false resume --remote ws://127.0.0.1:") ||
		!strings.Contains(out, " --remote-auth-token-env KOECODE_CODEX_REMOTE_TOKEN ") ||
		!strings.Contains(out, " -- "+thread) {
		t.Errorf("the TUI's arguments: %q", out)
	}
	if tm := f.m.Host().Get(owner, string(term.SlotAgent)); tm == nil || tm.Waiting() || tm.Process() == nil {
		t.Fatalf("the agent slot before the first turn: %v, want the TUI running", tm)
	}

	// The first turn, from the chat, with the TUI open.
	r, kept = c1.CallKeep(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "m-1", Text: "first"})
	if r.Error != nil {
		t.Fatalf("session.send: %+v", r.Error)
	}
	read(c1, out, "agent: echo: first", kept)
	testutil.Eventually(t, "idle after the turn", 15*time.Second, idle)

	c2 := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res2, err := koewire.RPCTerminalSubscribe.ParseResult(c2.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "agent"}))
	if err != nil {
		t.Fatalf("second terminal.subscribe: %v", err)
	}
	if !strings.Contains(string(res2.Buffer), "resumed "+thread) {
		t.Errorf("second viewer's dump %q", res2.Buffer)
	}
	for _, c := range []*testclient.KoeWire{c1, c2} {
		if r := c.Call(koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: id, Slot: "agent"}); r.Error != nil {
			t.Fatalf("terminal.close: %+v", r.Error)
		}
	}
	testutil.Eventually(t, "the TUI stopped once its last viewer left", 10*time.Second, func() bool {
		return f.m.Host().Get(owner, string(term.SlotAgent)) == nil
	})

	// The session goes on, on the same thread.
	n := len(cxscript.Requests(t, log, "turn/start"))
	if r := c1.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "m-2", Text: "still here"}); r.Error != nil {
		t.Fatalf("session.send: %+v", r.Error)
	}
	testutil.Eventually(t, "the turn", 15*time.Second, func() bool { return len(cxscript.Requests(t, log, "turn/start")) == n+1 })
	testutil.Eventually(t, "idle after the turn", 15*time.Second, idle)
	if p := cxscript.Requests(t, log, "turn/start")[n]; !strings.Contains(string(p.Params), thread) {
		t.Errorf("turn/start %s, not on thread %s", p.Params, thread)
	}

	// Closing it leaves no process of it and nothing in the temporary
	// folder.
	if r := c1.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); r.Error != nil {
		t.Fatalf("session.close: %+v", r.Error)
	}
	testutil.Eventually(t, "the session's processes gone", 10*time.Second, func() bool {
		for _, g := range f.m.Host().Processes() {
			if g.Owner != nil && *g.Owner == owner {
				return false
			}
		}
		return true
	})
	if left, _ := os.ReadDir(temp); len(left) != 0 {
		t.Fatalf("left in the temporary folder: %v", left)
	}
}

// Each session says whether it has an agent terminal to a client:
// Claude Code and Codex do (Codex not on Windows; OpenCode in
// TestProviderCapabilitiesOverKoeWire, ACP in TestWithAgentTerminal).
func TestAgentTerminalAnnouncedOverKoeWire(t *testing.T) {
	cx, _ := fakeprovider.New(t, "")
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.Providers = append(cfg.Providers, cx)
	})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	proj := koewireCreateProject(t, c, f.cwd)
	ids := map[koewire.AgentProvider]string{}
	for _, kind := range []koewire.AgentProvider{koewire.AgentProviderClaudeCode, koewire.AgentProviderCodex} {
		created, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind}))
		if err != nil {
			t.Fatal(err)
		}
		ids[kind] = created.Session.ID
	}
	running := func(id string) func() bool {
		return func() bool {
			s, ok := f.m.Session(id)
			return ok && s.Status == koewire.SessionStatusRunning && s.AgentSessionID != nil
		}
	}
	for _, id := range ids {
		testutil.Eventually(t, "the session running", 15*time.Second, running(id))
	}
	list := func(c *testclient.KoeWire) map[string]koewire.Session {
		l, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]koewire.Session{}
		for _, s := range l.Sessions {
			out[s.ID] = s
		}
		return out
	}
	now := list(c)
	for kind, want := range map[koewire.AgentProvider]bool{koewire.AgentProviderClaudeCode: true, koewire.AgentProviderCodex: true} {
		s := now[ids[kind]]
		if got := slices.Contains(s.ProviderCapabilities, koewire.ProviderCapabilityAgentTerminal); got != want {
			t.Errorf("%s: agent_terminal %v, want %v (%v)", kind, got, want, s.ProviderCapabilities)
		}
	}
}
