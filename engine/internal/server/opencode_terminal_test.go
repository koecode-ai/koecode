// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider/opencode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakeopencode/fakeprovider"
	ocscript "koecode.ai/engine/internal/testutil/fakeopencode/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The agent terminal of an OpenCode session over KoeWire: the first
// terminal.subscribe starts OpenCode's TUI (the fake one), a second
// viewer gets its dump and size as with any terminal, and once both closed
// it the TUI stops while the session goes on.
func TestOpenCodeAgentTerminalOverKoeWire(t *testing.T) {
	base := t.TempDir()
	oc, _ := fakeprovider.New(t, "", ocscript.EnvAttachLog+"="+filepath.Join(base, "attach.jsonl"))
	f := newDispatchFixtureWith(t, script.Script{}, func(cfg *session.Config) {
		cfg.UnwatchedGrace = 200 * time.Millisecond
		cfg.Providers = append(cfg.Providers, oc)
	})
	c1, _ := f.koewireWelcome(t)
	proj := koewireCreateProject(t, c1, f.cwd)
	kind := koewire.AgentProviderOpencode
	created, err := koewire.RPCSessionCreate.ParseResult(c1.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: proj, Provider: &kind}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Session.ID
	owner := host.SessionOwner(id)
	if f.m.Host().Get(owner, string(term.SlotAgent)) != nil {
		t.Fatal("the TUI runs before anybody watches it")
	}
	// Input alone, with nobody subscribed, does not start it:
	// the keys would reach a TUI not ready for them. It is dropped, as for
	// any terminal that is not running.
	c1.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "agent", Data: []byte("hello\r")})
	if r := c1.Call(koewire.MethodEnginePing, &koewire.EnginePingParams{}); r.Error != nil {
		t.Fatalf("engine.ping: %+v", r.Error)
	}
	time.Sleep(300 * time.Millisecond)
	if starts := ocscript.ReadAttachLog(t, filepath.Join(base, "attach.jsonl")); len(starts) != 0 || f.m.Host().Get(owner, string(term.SlotAgent)) != nil {
		t.Fatalf("input with nobody subscribed started the TUI: %+v", starts)
	}

	res, err := koewire.RPCTerminalSubscribe.ParseResult(c1.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{
		SessionID: id, Slot: "agent", Cols: ptr(int64(100)), Rows: ptr(int64(30)), Drive: ptr(true)}))
	if err != nil {
		t.Fatalf("terminal.subscribe: %v", err)
	}
	const banner = "fakeopencode: session ses_"
	out := string(res.Buffer)
	for !strings.Contains(out, banner) {
		fr, _, err := c1.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("waiting for the TUI (%q): %v", out, err)
		}
		if m, ok := fr.Msg.(*koewire.TerminalOut); ok {
			out += string(m.Data)
		}
	}

	c2 := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res2, err := koewire.RPCTerminalSubscribe.ParseResult(c2.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "agent"}))
	if err != nil {
		t.Fatalf("second terminal.subscribe: %v", err)
	}
	if !strings.Contains(string(res2.Buffer), banner) {
		t.Errorf("second viewer's dump %q", res2.Buffer)
	}
	if tm, err := f.m.Terminal(id, term.SlotAgent); err != nil {
		t.Fatal(err)
	} else if cols, rows := tm.Size(); cols != 100 || rows != 30 {
		t.Errorf("TUI size %dx%d, want the driver's 100x30", cols, rows)
	}

	for _, c := range []*testclient.KoeWire{c1, c2} {
		if r := c.Call(koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: id, Slot: "agent"}); r.Error != nil {
			t.Fatalf("terminal.close: %+v", r.Error)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for f.m.Host().Get(owner, string(term.SlotAgent)) != nil {
		if time.Now().After(deadline) {
			t.Fatal("the TUI did not stop when its last viewer left")
		}
		time.Sleep(20 * time.Millisecond)
	}
	var runs bool
	for _, g := range f.m.Host().Processes() {
		// The server is piped: Host.Get does not see it.
		runs = runs || g.Owner != nil && *g.Owner == owner && g.Slot == opencode.ServerSlot
	}
	if !runs {
		t.Fatal("the server stopped with the TUI")
	}
	if s, _ := f.m.Session(id); s.Status != koewire.SessionStatusRunning {
		t.Fatalf("session %v after the TUI stopped", s.Status)
	}
}
