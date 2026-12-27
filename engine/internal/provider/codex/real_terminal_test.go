// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_real

package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// realClient is another client of a session's real app-server, joined with
// the session's token as the agent terminal's TUI joins it, through the engine's
// own WebSocket stream and JSON-RPC connection (what the server sends on
// its own is dropped).
type realClient struct {
	t    *testing.T
	ws   *jsonrpc.WSStream
	conn *jsonrpc.Conn
}

func dialReal(t *testing.T, ep *endpoint) *realClient {
	t.Helper()
	c, err := ep.dial(testutil.Context(t, realWait))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ws := jsonrpc.NewWSStream(ctx, c)
	k := &realClient{t: t, ws: ws, conn: jsonrpc.New(ws, ws, jsonrpc.Options{Name: "codex test client", Timeout: realWait})}
	if _, err := k.call("initialize", map[string]any{"clientInfo": map[string]any{"name": "codex-tui-test", "version": "0"}}); err != nil {
		t.Fatal(err)
	}
	if err := k.conn.Notify("initialized", nil); err != nil {
		t.Fatal(err)
	}
	return k
}

// call sends a request and waits for its result.
func (k *realClient) call(method string, params any) (json.RawMessage, error) {
	var out json.RawMessage
	err := k.conn.Call(testutil.Context(k.t, realWait), method, params, &out)
	return out, err
}

// drop goes without closing the connection, as a client that died.
func (k *realClient) drop() { _ = k.ws.Drop() }

// policy is the thread's policy as another client resuming it sees it:
// what differs from the session's (threadSettings.mismatch), nil when
// none.
func (k *realClient) policy(s *session, thread string) []any {
	k.t.Helper()
	raw, err := k.call(protocol.MethodThreadResume, map[string]any{"threadId": thread})
	if err != nil {
		k.t.Fatalf("another client's resume: %v", err)
	}
	var res protocol.ThreadResumeResponse
	if err := json.Unmarshal(raw, &res); err != nil {
		k.t.Fatalf("the resume's response: %v", err)
	}
	return settingsOf(s.Cfg, nil).mismatch(res.ApprovalPolicy, res.ApprovalsReviewer, res.Sandbox)
}

// The agent terminal against the real server and the real TUI: the
// app-server listens on the loopback and
// lets in only the session's token; the terminal runs `codex resume
// --remote` on the thread before its first turn (the app-server rejoins a
// running thread, turns or not); a prompt typed in the TUI is the thread's
// first turn, reaches the session as a prompt typed elsewhere and is
// answered; once the TUI is gone, and another client of the server goes
// without closing its connection, the session's next turn runs.
func TestRealAgentTerminal(t *testing.T) {
	r := openReal(t, koewire.PermissionModeDefault, realOpts{})
	s := r.S.(*session)
	if s.srv.ep == nil {
		t.Fatal("the real server does not listen on the loopback")
	}
	// Without the token, or with another, the real server lets nobody in.
	for _, h := range []http.Header{nil, {"Authorization": {"Bearer " + strings.Repeat("0", 64)}}} {
		c, res, err := websocket.Dial(testutil.Context(t, realWait), s.srv.ep.url, &websocket.DialOptions{HTTPHeader: h})
		if err == nil {
			c.CloseNow()
			t.Fatal("the real server took a client without the session's token")
		}
		if res == nil || res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("a client without the token: %v, want HTTP 401", err)
		}
	}
	thread := s.AgentSessionID()
	// Before its first turn the terminal runs the TUI on the thread.
	l := s.Launch()
	if args := l.Command.Args; l.Terminal != provider.TerminalOnDemand || l.Waiting != "" || !slices.Contains(args, s.srv.ep.url) || len(args) == 0 || args[len(args)-1] != thread {
		t.Fatalf("launch before the first turn: %v %q %v", l.Terminal, l.Waiting, l.Command.Args)
	}
	spec := l.Command
	spec.Cols, spec.Rows = 120, 40
	tm, err := s.Cfg.Spawner.Start("agent", spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Cfg.Spawner.Close("agent") })
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the terminal shows:\n%s", strings.Join(tm.ScreenText(), "\n"))
		}
	})
	shows := func(what, want string) {
		t.Helper()
		testutil.Eventually(t, "the terminal showing "+what, realWait, func() bool {
			return strings.Contains(string(tm.Scrollback()), want)
		})
	}
	shows("the TUI", "OpenAI Codex")
	from := r.Mark()
	// A command the agent runs for a turn typed in the TUI (which holds
	// the token) runs on the server: its environment lacks the token.
	r.Budget.Prompt(t)
	for _, b := range []string{"From the terminal. [run env > tui-env.txt]", "\r"} {
		if err := tm.WriteWait(testutil.Context(t, realWait), []byte(b)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(300 * time.Millisecond)
	}
	r.NextOf(func(ev provider.Event) bool {
		return ev.Kind == provider.EvPromptSubmitted && strings.Contains(ev.Text, "From the terminal.")
	})
	r.Next(provider.EvProcessingFinished)
	if len(r.Since(from, provider.EvResponse)) == 0 {
		t.Errorf("no answer to the terminal's turn: %s", r.Kinds())
	}
	// It was the thread's first turn: the engine had sent none.
	if n := len(r.Since(0, provider.EvPromptSubmitted)); n != 1 {
		t.Errorf("%d prompts before the terminal's, want the terminal's alone: %s", n-1, r.Kinds())
	}
	env, err := os.ReadFile(filepath.Join(r.Work, "tui-env.txt"))
	if err != nil || !strings.Contains(string(env), "PATH=") {
		t.Fatalf("the agent's command did not write its environment: %v", err)
	}
	if strings.Contains(string(env), tokenEnv) || strings.Contains(string(env), s.srv.ep.token) {
		t.Fatal("the agent's command sees the session's token")
	}
	_ = s.Cfg.Spawner.Close("agent")
	<-tm.Done()

	// The TUI takes no policy of its own (Codex refuses overrides on a
	// remote resume): its turn ran with the thread's, the session's.
	other := dialReal(t, s.srv.ep)
	if diff := other.policy(s, thread); diff != nil {
		t.Errorf("after the terminal's turn the thread's policy differs from the session's: %v", diff)
	}
	// Another client (as the TUI's /permissions) moves the thread to
	// another policy; the engine's next turn sets the session's again.
	r.Budget.Prompt(t)
	if _, err := other.call(protocol.MethodTurnStart, map[string]any{
		"threadId": thread, "approvalPolicy": "never", "sandboxPolicy": map[string]any{"type": "dangerFullAccess"},
		"input": []map[string]any{{"type": "text", "text": "[text] Drift."}},
	}); err != nil {
		t.Fatalf("another client's turn: %v", err)
	}
	r.NextOf(func(ev provider.Event) bool {
		return ev.Kind == provider.EvPromptSubmitted && strings.Contains(ev.Text, "Drift.")
	})
	r.Next(provider.EvProcessingFinished)
	if other.policy(s, thread) == nil {
		t.Fatal("another client's turn did not move the thread's policy: the check below proves nothing")
	}
	other.drop()
	from = r.Turn("[text] Say hello again.")
	if len(r.Since(from, provider.EvResponse)) == 0 {
		t.Errorf("no answer after the terminal went: %s", r.Kinds())
	}
	again := dialReal(t, s.srv.ep)
	if diff := again.policy(s, thread); diff != nil {
		t.Errorf("the engine's turn left the thread on another policy than the session's: %v", diff)
	}
	again.drop()
	select {
	case <-s.Done():
		t.Fatal("the session ended with the terminal")
	default:
	}
	fmt.Fprintln(os.Stderr, "real codex agent terminal: ok on", s.srv.ep.url)
}
