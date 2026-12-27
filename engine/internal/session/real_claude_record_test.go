// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"encoding/json"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
)

// recordCase is one cancel case recorded on the real CLI: the prompts typed
// before it, the prompt it interrupts, and the hook after which (and how
// long after) the Escape is typed.
type recordCase struct {
	name string
	// before are prompts that run to their Stop first.
	before []string
	prompt string
	// escapeOn is the hook that arms the Escape; agent, when set, requires
	// the hook to come from a subagent (agent_id). Empty escapeOn records a
	// turn with no Escape.
	escapeOn string
	tool     string
	agent    bool
	after    time.Duration
	// typeText, when set, is typed into the CLI's terminal (as the user
	// types it) where the Escape would go, with no Escape.
	typeText string
	// queue, when set, is a prompt the engine types (as SendPrompt does)
	// where the Escape would go, which the busy CLI queues; the Escape
	// follows once it is typed.
	queue string
	// deny: the engine refuses the request the CLI shows where the Escape
	// would go, with the keys of its answer (claudecode.PermissionKeys),
	// recorded as "(deny)".
	deny bool
	// settle is how long the recording goes on after the Escape (or, with
	// no Escape, after the Stop).
	settle time.Duration
	// endOn is the hook that ends a turn with no Escape: Stop when empty,
	// PostCompact for a /compact, which has no Stop.
	endOn string
	// mode is the session's permission mode, the default when empty.
	mode koewire.PermissionMode
}

var recordCases = []recordCase{
	// Escaped while the story streams, after a first text and a tool.
	{name: "reply", prompt: "First reply with the single sentence 'Starting.' Then run the Bash command `echo ready`. Then write a story of about 1500 words about a lighthouse keeper.",
		escapeOn: "PostToolUse", tool: "Bash", after: 3 * time.Second, settle: 8 * time.Second},
	{name: "tool", prompt: "Run exactly this Bash command in the foreground and nothing else: ping -c 30 127.0.0.1",
		escapeOn: "PreToolUse", tool: "Bash", after: 2 * time.Second, settle: 8 * time.Second},
	// The CLI runs every Agent call in the background: the main turn is
	// kept busy by a tool of its own while the subagent works.
	{name: "subagent", prompt: "Do two things. First use the Agent tool to launch one general-purpose subagent with this task: run the Bash command `ping -c 20 127.0.0.1` in the foreground, then reply done. Right after launching it, run the Bash command `ping -c 25 127.0.0.1` yourself in the foreground.",
		escapeOn: "PreToolUse", tool: "Bash", agent: true, after: 3 * time.Second, settle: 30 * time.Second},
	{name: "subagent-done", prompt: "Use the Agent tool to launch one general-purpose subagent whose task is to reply with the single word PONG without using any tool. Then tell me what it answered.",
		settle: 10 * time.Second},
	{name: "compact", before: []string{"Reply with the single word OK."}, prompt: "/compact",
		escapeOn: "PreCompact", after: 1500 * time.Millisecond, settle: 10 * time.Second},
	{name: "after-end", prompt: "Reply with the single word OK.",
		escapeOn: "Stop", after: 1 * time.Second, settle: 5 * time.Second},
	{name: "no-output", prompt: "Reply with the single word OK.",
		escapeOn: "UserPromptSubmit", settle: 8 * time.Second},
	// Escaped once the model has the prompt and before any output: the
	// CLI sends Interrupt and puts the prompt back in its box (it drops
	// the turn). The Escape of no-output, on the prompt's hook, comes
	// while the hooks still check the prompt: it never reaches the model.
	{name: "dropped", prompt: "Think carefully, then write a 300-word poem about the sea.",
		escapeOn: "UserPromptSubmit", after: 600 * time.Millisecond, settle: 8 * time.Second},
	// Escaped while the first text streams, before the CLI wrote any of it
	// to the transcript: it keeps the turn.
	{name: "streaming", prompt: "Write a story of about 1500 words about a lighthouse keeper. Do not use any tool.",
		escapeOn: "UserPromptSubmit", after: 4 * time.Second, settle: 6 * time.Second},
	// Escaped before any output, with a prompt the engine typed while the
	// turn ran queued behind it: which prompt the CLI puts back in its
	// box, and what it does with the queued one.
	{name: "queued", prompt: "Think carefully, then write a 300-word poem about the sea.",
		escapeOn: "UserPromptSubmit", after: 100 * time.Millisecond, queue: "Also reply with the single word EXTRA.", settle: 15 * time.Second},
	// A permission refused with Escape in the CLI's dialog.
	{name: "refused", prompt: "Run exactly this Bash command and nothing else: curl -s -m 1 http://127.0.0.1:9/",
		mode: koewire.PermissionModeAcceptEdits, escapeOn: "PermissionRequest", tool: "Bash", after: time.Second, settle: 6 * time.Second},
	// A permission refused as the engine refuses it from a client
	// (claudecode.PermissionKeys).
	{name: "refused-engine", prompt: "Run exactly this Bash command and nothing else: curl -s -m 1 http://127.0.0.1:9/",
		mode: koewire.PermissionModeAcceptEdits, escapeOn: "PermissionRequest", tool: "Bash", after: time.Second, deny: true, settle: 6 * time.Second},
	// An AskUserQuestion refused as the engine refuses it: Escape.
	{name: "question-refused", prompt: "Use the AskUserQuestion tool once to ask me which color I prefer, with the two options Red and Blue. Do nothing else before it.",
		escapeOn: "PermissionRequest", tool: provider.QuestionTool, after: time.Second, deny: true, settle: 6 * time.Second},
	// A prompt the user types in the terminal while the turn runs a tool.
	{name: "mid-turn", prompt: "Run exactly this Bash command in the foreground and nothing else: ping -c 12 127.0.0.1. Then reply with the single word DONE.",
		escapeOn: "PreToolUse", tool: "Bash", after: 2 * time.Second, typeText: "Also reply with the single word EXTRA.", settle: 40 * time.Second},
	// A prompt typed the moment the turn's Stop came, before the CLI is
	// idle: the closest the real CLI comes to a late UserPromptSubmit.
	{name: "after-stop", prompt: "Reply with the single word OK.",
		escapeOn: "Stop", typeText: "Reply with the single word AGAIN.", settle: 20 * time.Second},
	// A /compact that runs to its end: PreCompact and PostCompact (trigger
	// manual), no Stop.
	{name: "compact-done", before: []string{"Reply with the single word OK."}, prompt: "/compact",
		endOn: "PostCompact", settle: 5 * time.Second},
	// A turn that ends while a command it started runs in the background:
	// the CLI wakes the session itself when the command ends. The two
	// background cases live in the claudecode package's testdata/background
	// (as command and monitor), with the CLI they were recorded with.
	{name: "background-command", prompt: "Run exactly this Bash command with run_in_background set to true, and nothing else: ping -c 12 127.0.0.1. Do not wait for it: end your turn at once by replying with the single word WAITING. When you are notified that it finished, reply with the single word FINISHED.",
		settle: 30 * time.Second},
	// The same with a Monitor whose command ends by itself.
	{name: "background-monitor", prompt: "Use the Monitor tool once, with timeout_ms 60000, to watch exactly this command: ping -c 10 127.0.0.1. Do not wait for it: end your turn at once by replying with the single word WAITING. When the monitor ends, reply with the single word FINISHED.",
		settle: 30 * time.Second},
}

// TestRecordClaudeCancels records the Claude Code cancel cases on the real
// CLI into the directory KOECODE_RECORD_CLAUDE names, scrubbed of paths,
// names and e-mails: per case, hooks.jsonl (every hook in order, with the
// milliseconds since the session's start, the prompts the engine typed,
// the Escape's place and the input box after it), transcript.jsonl
// (and the subagents' transcripts) and screen.txt (the input box at the
// end). The claudecode package's fixture tests
// read them from testdata/interrupt. It makes a few small model requests
// (haiku); it runs only when asked.
func TestRecordClaudeCancels(t *testing.T) {
	realtests.Start(t)
	out := os.Getenv(testguard.EnvRecordClaude)
	for _, c := range recordCases {
		if only := os.Getenv("KOECODE_RECORD_ONLY"); only != "" && only != c.name {
			continue
		}
		t.Run(c.name, func(t *testing.T) { recordClaudeCase(t, c, filepath.Join(out, c.name)) })
	}
}

type recordedHook struct {
	At   int64           `json:"at_ms"`
	Hook string          `json:"hook"`
	Body json.RawMessage `json:"body,omitempty"`
}

func recordClaudeCase(t *testing.T, c recordCase, dir string) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home")
	}
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Bash ping and echo run without a permission request.
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".claude", "settings.local.json"),
		[]byte(`{"permissions":{"allow":["Bash(ping:*)","Bash(echo:*)","Monitor"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	folder := claudecode.ProjectFolder(home, project)
	t.Cleanup(func() {
		if strings.HasPrefix(folder, claudecode.ProjectsRoot(home)+string(filepath.Separator)) {
			_ = os.RemoveAll(folder)
		}
	})
	p := claudecode.New(claudecode.Options{Env: []string{"ANTHROPIC_MODEL=haiku", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}})

	var (
		mu      sync.Mutex
		start   time.Time
		hooks   []recordedHook
		hookSig = make(chan recordedHook, 256)
	)
	onHook := func(_, _, name string, raw json.RawMessage, _ time.Time) {
		mu.Lock()
		h := recordedHook{At: time.Since(start).Milliseconds(), Hook: name, Body: append(json.RawMessage(nil), raw...)}
		hooks = append(hooks, h)
		mu.Unlock()
		hookSig <- h
	}
	m, err := session.NewManager(session.Config{StateDir: t.TempDir(), Providers: []provider.Provider{p}, Grace: 3 * time.Second, OnHook: onHook})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	sub := m.Subscribe(session.SubscribeOptions{})
	defer sub.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	mu.Lock()
	start = time.Now()
	mu.Unlock()
	rec, err := m.Create(ctx, session.CreateRequest{Cwd: project, PermissionMode: c.mode})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := m.Terminal(rec.ID(), term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	// The CLI's probe and its reports of its state (OSC 7501), which the
	// engine's terminal answers and reads, among the hooks.
	recordStatus(ctx, t, agent, func(h recordedHook) {
		mu.Lock()
		h.At = time.Since(start).Milliseconds()
		hooks = append(hooks, h)
		mu.Unlock()
	})
	for {
		ev, err := sub.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for session_started: %v", err)
		}
		if c, ok := ev.Frame.(*koewire.ChatUpsert); ok && c.Item.Status != nil && c.Item.Status.Code == koewire.ChatStatusCodeSessionStarted {
			break
		}
	}
	// The box shows once the CLI is ready; a folder it has not seen asks
	// first whether to trust it.
	waitScreen := func(what string, ok func([]string) bool) {
		t.Helper()
		deadline := time.Now().Add(30 * time.Second)
		for !ok(agent.ScreenText()) {
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %s; screen:\n%s", what, strings.Join(agent.ScreenText(), "\n"))
			}
			if strings.Contains(strings.ToLower(strings.Join(agent.ScreenText(), "\n")), "trust") {
				acceptTrust(agent)
				time.Sleep(time.Second)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	boxShown := func(rows []string) bool { _, found := claudecode.InputBoxText(rows); return found }
	waitScreen("the input box", boxShown)
	// The box shows a moment before the CLI reads keys.
	time.Sleep(2 * time.Second)

	waitHook := func(name, tool string, agentOnly bool, limit time.Duration) recordedHook {
		t.Helper()
		timer := time.NewTimer(limit)
		defer timer.Stop()
		for {
			select {
			case h := <-hookSig:
				if h.Hook != name {
					continue
				}
				var b struct {
					ToolName string `json:"tool_name"`
					AgentID  string `json:"agent_id"`
				}
				_ = json.Unmarshal(h.Body, &b)
				if (tool == "" || b.ToolName == tool) && (!agentOnly || b.AgentID != "") && (agentOnly || name != "Stop" || b.AgentID == "") {
					return h
				}
			case <-timer.C:
				t.Fatalf("no %s %s hook in %v; screen:\n%s", name, tool, limit, strings.Join(agent.ScreenText(), "\n"))
			}
		}
	}
	budget := realtests.Start(t)
	send := func(text string, id string) {
		t.Helper()
		budget.Prompt(t)
		// The prompt the engine types: a slash command has no hook.
		body, _ := json.Marshal(map[string]string{"prompt": text})
		mu.Lock()
		hooks = append(hooks, recordedHook{At: time.Since(start).Milliseconds(), Hook: "(typed)", Body: body})
		mu.Unlock()
		if err := m.SendPrompt(ctx, rec.ID(), session.Prompt{Text: text, Origin: provenance.Device("test", "test"), MessageID: id}); err != nil {
			t.Fatal(err)
		}
	}
	for i, b := range c.before {
		send(b, "B"+string(rune('1'+i)))
		waitHook("Stop", "", false, 90*time.Second)
		waitScreen("the input box", boxShown)
	}
	send(c.prompt, "M1")

	var boxes []recordedHook
	if c.escapeOn == "" {
		end := c.endOn
		if end == "" {
			end = "Stop"
		}
		waitHook(end, "", false, 180*time.Second)
	} else {
		waitHook(c.escapeOn, c.tool, c.agent, 120*time.Second)
		time.Sleep(c.after)
		if c.typeText != "" {
			body, _ := json.Marshal(map[string]string{"prompt": c.typeText})
			mu.Lock()
			hooks = append(hooks, recordedHook{At: time.Since(start).Milliseconds(), Hook: "(terminal)", Body: body})
			mu.Unlock()
			budget.Prompt(t)
			if err := agent.Write([]byte(c.typeText)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(300 * time.Millisecond)
			if err := agent.Write([]byte("\r")); err != nil {
				t.Fatal(err)
			}
		} else if c.deny {
			keys, _, err := claudecode.PermissionKeys(provider.PermissionAnswer{}, c.tool == provider.QuestionTool, false)
			if err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			hooks = append(hooks, recordedHook{At: time.Since(start).Milliseconds(), Hook: "(deny)"})
			mu.Unlock()
			if err := agent.Write([]byte(keys)); err != nil {
				t.Fatal(err)
			}
		} else {
			if c.queue != "" {
				send(c.queue, "M2")
			}
			mu.Lock()
			hooks = append(hooks, recordedHook{At: time.Since(start).Milliseconds(), Hook: "(escape)"})
			mu.Unlock()
			// The engine's interrupt: Escape as a CSI u sequence.
			if err := agent.Write([]byte("\x1b[27u")); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The input box while the recording goes on, each time it changed.
	last := "\x00"
	until := time.Now().Add(c.settle)
	for time.Now().Before(until) {
		text, found := claudecode.InputBoxText(agent.ScreenText())
		if !found {
			text = "(no box)"
		}
		if text != last {
			last = text
			body, _ := json.Marshal(map[string]string{"box": text})
			mu.Lock()
			boxes = append(boxes, recordedHook{At: time.Since(start).Milliseconds(), Hook: "(box)", Body: body})
			mu.Unlock()
		}
		time.Sleep(50 * time.Millisecond)
	}

	scrub := newScrubber(home, project, folder)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	all := append(append([]recordedHook(nil), hooks...), boxes...)
	mu.Unlock()
	sortHooks(all)
	var lines []string
	for _, h := range all {
		b, _ := json.Marshal(h)
		lines = append(lines, string(b))
	}
	writeScrubbed(t, filepath.Join(dir, "hooks.jsonl"), strings.Join(lines, "\n")+"\n", scrub)
	// The input box and the mode line under it: the banner above names the
	// project's folder, and the rows below the mode line the account's use.
	rows := agent.ScreenText()
	for i := len(rows) - 1; i > 0; i-- {
		if strings.HasPrefix(rows[i], "❯") && strings.HasPrefix(rows[i-1], "────") {
			rows = rows[i-1:]
			for j := 2; j < len(rows); j++ {
				if strings.HasPrefix(rows[j], "────") {
					rows = rows[:min(j+2, len(rows))]
					break
				}
			}
			break
		}
	}
	writeScrubbed(t, filepath.Join(dir, "screen.txt"), strings.TrimRight(strings.Join(rows, "\n"), "\n ")+"\n", scrub)

	rec, _ = m.Store().Session(rec.ID())
	session := strings.ToLower(rec.AgentSessionID)
	// A turn dropped before any output may leave no transcript at all.
	data, err := os.ReadFile(filepath.Join(folder, session+".jsonl"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("transcript: %v", err)
	}
	writeScrubbed(t, filepath.Join(dir, "transcript.jsonl"), conversationLines(data), scrub)
	subs, _ := filepath.Glob(filepath.Join(folder, session, "subagents", "*.jsonl"))
	for _, s := range subs {
		data, err := os.ReadFile(s)
		if err != nil {
			t.Fatal(err)
		}
		writeScrubbed(t, filepath.Join(dir, "subagents", filepath.Base(s)), conversationLines(data), scrub)
	}
	t.Logf("%s: %d hooks, %d box changes, %d subagent transcripts, written to %s", c.name, len(hooks), len(boxes), len(subs), dir)
}

// acceptTrust accepts the folder-trust dialog: since 2.1.332 the CLI
// selects «No, exit» first, before «Yes, I trust this folder».
func acceptTrust(agent *term.Terminal) {
	for _, row := range agent.ScreenText() {
		if strings.Contains(row, "❯") && strings.Contains(row, "No, exit") {
			_ = agent.Write([]byte("\x1b[B"))
			time.Sleep(300 * time.Millisecond)
			break
		}
	}
	_ = agent.Write([]byte("\r"))
}

// statusSeq is an OSC 7501 sequence: the probe, or a report.
var statusSeq = regexp.MustCompile("\x1b\\]7501;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

// recordStatus records, as add gets them, the CLI's probe ((probe)) and
// its reports ((status), decoded as the engine decodes them) from the
// output of its terminal.
func recordStatus(ctx context.Context, t *testing.T, agent *term.Terminal, add func(recordedHook)) {
	t.Helper()
	v, _, err := agent.Subscribe(term.SubscribeOptions{ID: "recorder"})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer v.Close()
		var pending []byte
		for {
			ev, err := v.Next(ctx)
			if err != nil || ev.Kind == term.EventExit {
				return
			}
			pending = append(pending, ev.Data...)
			end := 0
			for _, m := range statusSeq.FindAllSubmatchIndex(pending, -1) {
				end = m[1]
				body := string(pending[m[2]:m[3]])
				if body == "?" {
					add(recordedHook{Hook: "(probe)"})
					continue
				}
				r, ok := term.ParseProgramStatus(body)
				if !ok {
					continue
				}
				b, _ := json.Marshal(r)
				add(recordedHook{Hook: "(status)", Body: b})
			}
			pending = pending[end:]
			if i := strings.LastIndex(string(pending), "\x1b]"); i >= 0 {
				pending = pending[i:]
			} else {
				pending = nil
			}
		}
	}()
}

// conversationLines keeps the transcript's user, assistant and system
// lines: the others (attachments, API request blobs) carry the machine's
// own instructions and settings.
func conversationLines(data []byte) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(string(data), "\n") {
		var l struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(line), &l) != nil {
			continue
		}
		switch l.Type {
		case "user", "assistant", "system":
			b.WriteString(line)
		}
	}
	return b.String()
}

func sortHooks(h []recordedHook) {
	for i := 1; i < len(h); i++ {
		for j := i; j > 0 && h[j].At < h[j-1].At; j-- {
			h[j], h[j-1] = h[j-1], h[j]
		}
	}
}

// newScrubber replaces what names this machine or its user: the project's
// path, the CLI's folder for it, the home folder, the user's name and any
// e-mail address.
func newScrubber(home, project, folder string) func(string) string {
	pairs := []string{
		project, "/work/project",
		filepath.Base(folder), claudecode.EncodedName("/work/project"),
		home, "/home/user",
	}
	if u, err := user.Current(); err == nil && len(u.Username) > 2 {
		pairs = append(pairs, u.Username, "user")
		if u.Name != "" {
			pairs = append(pairs, u.Name, "User")
		}
	}
	r := strings.NewReplacer(pairs...)
	email := regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	temp := regexp.MustCompile(`/(private/)?var/folders/[^"\s\\]*|/private/tmp/claude-[0-9]+`)
	return func(s string) string {
		s = r.Replace(s)
		s = temp.ReplaceAllString(s, "/tmp/scratch")
		return email.ReplaceAllString(s, "someone@example.com")
	}
}

func writeScrubbed(t *testing.T, path, data string, scrub func(string) string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(scrub(data)), 0o644); err != nil {
		t.Fatal(err)
	}
}
