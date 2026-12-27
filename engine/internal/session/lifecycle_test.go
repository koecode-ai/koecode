// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

// Full-lifecycle tests: a session.Manager driving fakeclaude in a real
// PTY, with a client talking to it over the in-memory transport.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/procs"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

// open creates a session in the harness's cwd and waits until it is ready.
func open(t *testing.T, h *harness, c *client) string {
	t.Helper()
	rec, err := h.m.Create(context.Background(), session.CreateRequest{Cwd: h.cwd, Name: "ciclo"})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, ready(rec.ID()))
	return rec.ID()
}

// send sends a prompt with session.send.
func send(t *testing.T, c *client, id, text, messageID string) {
	t.Helper()
	call(t, c, koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: messageID, Text: text})
}

// answer answers the session's permission prompt with permission.answer.
func answer(t *testing.T, m *session.Manager, c *client, id string, d koewire.PermissionAnswerParamsDecision) {
	t.Helper()
	call(t, c, koewire.MethodPermissionAnswer, &koewire.PermissionAnswerParams{SessionID: id, RequestID: m.RequestID(id, ""), Decision: d})
}

// isUser matches any chat item of a prompt.
func isUser(e event) bool { it := e.item(); return it != nil && it.User != nil }

// inDialog tells whether the session waits on a dialog of the CLI (the
// folder trust or a first-use dialog).
func inDialog(s *koewire.Session) bool {
	return s.Activity == koewire.SessionActivityWaitingFolderTrust || s.Activity == koewire.SessionActivityWaitingDialog
}

// idle waits for an idle session.
func idle(t *testing.T, c *client) []event {
	t.Helper()
	return waitFor(t, c, isIdle)
}

// history is the session's prompts and replies (chat.history), as
// "kind:text".
func history(t *testing.T, c *client, id string) []string {
	t.Helper()
	r := call(t, c, koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id})
	res, err := koewire.RPCChatHistory.ParseResult(r)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range res.Items {
		switch {
		case it.User != nil:
			out = append(out, "user:"+it.User.Text)
		case it.Assistant != nil:
			out = append(out, "assistant:"+it.Assistant.Text)
		}
	}
	return out
}

func TestLifecyclePromptToolAndResponse(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		script.Print("\r\n● Leyendo\r\n"),
		{Tool: &script.ToolCall{Name: "Read", Input: map[string]any{"file_path": "{{cwd}}/README.md"}, Response: map[string]any{"content": "léeme"}}},
		{Tool: &script.ToolCall{Name: "Write", Input: map[string]any{"file_path": "{{cwd}}/nota.txt", "content": "una\ndos\n"}}},
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
	}}}
	var hooks atomic.Int32
	h := newHarnessWith(t, sc, func(cfg *session.Config) {
		// Hooks are not on the bus: they go to the log.
		cfg.OnHook = func(_, _, _ string, _ json.RawMessage, _ time.Time) { hooks.Add(1) }
	})
	c := connect(t, h.m)
	id := open(t, h, c)

	text := "lee el README\ny escribe una nota"
	send(t, c, id, text, "M1")
	seen := waitFor(t, c, finished)

	received := indexOf(seen, userDelivery("M1", koewire.ChatUserDeliveryReceived))
	delivered := indexOf(seen, userDelivery("M1", koewire.ChatUserDeliveryDelivered))
	if received < 0 || delivered < received || count(seen, userDelivery("M1", koewire.ChatUserDeliveryDelivered)) != 1 {
		t.Fatalf("prompt received=%d delivered=%d in %s", received, delivered, types(seen))
	}
	started := indexOf(seen, workStarted)
	readStart := indexOf(seen, func(e event) bool {
		it := e.item()
		if it == nil || it.Tool == nil || it.Tool.Name != "Read" || it.Tool.State != koewire.ChatToolStateRunning || it.Tool.ToolUseID == "" {
			return false
		}
		path, _ := it.Tool.Input["file_path"].(string)
		return strings.HasSuffix(path, "README.md")
	})
	readEnd := indexOf(seen, tool("Read", koewire.ChatToolStateSucceeded))
	writeEnd := indexOf(seen, tool("Write", koewire.ChatToolStateSucceeded))
	files := indexOf(seen, func(e event) bool {
		it := e.item()
		return it != nil && it.Files != nil && len(it.Files.Files) == 1 && strings.HasSuffix(it.Files.Files[0].Path, "nota.txt")
	})
	replied := indexOf(seen, reply("Hecho: "+text))
	end := len(seen) - 1
	if started < 0 || !(started < readStart && readStart < readEnd && readEnd < writeEnd && writeEnd < files && files < replied && replied < end) {
		t.Fatalf("order started=%d read=%d..%d write=%d files=%d reply=%d finished=%d in %s",
			started, readStart, readEnd, writeEnd, files, replied, end, types(seen))
	}
	if hooks.Load() == 0 {
		t.Fatal("no hook reached Config.OnHook")
	}
	idle(t, c)

	// The prompt reached the CLI whole and once.
	rec, _ := h.m.Store().Session(id)
	data, err := os.ReadFile(claudecode.TranscriptPath(h.home, h.cwd, rec.AgentSessionID))
	if err != nil {
		t.Fatal(err)
	}
	quoted, _ := json.Marshal(text)
	if n := bytes.Count(data, quoted); n != 1 {
		t.Fatalf("prompt %d times in transcript:\n%s", n, data)
	}
	st, err := state(h.m, id)
	if err != nil || busy(&st) || st.Status != koewire.SessionStatusRunning || st.CurrentTool != nil {
		t.Fatalf("state %+v, %v", st, err)
	}
}

func TestLifecyclePermissions(t *testing.T) {
	suggestions := []any{map[string]any{"type": "addRules", "rules": []any{map[string]any{"toolName": "Bash"}}, "behavior": "allow", "destination": "localSettings"}}
	sc := script.Script{Turns: [][]script.Step{
		// 1: granted.
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("Listado"),
			script.Stop(),
		},
		// 2: granted always (the CLI offers a rule).
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "pwd"}, Permission: true, PermissionSuggestions: suggestions}},
			script.Say("Siempre"),
			script.Stop(),
		},
		// 3: denied — the CLI aborts the turn with no Stop.
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "rm -rf /tmp/x"}, Permission: true}},
			script.Say("no debería llegar"),
			script.Stop(),
		},
		// 4: a question.
		{
			{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": []any{map[string]any{
				"question": "¿Qué color?", "header": "Color", "multiSelect": false,
				"options": []any{map[string]any{"label": "Rojo", "description": "cálido"}, map[string]any{"label": "Azul"}},
			}}}, After: []script.Step{script.Say("Elegiste {{answer}}")}}},
			script.Stop(),
		},
	}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	// waitPrompt waits for a new permission prompt and for the session to
	// wait on it, and returns it.
	waitPrompt := func(t *testing.T) *koewire.PendingPermission {
		t.Helper()
		seen := waitFor(t, c, newPermission)
		last := seen[len(seen)-1]
		p := last.s.PendingPermission
		if !waitingPermission(p.Tool)(last) {
			waitFor(t, c, waitingPermission(p.Tool))
		}
		return p
	}
	outcome := func(t *testing.T, seen []event) koewire.ChatPermissionOutcome {
		t.Helper()
		r := outcomes(seen)
		if len(r) != 1 {
			t.Fatalf("permission answered %d times in %s", len(r), types(seen))
		}
		return r[0]
	}

	// The steps share one session: stop at the first that fails.
	step := func(name string, f func(t *testing.T)) {
		t.Helper()
		if !t.Run(name, f) {
			t.FailNow()
		}
	}

	step("granted", func(t *testing.T) {
		send(t, c, id, "lista", "P1")
		p := waitPrompt(t)
		if p.Tool != "Bash" || p.AllowAlways || p.Message.Text == "" || p.ToolUseID == nil {
			t.Fatalf("prompt %+v", p)
		}
		answer(t, h.m, c, id, koewire.PermissionAnswerParamsDecisionAllow)
		seen := waitFor(t, c, finished)
		if o := outcome(t, seen); o != koewire.ChatPermissionOutcomeAllowed {
			t.Fatalf("outcome %s", o)
		}
		if indexOf(seen, tool("Bash", koewire.ChatToolStateSucceeded)) < 0 || !hasReply(seen, "Listado") {
			t.Fatalf("no finished tool/reply in %s", types(seen))
		}
		idle(t, c)
	})

	step("always", func(t *testing.T) {
		send(t, c, id, "dónde estoy", "P2")
		p := waitPrompt(t)
		if !p.AllowAlways {
			t.Fatalf("prompt %+v", p)
		}
		if st, _ := state(h.m, id); st.PendingPermission == nil || !st.PendingPermission.AllowAlways {
			t.Fatalf("state %+v", st)
		}
		answer(t, h.m, c, id, koewire.PermissionAnswerParamsDecisionAllowAlways)
		seen := waitFor(t, c, finished)
		if o := outcome(t, seen); o != koewire.ChatPermissionOutcomeAllowedAlways {
			t.Fatalf("outcome %s", o)
		}
		if !hasReply(seen, "Siempre") {
			t.Fatalf("no reply in %s", types(seen))
		}
		idle(t, c)
		b, _ := os.ReadFile(h.log)
		if !bytes.Contains(b, []byte(`rule menu key "\r"`)) {
			t.Fatalf("the rule menu got no Enter:\n%s", b)
		}
	})

	step("denied", func(t *testing.T) {
		send(t, c, id, "borra", "P3")
		waitPrompt(t)
		answer(t, h.m, c, id, koewire.PermissionAnswerParamsDecisionDeny)
		seen := waitFor(t, c, permissionAnswered)
		if indexOf(seen, isIdle) < 0 {
			seen = append(seen, idle(t, c)...)
		}
		if o := outcome(t, seen); o != koewire.ChatPermissionOutcomeDenied {
			t.Fatalf("outcome %s", o)
		}
		if indexOf(seen, tool("Bash", koewire.ChatToolStateSucceeded)) >= 0 {
			t.Fatalf("refused tool ran: %s", types(seen))
		}
		if hasReply(seen, "no debería llegar") {
			t.Fatal("the turn went on after the refusal")
		}
		testutil.Eventually(t, "the fake to refuse", 10*time.Second, func() bool {
			b, _ := os.ReadFile(h.log)
			return bytes.Contains(b, []byte("refused Bash"))
		})
		// The refusal recorded in the transcript keeps the session idle.
		testutil.Eventually(t, "refusal in the transcript", 10*time.Second, func() bool {
			rec, _ := h.m.Store().Session(id)
			d, _ := os.ReadFile(claudecode.TranscriptPath(h.home, h.cwd, rec.AgentSessionID))
			return bytes.Contains(d, []byte("The tool use was rejected"))
		})
		time.Sleep(3 * claudecode.DefaultTranscriptPoll)
		if st, _ := state(h.m, id); busy(&st) || st.Activity == koewire.SessionActivityWaitingPermission || st.Status != koewire.SessionStatusRunning {
			t.Fatalf("state after refusal %+v", st)
		}
	})

	step("question", func(t *testing.T) {
		send(t, c, id, "pregúntame", "P4")
		p := waitPrompt(t)
		q := p.Question
		if p.Tool != "AskUserQuestion" || q == nil || len(q.Questions) != 1 || len(q.Questions[0].Options) != 2 ||
			q.Questions[0].Question != "¿Qué color?" || q.Questions[0].Options[1].Label != "Azul" {
			t.Fatalf("question %+v", p)
		}
		if st, _ := state(h.m, id); st.PendingPermission == nil || st.PendingPermission.Question == nil {
			t.Fatalf("state without the question %+v", st)
		}
		call(t, c, koewire.MethodQuestionAnswer, &koewire.QuestionAnswerParams{SessionID: id, RequestID: p.RequestID, QuestionIndex: q.CurrentIndex, OptionIndex: 1})
		seen := waitFor(t, c, finished)
		if o := outcome(t, seen); o == koewire.ChatPermissionOutcomeDenied {
			t.Fatalf("outcome %s", o)
		}
		if !hasReply(seen, "Elegiste 2") {
			t.Fatalf("no answer 2 in %s", types(seen))
		}
		idle(t, c)
		if st, _ := state(h.m, id); st.PendingPermission != nil {
			t.Fatalf("question still pending %+v", st)
		}
	})
}

func TestLifecycleCancel(t *testing.T) {
	interrupted := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "[Request interrupted by user]"},
	}}}
	sc := script.Script{Turns: [][]script.Step{
		{
			script.Say("Empiezo"),
			{AwaitKey: true,
				Cases:   map[string][]script.Step{"\x1b": {{Transcript: interrupted}}},
				Default: []script.Step{script.Say("no cancelado"), script.Stop()}},
		},
		script.DefaultTurn(),
	}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "trabajo largo", "C1")
	waitFor(t, c, reply("Empiezo"))
	if st, _ := state(h.m, id); !busy(&st) {
		t.Fatalf("not processing before cancel: %+v", st)
	}
	call(t, c, koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: id})
	seen := idle(t, c)
	if hasReply(seen, "no cancelado") {
		t.Fatal("the turn was not interrupted")
	}
	testutil.Eventually(t, "Escape at the fake", 10*time.Second, func() bool {
		b, _ := os.ReadFile(h.log)
		return bytes.Contains(b, []byte(`key "\x1b"`))
	})
	// Let the watcher read the CLI's record of the interruption before the
	// next turn starts.
	testutil.Eventually(t, "interruption in the transcript", 10*time.Second, func() bool {
		rec, _ := h.m.Store().Session(id)
		d, _ := os.ReadFile(claudecode.TranscriptPath(h.home, h.cwd, rec.AgentSessionID))
		return bytes.Contains(d, []byte("[Request interrupted by user]"))
	})
	time.Sleep(3 * claudecode.DefaultTranscriptPoll)
	if st, _ := state(h.m, id); busy(&st) {
		t.Fatalf("still processing after cancel: %+v", st)
	}

	// The session takes the next prompt as usual.
	send(t, c, id, "otra cosa", "C2")
	seen = waitFor(t, c, finished)
	if !hasReply(seen, "Received: otra cosa") {
		t.Fatalf("no reply after cancel in %s", types(seen))
	}
	idle(t, c)
}

func TestLifecycleResumeWithHistory(t *testing.T) {
	h := newHarness(t, script.Script{})
	c := connect(t, h.m)
	id := open(t, h, c)
	ctx := context.Background()

	for i, text := range []string{"primero", "segundo"} {
		send(t, c, id, text, "R"+strconv.Itoa(i))
		waitFor(t, c, finished)
	}
	rec, _ := h.m.Store().Session(id)
	agentID := rec.AgentSessionID

	call(t, c, koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id})
	waitFor(t, c, stopped)
	if err := h.m.Wait(ctx, id); err != nil {
		t.Fatal(err)
	}
	if r, _ := h.m.Store().Session(id); running(h.m, id) || r.AgentSessionID != agentID {
		t.Fatalf("record after close %+v", r)
	}

	want := []string{"user:primero", "assistant:Received: primero", "user:segundo", "assistant:Received: segundo"}
	check := func(got []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("history %q, want %q", got, want)
		}
	}

	// Asked while it is not running, the history comes from the transcript,
	// without touching the session's --settings file (a start of the same
	// session at the same time owns it).
	settings := claudecode.SettingsPath(h.state, id)
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	check(history(t, c, id))
	if b, err := os.ReadFile(settings); err != nil || string(b) != "theirs" {
		t.Fatalf("settings file after reading the history: %q, %v", b, err)
	}
	if err := os.Remove(settings); err != nil {
		t.Fatal(err)
	}

	// Resuming continues the same conversation, says so in the chat and
	// keeps its history.
	if err := h.m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	seen := waitFor(t, c, ready(id))
	resumed := func(e event) bool {
		it := e.item()
		return statusItem(koewire.ChatStatusCodeSessionStarted)(e) && strOf(it.Status.Text) == "resume"
	}
	if indexOf(seen, resumed) < 0 {
		seen = append(seen, waitFor(t, c, resumed)...)
	}
	if n := count(seen, statusItem(koewire.ChatStatusCodeSessionStarted)); n != 1 {
		t.Fatalf("%d session_started items in %s", n, types(seen))
	}
	if st, _ := state(h.m, id); strOf(st.AgentSessionID) != agentID {
		t.Fatalf("agent session after resume %+v, want %s", st, agentID)
	}
	check(history(t, c, id))
	send(t, c, id, "tercero", "R3")
	seen = waitFor(t, c, finished)
	if !hasReply(seen, "Received: tercero") {
		t.Fatalf("no reply after resume in %s", types(seen))
	}
	if h2 := history(t, c, id); len(h2) != 6 || h2[4] != "user:tercero" {
		t.Fatalf("history after resume %q", h2)
	}
}

// trackedGroups is how many process groups the tracker file lists.
func trackedGroups(t *testing.T, stateDir string) int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(stateDir, host.TrackerFile))
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Groups []json.RawMessage `json:"groups"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return len(f.Groups)
}

func TestLifecycleCloseLeavesNoProcesses(t *testing.T) {
	pids := t.TempDir()
	child := filepath.Join(pids, "child")
	wrapper := filepath.Join(pids, "wrapper")
	grandchild := filepath.Join(pids, "grandchild")
	bg, fg := filepath.Join(pids, "bg"), filepath.Join(pids, "fg")
	sc := script.Script{Steps: []script.Step{
		{Spawn: []string{sleeper(t)}, PIDFile: child},
		{Spawn: []string{staying(t, fakecli.Spec{Spawn: []string{sleeper(t)}, ChildPid: grandchild}).Path}, PIDFile: wrapper},
	}}
	shellHome := t.TempDir()
	for _, rc := range []string{".zshrc", ".zprofile", ".bashrc", ".bash_profile", ".profile"} {
		if err := os.WriteFile(filepath.Join(shellHome, rc), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h := newHarnessWith(t, sc, func(cfg *session.Config) {
		// A login shell with an empty profile.
		cfg.ShellEnv = append(testshell.Env(shellHome), "TERM=xterm-256color")
	})
	c := connect(t, h.m)
	id := open(t, h, c)

	agentTerm, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	agentPid := agentTerm.Process().Pid()
	shell, err := h.m.Shell(id, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	shellPid := shell.Process().Pid()
	// A command running in the shell slot, and one left in the background.
	bgCmd, fgCmd := staying(t, fakecli.Spec{Pid: bg}).Path, staying(t, fakecli.Spec{Pid: fg}).Path
	enter := testshell.Line("\n", "\r")
	if err := shell.Write([]byte(testshell.Background(bgCmd) + enter)); err != nil {
		t.Fatal(err)
	}
	if err := shell.Write([]byte(testshell.Run(fgCmd) + enter)); err != nil {
		t.Fatal(err)
	}

	started := map[string]int{
		"agent": agentPid, "child": testutil.ReadPid(t, child, 10*time.Second), "wrapper": testutil.ReadPid(t, wrapper, 10*time.Second), "grandchild": testutil.ReadPid(t, grandchild, 10*time.Second),
		"shell": shellPid, "shell background job": testutil.ReadPid(t, bg, 10*time.Second), "shell foreground job": testutil.ReadPid(t, fg, 10*time.Second),
	}
	var all []int
	for name, pid := range started {
		if !procs.Running(pid) {
			t.Fatalf("%s (%d) not running before close", name, pid)
		}
		all = append(all, pid)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("processes: %v", started)
		}
	})
	if n := trackedGroups(t, h.state); n != 2 {
		t.Fatalf("tracker lists %d groups, want 2", n)
	}

	call(t, c, koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id})
	seen := waitFor(t, c, statusItem(koewire.ChatStatusCodeSessionEnded))
	if indexOf(seen, stopped) < 0 {
		waitFor(t, c, stopped)
	}
	if err := h.m.Wait(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, 10*time.Second, all...)
	if n := trackedGroups(t, h.state); n != 0 {
		t.Fatalf("tracker still lists %d groups", n)
	}
	if running(h.m, id) {
		t.Fatal("record still running")
	}
	if _, err := h.m.Terminal(id, term.SlotAgent); !errors.Is(err, session.ErrNotRunning) {
		t.Fatalf("terminals after close: %v", err)
	}
}

func TestLifecycleAgentExitLeavesNoProcesses(t *testing.T) {
	pids := t.TempDir()
	child := filepath.Join(pids, "child")
	sc := script.Script{Steps: []script.Step{
		{Spawn: []string{sleeper(t)}, PIDFile: child},
		script.Sleep(200),
		script.Exit(0),
	}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	rec, err := h.m.Create(context.Background(), session.CreateRequest{Cwd: h.cwd})
	if err != nil {
		t.Fatal(err)
	}
	pid := testutil.ReadPid(t, child, 10*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := h.m.Wait(ctx, rec.ID()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, statusItem(koewire.ChatStatusCodeSessionEnded))
	procs.WaitExited(t, 10*time.Second, pid)
	if running(h.m, rec.ID()) {
		t.Fatal("record still running")
	}
}

func TestLifecycleShutdownLeavesNoProcesses(t *testing.T) {
	pids := t.TempDir()
	h := newHarness(t, script.Script{Steps: []script.Step{{Spawn: []string{sleeper(t)}, PIDFile: filepath.Join(pids, "{{session_id}}")}}})
	ctx := context.Background()
	var agents []int
	for i := 0; i < 2; i++ {
		rec, err := h.m.Create(ctx, session.CreateRequest{Cwd: h.cwd})
		if err != nil {
			t.Fatal(err)
		}
		agents = append(agents, testutil.ReadPid(t, filepath.Join(pids, rec.AgentSessionID), 10*time.Second))
		agent, err := h.m.Terminal(rec.ID(), term.SlotAgent)
		if err != nil {
			t.Fatal(err)
		}
		agents = append(agents, agent.Process().Pid())
	}
	if err := h.m.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	procs.WaitExited(t, 10*time.Second, agents...)
	if n := len(h.m.Running()); n != 0 {
		t.Fatalf("%d sessions running after shutdown", n)
	}
	if _, err := h.m.Create(ctx, session.CreateRequest{Cwd: h.cwd}); !errors.Is(err, session.ErrManagerClosed) {
		t.Fatalf("create after shutdown: %v", err)
	}
}

func TestLifecycleSlowSubscriber(t *testing.T) {
	h := newHarness(t, script.Script{})
	ctx := context.Background()

	// A client that never reads: one frame fits in the pipe, then the
	// subscription fills up to its limit and is cut off.
	slow, server := pipe(1)
	defer slow.Close()
	served := make(chan error, 1)
	sub := h.m.Subscribe(session.SubscribeOptions{Limit: 8})
	go func() { served <- serveBus(ctx, h.m, sub, server) }()
	// A client that keeps up.
	fast := connect(t, h.m)

	id := open(t, h, fast)
	for i, text := range []string{"uno", "dos", "tres"} {
		if err := h.m.SendPrompt(ctx, id, session.Prompt{Text: text, MessageID: "S" + strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
		seen := waitFor(t, fast, finished)
		if !hasReply(seen, "Received: "+text) {
			t.Fatalf("turn %q: %s", text, types(seen))
		}
	}
	select {
	case err := <-served:
		if !errors.Is(err, session.ErrSlowSubscriber) {
			t.Fatalf("slow client's connection ended with %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the slow client was not cut off")
	}
	// What it read before falling behind is intact and in order; a new
	// subscription resyncs from the current state.
	f, err := slow.Recv(ctx)
	if err != nil || f.Seq == nil || *f.Seq != 1 {
		t.Fatalf("first frame %+v, %v", f, err)
	}
	st, err := state(h.m, id)
	if err != nil || busy(&st) || st.Status != koewire.SessionStatusRunning {
		t.Fatalf("state %+v, %v", st, err)
	}
	again := connect(t, h.m)
	if err := h.m.SendPrompt(ctx, id, session.Prompt{Text: "cuatro"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, again, reply("Received: cuatro"))
}

func TestLifecycleDriverChange(t *testing.T) {
	h := newHarness(t, script.Script{})
	c := connect(t, h.m)
	id := open(t, h, c)
	agent, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// The banner, not the program's path: ConPTY puts that in the
	// window's title before the program writes anything.
	banner := []byte("✻ fakeclaude")
	testutil.Eventually(t, "the CLI's banner", 10*time.Second, func() bool { return bytes.Contains(agent.Scrollback(), banner) })
	mac, snapshot, err := agent.Subscribe(term.SubscribeOptions{ID: "mac", Cols: 132, Rows: 43})
	if err != nil {
		t.Fatal(err)
	}
	defer mac.Close()
	if !bytes.Contains(snapshot, banner) {
		t.Fatalf("scrollback without the banner: %q", snapshot)
	}
	phone, _, err := agent.Subscribe(term.SubscribeOptions{ID: "iphone", Cols: 60, Rows: 30})
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()

	// driverIs reads v's events until one says id drives at cols × rows;
	// the output read on the way is returned.
	driverIs := func(v *term.Viewer, id string, cols, rows uint16) []byte {
		t.Helper()
		var out []byte
		for {
			ev, err := v.Next(ctx)
			if err != nil {
				t.Fatalf("%s: waiting for driver %s %dx%d: %v", v.ID(), id, cols, rows, err)
			}
			switch ev.Kind {
			case term.EventOutput:
				out = append(out, ev.Data...)
			case term.EventDriver:
				if ev.DriverID == id && ev.Cols == cols && ev.Rows == rows {
					return out
				}
			}
		}
	}
	ptySize := func(cols, rows uint16) {
		t.Helper()
		c, r, err := agent.Process().Size()
		if err != nil || c != cols || r != rows {
			t.Fatalf("PTY is %dx%d (%v), want %dx%d", c, r, err, cols, rows)
		}
	}

	// The first viewer drives.
	driverIs(mac, "mac", 132, 43)
	driverIs(phone, "mac", 132, 43)
	ptySize(132, 43)

	// The phone takes over.
	if err := phone.Drive(60, 30); err != nil {
		t.Fatal(err)
	}
	driverIs(mac, "iphone", 60, 30)
	driverIs(phone, "iphone", 60, 30)
	ptySize(60, 30)
	if applied, err := mac.Resize(100, 50); err != nil || applied {
		t.Fatalf("a viewer that does not drive resized: %v %v", applied, err)
	}
	ptySize(60, 30)

	// Typing makes the Mac drive again, at its own size, and the prompt
	// typed in the terminal is a turn like any other.
	if err := mac.Input([]byte("desde el terminal\r")); err != nil {
		t.Fatal(err)
	}
	driverIs(phone, "mac", 100, 50)
	driverIs(mac, "mac", 100, 50)
	ptySize(100, 50)
	waitFor(t, c, reply("Received: desde el terminal"))

	// Both viewers saw the reply's output.
	for _, v := range []*term.Viewer{mac, phone} {
		var out []byte
		for !bytes.Contains(out, []byte("● ok")) {
			ev, err := v.Next(ctx)
			if err != nil {
				t.Fatalf("%s: no output: %v (%q)", v.ID(), err, out)
			}
			if ev.Kind == term.EventOutput {
				out = append(out, ev.Data...)
			}
		}
	}

	// When the driver leaves, nobody drives until another viewer asks.
	mac.Close()
	driverIs(phone, "", 100, 50)
	if _, err := phone.Resize(70, 20); err != nil {
		t.Fatal(err)
	}
	ptySize(100, 50)
	if err := phone.Drive(0, 0); err != nil {
		t.Fatal(err)
	}
	driverIs(phone, "iphone", 70, 20)
	ptySize(70, 20)
	if d, cols, rows := agent.Driver(); d != "iphone" || cols != 70 || rows != 20 {
		t.Fatalf("driver %q %dx%d", d, cols, rows)
	}
}

// TestLifecycleStopBeforeFinalMessage: the real CLI posts the Stop hook
// before the final message is in the transcript, but the hook carries it. The
// reply comes from Stop, before the end of the turn, and its later line is no
// second item: the chat and the agent's history name it once, with one id.
func TestLifecycleStopBeforeFinalMessage(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		script.Hook("Stop", "stop_hook_active", false, "last_assistant_message", "Final: {{prompt}}"),
		script.Sleep(200),
		script.Say("Final: {{prompt}}"),
	}}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "hola", "M1")
	seen := waitFor(t, c, finished)
	if !hasReply(seen, "Final: hola") {
		t.Fatalf("the turn ended before the final reply: %s", types(seen))
	}
	if n := count(seen, finished); n != 1 {
		t.Fatalf("the turn ended %d times in %s", n, types(seen))
	}
	idle(t, c)
	live := seen[indexOf(seen, reply("Final: hola"))].item().ID

	ctx := context.Background()
	var agent []koewire.ChatItem
	// The history reads the transcript itself, and the final line takes
	// the live reply's id once the session's watcher has read it too: wait
	// for that, not only for the line.
	testutil.Eventually(t, "the final message in the agent's history, with the live reply's id", 10*time.Second, func() bool {
		items, err := h.m.AgentHistory(ctx, id)
		if err != nil {
			return false
		}
		agent = items
		return len(items) > 0 && items[len(items)-1].ID == live
	})
	if n := replies(agent, "Final: hola"); n != 1 || agent[len(agent)-1].ID != live {
		t.Fatalf("the agent's history has %d final replies, last %+v; want one named %q", n, agent[len(agent)-1], live)
	}
	page, err := h.m.ChatHistory(ctx, id, "", "", 100)
	if err != nil {
		t.Fatal(err)
	}
	if n := replies(page.Items, "Final: hola"); n != 1 {
		t.Fatalf("the chat has the final reply %d times", n)
	}
}

// replies counts the assistant items of text in items.
func replies(items []koewire.ChatItem, text string) int {
	n := 0
	for _, it := range items {
		if it.Assistant != nil && it.Assistant.Text == text {
			n++
		}
	}
	return n
}

// A turn cancelled before any output: Claude Code
// drops it and puts its prompt back in the input box, where the user's next
// message would be glued to it. The engine empties the box after the Escape
// and marks the prompt discarded, with the turn's cancelled status; the next
// message reaches the agent alone.
func TestLifecycleCancelBeforeOutput(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{
		{{AwaitKey: true,
			Cases:   map[string][]script.Step{"\x1b": {{Restore: true}}},
			Default: []script.Step{script.Say("no cancelado"), script.Stop()}}},
		script.DefaultTurn(),
	}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	send(t, c, id, "Aviso de prueba", "C1")
	testutil.Eventually(t, "the turn runs", 10*time.Second, func() bool {
		st, _ := state(h.m, id)
		return busy(&st)
	})
	call(t, c, koewire.MethodSessionCancel, &koewire.SessionCancelParams{SessionID: id})
	idle(t, c)
	testutil.Eventually(t, "the prompt marked discarded", 10*time.Second, func() bool {
		p, err := h.m.ChatHistory(context.Background(), id, "", "", 0)
		if err != nil {
			return false
		}
		discarded, cancelled := false, false
		for _, it := range p.Items {
			discarded = discarded || (it.ID == "C1" && it.User != nil && it.User.Delivery == koewire.ChatUserDeliveryDiscarded)
			cancelled = cancelled || (it.Status != nil && it.Status.Code == koewire.ChatStatusCodeCancelled)
		}
		return discarded && cancelled
	})
	testutil.Eventually(t, "the input box emptied at the fake", 10*time.Second, func() bool {
		b, _ := os.ReadFile(h.log)
		return bytes.Contains(b, []byte("input cleared"))
	})

	send(t, c, id, "Sí", "C2")
	seen := waitFor(t, c, finished)
	if !hasReply(seen, "Received: Sí") {
		t.Fatalf("the next message did not reach the agent alone: %s", types(seen))
	}
	idle(t, c)
}

// A wake digest is one chat item, live and in the history: the peer item
// of its prompt hook, under the same id in both, and no user item.
func TestLifecycleDigestOneItem(t *testing.T) {
	h := newHarness(t, script.Script{})
	c := connect(t, h.m)
	id := open(t, h, c)
	digest := "[KoeCode] Changes since 00:28:\n- Android finished its turn"
	if err := h.m.SendPrompt(context.Background(), id, session.Prompt{Text: digest, Origin: provenance.Digest()}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, finished)
	idle(t, c)
	ids := func(items []koewire.ChatItem) (peers, users []string) {
		for _, it := range items {
			switch {
			case it.Peer != nil && strings.Contains(it.Peer.Text, "Android finished"):
				peers = append(peers, it.ID)
			case it.User != nil && strings.Contains(it.User.Text, "Android finished"):
				users = append(users, it.ID)
			}
		}
		return peers, users
	}
	livePeers, liveUsers := ids(h.m.RecentChat(id))
	if len(livePeers) != 1 || len(liveUsers) != 0 {
		t.Fatalf("live: peers %q, users %q", livePeers, liveUsers)
	}
	testutil.Eventually(t, "the history names it as the live chat", 10*time.Second, func() bool {
		p, err := h.m.ChatHistory(context.Background(), id, "", "", 0)
		if err != nil {
			return false
		}
		peers, users := ids(p.Items)
		return len(peers) == 1 && peers[0] == livePeers[0] && len(users) == 0
	})
}
