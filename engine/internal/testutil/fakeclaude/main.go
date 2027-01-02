// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command fakeclaude is the test double of the Claude Code CLI. It takes the
// CLI's flags, reads the hooks from --settings, and plays a script (package
// script, path in $FAKECLAUDE_SCRIPT): hooks POSTed (or command hooks run)
// like the CLI's, transcript lines written under $HOME/.claude/projects, text
// printed to the PTY, prompts read as typed and permission prompts that wait
// for a key. With $FAKECLAUDE_RECORDING it replays a recording of the real
// CLI instead (replay.go). `claude mcp add-json` and `claude mcp remove` edit
// the MCP configuration as the CLI does (mcp.go).
package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakeclaude/recordings"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// errAbort ends the current turn (a refusal or an interruption): the CLI
// fires no Stop then.
var errAbort = errors.New("turn aborted")

type hookDef struct {
	Type    string `json:"type"`
	URL     string `json:"url"`
	Command string `json:"command"`
}

type fake struct {
	sessionID  string
	resumed    bool
	initial    string
	cwd        string
	transcript string
	hooks      map[string][]hookDef
	statusLine string
	script     script.Script
	// pluginDirs are the --plugin-dir folders, logged at the start.
	pluginDirs []string
	// mcpConfig is the inline --mcp-config, logged at the start.
	mcpConfig string
	// mode and model are --permission-mode and --model, logged at the
	// start.
	mode, model string
	// systemPrompt is --append-system-prompt, logged at the start in
	// base64.
	systemPrompt string
	// name is --name, logged at the start.
	name string

	keys chan byte
	// escapes is signalled on each Escape key, which also goes to keys: a
	// step that waits (Sleep) is interrupted by it.
	escapes chan struct{}
	// running: a turn runs that no Escape interrupted yet; asking: it
	// shows a permission or a question (readKeys' Interrupt hook).
	running, asking atomic.Bool
	// input is what the input box holds before the next key: a prompt
	// put back by Restore.
	input string
	stash string
	// held is a prompt typed and held by an AwaitPrompt step (holding),
	// submitted as the next one.
	held    string
	holding bool
	vars    map[string]string
	turn    int
	logMu   sync.Mutex
	logF    *os.File
	fileMu  sync.Mutex
	// output (under fileMu): the turn wrote an assistant line.
	output bool
	hookMu sync.Mutex
}

func main() {
	testguard.Fake()
	// `claude --version`, which the provider runs once per install: the
	// fake is a CLI the provider runs (claudecode.MinVersion or later),
	// and the probe is no session start in its log.
	rec, err := fakekit.FromEnv(script.EnvRecording, recordings.Load)
	if err != nil {
		fakekit.Exit(2, "fakeclaude:", err)
	}
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		version := "2.1.337"
		if rec != nil {
			version = rec.Meta.Version
		}
		fmt.Println(version + " (Claude Code)")
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		os.Exit(runMCP(os.Args[2:]))
	}
	if isPrint(os.Args[1:]) && hasStreamInput(os.Args[1:]) && !slices.Contains(os.Args, "--append-system-prompt") {
		os.Exit(runControl(os.Args[1:]))
	}
	if isPrint(os.Args[1:]) && rec != nil {
		os.Exit(replayPrint(rec))
	}
	if isPrint(os.Args[1:]) {
		os.Exit(runPrint(os.Args[1:]))
	}
	f, err := setup(os.Args[1:])
	if err != nil {
		fakekit.Exit(2, "fakeclaude:", err)
	}
	if rec != nil {
		os.Exit(f.replay(rec))
	}
	os.Exit(f.run())
}

// headless is how a headless run (print or control) starts: it records its
// command line to $FAKECLAUDE_ARGS and loads the script, the zero Script
// without one. When the script cannot be read it exits 2.
func headless(args []string) script.Script {
	fakekit.RecordArgs(script.EnvArgs, args)
	s, err := fakekit.FromEnv(script.EnvScript, script.Load)
	if err != nil {
		fakekit.Exit(2, "fakeclaude:", err)
	}
	return s
}

func setup(args []string) (*fake, error) {
	f := &fake{keys: make(chan byte, 1<<16), escapes: make(chan struct{}, 1), vars: map[string]string{}, hooks: map[string][]hookDef{}}
	var settings string
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() string {
			if i+1 < len(args) {
				i++
				return args[i]
			}
			return ""
		}
		switch a {
		case "--session-id":
			f.sessionID = next()
		case "--resume":
			f.sessionID, f.resumed = next(), true
		case "--settings":
			settings = next()
		case "--plugin-dir":
			f.pluginDirs = append(f.pluginDirs, next())
		case "--mcp-config":
			f.mcpConfig = next()
		case "--append-system-prompt":
			f.systemPrompt = next()
		case "--permission-mode":
			f.mode = next()
		case "--model":
			f.model = next()
		case "--name":
			f.name = next()
		case "--":
			f.initial = strings.Join(args[i+1:], " ")
			i = len(args)
		default:
			if !strings.HasPrefix(a, "-") {
				f.initial = a
			}
		}
	}
	if f.sessionID == "" {
		f.sessionID = ids.UUID()
	}
	var err error
	if f.cwd, err = os.Getwd(); err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	f.transcript = claudecode.TranscriptPath(home, f.cwd, f.sessionID)
	if f.script, err = fakekit.FromEnv(script.EnvScript, script.Load); err != nil {
		return nil, err
	}
	if p := os.Getenv(script.EnvLog); p != "" {
		f.logF, _ = os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	}
	if settings != "" {
		var s struct {
			Hooks map[string][]struct {
				Hooks []hookDef `json:"hooks"`
			} `json:"hooks"`
			StatusLine struct {
				Command string `json:"command"`
			} `json:"statusLine"`
		}
		b, err := os.ReadFile(settings)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, err
		}
		f.statusLine = s.StatusLine.Command
		for name, ms := range s.Hooks {
			for _, m := range ms {
				f.hooks[name] = append(f.hooks[name], m.Hooks...)
			}
		}
	}
	f.vars["session_id"] = f.sessionID
	f.vars["cwd"] = f.cwd
	f.vars["transcript_path"] = f.transcript
	return f, nil
}

func (f *fake) logf(format string, args ...any) {
	if f.logF == nil {
		return
	}
	f.logMu.Lock()
	defer f.logMu.Unlock()
	fmt.Fprintf(f.logF, "%s "+format+"\n", append([]any{time.Now().Format("15:04:05.000")}, args...)...)
}

func (f *fake) run() int {
	if f.resumed {
		f.logf("start --resume %s pid %d", f.sessionID, os.Getpid())
	} else {
		f.logf("start --session-id %s pid %d", f.sessionID, os.Getpid())
	}
	if f.name != "" {
		f.logf("name %s", f.name)
	}
	for _, d := range f.pluginDirs {
		f.logf("plugin-dir %s", d)
	}
	if f.mcpConfig != "" {
		f.logf("mcp-config %s", f.mcpConfig)
	}
	if f.mode != "" {
		f.logf("permission-mode %s", f.mode)
	}
	if f.model != "" {
		f.logf("model %s", f.model)
	}
	if f.systemPrompt != "" {
		// Base64: tests look for words in the log ("prompt ", "key "), and
		// the prompt has any.
		f.logf("system-prompt-b64 %s", base64.StdEncoding.EncodeToString([]byte(f.systemPrompt)))
	}
	defer f.start()()
	testguard.Write(f.transcript)
	if err := os.MkdirAll(dirOf(f.transcript), 0o700); err != nil {
		f.logf("transcript dir: %v", err)
	}
	start := f.script.Start
	if len(start) == 0 {
		source := "startup"
		if f.resumed {
			source = "resume"
		}
		start = []script.Step{
			script.Hook("SessionStart", "source", source, "model", "fake-model"),
			// The REPL with its input box, as the CLI draws it once it
			// takes input (the engine waits for the box).
			script.Print("✻ fakeclaude {{session_id}}\r\n" + boxText("")),
		}
	}
	if code, done := f.steps(start); done {
		return code
	}
	if f.initial != "" {
		if code, done := f.submit(f.initial); done {
			return code
		}
	}
	if code, done := f.steps(f.script.Steps); done {
		return code
	}
	if len(f.script.Steps) > 0 && len(f.script.Turns) == 0 {
		select {} // idle until signalled
	}
	for {
		prompt, ok := f.nextPrompt()
		if !ok {
			f.logf("stdin closed")
			return 0
		}
		switch strings.TrimSpace(prompt) {
		case reloadSkills:
			// A local command of the CLI: no hook, no turn.
			f.logf("reload-skills")
			continue
		case clearCommand:
			f.clear()
			continue
		case usageCommand:
			f.usagePanel()
			continue
		case contextCommand:
			f.localCommand(contextCommand, "Context usage")
			continue
		}
		if code, done := f.submit(prompt); done {
			return code
		}
	}
}

// start puts the terminal in raw mode, reads the keys and ends the fake
// on a signal, after its SessionEnd hook, as the CLI does. It returns the
// terminal's restore function.
func (f *fake) start() (restore func()) {
	restore = fakekit.MakeRaw(int(os.Stdin.Fd()))
	go f.readKeys()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	go func() {
		s := <-sig
		f.logf("signal %v", s)
		f.hook("SessionEnd", map[string]any{"reason": "other"})
		restore()
		os.Exit(0)
	}()
	return restore
}

// reloadSkills is the CLI's local command that loads the skills of the
// --plugin-dir folders again.
const reloadSkills = "/reload-skills"

// clearCommand is the CLI's /clear.
const clearCommand = "/clear"

// usageCommand and contextCommand are two of the CLI's local commands,
// which run without a turn and fire no hook (Claude Code 2.1.331): /usage
// opens a panel in the terminal until Escape, /context prints at once.
const (
	usageCommand   = "/usage"
	contextCommand = "/context"
)

// usagePanel is /usage: the CLI's settings panel, open until an Escape.
// The keys typed meanwhile go to the panel, never to a prompt. Once it
// closes, the CLI records the command in the transcript.
func (f *fake) usagePanel() {
	f.logf("panel %s open", usageCommand)
	os.Stdout.WriteString("\r\n Settings  Status  Config  Usage  Stats\r\n Current week (all models) 36% used\r\n ←/→ to switch · Esc to close\r\n")
	for b := range f.keys {
		if b == 0x1b {
			f.drainEscape()
			f.logf("panel %s closed", usageCommand)
			f.localCommand(usageCommand, "Settings dialog dismissed")
			os.Stdout.WriteString("\r\n> ")
			return
		}
		f.logf("panel key %q", string([]byte{b}))
	}
}

// localCommand writes the CLI's record of a local command that ran, as
// Claude Code 2.1.331 does (testdata/localcommand in the provider): its
// name, then its output. No hook reports it.
func (f *fake) localCommand(name, stdout string) {
	f.logf("local command %s", name)
	f.appendLine(map[string]any{"type": "system", "subtype": "local_command", "level": "info",
		"content": "<command-name>" + name + "</command-name>\n            <command-message>" + strings.TrimPrefix(name, "/") +
			"</command-message>\n            <command-args></command-args>"})
	f.appendLine(map[string]any{"type": "system", "subtype": "local_command", "level": "info",
		"content":    "<local-command-stdout>" + stdout + "</local-command-stdout>",
		"commandRun": map[string]any{"command": strings.TrimPrefix(name, "/"), "args": ""}})
}

// clear is /clear: the conversation ends (SessionEnd, reason clear) and a
// new one starts in the same process, with a new id and transcript
// (SessionStart, source clear). No UserPromptSubmit and no turn.
func (f *fake) clear() {
	f.logf("clear %s pid %d", f.sessionID, os.Getpid())
	f.hook("SessionEnd", map[string]any{"reason": "clear"})
	f.steps(f.script.Clear)
	home, _ := os.UserHomeDir()
	id := ids.UUID()
	// The signal handler's hook reads them meanwhile.
	f.hookMu.Lock()
	f.fileMu.Lock()
	f.sessionID, f.transcript = id, claudecode.TranscriptPath(home, f.cwd, id)
	f.fileMu.Unlock()
	f.hookMu.Unlock()
	f.vars["session_id"] = id
	f.vars["transcript_path"] = f.transcript
	f.logf("cleared %s", id)
	f.hook("SessionStart", map[string]any{"source": "clear", "model": "fake-model"})
	os.Stdout.WriteString("✻ fakeclaude " + id + "\r\n" + boxText(""))
}

// readKeys feeds the bytes typed into the PTY to f.keys; Escape as a
// CSI u sequence (ESC [ 2 7 u) is the Escape key, as for Claude Code.
func (f *fake) readKeys() {
	r := bufio.NewReader(os.Stdin)
	for {
		b, err := r.ReadByte()
		if err != nil {
			close(f.keys)
			return
		}
		// The terminal's answer to the OSC 7501 probe (a replay sends the
		// probe) is no key: up to its ST (ESC \) or BEL.
		if fakekit.IsOSC(b, r) {
			fakekit.SkipOSC(r)
			continue
		}
		// The sequence comes in one write; a lone ESC must not wait for
		// more keys.
		if b == 0x1b && r.Buffered() >= 4 {
			if next, err := r.Peek(4); err == nil && string(next) == "[27u" {
				_, _ = r.Discard(4)
			}
		}
		if b == 0x1b && f.running.CompareAndSwap(true, false) {
			f.interrupt()
		}
		f.keys <- b
		if b == 0x1b {
			select {
			case f.escapes <- struct{}{}:
			default:
			}
		}
	}
}

// interrupt sends the Interrupt hook of the running turn, as Claude Code
// does (2.1.335 on) as soon as an Escape stops it, before the turn's
// records: reason permission_denied for a permission or question
// refused, stop otherwise. A turn gets it once; an Escape with no turn
// running gets none.
func (f *fake) interrupt() {
	reason := "stop"
	if f.asking.Load() {
		reason = "permission_denied"
	}
	f.hook("Interrupt", map[string]any{"source": "user", "reason": reason, "via": "terminal"})
}

// readPrompt reads a prompt up to Enter: Ctrl+J is a line break, DEL
// deletes. Empty submissions are skipped.
func (f *fake) readPrompt() (string, bool) {
	buf := []byte(f.input)
	f.input = ""
	var last byte
	for b := range f.keys {
		prev := last
		last = b
		switch b {
		case '\r':
			if f.script.EntersPasted > 0 {
				f.script.EntersPasted--
				buf = append(buf, '\n')
				drawBox(string(buf))
				f.logf("enter taken as pasted")
				continue
			}
			if strings.TrimSpace(string(buf)) == "" {
				buf = buf[:0]
				continue
			}
			if f.script.EchoInput {
				f.input, f.stash = f.stash, ""
				drawBox(f.input)
			}
			return string(buf), true
		case 0x05: // Ctrl+E: the cursor is already at the end.
		case 0x13:
			buf, f.stash = []byte(f.stash), string(buf)
		case '\n':
			buf = append(buf, '\n')
		case 0x7f:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
			}
		case 0x1b:
			// One Escape at the prompt does nothing; two in a row empty
			// the input box.
			if prev == 0x1b && len(buf) > 0 {
				f.logf("input cleared")
				buf = buf[:0]
				last = 0
				drawBox("")
			}
		default:
			buf = append(buf, b)
		}
		if f.script.EchoInput {
			drawBox(string(buf))
		}
	}
	return "", false
}

// nextPrompt is the prompt an AwaitPrompt step held, else the next one
// typed (readPrompt).
func (f *fake) nextPrompt() (string, bool) {
	if f.holding {
		f.holding = false
		return f.held, true
	}
	return f.readPrompt()
}

// drawBox draws the CLI's input box holding text, as Claude Code 2.1.325
// does (a rule, «❯ » and the text, continuation rows indented, a rule).
// The fake draws it only when what the box holds changes by itself (a
// prompt put back, the box emptied), not as keys are typed.
func drawBox(text string) { os.Stdout.WriteString(boxText(text)) }

// boxText is the CLI's input box holding text (drawBox).
func boxText(text string) string {
	const rule = "────────────────────────────────────────"
	return "\r\n" + rule + "\r\n❯ " + strings.ReplaceAll(text, "\n", "\r\n  ") + "\r\n" + rule + "\r\n"
}

// submit is a typed prompt: UserPromptSubmit, the user line, the turn.
func (f *fake) submit(prompt string) (int, bool) {
	f.turn++
	f.vars["prompt"] = prompt
	f.vars["turn"] = strconv.Itoa(f.turn)
	f.logf("prompt %d (%d bytes)", f.turn, len(prompt))
	f.newTurn()
	f.running.Store(true)
	defer f.running.Store(false)
	f.hook("UserPromptSubmit", map[string]any{"prompt": prompt})
	f.appendLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": prompt}})
	turn := script.DefaultTurn()
	if n := len(f.script.Turns); n > 0 {
		i := f.turn - 1
		if i >= n {
			i = n - 1
		}
		turn = f.script.Turns[i]
	}
	return f.steps(turn)
}

// steps runs steps; done is true when one exited (code).
func (f *fake) steps(steps []script.Step) (code int, done bool) {
	for _, s := range steps {
		code, done, err := f.step(s)
		if done {
			return code, true
		}
		if errors.Is(err, errAbort) {
			return 0, false
		}
	}
	return 0, false
}

func (f *fake) step(s script.Step) (int, bool, error) {
	switch {
	case s.Hook != "":
		f.hook(s.Hook, f.expandMap(s.Fields))
	case s.StatusLine != nil:
		f.runStatusLine(f.expandMap(s.StatusLine))
	case s.Transcript != nil:
		f.appendLine(f.expandMap(s.Transcript))
	case s.Say != "":
		f.appendLine(map[string]any{"type": "assistant", "message": map[string]any{
			"role": "assistant", "model": "fake-model",
			"content": []any{map[string]any{"type": "text", "text": f.expand(s.Say)}},
		}})
	case s.Print != "":
		os.Stdout.WriteString(f.expand(s.Print))
	case s.Tool != nil:
		return f.tool(*s.Tool)
	case s.PromptCases != nil || s.PromptContains != nil:
		next, best := s.Default, -1
		for prefix, steps := range s.PromptCases {
			if strings.HasPrefix(f.vars["prompt"], prefix) && len(prefix) > best {
				next, best = steps, len(prefix)
			}
		}
		for _, c := range s.PromptContains {
			if containsAll(f.vars["prompt"], c.When) {
				next = c.Steps
				break
			}
		}
		for _, n := range next {
			if code, done, err := f.step(n); done || err != nil {
				return code, done, err
			}
		}
	case s.AwaitKey:
		b, ok := <-f.keys
		if !ok {
			return 0, true, nil
		}
		key := string([]byte{b})
		if b == 0x1b {
			f.drainEscape()
		}
		f.vars["key"] = key
		f.logf("key %q", key)
		next, found := s.Cases[key]
		if !found {
			next = s.Default
		}
		for _, n := range next {
			if code, done, err := f.step(n); done || err != nil {
				return code, done, err
			}
		}
	case s.Restore:
		f.input = f.vars["prompt"]
		f.logf("turn dropped, prompt back in the input box")
		drawBox(f.input)
		return 0, false, errAbort
	case s.AwaitPrompt:
		p, ok := f.readPrompt()
		if !ok {
			return 0, true, nil
		}
		f.held, f.holding = p, true
		f.logf("input held (%d bytes)", len(p))
	case s.SleepMS > 0:
		return f.sleep(time.Duration(s.SleepMS) * time.Millisecond)
	case s.AwaitPipe != "":
		f.logf("await pipe")
		if _, err := os.ReadFile(f.expand(s.AwaitPipe)); err != nil {
			f.logf("await pipe: %v", err)
		}
		f.logf("pipe closed")
	case len(s.Spawn) > 0:
		args := make([]string, len(s.Spawn))
		for i, a := range s.Spawn {
			args[i] = f.expand(a)
		}
		cmd := exec.Command(args[0], args[1:]...)
		if err := cmd.Start(); err != nil {
			f.logf("spawn: %v", err)
			break
		}
		pid := strconv.Itoa(cmd.Process.Pid)
		f.vars["child_pid"] = pid
		f.logf("spawned %s", pid)
		if s.PIDFile != "" {
			_ = os.WriteFile(f.expand(s.PIDFile), []byte(pid), 0o600)
		}
	case s.MCP != nil:
		f.mcpSession(*s.MCP)
	case s.Exit != nil:
		f.logf("exit %d", *s.Exit)
		return *s.Exit, true, nil
	}
	return 0, false, nil
}

// newTurn starts a turn with no output and no Escape pending.
func (f *fake) newTurn() {
	f.fileMu.Lock()
	f.output = false
	f.fileMu.Unlock()
	f.drainEscape()
}

// drainEscape forgets an Escape already acted on.
func (f *fake) drainEscape() {
	select {
	case <-f.escapes:
	default:
	}
}

// sleep waits d, or until an Escape interrupts the turn as the real CLI
// does (the Claude Code provider's testdata/interrupt): a turn that wrote
// output gets the interruption record and no Stop; one with none is
// dropped, its prompt back in the input box. The Escape stays in keys,
// where the next prompt's reading skips it.
func (f *fake) sleep(d time.Duration) (int, bool, error) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return 0, false, nil
	case <-f.escapes:
	}
	f.fileMu.Lock()
	output := f.output
	f.fileMu.Unlock()
	if !output {
		return f.step(script.Step{Restore: true})
	}
	f.logf("turn interrupted")
	f.appendLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "[Request interrupted by user]"},
	}}})
	return 0, false, errAbort
}

// tool plays a tool call, with its permission prompt if any.
func (f *fake) tool(t script.ToolCall) (int, bool, error) {
	id := t.ID
	if id == "" {
		id = "toolu_" + strings.ReplaceAll(ids.UUID(), "-", "")[:20]
	}
	input := f.expandMap(t.Input)
	if input == nil {
		input = map[string]any{}
	}
	// The CLI writes the call to the transcript before it runs it, and its
	// result once it ran.
	f.appendLine(map[string]any{"type": "assistant", "message": map[string]any{
		"role": "assistant", "model": "fake-model",
		"content": []any{map[string]any{"type": "tool_use", "id": id, "name": t.Name, "input": input}},
	}})
	base := map[string]any{"tool_name": t.Name, "tool_input": input, "tool_use_id": id}
	// As the CLI, a PreToolUse denial stops the call: the agent gets the
	// reason as the tool's error.
	if reason, denied := hookDenial(f.hook("PreToolUse", base)); denied {
		f.logf("denied %s: %s", t.Name, reason)
		f.appendLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true, "content": reason},
		}}})
		return 0, false, nil
	}
	if t.Permission || t.Question {
		req := map[string]any{"tool_name": t.Name, "tool_input": input}
		if len(t.PermissionSuggestions) > 0 {
			req["permission_suggestions"] = t.PermissionSuggestions
		}
		f.hook("PermissionRequest", req)
		if t.Question {
			os.Stdout.WriteString("\r\n? " + t.Name + "\r\n❯ 1.\r\n  2.\r\n")
		} else {
			os.Stdout.WriteString("\r\nDo you want to proceed?\r\n❯ 1. Yes\r\n  2. Yes, and don't ask again\r\n  3. No\r\n")
		}
		f.asking.Store(true)
		allowed, answer := f.permissionKey(t, questionCount(input))
		// «No» ends the turn as an Escape does (readKeys).
		if !allowed && f.running.CompareAndSwap(true, false) {
			f.interrupt()
		}
		f.asking.Store(false)
		if !allowed {
			f.logf("refused %s", t.Name)
			f.appendLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": id, "is_error": true,
					"content": "The user doesn't want to proceed with this tool use. The tool use was rejected."},
			}}})
			return 0, false, errAbort
		}
		if answer != "" {
			f.vars["answer"] = answer
		}
	}
	resp := f.expandMap(t.Response)
	if resp == nil {
		resp = map[string]any{"ok": true}
	}
	post := map[string]any{"tool_name": t.Name, "tool_input": input, "tool_use_id": id, "tool_response": resp}
	f.hook("PostToolUse", post)
	if b, err := json.Marshal(resp); err == nil {
		f.appendLine(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "content": string(b)},
		}}})
	}
	for _, s := range t.After {
		if code, done, err := f.step(s); done || err != nil {
			return code, done, err
		}
	}
	return 0, false, nil
}

// permissionKey waits for the answer to a permission prompt or a
// question: allowed, and for a question the option numbers typed (comma
// separated). A question with several (n) takes one option per question,
// then, as the CLI's «Submit answers» screen, «1» to submit them (Escape or
// «2» cancels); a single question is done with its option.
func (f *fake) permissionKey(t script.ToolCall, n int) (allowed bool, answer string) {
	var answers []string
	for b := range f.keys {
		key := string([]byte{b})
		if b == 0x1b {
			f.drainEscape()
		}
		f.vars["key"] = key
		f.logf("permission key %q", key)
		switch {
		case b == 0x1b:
			return false, ""
		case t.Question && len(answers) == n:
			// The submit screen.
			switch b {
			case '1':
				f.logf("submitted %s", strings.Join(answers, ","))
				return true, strings.Join(answers, ",")
			case '2':
				return false, ""
			}
		case t.Question && b >= '1' && b <= '9':
			answers = append(answers, key)
			if n == 1 {
				return true, key
			}
			if len(answers) == n {
				os.Stdout.WriteString("\r\nReview your answers\r\n❯ 1. Submit answers\r\n  2. Cancel\r\n")
			}
		case t.Question:
			continue
		case b == '1':
			return true, ""
		case b == '2':
			if len(t.PermissionSuggestions) > 0 {
				// The rule menu takes an Enter.
				select {
				case k := <-f.keys:
					f.logf("rule menu key %q", string([]byte{k}))
				case <-time.After(2 * time.Second):
				}
			}
			return true, ""
		case b == '3':
			return false, ""
		}
	}
	return false, ""
}

// questionCount is how many questions an AskUserQuestion input asks (at
// least one).
func questionCount(input map[string]any) int {
	if qs, ok := input["questions"].([]any); ok && len(qs) > 1 {
		return len(qs)
	}
	return 1
}

// hookDenial is the reason of a PreToolUse answer that denies the call.
func hookDenial(answer []byte) (string, bool) {
	var out struct {
		HookSpecificOutput struct {
			PermissionDecision       string `json:"permissionDecision"`
			PermissionDecisionReason string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if len(answer) == 0 || json.Unmarshal(answer, &out) != nil || out.HookSpecificOutput.PermissionDecision != "deny" {
		return "", false
	}
	return out.HookSpecificOutput.PermissionDecisionReason, true
}

// hook fires every hook of the event the settings define, as the CLI does:
// HTTP hooks are POSTed, command hooks run with the body on stdin. It
// returns the last HTTP hook's answer.
func (f *fake) hook(name string, fields map[string]any) (answer []byte) {
	f.hookMu.Lock()
	defer f.hookMu.Unlock()
	body := map[string]any{
		"session_id": f.sessionID, "cwd": f.cwd, "hook_event_name": name,
		"transcript_path": f.transcript, "permission_mode": "default",
	}
	for k, v := range fields {
		body[k] = v
	}
	data, _ := json.Marshal(body)
	return f.fire(name, data)
}

// fire sends data to every hook of the event the settings define (f.hookMu
// held): HTTP hooks are POSTed, command hooks run with it on stdin. It
// returns the last HTTP hook's answer.
func (f *fake) fire(name string, data []byte) (answer []byte) {
	for _, h := range f.hooks[name] {
		switch h.Type {
		case "http":
			status, body, err := fakekit.PostHook(h.URL, data)
			if err != nil {
				f.logf("hook %s: %v", name, err)
				continue
			}
			answer = body
			f.logf("hook %s -> %d %s", name, status, bytes.TrimSpace(answer))
		case "command":
			cmd := commandLine(h.Command)
			cmd.Stdin = bytes.NewReader(data)
			err := cmd.Run()
			f.logf("hook %s (command) -> %v", name, err)
		}
	}
	return answer
}

// runStatusLine runs the statusLine command of the settings with the
// status line's data on stdin, as the CLI does, and prints what it prints.
func (f *fake) runStatusLine(fields map[string]any) {
	if f.statusLine == "" {
		return
	}
	body := map[string]any{"session_id": f.sessionID, "cwd": f.cwd, "hook_event_name": "Status"}
	for k, v := range fields {
		body[k] = v
	}
	data, _ := json.Marshal(body)
	f.statusLineData(data)
}

// statusLineData runs the statusLine command with data on stdin and prints
// what it prints.
func (f *fake) statusLineData(data []byte) {
	if f.statusLine == "" {
		return
	}
	cmd := commandLine(f.statusLine)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.Output()
	f.logf("statusLine -> %v %q", err, out)
	os.Stdout.Write(out)
}

// commandLine is line run by the shell the CLI runs its command hooks and
// statusLine with (term.CommandLine: /bin/sh on Unix, the user's shell on
// Windows).
func commandLine(line string) *exec.Cmd {
	spec := term.CommandLine(line)
	return exec.Command(spec.Path, spec.Args...)
}

// appendLine writes a transcript line, filling the fields the CLI always
// writes.
func (f *fake) appendLine(line map[string]any) {
	if _, ok := line["uuid"]; !ok {
		line["uuid"] = ids.UUID()
	}
	if _, ok := line["timestamp"]; !ok {
		line["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if _, ok := line["sessionId"]; !ok {
		line["sessionId"] = f.sessionID
	}
	if _, ok := line["cwd"]; !ok {
		line["cwd"] = f.cwd
	}
	f.fileMu.Lock()
	defer f.fileMu.Unlock()
	if line["type"] == "assistant" {
		f.output = true
	}
	path := f.transcript
	if side, _ := line["isSidechain"].(bool); side {
		if id, _ := line["agentId"].(string); id != "" {
			path = claudecode.SubagentTranscriptPath(path, id)
			if err := os.MkdirAll(dirOf(path), 0o700); err != nil {
				f.logf("subagent transcript: %v", err)
				return
			}
		}
	}
	if err := fakekit.AppendJSON(path, line); err != nil {
		f.logf("transcript: %v", err)
	}
}

func (f *fake) expand(s string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	for k, v := range f.vars {
		s = strings.ReplaceAll(s, "{{"+k+"}}", v)
	}
	return s
}

func (f *fake) expandMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = f.expandAny(v)
	}
	return out
}

func (f *fake) expandAny(v any) any {
	switch x := v.(type) {
	case string:
		return f.expand(x)
	case map[string]any:
		return f.expandMap(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = f.expandAny(e)
		}
		return out
	}
	return v
}

// containsAll reports whether s holds every string of subs.
func containsAll(s string, subs []string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

// dirOf is the folder of p, with the system's separators.
func dirOf(p string) string { return filepath.Dir(p) }
