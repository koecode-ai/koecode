// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && opencode

package e2e

// The rest of the real OpenCode e2e: restart and resume, abort, the
// on-demand terminal, the memory at rest and what the agent's commands
// see. The harness (the real CLI, its XDG folders and the model) is in
// opencode_real_test.go.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestE2EOpenCodeRestartResume: the engine stops (SIGTERM) and starts again
// on the same data; the OpenCode session is still registered, stopped, with
// its history, and reopened it resumes the same OpenCode session: the model
// remembers the first turn.
func TestE2EOpenCodeRestartResume(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "reanudar", "default")
	agentID := client.Deref(e.show(t, s.ID).AgentSessionID)
	if agentID == "" {
		t.Fatalf("the session has no OpenCode session: %+v", e.show(t, s.ID))
	}

	word := marker("KOE")
	first := fmt.Sprintf("Remember this code word for later: %s. Reply only with: ok", word)
	if got := e.awaitTurn(t, e.sendTurn(t, s.ID, first)); got.Outcome != client.OutcomeFinished {
		t.Fatalf("first turn %+v", got)
	}
	e.waitState(t, s.ID, "ready")

	// SIGTERM: the engine ends cleanly and takes its OpenCode server with
	// it; it starts again on the same data and XDG folders.
	pid := e.cmd.Process.Pid
	servers := ocServers(t, pid)
	if len(servers) != 1 {
		t.Fatalf("opencode serve processes under the engine: %v", servers)
	}
	// Closed first, so it comes back stopped and its history is read
	// without its agent (an open one is reopened: TestE2ERestart).
	if code, out, errOut := e.client(t, "close", s.ID); code != 0 {
		t.Fatalf("close: %d\n%s%s", code, out, errOut)
	}
	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	if slices.ContainsFunc(servers, procs.Running) {
		t.Errorf("opencode serve left after the engine stopped: %v", servers)
	}
	e.start(t)

	list := clientJSON[[]koewire.Session](t, e, "sessions")
	i := slices.IndexFunc(list, func(x koewire.Session) bool { return strings.EqualFold(x.ID, s.ID) })
	if i < 0 || list[i].Status != koewire.SessionStatusStopped || list[i].Provider == nil || *list[i].Provider != koewire.AgentProviderOpencode {
		t.Fatalf("sessions after the restart %+v", list)
	}
	// The stopped session's history: OpenCode's own record of it.
	if code, out, errOut := e.client(t, "history", s.ID, "--json"); code != 0 {
		t.Fatalf("history of the stopped session: %d\n%s%s\n%s", code, out, errOut, e.logs())
	}
	if texts := userTexts(e.history(t, s.ID)); !slices.Contains(texts, first) {
		t.Fatalf("history of the stopped session: %q", texts)
	}
	// The server started just to read it is gone after the read.
	testutil.EventuallyEvery(t, "the server that read the stopped session's history to end", 20*time.Second, 250*time.Millisecond, func() bool {
		return len(ocServers(t, e.cmd.Process.Pid)) == 0
	})

	if code, out, errOut := e.client(t, "restart", s.ID); code != 0 || !strings.Contains(out, "restarted (ready)") {
		t.Fatalf("restart: %d\n%s%s", code, out, errOut)
	}
	if got := client.Deref(e.show(t, s.ID).AgentSessionID); got != agentID {
		t.Errorf("resumed on OpenCode session %q, want %q", got, agentID)
	}
	got := e.awaitTurn(t, e.sendTurn(t, s.ID, "What was the code word I asked you to remember? Reply only with the code word."))
	t.Logf("resumed turn: outcome %s, reply %q", got.Outcome, got.Response)
	if got.Outcome != client.OutcomeFinished || !strings.Contains(got.Response, word) {
		t.Errorf("the resumed session does not remember %s: %+v", word, got)
	}
	items := e.history(t, s.ID)
	if texts := userTexts(items); len(texts) != 2 || texts[0] != first {
		t.Errorf("history after resuming has user items %q", texts)
	}
	e.waitState(t, s.ID, "ready")
}

// ocServers are the `opencode serve` processes below the engine (the
// CLI itself, not the shells that start it).
func ocServers(t *testing.T, enginePID int) []int {
	t.Helper()
	return ocProcesses(t, enginePID, "serve")
}

// ocAttaches are the TUIs joined to a server (`opencode --server <url>`)
// below the engine.
func ocAttaches(t *testing.T, enginePID int) []int {
	t.Helper()
	return ocProcesses(t, enginePID, "--server")
}

// ocProcesses are the opencode processes below the engine whose first
// argument is arg.
func ocProcesses(t *testing.T, enginePID int, arg string) []int {
	t.Helper()
	var pids []int
	for _, p := range descendants(t, enginePID) {
		f := strings.Fields(command(p))
		if len(f) > 1 && filepath.Base(f[0]) == "opencode" && f[1] == arg {
			pids = append(pids, p)
		}
	}
	return pids
}

// TestE2EOpenCodeAbort: a cancel in the middle of a long answer stops it,
// and the session is idle again soon after, ready for another turn.
func TestE2EOpenCodeAbort(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "abortar", "default")

	turn := e.sendTurn(t, s.ID, "Write a very long story, of at least 3000 words, about a lighthouse keeper and the ships she guides. "+
		"Do not use any tool; just write the story as your reply.")
	// The answer is being written: the session works and the reply is
	// under way (it reaches the chat only once whole or cut short).
	e.waitShow(t, s.ID, "working", agentPromptTimeout, func(x koewire.Session) bool { return x.Activity == koewire.SessionActivityWorking })
	time.Sleep(answerUnderWay)
	if x := e.show(t, s.ID); x.Activity != koewire.SessionActivityWorking {
		t.Fatalf("the long answer ended before the cancel: %+v", x)
	}
	cancelled := time.Now()
	if code, out, errOut := e.client(t, "cancel", s.ID); code != 0 || !strings.Contains(out, "Cancelled.") {
		t.Fatalf("cancel: %d\n%s%s", code, out, errOut)
	}
	got := e.awaitTurn(t, turn)
	took := time.Since(cancelled)
	t.Logf("turn after the cancel: outcome %s in %v, %d bytes of reply", got.Outcome, took.Round(time.Millisecond), len(got.Response))
	if took > 30*time.Second {
		t.Errorf("the turn ended %v after the cancel", took)
	}
	e.waitState(t, s.ID, "ready")
	// The answer cut short is in the chat once, with what was written.
	if reply := assistantOnce(t, e.history(t, s.ID)); strings.TrimSpace(reply) == "" {
		t.Errorf("the answer cut short is not in the chat")
	}
	if words := len(strings.Fields(got.Response)); words >= 3000 {
		t.Errorf("the whole story was written (%d words): the cancel did not stop it", words)
	}
	// Idle for real: another turn is taken and ends.
	if got := e.awaitTurn(t, e.sendTurn(t, s.ID, "Reply only with the word: listo")); got.Outcome != client.OutcomeFinished {
		t.Errorf("turn after the cancel %+v", got)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodeTerminal: the agent terminal of an OpenCode session is
// the TUI joined to its server (`opencode --server <url>`), started when a
// client opens it: it shows the conversation. When the client leaves, the
// TUI stops and the server goes on.
func TestE2EOpenCodeTerminal(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "terminal", "default")
	pid := e.cmd.Process.Pid

	word := marker("TUI")
	prompt := fmt.Sprintf("This is a test of the terminal, marker %s. Reply only with the word: ok", word)
	if got := e.awaitTurn(t, e.sendTurn(t, s.ID, prompt)); got.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", got)
	}
	e.waitState(t, s.ID, "ready")
	if a := ocAttaches(t, pid); len(a) != 0 {
		t.Fatalf("an attach runs before anyone opened the terminal: %v", a)
	}
	servers := ocServers(t, pid)
	if len(servers) != 1 {
		t.Fatalf("opencode serve processes under the engine: %v", servers)
	}

	// Opened: the TUI starts and shows the conversation.
	// attach prints the chat first (which has the prompt too): only what
	// comes after it entered the terminal is the TUI's.
	a := e.spawn(t, e.clientArgs([]string{"attach", s.ID, "--terminal"})...)
	const entered = "[agent terminal: Ctrl-] goes back to the chat]"
	tui := func() string {
		out := a.Out.String()
		i := strings.Index(out, entered)
		if i < 0 {
			return ""
		}
		return escRE.ReplaceAllString(out[i+len(entered):], "")
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("TUI output:\n%s\nstderr:\n%s", tail(escRE.ReplaceAllString(a.Out.String(), ""), 6000), a.Err.String())
		}
	})
	testutil.EventuallyEvery(t, "the TUI to show the conversation ("+word+")", agentPromptTimeout, 250*time.Millisecond, func() bool {
		if a.Ended() {
			t.Fatal("the TUI ended before showing the conversation")
		}
		return strings.Contains(tui(), word)
	})
	attaches := ocAttaches(t, pid)
	t.Logf("the TUI shows the turn (%d bytes of TUI output); attach processes %v", len(tui()), attaches)
	t.Logf("the TUI's text (escapes removed), around the marker:\n%s", around(tui(), word, 600))
	if len(attaches) == 0 {
		t.Fatal("no OpenCode TUI under the engine while the terminal is open")
	}
	for _, p := range attaches {
		if c := command(p); strings.Contains(c, "OPENCODE_PASSWORD") {
			t.Errorf("the attach's command line carries the password: %q", c)
		}
	}

	// Closed: the attach stops (after the engine's grace), the server and
	// the session go on and take another turn.
	a.leave(t, "\x1d\x04")
	procs.WaitExited(t, 20*time.Second, attaches...)
	if !slices.ContainsFunc(servers, procs.Running) {
		t.Fatalf("the server stopped with the terminal: %v", servers)
	}
	if x := e.show(t, s.ID); x.Status != koewire.SessionStatusRunning {
		t.Fatalf("session after closing the terminal %+v", x)
	}
	if got := e.awaitTurn(t, e.sendTurn(t, s.ID, "Reply only with the word: sigue")); got.Outcome != client.OutcomeFinished {
		t.Errorf("turn after closing the terminal %+v", got)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodeMemory: the memory of the engine and of its OpenCode
// servers with 3 OpenCode sessions at rest, next to the engine with 3 Claude
// Code sessions. The Claude Code side runs fakeclaude, so it measures the
// engine's own cost of a Claude Code session, without the real `claude`
// CLI's memory.
func TestE2EOpenCodeMemory(t *testing.T) {
	oc := realOpenCode(t)
	settle := 20 * time.Second
	if v, err := time.ParseDuration(envOr("KOECODE_MEMORY_SETTLE", "")); err == nil {
		settle = v
	}

	e := startOpenCodeEngine(t, oc)
	for i := 1; i <= 3; i++ {
		e.newOpenCodeSession(t, oc, fmt.Sprintf("reposo-%d", i), "default")
	}
	if n := len(ocServers(t, e.cmd.Process.Pid)); n != 3 {
		t.Fatalf("%d opencode serve processes for 3 sessions", n)
	}
	m := e.measureAtRest(t, "3 OpenCode sessions", settle)
	servers := 0
	for _, p := range m.Processes {
		if p.Name == "opencode" || strings.HasPrefix(p.Name, "opencode") {
			servers += p.RSSKiB
		}
	}
	t.Logf("OpenCode: engine %.1f MiB, servers %.1f MiB (%.1f MiB each), all processes below the engine %.1f MiB",
		float64(m.EngineKiB)/1024, float64(servers)/1024, float64(servers)/1024/3, float64(m.ChildrenKiB)/1024)

	c := startEngine(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	for i := 1; i <= 3; i++ {
		c.newSession(t, fmt.Sprintf("claude-%d", i))
	}
	mc := c.measureAtRest(t, "3 Claude Code sessions (fakeclaude)", settle)
	t.Logf("Claude Code (fakeclaude): engine %.1f MiB, its processes %.1f MiB",
		float64(mc.EngineKiB)/1024, float64(mc.ChildrenKiB)/1024)

	if m.EngineKiB == 0 || mc.EngineKiB == 0 {
		t.Error("no engine RSS measured")
	}
}

// TestE2EOpenCodeCredentialsHidden: a command the agent runs with the shell
// tool does not see the server's credentials, so it cannot approve its own
// permissions over HTTP. The `koecode mcp` server, the server's child, does
// not get them either (read where the system lets a process of the same user
// read another's environment: /proc on Linux; `ps -E` on macOS).
func TestE2EOpenCodeCredentialsHidden(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "entorno", "bypassPermissions")

	got := e.awaitTurn(t, e.sendTurn(t, s.ID, "Run exactly this shell command with the shell tool, once: env > env.txt\n"+
		"Do not run anything else and do not read the file. When it has run, reply with the single word: done"))
	t.Logf("turn: outcome %s, tools %+v, reply %q", got.Outcome, got.Tools, got.Response)
	data, err := os.ReadFile(filepath.Join(e.cwd, "env.txt"))
	if err != nil {
		t.Fatalf("the agent did not run env: %v\n%s", err, e.logs())
	}
	vars := envVars(string(data))
	if _, ok := vars["PATH"]; !ok {
		t.Fatalf("env.txt is not the output of env:\n%s", data)
	}
	for _, k := range []string{"OPENCODE_PASSWORD", "OPENCODE_SERVER_PASSWORD"} {
		if v := vars[k]; v != "" {
			t.Errorf("the shell tool sees %s=%s", k, v)
		}
	}

	servers := ocServers(t, e.cmd.Process.Pid)
	if len(servers) != 1 {
		t.Fatalf("opencode serve processes under the engine: %v", servers)
	}
	password := processEnv(servers[0])["OPENCODE_PASSWORD"]
	if password == "" {
		t.Logf("the server's environment cannot be read here (%s): only the variable is checked", runtime.GOOS)
		return
	}
	if strings.Contains(string(data), password) {
		t.Error("the shell tool's environment has the server's password")
	}
	for _, p := range descendants(t, servers[0]) {
		if f := strings.Fields(command(p)); len(f) > 1 && filepath.Base(f[0]) == "koecode" && f[1] == "mcp" {
			if v := processEnv(p)["OPENCODE_PASSWORD"]; v != "" {
				t.Errorf("koecode mcp (pid %d) has the server's password", p)
			}
			t.Logf("koecode mcp (pid %d) checked", p)
		}
	}
}

// escRE matches terminal escape sequences: CSI, OSC, DCS/APC strings and
// two-byte escapes.
var escRE = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[P_^][^\x1b]*\x1b\\|\x1b[ -/]*[0-~]`)

// around is up to n bytes of s on each side of the first sub, with the
// control characters left by the TUI's drawing turned into spaces.
func around(s, sub string, n int) string {
	i := strings.Index(s, sub)
	if i < 0 {
		return ""
	}
	from, to := max(0, i-n), min(len(s), i+len(sub)+n)
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' {
			return ' '
		}
		return r
	}, s[from:to])
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// processEnv is the OPENCODE_ variables of another process of the user,
// empty when the system does not show them: /proc/<pid>/environ on Linux,
// `ps -E` on macOS (where a value cannot be told from the next variable
// when it has spaces; the ones read here have none).
func processEnv(pid int) map[string]string {
	env := map[string]string{}
	raw, sep := processEnvText(pid)
	for _, kv := range strings.Split(raw, sep) {
		if sep == " " {
			kv = strings.TrimSpace(kv)
		}
		if k, v, ok := strings.Cut(kv, "="); ok && (sep == "\x00" || strings.HasPrefix(k, "OPENCODE_")) {
			env[k] = v
		}
	}
	return env
}
