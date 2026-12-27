// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build claude_record

package recordings

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	engine "koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	fcsm "koecode.ai/engine/internal/testutil/fakeclaude/scriptedmodel"
	sm "koecode.ai/engine/internal/testutil/scriptedmodel"
	"koecode.ai/engine/internal/wire/koewire"
)

// The background work of a session of the real CLI, through the engine's
// whole session manager, as the apps get it (session.list's state and
// active_subagent_ids): a subagent the agent stops must stop counting,
// and once the turn is over with nothing running the session is idle.

// longChild is a subagent's answer that streams for about two minutes:
// a subagent that keeps working until something stops it.
func longChild() sm.Answer {
	var chunks []string
	for i := 0; i < 120; i++ {
		chunks = append(chunks, "Still working.\n")
	}
	return sm.Answer{Chunks: chunks, Pause: time.Second}
}

// shortChild works for about 15 seconds.
func shortChild() sm.Answer {
	var chunks []string
	for i := 0; i < 15; i++ {
		chunks = append(chunks, "Working.\n")
	}
	return sm.Answer{Chunks: chunks, Pause: time.Second}
}

func agentCall(desc, prompt string) sm.Call {
	return sm.Call{Name: "Agent", Args: map[string]any{
		"description": desc, "prompt": prompt, "subagent_type": "general-purpose", "run_in_background": true,
	}}
}

func bluedotScript() sm.Script {
	slowMain := func() sm.Answer {
		var chunks []string
		for i := 0; i < 30; i++ {
			chunks = append(chunks, "Main line.\n")
		}
		return sm.Answer{Chunks: chunks, Pause: time.Second}
	}
	return sm.Script{
		Title:   fcsm.Title,
		Default: "Scripted summary.",
		Markers: []sm.Marker{
			sm.RunAs("[stop-task ", func(id string) sm.Call {
				return sm.Call{Name: "TaskStop", Args: map[string]any{"task_id": strings.TrimSpace(id)}}
			}),
			// The main agent starts a subagent that starts another and ends.
			sm.Fixed("[spawn-nested]", sm.Calls(agentCall("Outer", "[spawn-child] Start a helper."))),
			sm.Fixed("[spawn-child]", sm.Calls(agentCall("Inner", "[long-child] Keep working."))),
			// The main agent starts a subagent that works long.
			sm.Fixed("[spawn-long]", sm.Calls(agentCall("Worker", "[long-child] Keep working."))),
			// The main agent starts a subagent that works 15 s, and goes on
			// streaming its own answer for 30 s.
			sm.Steps("[spawn-busy]", sm.Calls(agentCall("Busy", "[short-child] Work a while.")), slowMain()),
			sm.Fixed("[long-child]", longChild()),
			sm.Fixed("[short-child]", shortChild()),
		},
	}
}

type bluedot struct {
	t    *testing.T
	m    *engine.Manager
	id   string
	home string
	dir  string
	log  string
}

func newBluedot(t *testing.T) *bluedot {
	bin, err := testutil.ClaudeBinary()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("claude %s", cliVersion(t, bin))
	isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &bluedot{t: t, home: filepath.Join(root, "home"), dir: filepath.Join(root, "work"), log: filepath.Join(root, "engine.log")}
	for _, d := range []string{b.home, b.dir, filepath.Join(root, "tmp"), filepath.Join(root, "state")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(b.home, ".claude.json"), fcsm.AccountJSON(b.dir), 0o600); err != nil {
		t.Fatal(err)
	}
	_, base := sm.New(t, sm.Messages, bluedotScript())
	base = strings.TrimSuffix(base, "/v1")
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "no connection off this machine", http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	env := append(fcsm.Env(base, b.home), "CLAUDE_CODE_TMPDIR="+filepath.Join(root, "tmp"),
		"HTTPS_PROXY="+proxy.URL, "HTTP_PROXY="+proxy.URL, "NO_PROXY=127.0.0.1,localhost")
	lf, err := os.Create(b.log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = lf.Close()
		if !t.Failed() {
			return
		}
		// The hooks and the session's states, for whoever reads a failure.
		raw, _ := os.ReadFile(b.log)
		var lines []string
		for _, l := range strings.Split(string(raw), "\n") {
			if strings.Contains(l, "msg=rawhook") || strings.Contains(l, `msg="session state"`) || strings.Contains(l, "background") {
				lines = append(lines, l)
			}
		}
		t.Logf("engine log:\n%s", strings.Join(lines, "\n"))
	})
	log := slog.New(slog.NewTextHandler(lf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	p := claudecode.New(claudecode.Options{Executable: bin, Shell: "/bin/sh", Home: b.home, Env: env})
	m, err := engine.NewManager(engine.Config{
		StateDir:  filepath.Join(root, "state"),
		Providers: []provider.Provider{p},
		Grace:     2 * time.Second,
		Log:       log,
		OnHook: func(_, _, name string, raw json.RawMessage, at time.Time) {
			var h struct {
				AgentID   string `json:"agent_id"`
				AgentType string `json:"agent_type"`
				Tool      string `json:"tool_name"`
				Input     struct {
					TaskID string `json:"task_id"`
				} `json:"tool_input"`
				Background *[]struct {
					ID     string `json:"id"`
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"background_tasks"`
			}
			_ = json.Unmarshal(raw, &h)
			attrs := []any{"name", name}
			for k, v := range map[string]string{"agent_id": h.AgentID, "agent_type": h.AgentType, "tool": h.Tool, "task_id": h.Input.TaskID} {
				if v != "" {
					attrs = append(attrs, k, v)
				}
			}
			if h.Background != nil {
				attrs = append(attrs, "background_tasks", fmt.Sprint(*h.Background))
			}
			log.Info("rawhook", attrs...)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	b.m = m
	rec, err := m.Create(context.Background(), engine.CreateRequest{Cwd: b.dir, Name: "Background", PermissionMode: koewire.PermissionModeAcceptEdits})
	if err != nil {
		t.Fatal(err)
	}
	b.id = rec.ID()
	b.waitFor("the session to start", 60*time.Second, func(s koewire.Session) bool { return st(s) == koewire.SessionStateIdle })
	return b
}

func (b *bluedot) session() koewire.Session {
	s, ok := b.m.Session(b.id)
	if !ok {
		b.t.Fatal("no session")
	}
	return s
}

func (b *bluedot) waitFor(what string, d time.Duration, ok func(koewire.Session) bool) koewire.Session {
	b.t.Helper()
	deadline := time.Now().Add(d)
	for {
		s := b.session()
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			b.t.Fatalf("waiting for %s: state %s, active_subagent_ids %v", what, st(s), s.ActiveSubagentIDs)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (b *bluedot) prompt(text string) {
	b.t.Helper()
	if err := b.m.SendPrompt(context.Background(), b.id, engine.Prompt{Text: text, Origin: provenance.Origin{Kind: provenance.KindDevice}}); err != nil {
		b.t.Fatal(err)
	}
}

// settled is the session's state once its main turn is over: it waits for
// no working state, then a few seconds more, for any late signal.
func (b *bluedot) settled() koewire.Session {
	b.t.Helper()
	b.waitFor("the turn's end", 60*time.Second, func(s koewire.Session) bool { return st(s) != koewire.SessionStateWorking })
	time.Sleep(5 * time.Second)
	s := b.session()
	b.t.Logf("settled: state %s, active_subagent_ids %v", st(s), s.ActiveSubagentIDs)
	return s
}

// killed waits for the CLI's own record that it stopped task id: the
// <task-notification> with status killed it queues in its transcript. A
// test that did not manage to stop the subagent fails here, not in its
// check of the session.
func (b *bluedot) killed(id string) {
	b.t.Helper()
	want := []string{"<task-id>" + id + "</task-id>", "<status>killed</status>"}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob(filepath.Join(b.home, ".claude", "projects", "*", "*.jsonl"))
		for _, f := range files {
			raw, _ := os.ReadFile(f)
			for _, l := range strings.Split(string(raw), "\n") {
				if strings.Contains(l, `"queue-operation"`) && strings.Contains(l, want[0]) && strings.Contains(l, want[1]) {
					return
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	b.t.Fatalf("the CLI never stopped %s", id)
}

func (b *bluedot) wantIdle(s koewire.Session) {
	b.t.Helper()
	if st(s) != koewire.SessionStateIdle || len(s.ActiveSubagentIDs) != 0 {
		b.t.Errorf("nothing runs, but the session is %s with active_subagent_ids %v", st(s), s.ActiveSubagentIDs)
	}
}

// Case a: a background subagent the main agent stops with TaskStop.
func TestBlueDotTaskStop(t *testing.T) {
	b := newBluedot(t)
	b.prompt("[spawn-long] Start a worker.")
	s := b.waitFor("the subagent", 60*time.Second, func(s koewire.Session) bool {
		return len(s.ActiveSubagentIDs) == 1 && st(s) != koewire.SessionStateWorking
	})
	if st(s) != koewire.SessionStateWaitingForBackground {
		t.Fatalf("a subagent runs, but the session is %s", st(s))
	}
	child := s.ActiveSubagentIDs[0]
	b.prompt("[stop-task " + child + "]\nStop it.")
	b.killed(child)
	b.wantIdle(b.settled())
}

// Case b: the same with a subagent another subagent started (the case of
// the log).
func TestBlueDotNestedTaskStop(t *testing.T) {
	b := newBluedot(t)
	b.prompt("[spawn-nested] Start a helper that starts another.")
	// The outer subagent starts the inner one and ends; its notification
	// opens a turn of the main agent, which ends too.
	s := b.waitFor("the inner subagent alone", 90*time.Second, func(s koewire.Session) bool {
		return len(s.ActiveSubagentIDs) == 1 && st(s) == koewire.SessionStateWaitingForBackground
	})
	time.Sleep(3 * time.Second)
	s = b.waitFor("the inner subagent alone", 30*time.Second, func(s koewire.Session) bool {
		return len(s.ActiveSubagentIDs) == 1 && st(s) == koewire.SessionStateWaitingForBackground
	})
	inner := s.ActiveSubagentIDs[0]
	b.prompt("[stop-task " + inner + "]\nStop it.")
	b.killed(inner)
	b.wantIdle(b.settled())
}

// Case d: the user interrupts the main turn (Escape, the apps' stop)
// while a subagent works: while it lives it counts, and its end makes the
// session idle.
func TestBlueDotEscapeWhileSubagentWorks(t *testing.T) {
	b := newBluedot(t)
	b.prompt("[spawn-busy] Start a worker and keep talking.")
	b.waitFor("the subagent and the main turn", 60*time.Second, func(s koewire.Session) bool {
		return len(s.ActiveSubagentIDs) == 1 && st(s) == koewire.SessionStateWorking
	})
	time.Sleep(2 * time.Second)
	if err := b.m.Cancel(context.Background(), b.id); err != nil {
		t.Fatal(err)
	}
	s := b.waitFor("the cancel", 30*time.Second, func(s koewire.Session) bool { return st(s) != koewire.SessionStateWorking })
	t.Logf("after the cancel: state %s, active_subagent_ids %v", st(s), s.ActiveSubagentIDs)
	// The subagent works some 12 s more: it still counts.
	time.Sleep(3 * time.Second)
	if s = b.session(); st(s) != koewire.SessionStateWaitingForBackground || len(s.ActiveSubagentIDs) != 1 {
		t.Errorf("the subagent still works, but the session is %s with active_subagent_ids %v", st(s), s.ActiveSubagentIDs)
	}
	end := time.Now().Add(40 * time.Second)
	for time.Now().Before(end) {
		s = b.session()
		if st(s) == koewire.SessionStateIdle && len(s.ActiveSubagentIDs) == 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Logf("40 s later: state %s, active_subagent_ids %v", st(s), s.ActiveSubagentIDs)
	b.wantIdle(s)
}

// st is the session's state as the apps get it ("" when none).
func st(s koewire.Session) koewire.SessionState {
	if s.State == nil {
		return ""
	}
	return *s.State
}

// keys types into the CLI's terminal as the user does, a second apart.
func (b *bluedot) keys(keys ...string) {
	b.t.Helper()
	tm, err := b.m.Terminal(b.id, term.SlotAgent)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, k := range keys {
		b.m.TerminalInput(b.id, term.SlotAgent, provenance.Origin{Kind: provenance.KindDevice}, []byte(k))
		if err := tm.Write([]byte(k)); err != nil {
			b.t.Fatal(err)
		}
		time.Sleep(time.Second)
	}
}

const keyDown = "\x1b[B"

// Case c: the user stops the subagent from the CLI's list of agents
// (↓ to manage, the subagent, x to stop).
func TestBlueDotUserStopsInTerminal(t *testing.T) {
	b := newBluedot(t)
	b.prompt("[spawn-long] Start a worker.")
	s := b.waitFor("the subagent", 60*time.Second, func(s koewire.Session) bool {
		return len(s.ActiveSubagentIDs) == 1 && st(s) == koewire.SessionStateWaitingForBackground
	})
	time.Sleep(2 * time.Second)
	b.keys(keyDown, keyDown, "x")
	b.killed(s.ActiveSubagentIDs[0])
	b.wantIdle(b.settled())
}

// Case c with the subagent another subagent started: the list shows the
// outer one, enter opens its tree, and the inner one is below it.
func TestBlueDotUserStopsNestedInTerminal(t *testing.T) {
	b := newBluedot(t)
	b.prompt("[spawn-nested] Start a helper that starts another.")
	s := b.waitFor("the inner subagent alone", 90*time.Second, func(s koewire.Session) bool {
		return len(s.ActiveSubagentIDs) == 1 && st(s) == koewire.SessionStateWaitingForBackground
	})
	time.Sleep(3 * time.Second)
	b.keys(keyDown, keyDown, "\r", keyDown, "x")
	b.killed(s.ActiveSubagentIDs[0])
	b.wantIdle(b.settled())
}
