// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// A revoked device loses its live connection and cannot open a new one; the
// engine stopped with SIGTERM and started again keeps its sessions, which
// resume with fakeclaude's --resume and their history rebuilt; a process
// inside a session cannot connect as a client; and once the engine stops no
// child process is left.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/wire/koewire"
)

// pairPIN pairs a client with its own configuration by PIN and returns the
// engine as the client saved it and the flags that reach it over TCP+mTLS.
func pairPIN(t *testing.T, e *engine, device string) (client.Engine, []string) {
	t.Helper()
	cfg := t.TempDir()
	_, pin, pairing := e.openPairing(t)
	eng := clientJSON[client.Engine](t, e, "pair", "--host", e.tcpAddr, "--pin", pin, "--config-dir", cfg, "--device-name", device)
	if code := pairing.Wait(t); code != 0 {
		t.Fatalf("koecode pair ended with %d\n%s", code, pairing.Err.String())
	}
	if eng.DeviceID == "" {
		t.Fatalf("paired engine %+v", eng)
	}
	e.assertPINNotLogged(t, pin)
	return eng, []string{"--engine", e.tcpAddr, "--config-dir", cfg}
}

// TestE2ERevocation: a revoked device loses its live connection and cannot
// open a new one.
func TestE2ERevocation(t *testing.T) {
	e := startEngineTCP(t, script.Script{})
	engA, remoteA := pairPIN(t, e, "revocado")
	engB, remoteB := pairPIN(t, e, "se queda")

	watchA := e.attach(t, append([]string{"--watch", "--json"}, remoteA...)...)
	watchB := e.attach(t, append([]string{"--watch", "--json"}, remoteB...)...)
	watchA.WaitErr(t, "watching the whole engine")
	watchB.WaitErr(t, "watching the whole engine")

	// The local client revokes A: its live connection gets close {revoked}
	// and is closed, and its client does not get back in.
	res := clientJSON[map[string]any](t, e, "revoke", engA.DeviceID)
	if res["revoked"] != true || res["device_id"] != engA.DeviceID {
		t.Fatalf("revoke %+v", res)
	}
	closed := watchA.waitEvent(t, "close", func(ev event) bool { return ev.Type == string(koewire.TypeClose) })
	if closed.Message["code"] != string(koewire.CloseCodeRevoked) {
		t.Fatalf("A's watcher got close %v, want %s", closed.Message, koewire.CloseCodeRevoked)
	}
	if code := watchA.Wait(t); code != 1 || !strings.Contains(watchA.Err.String(), "does not trust this client") {
		t.Fatalf("A's watcher ended with %d:\nstdout:\n%s\nstderr:\n%s", code, watchA.Out.String(), watchA.Err.String())
	}

	// A new connection of A is refused.
	code, out, errOut := e.client(t, append([]string{"info"}, remoteA...)...)
	if code != 1 || !strings.Contains(errOut, "does not trust this client") || !strings.Contains(errOut, "pair again") {
		t.Fatalf("info after the revocation: %d\n%s%s", code, out, errOut)
	}

	// B is untouched: its live connection stays and it still connects.
	devices := clientJSON[[]koewire.PairedDevice](t, e, "devices")
	if len(devices) != 1 || devices[0].DeviceID != engB.DeviceID {
		t.Fatalf("devices after the revocation %+v", devices)
	}
	if watchB.Ended() || strings.Contains(watchB.Out.String(), `"type":"close"`) {
		t.Fatalf("B's watcher was cut:\n%s\n%s", watchB.Out.String(), watchB.Err.String())
	}
	clientJSON[koewire.EngineInfoResult](t, e, append([]string{"info"}, remoteB...)...)
	if !strings.Contains(e.logs(), "device revoked") {
		t.Errorf("the engine did not log the revocation:\n%s", e.logs())
	}
	watchB.leave(t, "\x04")
}

var startRE = regexp.MustCompile(`start (--session-id|--resume) (\S+) pid (\d+)`)

// fakeStarts are fakeclaude's starts so far: the flag and the agent
// session id of each.
func (e *engine) fakeStarts() [][2]string {
	b, _ := os.ReadFile(e.fakeLog)
	var out [][2]string
	for _, m := range startRE.FindAllStringSubmatch(string(b), -1) {
		out = append(out, [2]string{m[1], m[2]})
	}
	return out
}

// historyText is a chat.history page as kind:text lines (user and
// assistant items).
func historyText(h koewire.ChatHistoryResult) string {
	var texts []string
	for _, it := range h.Items {
		switch {
		case it.User != nil:
			texts = append(texts, "user:"+it.User.Text)
		case it.Assistant != nil:
			texts = append(texts, "assistant:"+it.Assistant.Text)
		}
	}
	return strings.Join(texts, "\n")
}

// TestE2ERestart: the engine stopped with SIGTERM and started again keeps
// its sessions, which resume with their history.
func TestE2ERestart(t *testing.T) {
	e := startEngine(t, script.Script{Turns: [][]script.Step{{script.Say("Respuesta: {{prompt}}"), script.Stop()}}})
	s1 := e.newSession(t, "con historia")
	starts := e.fakeStarts()
	if len(starts) != 1 || starts[0][0] != "--session-id" {
		t.Fatalf("fakeclaude starts %v", starts)
	}
	agentID := starts[0][1]
	s2 := e.newSession(t, "sin actividad")
	// The project's main session, made with the project and never started.
	projects := clientJSON[[]koewire.Project](t, e, "projects")
	if len(projects) != 1 || projects[0].MainSessionID == nil {
		t.Fatalf("projects %+v", projects)
	}
	mainSession := clientJSON[koewire.Session](t, e, "session", "show", *projects[0].MainSessionID)
	turn := clientJSON[client.Turn](t, e, "send", s1.ID, "primero", "--wait")
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Respuesta: primero" {
		t.Fatalf("turn %+v", turn)
	}

	// Closed by the user, it stays closed.
	if code, out, errOut := e.client(t, "close", s2.ID); code != 0 {
		t.Fatalf("close s2: %d\n%s%s", code, out, errOut)
	}

	// SIGTERM: the engine ends cleanly, and starts again on the same data.
	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	e.start(t)

	// The sessions are still registered: the one open when the engine
	// stopped is reopened with its conversation (--resume), the one the
	// user closed stays stopped, and so does the main one, never started.
	e.waitState(t, s1.ID, "ready")
	// Restoration is lazy. Both launches so far predate the restart.
	if dormant := clientJSON[koewire.Session](t, e, "session", "show", s1.ID).Dormant; dormant == nil || !*dormant || len(e.fakeStarts()) != 2 {
		t.Fatalf("expected dormant restoration, starts: %v", e.fakeStarts())
	}
	turn = clientJSON[client.Turn](t, e, "send", s1.ID, "continuar", "--wait")
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Respuesta: continuar" {
		t.Fatalf("first use after restart: %+v", turn)
	}
	if last := e.fakeStarts(); last[len(last)-1] != [2]string{"--resume", agentID} {
		t.Fatalf("the open session was reopened with %v, not --resume %s", last[len(last)-1], agentID)
	}
	list := clientJSON[[]koewire.Session](t, e, "sessions")
	if len(list) != 3 {
		t.Fatalf("sessions after the restart %+v", list)
	}
	for _, want := range []struct {
		s      koewire.Session
		status koewire.SessionStatus
	}{{s1, koewire.SessionStatusRunning}, {s2, koewire.SessionStatusStopped}, {mainSession, koewire.SessionStatusStopped}} {
		found := false
		for _, s := range list {
			if strings.EqualFold(s.ID, want.s.ID) {
				found = true
				if s.Name != want.s.Name || client.Deref(s.ProjectID) != client.Deref(want.s.ProjectID) || s.Status != want.status {
					t.Errorf("session after the restart %+v, before %+v, want %s", s, want.s, want.status)
				}
			}
		}
		if !found {
			t.Errorf("session %s (%s) is gone", want.s.Name, want.s.ID)
		}
	}
	if t.Failed() {
		t.FailNow()
	}
	// The reopened session's history comes from its transcript.
	if h := historyText(clientJSON[koewire.ChatHistoryResult](t, e, "history", s1.ID)); !strings.Contains(h, "user:primero") || !strings.Contains(h, "assistant:Respuesta: primero") {
		t.Fatalf("history of the reopened session:\n%s", h)
	}

	// Restarted: fakeclaude gets --resume with the same agent session, and
	// the clients watching its chat are told it resumed.
	w := e.attach(t, "--watch", s1.ID, "--json")
	w.WaitErr(t, "watching «con historia»")
	code, out, errOut := e.client(t, "restart", s1.ID)
	if code != 0 || !strings.Contains(out, "restarted (ready)") {
		t.Fatalf("restart: %d\n%s%s", code, out, errOut)
	}
	starts = e.fakeStarts()
	if last := starts[len(starts)-1]; last != [2]string{"--resume", agentID} {
		t.Fatalf("fakeclaude was started with %v, not --resume %s (all: %v)", last, agentID, starts)
	}
	w.waitEvent(t, "the session resumed in its chat", func(ev event) bool {
		status := object(object(ev.Message, "item"), "status")
		return ev.Type == string(koewire.TypeChatUpsert) && ev.session() == s1.ID &&
			status["code"] == string(koewire.ChatStatusCodeSessionStarted) && status["text"] == "resume"
	})
	e.waitState(t, s1.ID, "ready")
	if h := historyText(clientJSON[koewire.ChatHistoryResult](t, e, "history", s1.ID)); !strings.Contains(h, "user:primero") || !strings.Contains(h, "assistant:Respuesta: primero") {
		t.Fatalf("history of the resumed session:\n%s", h)
	}

	// The conversation goes on, with both turns in its history.
	turn = clientJSON[client.Turn](t, e, "send", "con historia", "segundo", "--wait")
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Respuesta: segundo" {
		t.Fatalf("turn after the restart %+v", turn)
	}
	h := historyText(clientJSON[koewire.ChatHistoryResult](t, e, "history", s1.ID))
	for _, want := range []string{"user:primero", "assistant:Respuesta: primero", "user:segundo", "assistant:Respuesta: segundo"} {
		if !strings.Contains(h, want) {
			t.Errorf("history after the restart lacks %q:\n%s", want, h)
		}
	}

	// The session that had no conversation starts a new one.
	if code, out, errOut := e.client(t, "restart", "sin actividad"); code != 0 {
		t.Fatalf("restart s2: %d\n%s%s", code, out, errOut)
	}
	starts = e.fakeStarts()
	if last := starts[len(starts)-1]; last[0] != "--session-id" || last[1] == agentID {
		t.Fatalf("s2 was started with %v", last)
	}
	w.leave(t, "\x04")
}

// TestE2ESessionProcessRejected: a process inside a session cannot connect
// as a client.
func TestE2ESessionProcessRejected(t *testing.T) {
	tmp := t.TempDir()
	e := newEngine(t, script.Script{})
	// From inside the session: a child of the agent, and an orphan whose
	// parent left before it connects (it is no longer a descendant).
	connect := func(name string) string {
		return shellQuote(filepath.Join(binDir, "koecode")) + " client info --json --socket " + shellQuote(e.sock) +
			" --data-dir " + shellQuote(e.data) + " > " + shellQuote(filepath.Join(tmp, name+".out")) +
			" 2>&1; echo $? > " + shellQuote(filepath.Join(tmp, name+".code"))
	}
	sc := script.Script{Turns: [][]script.Step{{
		{Spawn: []string{"/bin/sh", "-c", connect("child")}},
		{Spawn: []string{"/bin/sh", "-c", "( sleep 1; " + connect("orphan") + " ) & exit 0"}},
		script.Say("lanzados"),
		script.Stop(),
	}}}
	if err := sc.Write(e.script); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	e.newSession(t, "dentro")

	// The same command from outside a session works.
	clientJSON[koewire.EngineInfoResult](t, e, "info")

	if turn := clientJSON[client.Turn](t, e, "send", "dentro", "conecta", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	for _, name := range []string{"child", "orphan"} {
		var code []byte
		testutil.Eventually(t, "the client started from the session ("+name+")", waitTimeout, func() bool {
			b, err := os.ReadFile(filepath.Join(tmp, name+".code"))
			code = b
			return err == nil && len(strings.TrimSpace(string(b))) > 0
		})
		out, _ := os.ReadFile(filepath.Join(tmp, name+".out"))
		if strings.TrimSpace(string(code)) != "1" || !strings.Contains(string(out), "refuses clients started inside one of its sessions (session_process)") {
			t.Errorf("the %s client of the session ended with %s:\n%s", name, strings.TrimSpace(string(code)), out)
		}
	}
	if t.Failed() {
		t.Fatalf("fakeclaude:\n%s\n%s", readFile(e.fakeLog), e.logs())
	}
}

func readFile(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

// descendants are the processes below pid now (by ps).
func descendants(t *testing.T, pid int) []int {
	t.Helper()
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	children := map[int][]int{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		p, _ := strconv.Atoi(f[0])
		pp, _ := strconv.Atoi(f[1])
		children[pp] = append(children[pp], p)
	}
	var all []int
	queue := []int{pid}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, c := range children[p] {
			all = append(all, c)
			queue = append(queue, c)
		}
	}
	return all
}

func command(pid int) string {
	out, _ := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(pid)).Output()
	return strings.TrimSpace(string(out))
}

// TestE2EStopLeavesNoChildren: once the engine stops, no child process is
// left.
func TestE2EStopLeavesNoChildren(t *testing.T) {
	tmp := t.TempDir()
	childPID := filepath.Join(tmp, "child.pid")
	orphanPID := filepath.Join(tmp, "orphan.pid")
	e := startEngine(t, script.Script{Turns: [][]script.Step{
		// A child of the agent, and an orphan whose parent already left.
		{
			{Spawn: []string{"sleep", "300"}, PIDFile: childPID},
			{Spawn: []string{"/bin/sh", "-c", "sleep 300 & echo $! > " + shellQuote(orphanPID)}},
			script.Say("Dejo procesos"),
			script.Stop(),
		},
		// A turn left waiting for a permission when the engine stops.
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("no llega"),
			script.Stop(),
		},
	}})
	uno := e.newSession(t, "uno")
	e.newSession(t, "dos")
	if turn := clientJSON[client.Turn](t, e, "send", "uno", "procesos", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	if code, out, errOut := e.client(t, "send", "uno", "espera"); code != 0 {
		t.Fatalf("send: %d\n%s%s", code, out, errOut)
	}
	e.waitState(t, uno.ID, "waiting permission")
	// A client following the engine (a process of the user, not a child).
	w := e.attach(t, "--watch", "--json")
	w.WaitErr(t, "watching the whole engine")

	pids := descendants(t, e.cmd.Process.Pid)
	for _, f := range []string{childPID, orphanPID} {
		pid := testutil.ReadPid(t, f, waitTimeout)
		if !platform.ProcessExists(pid) {
			t.Fatalf("pid %d of %s is not running", pid, f)
		}
		pids = append(pids, pid)
	}
	// Two agents (each under its shell) and the spawned processes.
	agents := 0
	for _, p := range pids {
		if strings.Contains(command(p), filepath.Join(binDir, "claude")) || strings.HasPrefix(command(p), "claude") {
			agents++
		}
	}
	if agents < 2 {
		t.Logf("processes below the engine: %v", pids)
		for _, p := range pids {
			t.Logf("  %d %s", p, command(p))
		}
		t.Fatalf("%d agents found below the engine, want 2", agents)
	}

	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	// Reaped orphans may take a moment to leave the process table.
	deadline := time.Now().Add(5 * time.Second)
	var left []int
	for {
		left = left[:0]
		for _, p := range pids {
			if procs.Running(p) {
				left = append(left, p)
			}
		}
		if len(left) == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(left) > 0 {
		for _, p := range left {
			t.Errorf("process %d is still running: %s", p, command(p))
			if proc, err := os.FindProcess(p); err == nil {
				_ = proc.Kill()
			}
		}
		t.Fatalf("processes left after the engine stopped:\n%s", e.logs())
	}
	// The follower is told and keeps trying to reconnect: it is not a child.
	w.WaitErr(t, "cannot reconnect yet")
	w.leave(t, "\x04")
}
