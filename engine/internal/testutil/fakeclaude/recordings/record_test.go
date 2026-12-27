// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build claude_record

package recordings

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/scriptedmodel"
	"koecode.ai/engine/internal/testutil/recfile"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestRecord records every scenario with the real CLI against the scripted
// model and writes them next to this file, or in $KOECODE_RECORD_DIR
// (README.md). The CLI is $KOECODE_CLAUDE_BIN, claude on the PATH or
// ~/.local/bin/claude (testutil.ClaudeBinary); with
// $KOECODE_RECORD_CLAUDE_VERSION set, it must be that version.
// -run '^TestRecord$/^<name>$' records one.
func TestRecord(t *testing.T) {
	bin, err := testutil.ClaudeBinary()
	if err != nil {
		t.Fatal(err)
	}
	version := cliVersion(t, bin)
	if want := recfile.RecordVersion("claude", ""); want != "" && version != want {
		t.Fatalf("%s is %s, not %s (%s)", bin, version, want, recfile.EnvRecordVersion("claude"))
	}
	for _, sc := range tuiScenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := newRecorder(t, bin, Meta{Name: sc.name, Version: version, Description: sc.description, Mode: ModeTUI, PermissionMode: string(sc.mode)})
			r.openTUI(sc.mode)
			sc.run(r)
			r.settle()
			r.screen("end")
			r.write()
		})
	}
	for _, sc := range printScenarios {
		t.Run(sc.name, func(t *testing.T) {
			r := newRecorder(t, bin, Meta{Name: sc.name, Version: version, Description: sc.description, Mode: ModePrint})
			r.runPrint(sc.prompt, sc.allow)
			r.write()
		})
	}
}

// acceptEdits is the mode the scenarios run in. With none of its own a
// session takes the agent's default, auto, whose classifier would ask the
// model about every tool.
const acceptEdits = koewire.PermissionModeAcceptEdits

type tuiScenario struct {
	name        string
	description string
	mode        koewire.PermissionMode
	run         func(r *recorder)
}

var tuiScenarios = []tuiScenario{
	{"text", "A text answer: UserPromptSubmit, the reply in the transcript, Stop.", acceptEdits, func(r *recorder) {
		r.prompt("[text] Say hello.")
		r.waitStop()
	}},
	{"permission", "Bash asks in the default mode (PermissionRequest); the engine allows it once, the command runs (PostToolUse) and the turn ends.", acceptEdits, func(r *recorder) {
		r.prompt("[bash] Run the command.")
		ev := r.asked()
		r.screen("permission")
		r.input(ActionAnswer, "", func() { r.drv.Answer(ev, true, false) })
		r.waitStop()
	}},
	{"permission_refused", "Bash asks and the engine refuses: Interrupt (permission_denied), the call's refusal in the transcript and no Stop.", acceptEdits, func(r *recorder) {
		r.prompt("[bash] Run the command.")
		ev := r.asked()
		r.input(ActionAnswer, "", func() { r.drv.Answer(ev, false, false) })
		r.waitHook("Interrupt", nil)
	}},
	{"question", "AskUserQuestion: the question as a PermissionRequest, the engine picks the first option (Red), the answer in PostToolUse, and the turn ends.", acceptEdits, func(r *recorder) {
		r.prompt("[question] Ask me for a color.")
		ev := r.asked()
		r.screen("question")
		r.input(ActionAnswer, "", func() {
			if err := r.session.AnswerQuestion(testutil.Context(r.t, waitTimeout), provider.QuestionAnswer{Option: 0, ToolUseID: ev.ToolUseID}); err != nil {
				r.t.Fatal(err)
			}
		})
		r.waitStop()
	}},
	{"mcp", "list_tasks of the koecode MCP server, which the engine's settings allow without asking: PreToolUse, PostToolUse with the server's answer, Stop.", acceptEdits, func(r *recorder) {
		r.prompt("[list-tasks] List the tasks.")
		r.waitStop()
	}},
	{"subagent", "Agent starts a general-purpose subagent in the background: SubagentStart, the main turn ends (Stop), the subagent answers a second later (its transcript, SubagentStop) and its task-notification opens a turn (UserPromptSubmit, Stop).", acceptEdits, func(r *recorder) {
		r.prompt("[task] Ask a subagent to say hi.")
		stop := r.waitHook("SubagentStop", nil)
		r.waitHookAfter(stop, "Stop", mainThread)
	}},
	{"compact", "A text turn, then /compact: PreCompact and PostCompact (trigger manual), the summary in the transcript, no Stop.", acceptEdits, func(r *recorder) {
		r.prompt("[text] Say hello.")
		r.waitStop()
		r.prompt("/compact")
		r.waitHook("PostCompact", nil)
	}},
	{"clear", "A text turn, then /clear: SessionEnd (reason clear) and SessionStart (source clear) of a new conversation with its own transcript.", acceptEdits, func(r *recorder) {
		r.prompt("[text] Say hello.")
		r.waitStop()
		r.prompt("/clear")
		r.waitHook("SessionStart", func(b map[string]any) bool { return b["source"] == "clear" })
	}},
	{"cancel", "A slow answer the engine interrupts (Escape) while it streams: Interrupt (stop) and the interruption in the transcript, no Stop.", acceptEdits, func(r *recorder) {
		r.prompt("[slow] Write a long answer.")
		r.waitModelCalls(1)
		// The answer streams a chunk every 300 ms: a few are out.
		time.Sleep(1500 * time.Millisecond)
		r.input(ActionCancel, "", func() {
			if err := r.session.Cancel(testutil.Context(r.t, waitTimeout)); err != nil {
				r.t.Fatal(err)
			}
		})
		r.waitHook("Interrupt", nil)
	}},
	{"failed", "The model answers HTTP 400: StopFailure, the error in the transcript.", acceptEdits, func(r *recorder) {
		r.prompt("[fail] Fail.")
		r.waitHook("StopFailure", nil)
	}},
}

type printScenario struct {
	name        string
	description string
	prompt      string
	// allow are the job's allowed tools.
	allow []string
}

var printScenarios = []printScenario{
	{"print_text", "claude -p as a plan agent runs it: system/init, the reply, result.", "[text] Say hello.", nil},
	{"print_tool", "claude -p with Bash allowed: the call, its result and the reply.", "[run echo hi]", []string{"Bash(echo:*)"}},
	{"print_denied", "claude -p (dontAsk) with Bash not allowed: the call is refused, the model goes on.", "[bash] Run the command.", nil},
	{"print_mcp", "claude -p calling list_tasks of the koecode MCP server, allowed by the job.", "[list-tasks] List the tasks.", []string{"mcp__koecode__list_tasks"}},
	{"print_failed", "claude -p when the model answers HTTP 400: an error result and exit code 1.", "[fail] Fail.", nil},
}

const waitTimeout = 90 * time.Second

// cliVersion is the version `claude --version` prints.
func cliVersion(t *testing.T, bin string) string {
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		t.Fatalf("%s --version: %v", bin, err)
	}
	v, _, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return v
}

// recorder runs the real CLI with its own home against the scripted model
// and records what it sends.
type recorder struct {
	t    *testing.T
	meta Meta
	bin  string
	// root is the temporary folder as created and as it resolves; home
	// the CLI's home and dir the project, under it.
	root, realRoot, home, dir string
	model                     *scriptedmodel.Model
	env                       []string
	// hookURL is the URL the CLI posts its HTTP hooks to.
	hookURL string

	session provider.Session
	agent   *term.Terminal
	drv     *providertest.Driver
	// conversation is the CLI's conversation the session started with.
	conversation string

	mu   sync.Mutex
	cond *sync.Cond
	// lines are the recording, raw.
	lines []Line
	// typing is the index of the input line the keys typed now belong to
	// (-1: none).
	typing int
	// offline are the connections the CLI tried outside this machine.
	offline []string
}

// isolate keeps the developer's agent settings and credentials out of the
// CLI's environment: every variable of Claude Code and Anthropic is unset
// for the test.
func isolate(t *testing.T) {
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "ANTHROPIC_") || strings.HasPrefix(name, "CLAUDE") {
			t.Setenv(name, "")
			_ = os.Unsetenv(name)
		}
	}
}

func newRecorder(t *testing.T, bin string, meta Meta) *recorder {
	isolate(t)
	meta.Kind = KindMeta
	root := t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{t: t, meta: meta, bin: bin, root: root, realRoot: realRoot,
		home: filepath.Join(realRoot, "home"), dir: filepath.Join(realRoot, "work"), typing: -1}
	r.cond = sync.NewCond(&r.mu)
	for _, d := range []string{r.home, r.dir, filepath.Join(realRoot, "tmp")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.home, ".claude.json"), scriptedmodel.AccountJSON(r.dir), 0o600); err != nil {
		t.Fatal(err)
	}
	m, base := scriptedmodel.New(t, r.dir)
	r.model = m
	// Any connection the CLI makes but to this machine goes through this
	// proxy, which refuses it: the recording fails (write).
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.offline = append(r.offline, req.Method+" "+req.Host)
		r.mu.Unlock()
		http.Error(w, "the recorder allows no connection off this machine", http.StatusForbidden)
	}))
	t.Cleanup(proxy.Close)
	// The CLI's temporary files (a background task's output) go under the
	// root too, where the recording names them by a placeholder.
	r.env = append(scriptedmodel.Env(base, r.home), "CLAUDE_CODE_TMPDIR="+filepath.Join(realRoot, "tmp"),
		"HTTPS_PROXY="+proxy.URL, "HTTP_PROXY="+proxy.URL, "NO_PROXY=127.0.0.1,localhost")
	return r
}

// add records a line now.
func (r *recorder) add(l Line) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, l)
	r.cond.Broadcast()
	return len(r.lines) - 1
}

// mcpServer is the `koecode` MCP server: this test binary.
func mcpServer(t *testing.T) *provider.MCPServer {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return &provider.MCPServer{Command: exe, Env: map[string]string{envMCP: "1"}}
}

// openTUI opens the engine's session of the CLI in mode, as the engine
// does, with the hooks and the status line going through the recorder's
// tap, and starts the CLI in a terminal of 120×40.
func (r *recorder) openTUI(mode koewire.PermissionMode) {
	t := r.t
	p := claudecode.New(claudecode.Options{Executable: r.bin, Shell: "/bin/sh", Home: r.home, Env: r.env})
	t.Cleanup(func() { _ = p.Close() })
	rig := providertest.NewRig(t)
	s, err := rig.Open(p, nil, "s1", provider.SessionConfig{Cwd: r.dir, PermissionMode: mode, KoeCodeMCP: mcpServer(t)})
	if err != nil {
		t.Fatal(err)
	}
	r.session = s
	r.conversation = s.AgentSessionID()
	r.tap(claudecode.SettingsPath(rig.State, "s1"))
	r.agent = rig.StartAgent(s, "s1", r.dir)
	r.watchReports()
	s.Attach(typedPTY{r.agent, r})
	r.drv = providertest.NewDriver(t, s, r.dir, waitTimeout)
	go r.watchTranscripts(claudecode.ProjectFolder(r.home, r.dir))
	r.waitHook("SessionStart", nil)
}

var engineURL = regexp.MustCompile(`http://127\.0\.0\.1:\d+`)

// tap puts the recorder between the CLI and the engine's hook server: the
// session's settings file names the recorder's server instead, which
// records each hook (and status line) and passes it on to the engine,
// whose answer goes back to the CLI.
func (r *recorder) tap(settings string) {
	t := r.t
	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	target := engineURL.Find(b)
	if target == nil {
		t.Fatalf("no hook URL in %s", b)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		res, err := http.Post(string(target)+req.URL.Path, req.Header.Get("Content-Type"), bytes.NewReader(body))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		answer, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if strings.HasSuffix(req.URL.Path, "/status") {
			r.add(Line{Kind: KindStatus, Body: body})
		} else {
			var h struct {
				Name string `json:"hook_event_name"`
			}
			_ = json.Unmarshal(body, &h)
			l := Line{Kind: KindHook, Hook: h.Name, Body: body}
			if len(bytes.TrimSpace(answer)) > 0 && json.Valid(answer) {
				l.Answer = answer
			}
			r.add(l)
		}
		w.WriteHeader(res.StatusCode)
		_, _ = w.Write(answer)
	}))
	t.Cleanup(srv.Close)
	b = engineURL.ReplaceAll(b, []byte(srv.URL))
	if err := os.WriteFile(settings, b, 0o600); err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, URL string }
		}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	for _, m := range s.Hooks["Stop"] {
		for _, h := range m.Hooks {
			r.hookURL = h.URL
		}
	}
}

// typedPTY is the agent's terminal as the session gets it: what the
// engine types is recorded with the action it belongs to.
type typedPTY struct {
	*term.Terminal
	r *recorder
}

func (p typedPTY) Write(b []byte) error {
	p.r.typed(b)
	return p.Terminal.Write(b)
}

func (p typedPTY) WriteWait(ctx context.Context, b []byte) error {
	p.r.typed(b)
	return p.Terminal.WriteWait(ctx, b)
}

func (r *recorder) typed(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.typing >= 0 {
		r.lines[r.typing].Keys += string(b)
		return
	}
	r.lines = append(r.lines, Line{Kind: KindInput, Action: ActionKeys, Keys: string(b)})
	r.cond.Broadcast()
}

// input records an action of the engine that types (do), with the keys it
// typed.
func (r *recorder) input(action, text string, do func()) {
	i := r.add(Line{Kind: KindInput, Action: action, Text: text})
	r.mu.Lock()
	r.typing = i
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.typing = -1
		r.mu.Unlock()
	}()
	do()
}

func (r *recorder) prompt(text string) {
	r.input(ActionPrompt, text, func() { r.drv.Prompt(text) })
}

// statusSeq is an OSC 7501 sequence: the CLI's probe, or a report of its
// state.
var statusSeq = regexp.MustCompile("\x1b\\]7501;([^\x07\x1b]*)(?:\x07|\x1b\\\\)")

// watchReports records the CLI's reports of its state to its terminal.
func (r *recorder) watchReports() {
	v, _, err := r.agent.Subscribe(term.SubscribeOptions{ID: "recorder"})
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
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
				r.add(Line{Kind: KindReport, Report: string(pending[m[2]:m[3]])})
			}
			pending = pending[end:]
			if i := bytes.LastIndex(pending, []byte("\x1b]")); i >= 0 {
				pending = pending[i:]
			} else {
				pending = nil
			}
		}
	}()
}

// watchTranscripts records each line the CLI writes to a file of its
// transcripts' folder (the conversations and their subagents'), as it
// comes.
func (r *recorder) watchTranscripts(folder string) {
	offsets := map[string]int64{}
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	done := make(chan struct{})
	r.t.Cleanup(func() { close(done) })
	for {
		select {
		case <-done:
			return
		case <-tick.C:
		}
		_ = filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				return nil
			}
			defer f.Close()
			if _, err := f.Seek(offsets[path], io.SeekStart); err != nil {
				return nil
			}
			rd := bufio.NewReader(f)
			rel, _ := filepath.Rel(folder, path)
			for {
				line, err := rd.ReadBytes('\n')
				if err != nil {
					// A line not yet whole is read again next time.
					return nil
				}
				offsets[path] += int64(len(line))
				if data, keep := TranscriptLine(bytes.TrimSpace(line)); keep {
					r.add(Line{Kind: KindTranscript, File: filepath.ToSlash(rel), Data: data})
				}
			}
		})
	}
}

// screen records the agent's screen as the engine's emulator sees it.
func (r *recorder) screen(label string) {
	if r.agent == nil {
		return
	}
	rows := r.agent.ScreenText()
	for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1]
	}
	r.add(Line{Kind: KindScreen, Label: label, Rows: rows})
}

// mainThread is a hook of the main conversation, not of a subagent.
func mainThread(b map[string]any) bool { _, sub := b["agent_id"]; return !sub }

// waitHook waits for the next hook named name (that match takes, when
// set) and returns its index.
func (r *recorder) waitHook(name string, match func(map[string]any) bool) int {
	return r.waitHookAfter(-1, name, match)
}

// waitHookAfter waits for a hook named name after the line at index from
// (that match takes, when set) and returns its index.
func (r *recorder) waitHookAfter(from int, name string, match func(map[string]any) bool) int {
	r.t.Helper()
	deadline := time.Now().Add(waitTimeout)
	timer := time.AfterFunc(waitTimeout, func() { r.mu.Lock(); r.cond.Broadcast(); r.mu.Unlock() })
	defer timer.Stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	seen := from + 1
	for {
		for ; seen < len(r.lines); seen++ {
			l := r.lines[seen]
			if l.Kind != KindHook || l.Hook != name {
				continue
			}
			var b map[string]any
			_ = json.Unmarshal(l.Body, &b)
			if match == nil || match(b) {
				return seen
			}
		}
		if time.Now().After(deadline) {
			r.mu.Unlock()
			r.screen("timeout")
			r.mu.Lock()
			r.t.Fatalf("no %s hook in %v; so far: %s; screen:\n%s", name, waitTimeout, r.summary(), strings.Join(r.lines[len(r.lines)-1].Rows, "\n"))
		}
		r.cond.Wait()
	}
}

// summary is what was recorded so far, in short (r.mu held): the hooks
// and the inputs with their keys.
func (r *recorder) summary() string {
	var out []string
	for _, l := range r.lines {
		switch l.Kind {
		case KindHook:
			out = append(out, l.Hook)
		case KindInput:
			out = append(out, fmt.Sprintf("%s(%q)", l.Action, l.Keys))
		}
	}
	return strings.Join(out, " ")
}

// answerPause is how long the recorder looks at a request before it
// answers, as a person does: the CLI reports the request (and the engine
// shows it) before its dialog takes keys, and keys typed in that moment
// are lost (2.1.337 and 2.1.341).
const answerPause = time.Second

// asked waits for the request the engine shows and for its
// PermissionRequest hook, then for answerPause, and returns the request.
func (r *recorder) asked() provider.Event {
	ev := r.drv.Next(provider.EvPermissionRequested)
	r.waitHook("PermissionRequest", nil)
	time.Sleep(answerPause)
	return ev
}

// waitStop waits for the main conversation's next Stop.
func (r *recorder) waitStop() int { return r.waitHook("Stop", mainThread) }

// waitModelCalls waits until the model got n requests.
func (r *recorder) waitModelCalls(n int) {
	deadline := time.Now().Add(waitTimeout)
	for r.model.Calls() < n {
		if time.Now().After(deadline) {
			r.t.Fatalf("the model got %d requests, want %d", r.model.Calls(), n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// settle lets what the CLI does after the scenario's last wait come in (a
// status line, the transcript's last lines): until nothing came for a
// second.
func (r *recorder) settle() {
	for {
		r.mu.Lock()
		n := len(r.lines)
		r.mu.Unlock()
		time.Sleep(time.Second)
		r.mu.Lock()
		quiet := len(r.lines) == n
		r.mu.Unlock()
		if quiet {
			return
		}
	}
}

// runPrint runs `claude -p` as the engine runs a plan agent with prompt,
// allow its allowed tools, and records its stdout and exit code.
func (r *recorder) runPrint(prompt string, allow []string) {
	t := r.t
	args, err := claudecode.PrintArgs(provider.PrintJob{
		Dir: r.dir, Prompt: prompt, SystemPrompt: "You are a plan agent of KoeCode.",
		MCP: mcpServer(t), AllowedTools: allow, Timeout: 2 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(r.bin, args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), r.env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		r.add(Line{Kind: KindStdout, Stdout: line})
	}
	r.add(Line{Kind: KindExit, Code: &code})
	if stderr.Len() > 0 {
		t.Logf("stderr: %s", stderr.Bytes())
	}
}

// write checks the recording and writes it, normalized, next to this
// file: it fails when the CLI tried to reach anything off this machine,
// or when the recording names the developer's home or account.
func (r *recorder) write() {
	t := r.t
	r.mu.Lock()
	lines := slices.Clone(r.lines)
	offline := slices.Clone(r.offline)
	r.mu.Unlock()
	if len(offline) > 0 {
		t.Fatalf("the CLI tried to reach %q", offline)
	}
	session := r.conversation
	for _, l := range lines {
		if l.Kind == KindStdout && session == "" {
			var init struct {
				SessionID string `json:"session_id"`
			}
			_ = json.Unmarshal(l.Stdout, &init)
			session = init.SessionID
		}
	}
	n := NewNormalizer(session, map[string][]string{
		Projects: {claudecode.ProjectFolder(r.home, r.dir)},
		Dir:      {r.dir, strings.Replace(r.dir, r.realRoot, r.root, 1)},
		Home:     {r.home, strings.Replace(r.home, r.realRoot, r.root, 1)},
		Root:     {r.realRoot, r.root},
		HookURL:  {r.hookURL},
		Tmp:      {filepath.Join(r.realRoot, "tmp", fmt.Sprintf("claude-%d", os.Getuid()), filepath.Base(claudecode.ProjectFolder(r.home, r.dir)))},
	})
	for _, l := range lines {
		var b struct {
			AgentID string `json:"agent_id"`
		}
		if json.Unmarshal(l.Body, &b) == nil {
			n.AgentID(b.AgentID)
		}
	}
	if err := n.Number(lines); err != nil {
		t.Fatalf("numbering the ids: %v", err)
	}
	var out bytes.Buffer
	meta, _ := json.Marshal(r.meta)
	out.Write(append(meta, '\n'))
	var lastStatus, lastReport string
	for _, l := range lines {
		nl, err := n.Line(l)
		if err != nil {
			t.Fatalf("normalizing %+v: %v", l, err)
		}
		// A status line or a report like the one before adds nothing.
		switch nl.Kind {
		case KindStatus:
			if string(nl.Body) == lastStatus {
				continue
			}
			lastStatus = string(nl.Body)
		case KindReport:
			if nl.Report == lastReport {
				continue
			}
			lastReport = nl.Report
		}
		b, err := marshal(nl)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(append(b, '\n'))
	}
	recfile.CheckPrivate(t, out.Bytes())
	if err := os.WriteFile(recfile.RecordPath(r.meta.Name+Ext), out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: %d lines, %d model requests", r.meta.Name, len(lines), r.model.Calls())
	for _, l := range r.model.Log() {
		t.Log(l)
	}
}

// marshal is l as one JSON line, without HTML escapes.
func marshal(l Line) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(l); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}
