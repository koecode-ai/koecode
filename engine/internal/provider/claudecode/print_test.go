// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// TestMain removes the test doubles the tests built (testbin).
func TestMain(m *testing.M) { testbin.Main(m) }

// fakeClock is an injected awake clock: it only advances when the test says.
type fakeClock struct {
	mu    sync.Mutex
	awake time.Duration
}

func (c *fakeClock) Awake() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.awake
}
func (c *fakeClock) Wall() time.Time { return time.Now() }
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.awake += d
	c.mu.Unlock()
}

func printJob(t *testing.T) provider.PrintJob {
	return provider.PrintJob{
		ID:           "0e4c6a3e-58c4-4a51-9d55-2f1d9d1f2a01",
		Role:         "worker",
		Dir:          t.TempDir(),
		Prompt:       "Build it: it's \"quoted\" and $HOME stays literal",
		SystemPrompt: "You are the worker of ONE step.",
		MCP: &provider.MCPServer{Command: "/opt/koecode", Args: []string{"mcp"},
			Env: map[string]string{"KOECODE_SESSION_ROLE": "worker", "KOECODE_SOCKET": "/tmp/k.sock"}},
		AllowedTools: []string{"Read", "Edit(/w/**)", "mcp__koecode__finish_step"},
		AddDirs:      []string{"/plans/001", "/build"},
		PluginDirs:   []string{"/kb/plugin"},
		LogFile:      filepath.Join(t.TempDir(), "logs", "worker-1.jsonl"),
		Timeout:      60 * time.Minute,
		Model:        "opus",
		Name:         "Builder #1",
	}
}

// The command line of a print job: the settings with no hooks, the allow
// rules (Skill with plugins) and the job's time for Bash.
func TestPrintArgs(t *testing.T) {
	job := printJob(t)
	args, err := PrintArgs(job)
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := PrintSettings(job)
	mcp, _ := tuihooks.MCPConfigJSON(job.MCP)
	want := []string{
		"-p", "--input-format", "stream-json",
		"--append-system-prompt", job.SystemPrompt,
		"--output-format", "stream-json",
		"--verbose",
		"--permission-mode", "dontAsk",
		"--settings", settings,
		"--mcp-config", mcp,
		"--strict-mcp-config",
		"--no-session-persistence",
		"--add-dir", "/plans/001", "--add-dir", "/build",
		"--plugin-dir", "/kb/plugin",
		"--model", "opus",
		"--name", "Builder #1",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args:\n got %q\nwant %q", args, want)
	}
	var s struct {
		DisableAllHooks bool `json:"disableAllHooks"`
		Permissions     struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(settings), &s); err != nil {
		t.Fatal(err)
	}
	if !s.DisableAllHooks || s.Env["BASH_MAX_TIMEOUT_MS"] != "3600000" ||
		!reflect.DeepEqual(s.Permissions.Allow, []string{"Read", "Edit(/w/**)", "mcp__koecode__finish_step", "Skill"}) {
		t.Fatalf("settings: %s", settings)
	}
	if !strings.Contains(mcp, `"KOECODE_SESSION_ROLE":"worker"`) {
		t.Fatalf("mcp config without the role: %s", mcp)
	}
	job.PluginDirs, job.Model, job.Name = nil, "", ""
	settings, _ = PrintSettings(job)
	if strings.Contains(settings, "Skill") {
		t.Fatalf("Skill without plugins: %s", settings)
	}
	args, _ = PrintArgs(job)
	for _, a := range args {
		if a == "--model" || a == "--name" || a == "--plugin-dir" {
			t.Fatalf("flag %s without a value to pass: %q", a, args)
		}
	}
	job.MCP = nil
	if _, err := PrintArgs(job); err == nil {
		t.Fatal("a job without the MCP server must not launch")
	}
}

type harness struct {
	t      *testing.T
	host   *host.Host
	runner *PrintRunner
	clock  *fakeClock
	dir    string
}

func newHarness(t *testing.T, opts PrintOptions) *harness {
	t.Helper()
	h := &harness{t: t, host: host.New(host.Config{}), clock: &fakeClock{}, dir: t.TempDir()}
	opts.Executable = script.Build(t)
	opts.Shell = "/bin/sh"
	if opts.Clock == nil {
		opts.Clock = h.clock
	}
	if opts.Check == 0 {
		opts.Check = 10 * time.Millisecond
	}
	if opts.KillGrace == 0 {
		opts.KillGrace = 300 * time.Millisecond
	}
	opts.Start = func(id string, spec term.Spec) (*term.Piped, error) {
		owner := host.Owner{Kind: host.OwnerRun, ID: id}
		if err := h.host.Open(owner); err != nil {
			return nil, err
		}
		return h.host.StartPiped(owner, PrintSlot, spec)
	}
	opts.End = func(id string) {
		_ = h.host.CloseOwner(context.Background(), host.Owner{Kind: host.OwnerRun, ID: id})
	}
	h.runner = NewPrintRunner(opts)
	return h
}

func (h *harness) script(ps script.PrintScript) {
	path := filepath.Join(h.dir, "script.json")
	if err := (script.Script{PrintMode: &ps}).Write(path); err != nil {
		h.t.Fatal(err)
	}
	h.runner.opts.Env = []string{script.EnvScript + "=" + path, script.EnvArgs + "=" + filepath.Join(h.dir, "args.json")}
}

func (h *harness) launch(job provider.PrintJob) <-chan provider.PrintExit {
	h.t.Helper()
	ch := make(chan provider.PrintExit, 2)
	if err := h.runner.Launch(job, func(e provider.PrintExit) { ch <- e }); err != nil {
		h.t.Fatal(err)
	}
	return ch
}

func wait(t *testing.T, ch <-chan provider.PrintExit, d time.Duration) provider.PrintExit {
	t.Helper()
	select {
	case e := <-ch:
		return e
	case <-time.After(d):
		t.Fatal("the agent did not exit")
	}
	return provider.PrintExit{}
}

// quietMarker is a raw line a script writes after the steps that set the
// agent's stall signal: the runner reads lines in order, so once it is in
// the log the steps before it were parsed, and a clock advance from then
// on is judged on them.
const quietMarker = "agent-went-quiet"

// waitQuiet waits until the job's log shows quietMarker.
func waitQuiet(t *testing.T, job provider.PrintJob) {
	t.Helper()
	if !platform.PollUntil(time.Now().Add(20*time.Second), 10*time.Millisecond, func() bool {
		log, _ := os.ReadFile(job.LogFile)
		return strings.Contains(string(log), quietMarker)
	}) {
		t.Fatal("the agent's output never came")
	}
}

func TestPrintStreamReminder(t *testing.T) {
	h := newHarness(t, PrintOptions{})
	h.script(script.PrintScript{Result: "first", Cases: []script.PrintCase{{When: []string{"call finish_step"}, Script: script.PrintScript{Result: "second"}}}})
	job := printJob(t)
	messages := []string{"call finish_step", ""}
	job.NextPrompt = func() string { m := messages[0]; messages = messages[1:]; return m }
	e := wait(t, h.launch(job), 20*time.Second)
	if e.Failure != "" || e.ResultText != "second" || len(messages) != 0 {
		t.Fatalf("exit: %+v", e)
	}
}

// An agent that ends on its own: its usage from the result line (cache
// tokens count as input), its model from system/init, its last 5 commands
// and the SendMessage calls delivered; the stream-json in its log; the
// arguments reach the CLI intact through the login shell.
func TestPrintRunnerReadsTheStream(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "plans", "agents.pids")
	h := newHarness(t, PrintOptions{PIDFile: pidFile})
	steps := []script.PrintStep{{Text: "Reading the brief"}}
	for i := range 6 {
		steps = append(steps, script.PrintStep{Tool: &script.PrintTool{Name: "Bash", Input: map[string]any{"command": "go test ./x" + strconv.Itoa(i) + "\nmore"}, Result: "ok"}})
	}
	steps = append(steps,
		script.PrintStep{Tool: &script.PrintTool{Name: "SendMessage", Input: map[string]any{"to": "a"}, Result: `{"success": true}`}},
		script.PrintStep{Tool: &script.PrintTool{Name: "SendMessage", Input: map[string]any{"to": "b"}, Result: `{"success": false}`}},
		script.PrintStep{Tool: &script.PrintTool{Name: "SendMessage", Input: map[string]any{"to": "c"}, Result: "denied", IsError: true}},
		script.PrintStep{Raw: "zsh: some login noise"},
	)
	h.script(script.PrintScript{
		Steps:  steps,
		Result: "All done",
		Usage: map[string]int{"input_tokens": 10, "cache_creation_input_tokens": 200, "cache_read_input_tokens": 3000,
			"output_tokens": 45},
		CostUSD: 0.123456, Turns: 7, DurationMS: 4321,
	})
	job := printJob(t)
	job.MCP.Command = "/bin/true"
	ch := h.launch(job)
	if _, err := os.Stat(pidFile); err != nil && h.runner.Running(job.ID) {
		t.Fatalf("no pid file while the agent runs: %v", err)
	}
	e := wait(t, ch, 20*time.Second)
	if e.Failure != "" || e.ResultText != "All done" {
		t.Fatalf("exit: %+v", e)
	}
	u := e.Usage
	if u.InputTokens != 3210 || u.OutputTokens != 45 || u.Turns != 7 || u.WallClockMs != 4321 ||
		u.CostMicroUsd == nil || *u.CostMicroUsd != 123456 || !reflect.DeepEqual(u.Models, []string{"opus"}) {
		t.Fatalf("usage: %+v", u)
	}
	// The same tokens as the result line splits them.
	if e.Tokens == nil || *e.Tokens != (provider.PrintTokens{Input: 10, Output: 45, CacheRead: 3000, CacheWrite: 200}) {
		t.Fatalf("tokens as the agent split them: %+v", e.Tokens)
	}
	if e.MessagesSent != 1 {
		t.Fatalf("messages sent: %d", e.MessagesSent)
	}
	wantCmds := []string{"Bash: go test ./x4 more", "Bash: go test ./x5 more", "SendMessage", "SendMessage", "SendMessage"}
	if !reflect.DeepEqual(e.LastCommands, wantCmds) {
		t.Fatalf("last commands: %q", e.LastCommands)
	}
	var got []string
	b, err := os.ReadFile(filepath.Join(h.dir, "args.json"))
	if err != nil || json.Unmarshal(b, &got) != nil {
		t.Fatalf("args: %v %s", err, b)
	}
	want, _ := PrintArgs(job)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args through the shell:\n got %q\nwant %q", got, want)
	}
	log, _ := os.ReadFile(job.LogFile)
	if !strings.Contains(string(log), `"subtype":"init"`) || !strings.Contains(string(log), `"type":"result"`) {
		t.Fatalf("log: %s", log)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Fatalf("pid file left with no agent running: %v", err)
	}
	if h.runner.Running(job.ID) {
		t.Fatal("still running")
	}
}

// Failures: an error result, a non-zero exit with stderr, no result at all.
// Each is classified once, by what the CLI said in its structured fields: the
// model service's or the network's (External: an API error's status, its
// assistant message's error code), the CLI rejecting its arguments before
// writing anything (CannotRun, with its line), or the agent's own, whatever
// its words. A non-zero exit before doing any work with no reason it gave is
// the agent's own: taken for the service's, a broken setup would be held and
// relaunched as if the service were down.
func TestPrintRunnerFailures(t *testing.T) {
	apiError := func(status any) map[string]any {
		return map[string]any{"subtype": "success", "terminal_reason": "api_error", "api_error_status": status}
	}
	assistantError := func(code string) script.PrintStep {
		return script.PrintStep{Raw: `{"type":"assistant","message":{"model":"<synthetic>","role":"assistant","content":[{"type":"text","text":"API Error"}]},"error":"` + code + `"}`}
	}
	cases := []struct {
		name string
		ps   script.PrintScript
		// want begins the failure and tail ends it: between them may come
		// the login shell's noise on stderr (dash: «can't access tty»).
		want, tail string
		// cause: the failure is the model service's (PrintExit.External
		// and Cause).
		cause provider.ExternalCause
		// cannotRun is the CLI's line rejecting its arguments
		// (PrintExit.CannotRun), "" when it took them.
		cannotRun string
	}{
		{"error result", script.PrintScript{Result: "API Error: Repeated 529 Overloaded errors", IsError: true, Exit: 1, ResultFields: apiError(529)}, "agent exited with status 1: API Error: Repeated 529 Overloaded errors", "", provider.ExternalService, ""},
		{"usage limit", script.PrintScript{Result: "You've hit your weekly limit · resets 5pm (Europe/Madrid)", IsError: true, Exit: 1, Steps: []script.PrintStep{assistantError("rate_limit")}, ResultFields: apiError(429)}, "agent exited with status 1: You've hit your weekly limit · resets 5pm (Europe/Madrid)", "", provider.ExternalUsageLimit, ""},
		{"signed out", script.PrintScript{Result: "Invalid API key · Please run /login", IsError: true, Exit: 1, Steps: []script.PrintStep{assistantError("authentication_failed")}, ResultFields: apiError(401)}, "agent exited with status 1: Invalid API key · Please run /login", "", provider.ExternalCredentials, ""},
		{"no connection", script.PrintScript{Result: "API Error: Can't reach the API server (ENOTFOUND)", IsError: true, Exit: 1, Steps: []script.PrintStep{assistantError("server_error")}, ResultFields: apiError(nil)}, "agent exited with status 1: API Error: Can't reach the API server (ENOTFOUND)", "", provider.ExternalNetwork, ""},
		{"service's words alone", script.PrintScript{Result: "You've hit your usage limit · API Error: overloaded", IsError: true, Exit: 1}, "agent exited with status 1: You've hit your usage limit · API Error: overloaded", "", "", ""},
		{"error result of the task", script.PrintScript{Result: "gave up: the build is broken", IsError: true, Exit: 1, Turns: 12, Usage: map[string]int{"input_tokens": 900}}, "agent exited with status 1: gave up: the build is broken", "", "", ""},
		{"no result", script.PrintScript{NoResult: true, Stderr: "boom\n", Exit: 3}, "agent exited with status 3", "boom", "", ""},
		{"no result, exit 0", script.PrintScript{NoResult: true}, "agent exited with status 0", "", "", ""},
		{"exit before writing anything", script.PrintScript{NoInit: true, NoResult: true, Stderr: "Segmentation fault\n", Exit: 139}, "agent exited with status 139", "Segmentation fault", "", ""},
		{"rejected option", script.PrintScript{RejectOption: "--strict-mcp-config"}, "agent exited with status 1", "error: unknown option '--strict-mcp-config'", "", "error: unknown option '--strict-mcp-config'"},
		{"parser's words once it took its arguments", script.PrintScript{NoResult: true, Stderr: "error: unknown option '--x'\n", Exit: 1}, "agent exited with status 1", "error: unknown option '--x'", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, PrintOptions{})
			h.script(c.ps)
			e := wait(t, h.launch(printJob(t)), 20*time.Second)
			if !strings.HasPrefix(e.Failure, c.want) || !strings.HasSuffix(e.Failure, c.tail) ||
				(c.tail == "" && c.want != e.Failure && !strings.HasPrefix(e.Failure, c.want+": ")) {
				t.Fatalf("failure %q, want %q…%q", e.Failure, c.want, c.tail)
			}
			if e.Cause != c.cause || e.External != (c.cause != "") {
				t.Fatalf("external %v %q, want %q", e.External, e.Cause, c.cause)
			}
			var cr *provider.CannotRunError
			switch {
			case c.cannotRun == "" && e.CannotRun != nil:
				t.Fatalf("cannot run: %v", e.CannotRun)
			case c.cannotRun != "" && (!errors.As(e.CannotRun, &cr) || !errors.Is(e.CannotRun, provider.ErrCannotRun) || cr.Text != c.cannotRun || cr.Agent != Name):
				t.Fatalf("cannot run %#v, want the line %q", e.CannotRun, c.cannotRun)
			}
			if c.ps.NoInit || c.ps.RejectOption != "" {
				return
			}
			if !reflect.DeepEqual(e.Usage.Models, []string{"opus"}) {
				t.Fatalf("models: %v", e.Usage.Models)
			}
		})
	}
}

// A CLI that is not there, or that the system refuses to execute, is told
// at Launch, before the login shell runs it, and nothing starts: not there
// is the agent not installed; not executable, not an executable format or
// a script whose interpreter is missing cannot run, with the system's words.
// The login shell would exit 126 or 127 in its own words, which would read as
// a failure of the service.
func TestPrintRunnerLaunchErrors(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := []struct {
		name, executable string
		// notInstalled, or else cannot run with words in its text.
		notInstalled bool
		words        string
	}{
		{"missing path", filepath.Join(dir, "claude"), true, ""},
		{"missing name", "koecode-test-no-such-cli", true, ""},
		{"not executable", write("noexec", "#!/bin/sh\nexit 0\n", 0o644), false, "permission denied"},
		{"not an executable format", write("badformat", "\x00\x01\x02 not a program", 0o755), false, "exec format error"},
		{"interpreter missing", write("nointerp", "#!/nonexistent/interpreter\n", 0o755), false, "no such file or directory"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, PrintOptions{})
			h.script(script.PrintScript{})
			h.runner.opts.Executable = c.executable
			job := printJob(t)
			exited := make(chan provider.PrintExit, 1)
			err := h.runner.Launch(job, func(e provider.PrintExit) { exited <- e })
			if c.notInstalled {
				var se *provider.StartError
				if !errors.Is(err, provider.ErrAgentNotInstalled) || errors.Is(err, provider.ErrCannotRun) ||
					!errors.As(err, &se) || se.Message.Code == "" {
					t.Fatalf("launch: %v, want the agent not installed", err)
				}
			} else {
				var cr *provider.CannotRunError
				if !errors.Is(err, provider.ErrCannotRun) || errors.Is(err, provider.ErrAgentNotInstalled) ||
					!errors.As(err, &cr) || cr.Agent != Name {
					t.Fatalf("launch: %v, want cannot run", err)
				}
				// Windows has no execute bit nor #! lines: each of them is
				// a file of no program's extension, which the engine does
				// not start (term.ErrNotProgram).
				if runtime.GOOS == "windows" {
					if !errors.Is(err, term.ErrNotProgram) {
						t.Fatalf("launch: %v, want a file that is not a program", err)
					}
				} else if !strings.Contains(strings.ToLower(cr.Text), c.words) {
					t.Fatalf("launch: %v, want cannot run with %q", err, c.words)
				}
			}
			if h.runner.Running(job.ID) {
				t.Fatal("an agent runs")
			}
			if _, err := os.Stat(job.LogFile); !os.IsNotExist(err) {
				t.Fatalf("log opened: %v", err)
			}
			select {
			case e := <-exited:
				t.Fatalf("onExit called: %+v", e)
			default:
			}
		})
	}
}

// The limit is awake time: while the clock does not advance (the machine
// sleeps) the agent keeps running however long the wall clock goes; once
// it passes the limit, it is stopped (the app measured the wall clock
// minus the sleeps it saw).
func TestPrintRunnerTimeoutIsAwakeTime(t *testing.T) {
	h := newHarness(t, PrintOptions{})
	h.script(script.PrintScript{Steps: []script.PrintStep{
		{Tool: &script.PrintTool{Name: "Bash", Input: map[string]any{"command": "make"}, Pending: true}},
		{Raw: quietMarker},
		{SleepMS: 60_000},
	}})
	job := printJob(t)
	ch := h.launch(job)
	waitQuiet(t, job)
	h.clock.advance(59 * time.Minute)
	select {
	case e := <-ch:
		t.Fatalf("stopped at 59 awake min: %+v", e)
	case <-time.After(300 * time.Millisecond):
	}
	h.clock.advance(time.Minute)
	e := wait(t, ch, 10*time.Second)
	if e.Failure != "timed out after 60 min of work" {
		t.Fatalf("failure %q", e.Failure)
	}
	if !reflect.DeepEqual(e.LastCommands, []string{"Bash: make"}) {
		t.Fatalf("last commands: %q", e.LastCommands)
	}
}

// The watchdog: 10 awake minutes waiting for the model with no tool call
// pending stop the agent; a pending tool call (its own command, bounded by
// Bash's timeout) does not count.
func TestPrintRunnerStallWatchdog(t *testing.T) {
	h := newHarness(t, PrintOptions{})
	h.script(script.PrintScript{Steps: []script.PrintStep{
		{Tool: &script.PrintTool{Name: "Bash", Input: map[string]any{"command": "go build"}, Pending: true}},
		{Raw: quietMarker},
		{SleepMS: 60_000},
	}})
	job := printJob(t)
	pending := h.launch(job)
	waitQuiet(t, job)
	h.clock.advance(11 * time.Minute)
	select {
	case e := <-pending:
		t.Fatalf("a pending tool call counted as a stall: %+v", e)
	case <-time.After(300 * time.Millisecond):
	}
	h.runner.Cancel(printJob(t).ID)
	if e := wait(t, pending, 10*time.Second); e.Failure != "cancelled" {
		t.Fatalf("failure %q", e.Failure)
	}

	h2 := newHarness(t, PrintOptions{})
	h2.script(script.PrintScript{Steps: []script.PrintStep{{Text: "thinking"}, {Raw: quietMarker}, {SleepMS: 60_000}}})
	job2 := printJob(t)
	ch := h2.launch(job2)
	waitQuiet(t, job2)
	h2.clock.advance(10*time.Minute + time.Second)
	if e := wait(t, ch, 10*time.Second); e.Failure != "stalled: no answer from the model for 10 min" {
		t.Fatalf("failure %q", e.Failure)
	}
}

// A second launch of a job that runs is refused and leaves the running
// agent's log as it was (it emptied it).
func TestPrintRunnerRefusesARunningJob(t *testing.T) {
	h := newHarness(t, PrintOptions{})
	h.script(script.PrintScript{Steps: []script.PrintStep{{Text: "Reading the brief"}, {Hang: true}}})
	job := printJob(t)
	ch := h.launch(job)
	var log []byte
	platform.PollUntil(time.Now().Add(10*time.Second), 20*time.Millisecond, func() bool {
		log, _ = os.ReadFile(job.LogFile)
		return strings.Contains(string(log), "Reading the brief")
	})
	if !strings.Contains(string(log), "Reading the brief") {
		t.Fatalf("log of the running agent: %q", log)
	}
	if err := h.runner.Launch(job, func(provider.PrintExit) {}); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second launch: %v", err)
	}
	if again, _ := os.ReadFile(job.LogFile); !strings.HasPrefix(string(again), string(log)) {
		t.Fatalf("the running agent's log was emptied: %q", again)
	}
	h.runner.Cancel(job.ID)
	wait(t, ch, 10*time.Second)
}

// Cancel stops the agent and everything it started, also what left its
// group and an agent that ignores SIGTERM (SIGKILL after the grace); the
// agent's descendants belong to its run owner while they live.
func TestPrintRunnerCancelKillsTheTree(t *testing.T) {
	h := newHarness(t, PrintOptions{})
	childPID := filepath.Join(h.dir, "child.pid")
	// The cancel comes as soon as the child's pid shows, while the agent
	// is still on its way to the hang (a busy machine stretches that
	// moment; the pause makes it certain): an agent that ignores SIGTERM
	// ignores it from its start.
	sleeper := fakecli.Write(t, filepath.Join(h.dir, "sleeper"), fakecli.Spec{SleepMS: 300_000})
	h.script(script.PrintScript{Steps: []script.PrintStep{
		{Spawn: []string{sleeper}, PIDFile: childPID},
		{SleepMS: 300},
		{Hang: true},
	}})
	job := printJob(t)
	ch := h.launch(job)
	var pid int
	platform.PollUntil(time.Now().Add(10*time.Second), 20*time.Millisecond, func() bool {
		b, err := os.ReadFile(childPID)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return err == nil && pid > 0
	})
	if pid == 0 {
		t.Fatal("the child never started")
	}
	if o, ok := h.host.OwnerOf(pid); !ok || o != (host.Owner{Kind: host.OwnerRun, ID: job.ID}) {
		t.Fatalf("owner of the agent's child: %v %v", o, ok)
	}
	start := time.Now()
	h.runner.Cancel(job.ID)
	e := wait(t, ch, 10*time.Second)
	if e.Failure != "cancelled" {
		t.Fatalf("failure %q", e.Failure)
	}
	if time.Since(start) < 250*time.Millisecond {
		t.Fatalf("an agent ignoring SIGTERM ended before the grace period: %v", time.Since(start))
	}
	if !platform.PollUntil(time.Now().Add(5*time.Second), 20*time.Millisecond, func() bool {
		return !platform.ProcessExists(pid)
	}) {
		t.Fatalf("the agent's child %d outlived it", pid)
	}
}

// Agents an earlier run left in the pid file are killed with what they
// started, but only when the pid is still a claude.
func TestPrintRunnerKillsOrphans(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "s.json")
	if err := (script.Script{PrintMode: &script.PrintScript{Steps: []script.PrintStep{{Hang: true}}}}).Write(scriptPath); err != nil {
		t.Fatal(err)
	}
	orphan := exec.Command(script.Build(t), "-p", "x")
	orphan.Env = append(os.Environ(), script.EnvScript+"="+scriptPath)
	if _, err := platform.StartTree(orphan, platform.TreeSpec{}, nil); err != nil {
		t.Fatal(err)
	}
	other := exec.Command(fakecli.Write(t, filepath.Join(dir, "sleeper"), fakecli.Spec{SleepMS: 300_000}))
	if err := other.Start(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*exec.Cmd{orphan, other} {
		go c.Wait()
		t.Cleanup(func() { _ = c.Process.Kill() })
	}
	// A process just created may not answer its command line yet (on a
	// busy Windows, a moment longer).
	if !platform.PollUntil(time.Now().Add(10*time.Second), 20*time.Millisecond, func() bool {
		return IsClaudeProcess(orphan.Process.Pid)
	}) {
		t.Fatal("the orphan is not taken for a claude")
	}
	if !platform.PollUntil(time.Now().Add(10*time.Second), 20*time.Millisecond, func() bool {
		_, _, err := platform.ProcessCommand(other.Process.Pid)
		return err == nil
	}) || IsClaudeProcess(other.Process.Pid) {
		t.Fatal("another program is taken for a claude")
	}
	pidFile := filepath.Join(dir, "agents.pids")
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(orphan.Process.Pid)+"\n"+strconv.Itoa(other.Process.Pid)+"\n"), 0o600)
	h := newHarness(t, PrintOptions{PIDFile: pidFile})
	_ = h
	if !platform.PollUntil(time.Now().Add(5*time.Second), 20*time.Millisecond, func() bool {
		return !platform.ProcessExists(orphan.Process.Pid)
	}) {
		t.Fatal("the orphaned claude is alive")
	}
	if !platform.ProcessExists(other.Process.Pid) {
		t.Fatal("a pid that is not a claude was killed")
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Fatal("the pid file was kept")
	}
}

// TestPrintCommandQualifiesTheName: a plan agent's --name carries the
// engine's tag, as the sessions' native addresses.
func TestPrintCommandQualifiesTheName(t *testing.T) {
	r := NewPrintRunner(PrintOptions{EngineTag: "mac-3f2a", Start: func(string, term.Spec) (*term.Piped, error) { return nil, nil }})
	spec, err := r.PrintCommand(provider.PrintJob{Name: "Builder #1", Prompt: "p", MCP: &provider.MCPServer{Command: "koecode"}})
	if err != nil {
		t.Fatal(err)
	}
	if !spec.Stdin {
		t.Fatal("missing stream input")
	}
	if !strings.Contains(strings.Join(spec.Args, " "), "Builder #1@mac-3f2a") {
		t.Fatalf("args %q", spec.Args)
	}
}
