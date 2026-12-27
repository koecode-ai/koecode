// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
)

// lockedBuffer is a bytes.Buffer safe for the run's goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// fakeRun runs `koecode run` in process with fakeclaude playing sc. Input
// is typed into stdin once the agent's SessionStart hook is in the log.
type fakeRun struct {
	data, cwd string
	stdout    lockedBuffer
	stderr    lockedBuffer
}

func newFakeRun(t *testing.T, sc script.Script) *fakeRun {
	t.Helper()
	fake := fakeprovider.New(t, sc)
	testHooks.run = &runHooks{providers: fake.Providers, grace: 2 * time.Second}
	t.Cleanup(func() { testHooks.run = nil })
	return &fakeRun{data: t.TempDir(), cwd: t.TempDir()}
}

func (r *fakeRun) logText() string {
	matches, _ := filepath.Glob(filepath.Join(r.data, LogsDir, "run-*.log"))
	var all []string
	for _, m := range matches {
		b, _ := os.ReadFile(m)
		all = append(all, string(b))
	}
	return strings.Join(all, "")
}

// run runs the command and types input after the agent has started.
func (r *fakeRun) run(t *testing.T, input string, args ...string) int {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer inR.Close()
	before := strings.Count(r.logText(), "hook SessionStart ")
	go func() {
		defer inW.Close()
		deadline := time.Now().Add(15 * time.Second)
		for strings.Count(r.logText(), "hook SessionStart ") == before && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		_, _ = inW.Write([]byte(input))
		// Keep stdin open, as a terminal would, until the run is over.
		time.Sleep(20 * time.Second)
	}()
	env := &cliEnv{hooks: testHooks, stdin: inR, stdout: &r.stdout, stderr: &r.stderr}
	return dispatch(env, append([]string{"run", "--cwd", r.cwd, "--data-dir", r.data}, args...))
}

// TestRunFakeSession: `koecode run` without the real CLI. The session's PTY
// output reaches stdout, stdin reaches the PTY, hook and session events go
// to the log file (and to stderr with --verbose), and the run ends with the
// CLI and returns its exit code. A second run resumes the session.
func TestRunFakeSession(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{
		script.Print("\r\nrespuesta a {{prompt}}\r\n"),
		script.Say("Hecho: {{prompt}}"),
		script.Stop(),
		script.Exit(3),
	}}}
	r := newFakeRun(t, sc)

	done := make(chan int, 1)
	go func() { done <- r.run(t, "hola motor\r", "--verbose") }()
	var code int
	select {
	case code = <-done:
	case <-time.After(30 * time.Second):
		t.Fatalf("koecode run did not end with the CLI\nlog:\n%s", r.logText())
	}
	if code != 3 {
		t.Errorf("exit code %d, want the CLI's 3", code)
	}
	if out := r.stdout.String(); !strings.Contains(out, "respuesta a hola motor") {
		t.Errorf("stdout lacks the PTY output: %q", out)
	}
	log := r.logText()
	// The hooks are logged in order, and so are the session events, but not
	// the two against each other: a hook is logged when it arrives, and the
	// event it causes may come after the next hook (on Linux, the
	// session_started of SessionStart after UserPromptSubmit). The run's own
	// lines may land anywhere.
	for _, order := range [][]string{
		{"hook SessionStart ", "hook UserPromptSubmit ", "hook Stop "},
		{`"code":"session_started"`, `"activity":"working"`, `"activity":"idle"`, `"code":"session_ended"`},
	} {
		at := 0
		for _, want := range order {
			i := strings.Index(log[at:], want)
			if i < 0 {
				t.Fatalf("log: %q missing after offset %d:\n%s", want, at, log)
			}
			at += i + len(want)
		}
	}
	for _, want := range []*regexp.Regexp{
		regexp.MustCompile(`run session \S+ started in `),
		regexp.MustCompile(`run session \S+ ended, exit code 3`),
	} {
		if !want.MatchString(log) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	errOut := r.stderr.String()
	if !strings.Contains(errOut, "event log: "+filepath.Join(r.data, LogsDir)) || !strings.Contains(errOut, "hook UserPromptSubmit ") {
		t.Errorf("--verbose stderr lacks the log path or the events:\n%s", errOut)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.data, RunsDir)); len(entries) != 0 {
		t.Errorf("run tracker folder left behind: %v", entries)
	}
	private.Check(t, filepath.Join(r.data, LogsDir))

	// --resume with the agent's session id continues the same session.
	agentID := between(log, `"agent_session_id":"`, `"`)
	if agentID == "" {
		t.Fatalf("no agent session id in the log:\n%s", log)
	}
	if code := r.run(t, "otra vez\r", "--resume", agentID); code != 3 {
		t.Errorf("resumed run: exit code %d", code)
	}
	log2 := r.logText()[len(log):]
	if !strings.Contains(log2, `"source":"resume"`) || !strings.Contains(log2, `"code":"session_started","text":"resume"`) {
		t.Errorf("second run did not resume:\n%s", log2)
	}
	if strings.Contains(r.stderr.String()[len(errOut):], "hook ") {
		t.Errorf("events on stderr without --verbose")
	}
}

func TestRunRejectsBadOptions(t *testing.T) {
	if code, _, errOut := runCLI("run", "--permission-mode", "yolo"); code != 2 || !strings.Contains(errOut, "invalid permission mode") {
		t.Errorf("bad mode: %d %q", code, errOut)
	}
	if code, _, errOut := runCLI("run", "--cwd", filepath.Join(t.TempDir(), "nope")); code != 2 || !strings.Contains(errOut, "invalid working directory") {
		t.Errorf("bad cwd: %d %q", code, errOut)
	}
	if code, _, _ := runCLI("run", "extra"); code != 2 {
		t.Errorf("extra args: %d", code)
	}
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i+len(start):]
	j := strings.Index(s, end)
	if j < 0 {
		return ""
	}
	return s[:j]
}
