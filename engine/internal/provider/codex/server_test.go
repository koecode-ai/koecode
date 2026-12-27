// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// A server that dies before it listens fails the open with what
// it wrote on stderr (the engine reads it from the start, not only once
// connected) and its exit status.
func TestServerDiesBeforeListening(t *testing.T) {
	r := newRig(t, "", script.EnvListen+"="+script.ListenDie)
	_, err := r.open("s1", provider.SessionConfig{})
	var se *provider.StartError
	if !errors.As(err, &se) {
		t.Fatalf("open: %v, want a StartError", err)
	}
	if !strings.Contains(se.Output, script.ListenDieLine) {
		t.Fatalf("the start's output %q, want the server's stderr %q", se.Output, script.ListenDieLine)
	}
	if !errors.Is(err, agentkit.ErrNotListening) || se.Err == nil || !strings.Contains(se.Err.Error(), "exit status 2") {
		t.Fatalf("open: %v (%v), want the server's exit status 2", err, se.Err)
	}
}

// A server that writes much more than 16 KiB on stderr before its
// listening line is joined at that line's address: the line is read as the
// stream is read, not looked for in a snapshot of its start.
func TestListeningLineAfterLongStderr(t *testing.T) {
	r := newRig(t, writeRecording(t, turnLines...), script.EnvListen+"="+script.ListenChatty)
	s := r.mustOpen("s1", provider.SessionConfig{})
	if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted {
		t.Fatalf("first event %+v, want started", ev)
	}
	if !strings.HasPrefix(s.srv.ep.url, "ws://127.0.0.1:") {
		t.Fatalf("the session joined %q, want the loopback address of the listening line", s.srv.ep.url)
	}
}

// A connection to the server that drops while the server still runs is
// lost (agentkit.ServerWatch): with a reply open, the reply is handed with
// what came, then agent_server_disconnected naming Codex (not an exit
// status), then the turn's end; the server is stopped and Done is closed.
// What told it still ran is its exit status: the engine's SIGKILL ended
// it. A new session with the saved thread then resumes it.
func TestConnectionLost(t *testing.T) {
	lines := append(append([]string(nil), turnLines...),
		`{"kind":"server","message":{"method":"item/started","params":{"threadId":"{{thread}}","turnId":"t1","item":{"type":"agentMessage","id":"a1","text":"","phase":"commentary"}}}}`,
		`{"kind":"server","message":{"method":"item/agentMessage/delta","params":{"threadId":"{{thread}}","turnId":"t1","itemId":"a1","delta":"Half"}}}`,
	)
	r := newRig(t, writeRecording(t, lines...), script.EnvListen+"="+script.ListenDrop)
	s := r.mustOpen("s1", provider.SessionConfig{})
	if ev := providertest.NextEvent(t, s); ev.Kind != provider.EvStarted {
		t.Fatalf("first event %+v", ev)
	}
	thread := s.AgentSessionID()
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the reply's delta", 5*time.Second, func() bool {
		s.mapper.mu.Lock()
		defer s.mapper.mu.Unlock()
		return s.mapper.turn.Replies.Text("a1") == "Half"
	})
	// The steer that carries the mark makes the server drop the
	// connection; the call fails with it.
	_ = s.SendPrompt(context.Background(), provider.Prompt{Text: script.ListenDropMark + " now", MessageID: "m-2"})
	providertest.CheckLostEnd(t, s, "Codex", "Half")
	select {
	case <-s.srv.Proc.Exited():
	default:
		t.Fatal("the server still runs once Done is closed")
	}
	if code := s.srv.Proc.ExitCode(); code != -int(syscall.SIGKILL) {
		t.Fatalf("the server's exit status %d, want -SIGKILL", code)
	}

	s2 := r.mustOpen("s2", provider.SessionConfig{AgentSessionID: thread})
	if ev := providertest.NextEvent(t, s2); ev.Kind != provider.EvStarted || ev.Source != provider.SourceResume || ev.AgentSessionID != thread {
		t.Fatalf("reopened: %+v, want resume of %s", ev, thread)
	}
}

// Closing a session over the loopback is no failure: the connection the
// close ends is not taken for a lost one.
func TestCloseIsNoFailure(t *testing.T) {
	for range 5 {
		r := newRig(t, "")
		s := r.mustOpen("s1", provider.SessionConfig{})
		providertest.NextEvent(t, s)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		for ev := range s.Events() {
			if ev.Kind == provider.EvFailed {
				t.Fatalf("closing failed the session: %+v", ev.Error)
			}
		}
	}
}

// The server listens on the loopback, and only a client with the
// session's token gets in: none or another is refused with HTTP 401, as
// any other process of the machine, another user's too, would be. The
// token goes nowhere the agent's commands see: not on the server's
// command line (its digest only) nor in its environment; only the
// terminal's environment has it.
func TestServerToken(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	providertest.NextEvent(t, s)
	ep := s.srv.ep
	if !strings.HasPrefix(ep.url, "ws://127.0.0.1:") || len(ep.token) != 64 {
		t.Fatalf("endpoint %s with a token of %d hex digits, want the loopback and 256 bits", ep.url, len(ep.token))
	}
	ctx := testutil.Context(t, 10*time.Second)
	for name, h := range map[string]http.Header{
		"no token":    nil,
		"a wrong one": {"Authorization": {"Bearer " + strings.Repeat("0", 64)}},
		"its digest":  {"Authorization": {"Bearer " + ep.args()[5]}},
	} {
		c, res, err := websocket.Dial(ctx, ep.url, &websocket.DialOptions{HTTPHeader: h})
		if err == nil {
			c.CloseNow()
			t.Fatalf("%s: connected", name)
		}
		if res == nil || res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: %v, want HTTP 401", name, err)
		}
	}
	c, err := ep.dial(ctx)
	if err != nil {
		t.Fatalf("with the token: %v", err)
	}
	c.CloseNow()

	if args := strings.Join(ep.args(), " "); strings.Contains(args, ep.token) {
		t.Fatalf("the token is on the server's command line: %s", args)
	}
	for _, kv := range s.srv.Env {
		if strings.HasPrefix(kv, tokenEnv+"=") || strings.Contains(kv, ep.token) {
			t.Fatalf("the server's environment holds the token: %s", kv)
		}
	}
	l := s.launch()
	if strings.Contains(strings.Join(l.Command.Args, " "), ep.token) {
		t.Fatal("the token is on the terminal's command line")
	}
	if !slices.Contains(l.Command.Env, tokenEnv+"="+ep.token) {
		t.Fatal("the terminal's environment lacks the token")
	}
}
