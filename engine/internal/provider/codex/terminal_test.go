// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex_test

// The agent terminal of a Codex session: `codex resume --remote
// ws://127.0.0.1:<port> --remote-auth-token-env … -- <thread>`, started on
// demand and joined to the session's own app-server, which listens on the
// loopback for clients with the session's token. These go through the
// engine's session
// API with the fake server and its fake TUI.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakecodex/script"
	"koecode.ai/engine/internal/testutil/termtest"
	"koecode.ai/engine/internal/wire/koewire"
)

// slots is the slots of owner's running process groups (the app-server's
// is piped, so Host.Get does not see it).
func slots(m *session.Manager, owner host.Owner) []string {
	var out []string
	for _, g := range m.Host().Processes() {
		if g.Owner != nil && *g.Owner == owner {
			out = append(out, g.Slot)
		}
	}
	slices.Sort(out)
	return out
}

// waitSession polls the published session until ok.
func waitSession(t *testing.T, m *session.Manager, id, what string, ok func(koewire.Session) bool) koewire.Session {
	t.Helper()
	var s koewire.Session
	testutil.Eventually(t, "the session "+what, 15*time.Second, func() bool {
		x, found := m.Session(id)
		s = x
		return found && ok(x)
	})
	return s
}

func idle(s koewire.Session) bool {
	return s.Status == koewire.SessionStatusRunning && s.Activity == koewire.SessionActivityIdle && s.AgentSessionID != nil
}

// termRig is an engine with the Codex provider on the fake server, with
// the system's temporary folder pointed at temp (fakeprovider.TempDir).
type termRig struct {
	m        *session.Manager
	log, cwd string
	temp     string
}

func newTermRig(t *testing.T, env ...string) *termRig {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	state, cwd := filepath.Join(base, "state"), filepath.Join(base, "proj")
	for _, d := range []string{state, cwd} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	opts, log := fakeprovider.Options(t, "", env...)
	temp := fakeprovider.TempDir(t)
	m, err := session.NewManager(session.Config{StateDir: state, Providers: []provider.Provider{codex.New(opts)},
		Grace: 2 * time.Second, UnwatchedGrace: termtest.UnwatchedGrace})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	return &termRig{m: m, log: log, cwd: cwd, temp: temp}
}

func (r *termRig) create(t *testing.T, ctx context.Context) string {
	t.Helper()
	rec, err := r.m.Create(ctx, session.CreateRequest{Name: "CX", Cwd: r.cwd, Provider: koewire.AgentProviderCodex, Model: "gpt-6-luna",
		PermissionMode: koewire.PermissionModeDefault})
	if err != nil {
		t.Fatal(err)
	}
	waitSession(t, r.m, rec.ID(), "running and idle", idle)
	return rec.ID()
}

// prompt sends text from the Mac's chat.
func (r *termRig) prompt(t *testing.T, ctx context.Context, id, msgID, text string) {
	t.Helper()
	if err := r.m.SendPrompt(ctx, id, session.Prompt{Text: text, MessageID: msgID,
		Origin: provenance.Device("mac-1", "Mac"), DeviceName: "Mac"}); err != nil {
		t.Fatal(err)
	}
}

// tempFiles is what is in the rig's temporary folder.
func (r *termRig) tempFiles(t *testing.T) []string {
	t.Helper()
	des, err := os.ReadDir(r.temp)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, de := range des {
		out = append(out, de.Name())
	}
	return out
}

// turnStarts counts the turn/start the server got whose params hold text.
func (r *termRig) turnStarts(t *testing.T, text string) int {
	t.Helper()
	n := 0
	for _, req := range script.Requests(t, r.log, "turn/start") {
		if strings.Contains(string(req.Params), text) {
			n++
		}
	}
	return n
}

// The agent terminal opened before the thread's first turn runs the TUI on
// the thread at once: `codex -c tui.keymap.global.open_agents=[]
// -c check_for_update_on_startup=false resume
// --remote ws://127.0.0.1:<port> --remote-auth-token-env
// KOECODE_CODEX_REMOTE_TOKEN -- <thread>`. What the iPad types in it is the
// thread's first turn, with the iPad's provenance; a turn of the engine
// shows in it; the TUI stops when the last viewer leaves while the session
// goes on, and nothing is ever left in the temporary folder.
func TestAgentTerminalOnDemand(t *testing.T) {
	r := newTermRig(t)
	ctx := testutil.Context(t, 60*time.Second)
	id := r.create(t, ctx)
	owner := host.SessionOwner(id)
	s, _ := r.m.Session(id)
	thread := *s.AgentSessionID

	if files := r.tempFiles(t); len(files) != 0 {
		t.Fatalf("the session made %v in the temporary folder", files)
	}
	if got := r.m.Host().Get(owner, string(term.SlotAgent)); got != nil {
		t.Fatal("the agent terminal runs before anybody watches it")
	}

	tm, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	a, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 100, Rows: 30, Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	want := " --remote-auth-token-env KOECODE_CODEX_REMOTE_TOKEN -- " + thread
	got := termtest.ViewerOutput(t, a, dump, want)
	if !strings.Contains(got, "fakecodex tui: -c tui.keymap.global.open_agents=[] -c check_for_update_on_startup=false resume --remote ws://127.0.0.1:") {
		t.Fatalf("the TUI's command: %q", got)
	}
	got = termtest.ViewerOutput(t, a, []byte(got), "fakecodex tui: resumed "+thread)
	if tm.Process() == nil || r.m.Host().Get(owner, string(term.SlotAgent)) != tm {
		t.Fatal("the TUI did not start in the viewer's terminal")
	}
	if n := r.turnStarts(t, ""); n != 0 {
		t.Fatalf("%d turns before anything was typed", n)
	}

	// What the iPad types in the TUI is the thread's first turn, the iPad's.
	const typed = "from the tui"
	r.m.TerminalInput(id, term.SlotAgent, provenance.Device("ipad-1", "iPad"), []byte(typed+"\r"))
	if err := a.Input([]byte(typed + "\r")); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the TUI's turn", 15*time.Second, func() bool { return r.turnStarts(t, typed) == 1 })
	testutil.Eventually(t, "the TUI's prompt taken with its provenance", 15*time.Second, func() bool {
		return r.m.Provenance().Len(id) == 0
	})
	got = termtest.ViewerOutput(t, a, []byte(got), "agent: echo: "+typed)
	waitSession(t, r.m, id, "idle after the TUI's turn", idle)

	// The engine's turn shows in the TUI.
	r.prompt(t, ctx, id, "m-2", "from the chat")
	termtest.ViewerOutput(t, a, []byte(got), "agent: echo: from the chat")
	waitSession(t, r.m, id, "idle after the chat's turn", idle)

	// The last viewer leaves: the TUI stops, the session goes on.
	a.Close()
	select {
	case <-tm.Done():
	case <-time.After(20 * termtest.UnwatchedGrace):
		t.Fatal("the TUI did not stop once nobody watched it")
	}
	r.prompt(t, ctx, id, "m-3", "still here")
	testutil.Eventually(t, "the turn after the TUI left", 15*time.Second, func() bool { return r.turnStarts(t, "still here") == 1 })
	waitSession(t, r.m, id, "idle after the TUI left", idle)

	if err := r.m.Close(ctx, id); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, "the session's processes gone", 10*time.Second, func() bool { return len(slots(r.m, owner)) == 0 })
	if files := r.tempFiles(t); len(files) != 0 {
		t.Fatalf("the session left %v in the temporary folder", files)
	}
}

// A TUI that dies once it joined the server (without closing its
// connection) is started once more, then the terminal says so; the
// session, its server and its thread go on.
func TestAgentTerminalDies(t *testing.T) {
	r := newTermRig(t, script.EnvTUI+"="+script.TUICrash)
	ctx := testutil.Context(t, 60*time.Second)
	id := r.create(t, ctx)
	s, _ := r.m.Session(id)
	thread := *s.AgentSessionID

	tm, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	a, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 100, Rows: 30, Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got := termtest.ViewerOutput(t, a, dump, "closed twice and is not opened again")
	if n := strings.Count(got, "fakecodex tui: resumed "+thread); n != 2 {
		t.Fatalf("the TUI joined %d times, want 2: %q", n, got)
	}

	r.prompt(t, ctx, id, "m-2", "after the crashes")
	testutil.Eventually(t, "the turn after the crashes", 15*time.Second, func() bool { return r.turnStarts(t, "after the crashes") == 1 })
	now := waitSession(t, r.m, id, "idle after the crashes", idle)
	if *now.AgentSessionID != thread {
		t.Fatalf("thread %s, was %s", *now.AgentSessionID, thread)
	}
}

// A /clear with the agent terminal open ends the TUI, which showed the old
// thread (its turns would run unseen and its approvals be declined); the
// next viewer joins the new thread at once, before its first turn.
func TestAgentTerminalFollowsClear(t *testing.T) {
	r := newTermRig(t)
	ctx := testutil.Context(t, 60*time.Second)
	id := r.create(t, ctx)
	owner := host.SessionOwner(id)
	s, _ := r.m.Session(id)
	old := *s.AgentSessionID

	tm, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	a, dump, err := tm.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 100, Rows: 30, Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	termtest.ViewerOutput(t, a, dump, "fakecodex tui: resumed "+old)
	r.prompt(t, ctx, id, "m-1", "first")
	waitSession(t, r.m, id, "idle after the first turn", idle)

	r.prompt(t, ctx, id, "m-2", "/clear")
	s = waitSession(t, r.m, id, "on a new thread", func(s koewire.Session) bool { return idle(s) && *s.AgentSessionID != old })
	thread := *s.AgentSessionID
	select {
	case <-tm.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the TUI of the old thread still runs after /clear")
	}

	tm2, err := r.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	b, dump, err := tm2.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 100, Rows: 30, Drive: true})
	if err != nil {
		t.Fatal(err)
	}
	got := termtest.ViewerOutput(t, b, dump, "fakecodex tui: resumed "+thread)
	if strings.Contains(got, old) {
		t.Fatalf("the new terminal joined the old thread: %q", got)
	}
	if tm2.Process() == nil || r.m.Host().Get(owner, string(term.SlotAgent)) != tm2 {
		t.Fatal("the TUI did not start in the new viewer's terminal")
	}
}
