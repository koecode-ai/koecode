// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && codex

package e2e

// The rest of the real Codex e2e: restart and resume, cancel, the
// memory at rest and what the agent's commands see. The
// harness (the real CLI, its CODEX_HOME, the model and the count of model
// calls) is in codex_real_test.go.

import (
	"fmt"
	"os"
	"path/filepath"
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

// TestE2ECodexRestartResume: the engine stops (SIGTERM) and starts again on
// the same data; the Codex session is still registered, stopped, with its
// history, and reopened it resumes the same Codex thread: the model
// remembers the first turn. The server started only to read the history
// ends.
func TestE2ECodexRestartResume(t *testing.T) {
	cx := realCodex(t, 2)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "reanudar", "default")
	thread := client.Deref(e.show(t, s.ID).AgentSessionID)
	if thread == "" {
		t.Fatalf("the session has no Codex thread: %+v", e.show(t, s.ID))
	}

	word := marker("KOE")
	first := fmt.Sprintf("Remember this code word for later: %s. Reply only with: ok", word)
	e.turn(t, s.ID, first, nil)
	e.waitState(t, s.ID, "ready")

	// SIGTERM: the engine ends cleanly and takes its app-server with it;
	// it starts again on the same data and CODEX_HOME.
	servers := cxServers(t, e.cmd.Process.Pid)
	if len(servers) != 1 {
		t.Fatalf("codex app-server processes under the engine: %v", servers)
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
		t.Errorf("codex app-server left after the engine stopped: %v", servers)
	}
	e.start(t)

	list := clientJSON[[]koewire.Session](t, e.engine, "sessions")
	i := slices.IndexFunc(list, func(x koewire.Session) bool { return strings.EqualFold(x.ID, s.ID) })
	if i < 0 || list[i].Status != koewire.SessionStatusStopped || list[i].Provider == nil || *list[i].Provider != koewire.AgentProviderCodex {
		t.Fatalf("sessions after the restart %+v", list)
	}
	// The stopped session's history: Codex's own record of the thread.
	if texts := userTexts(e.history(t, s.ID)); !slices.Contains(texts, first) {
		t.Fatalf("history of the stopped session: %q", texts)
	}
	// The server started just to read it is gone after the read.
	testutil.EventuallyEvery(t, "the server that read the stopped session's history to end", 20*time.Second, 250*time.Millisecond, func() bool {
		return len(cxServers(t, e.cmd.Process.Pid)) == 0
	})

	if code, out, errOut := e.client(t, "restart", s.ID); code != 0 || !strings.Contains(out, "restarted (ready)") {
		t.Fatalf("restart: %d\n%s%s", code, out, errOut)
	}
	if got := client.Deref(e.show(t, s.ID).AgentSessionID); got != thread {
		t.Errorf("resumed on Codex thread %q, want %q", got, thread)
	}
	got := e.turn(t, s.ID, "What was the code word I asked you to remember? Reply only with the code word.", nil)
	if !strings.Contains(got.Reply, word) {
		t.Errorf("the resumed thread does not remember %s: %q", word, got.Reply)
	}
	if texts := userTexts(e.history(t, s.ID)); len(texts) != 2 || texts[0] != first {
		t.Errorf("history after resuming has user items %q", texts)
	}
	if n := len(cxServers(t, e.cmd.Process.Pid)); n != 1 {
		t.Errorf("%d codex app-server processes for the resumed session, want 1", n)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2ECodexCancel: a cancel in the middle of a long answer stops it, and
// the session is idle again soon after, ready for another turn. Followed by
// the session's state: `send` without --wait.
func TestE2ECodexCancel(t *testing.T) {
	cx := realCodex(t, 2)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "cancelar", "default")

	prompt := "Write a very long story, of at least 3000 words, about a lighthouse keeper and the ships she guides. " +
		"Do not use any tool; just write the story as your reply."
	if code, out, errOut := e.client(t, "send", s.ID, prompt); code != 0 {
		t.Fatalf("send: %d\n%s%s", code, out, errOut)
	}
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
	e.waitShow(t, s.ID, "idle after the cancel", 30*time.Second, func(x koewire.Session) bool { return x.Activity == koewire.SessionActivityIdle })
	t.Logf("idle %v after the cancel", time.Since(cancelled).Round(time.Millisecond))
	e.waitState(t, s.ID, "ready")
	// The answer cut short is in the chat once, with what was written.
	reply := assistantOnce(t, e.history(t, s.ID))
	if strings.TrimSpace(reply) == "" {
		t.Errorf("the answer cut short is not in the chat")
	}
	if words := len(strings.Fields(reply)); words >= 3000 {
		t.Errorf("the whole story was written (%d words): the cancel did not stop it", words)
	} else {
		t.Logf("%d words written before the cancel", words)
	}
	// Idle for real: another turn is taken and ends with a reply.
	if got := e.turn(t, s.ID, "Reply only with the word: listo", nil); strings.TrimSpace(got.Reply) == "" {
		t.Errorf("no reply to the turn after the cancel: %+v", got)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2ECodexMemory: the memory of the engine and of its app-servers with 3
// Codex sessions at rest, next to the engine with 3 Claude Code sessions
// (fakeclaude: the engine's own cost of a session, without the real `claude`
// CLI's memory). Each app-server is measured with its descendants (the
// `koecode mcp` and what else it starts). No model call.
func TestE2ECodexMemory(t *testing.T) {
	cx := realCodex(t, 0)
	settle := 20 * time.Second
	if v, err := time.ParseDuration(envOr("KOECODE_MEMORY_SETTLE", "")); err == nil {
		settle = v
	}

	e := startCodexEngine(t, cx)
	for i := 1; i <= 3; i++ {
		e.newCodexSession(t, fmt.Sprintf("reposo-%d", i), "default")
	}
	servers := cxServers(t, e.cmd.Process.Pid)
	if len(servers) != 3 {
		t.Fatalf("%d codex app-server processes for 3 sessions", len(servers))
	}
	m := e.measureAtRest(t, "3 Codex sessions", settle)
	rss := map[int]int{}
	for _, p := range m.Processes {
		rss[p.PID] = p.RSSKiB
	}
	total := 0
	for _, srv := range servers {
		kib := rss[srv]
		var below []string
		for _, d := range descendants(t, srv) {
			kib += rss[d]
			below = append(below, fmt.Sprintf("%d %s %d KiB", d, filepath.Base(strings.Fields(command(d) + " ?")[0]), rss[d]))
		}
		total += kib
		t.Logf("MEASURE app-server %d: %d KiB itself, %.1f MiB with its descendants [%s]", srv, rss[srv], float64(kib)/1024, strings.Join(below, "; "))
	}
	t.Logf("Codex: engine %.1f MiB, app-servers with descendants %.1f MiB (%.1f MiB each), all processes below the engine %.1f MiB",
		float64(m.EngineKiB)/1024, float64(total)/1024, float64(total)/1024/3, float64(m.ChildrenKiB)/1024)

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
	if mc.EngineKiB > 0 {
		t.Logf("engine RSS with 3 Codex sessions is %.0f%% of the one with 3 Claude Code sessions", 100*float64(m.EngineKiB)/float64(mc.EngineKiB))
	}
}

// TestE2ECodexCredentialsHidden: a command the agent runs does not see the
// credential: the env it dumps has none of its secrets (nor OPENAI_API_KEY /
// CODEX_API_KEY), and neither the session's app-server environment nor the
// `koecode mcp` server's carry them (read where the system lets a process of
// the same user read another's environment: /proc on Linux, `ps -E` on
// macOS). The terminal joins over authenticated loopback, without a
// filesystem socket.
func TestE2ECodexCredentialsHidden(t *testing.T) {
	cx := realCodex(t, 2)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "entorno", "bypassPermissions")

	got := e.turn(t, s.ID, "Run exactly this shell command, once: env > env.txt\n"+
		"Do not run anything else and do not read the file. When it has run, reply with the single word: done", nil)
	if len(got.Asked) != 0 {
		t.Errorf("bypassPermissions asked %d permissions", len(got.Asked))
	}
	data, err := os.ReadFile(filepath.Join(e.cwd, "env.txt"))
	if err != nil {
		t.Fatalf("the agent did not run env: %v\n%s", err, e.logs())
	}
	vars := envVars(string(data))
	if _, ok := vars["PATH"]; !ok {
		t.Fatalf("env.txt is not the output of env:\n%s", data)
	}
	for _, k := range []string{"OPENAI_API_KEY", "CODEX_API_KEY"} {
		if v := vars[k]; v != "" {
			t.Errorf("the agent's command sees %s", k)
		}
	}
	if len(cx.secrets) == 0 {
		t.Logf("the credential has no secret long enough to look for")
	}
	leaks := func(text string) bool {
		return slices.ContainsFunc(cx.secrets, func(sec string) bool { return strings.Contains(text, sec) })
	}
	if leaks(string(data)) {
		t.Error("the agent's command sees a secret of the credential in its environment")
	}

	servers := cxServers(t, e.cmd.Process.Pid)
	if len(servers) != 1 {
		t.Fatalf("codex app-server processes under the engine: %v", servers)
	}
	envText, _ := processEnvText(servers[0])
	if !strings.Contains(envText, "CODEX_HOME=") {
		t.Logf("the app-server's environment cannot be read here: only the command's output is checked")
		return
	}
	if leaks(envText) {
		t.Error("the engine put a secret of the credential in the app-server's environment")
	}
	mcps := koecodeMCPs(t, servers[0])
	if len(mcps) == 0 {
		t.Errorf("no koecode mcp below the app-server %d", servers[0])
	}
	for _, p := range mcps {
		text, _ := processEnvText(p)
		if leaks(text) {
			t.Errorf("koecode mcp (pid %d) has a secret of the credential in its environment", p)
		}
		t.Logf("koecode mcp (pid %d) checked (%d bytes of environment)", p, len(text))
	}
	if socks := testutil.Sockets(t, e.data, e.cwd, e.codexHome); len(socks) != 0 {
		t.Errorf("sockets a command could reach: %v", socks)
	}
}
