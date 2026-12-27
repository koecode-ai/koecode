// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/term"
)

// statusData is the status line's data of the docs, with rate_limits and
// fields the engine does not read.
const statusData = `{"hook_event_name":"Status","session_id":"conv-1","model":{"id":"claude-opus","display_name":"Opus"},` +
	`"workspace":{"current_dir":"/p"},"rate_limits":{"five_hour":{"used_percentage":23.5,"resets_at":1900000000},` +
	`"seven_day":{"used_percentage":91,"resets_at":1900400000}},"spend_limit":{"used":1}}`

// runCommandLine runs line as the CLI runs its hooks and statusLine (the
// agent's shell, term.CommandLine), with data on stdin, and returns what
// it prints; the engine's commands in it are this test binary
// (testbin.Main), found as the CLI finds them: by its path, or on Windows
// by its name, its folder first on the agent's PATH (selfcmd.EnginePathDir).
func runCommandLine(t *testing.T, line string, data []byte) string {
	t.Helper()
	spec := term.CommandLine(line)
	if spec.Path == "" {
		t.Skip("no shell for a command line on this system")
	}
	c := exec.Command(spec.Path, spec.Args...)
	dir, err := selfcmd.EnginePathDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != "" {
		c.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	c.Stdin = bytes.NewReader(data)
	out, err := c.Output()
	if err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	return string(out)
}

// runStatusLine runs the statusLine of the settings file at path as the CLI
// does (runCommandLine) and returns what it prints.
func runStatusLine(t *testing.T, path, data string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		StatusLine map[string]any `json:"statusLine"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatal(err)
	}
	cmd, _ := settings.StatusLine["command"].(string)
	if settings.StatusLine["type"] != "command" || cmd == "" {
		t.Fatalf("statusLine = %v", settings.StatusLine)
	}
	return runCommandLine(t, cmd, []byte(data))
}

func statusRoute(t *testing.T) (*tuihooks.HookRoute, chan provider.SubscriptionReport) {
	t.Helper()
	srv, err := tuihooks.StartHookServer()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	got := make(chan provider.SubscriptionReport, 4)
	route, err := srv.Register(claudeRoute(tuihooks.HookRouteConfig{
		SessionID: "S1", AgentSessionID: "conv-1", Cwd: t.TempDir(),
		Side: map[string]tuihooks.SideHandler{statusSide: statusHandler(func(r provider.SubscriptionReport) { got <- r }, nil)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	return route, got
}

func waitReport(t *testing.T, got chan provider.SubscriptionReport) provider.SubscriptionReport {
	t.Helper()
	select {
	case r := <-got:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no status line report")
	}
	return provider.SubscriptionReport{}
}

// the user's own statusLine prints the same through the
// engine's wrapper, its other keys are kept, and the data reaches the
// meter.
func TestStatusLineWrapsUsers(t *testing.T) {
	route, got := statusRoute(t)
	home, cwd := t.TempDir(), t.TempDir()
	// The user's line reads the data from stdin, with shell syntax of its
	// own (a pipe and a quote). On Windows it is a program, as Claude Code's
	// documentation has it there: it runs the same whichever of Git Bash
	// and PowerShell Claude Code picks, which neither it nor the engine
	// says. (There the line runs after a pipe, so a line of several
	// statements would give the data to its first only.)
	userCmd := `read -r line; echo "user's line: $(printf '%s' "$line" | grep -c five_hour)"`
	if runtime.GOOS == "windows" {
		ps1 := filepath.Join(t.TempDir(), "statusline.ps1")
		script := "$line = [Console]::In.ReadLine()\r\n\"user's line: $(@($line | Select-String five_hour).Count)\"\r\n"
		if err := os.WriteFile(ps1, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		userCmd = "powershell -NoProfile -ExecutionPolicy Bypass -File " + filepath.ToSlash(ps1)
	}
	writeJSON(t, filepath.Join(home, ".claude", "settings.json"), map[string]any{
		"statusLine": map[string]any{"type": "command", "command": userCmd, "padding": 2},
	})
	user := UserStatusLine(home, cwd)
	if user == nil {
		t.Fatal("the user's statusLine was not found")
	}
	path, err := WriteSettings(t.TempDir(), "S1", route.URL(), "", false, false, user)
	if err != nil {
		t.Fatal(err)
	}
	// What the terminal would show without KoeCode: the agent's shell
	// running the user's line itself.
	want := runCommandLine(t, userCmd, []byte(statusData))
	if out := runStatusLine(t, path, statusData); out != want || strings.TrimRight(out, "\r\n") != "user's line: 1" {
		t.Errorf("the terminal shows %q, without KoeCode %q", out, want)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"padding": 2`) {
		t.Errorf("the user's padding is lost: %s", raw)
	}
	r := waitReport(t, got)
	if len(r.Windows) != 2 {
		t.Fatalf("windows = %+v", r.Windows)
	}
	for _, w := range r.Windows {
		switch w.ID {
		case "five_hour":
			if w.UsedPercent == nil || *w.UsedPercent != 23.5 || w.DurationMins != 300 || w.ResetsAt.Unix() != 1900000000 {
				t.Errorf("five_hour = %+v", w)
			}
		case "seven_day":
			if w.UsedPercent == nil || *w.UsedPercent != 91 || w.DurationMins != 10080 || w.ResetsAt.Unix() != 1900400000 {
				t.Errorf("seven_day = %+v", w)
			}
		default:
			t.Errorf("window %q", w.ID)
		}
	}
}

// with no statusLine of the user's, the wrapper prints nothing.
func TestStatusLineNoneOfUsers(t *testing.T) {
	route, got := statusRoute(t)
	if UserStatusLine(t.TempDir(), t.TempDir()) != nil {
		t.Fatal("a statusLine out of nowhere")
	}
	path, err := WriteSettings(t.TempDir(), "S1", route.URL(), "", false, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if out := runStatusLine(t, path, statusData); out != "" {
		t.Errorf("the terminal shows %q", out)
	}
	waitReport(t, got)
}

// The project's settings.local.json, then its settings.json, then home's.
func TestUserStatusLineOrder(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	line := func(cmd string) map[string]any {
		return map[string]any{"statusLine": map[string]any{"type": "command", "command": cmd}}
	}
	check := func(want string) {
		t.Helper()
		got, _ := UserStatusLine(home, cwd)["command"].(string)
		if got != want {
			t.Errorf("statusLine = %q, want %q", got, want)
		}
	}
	writeJSON(t, filepath.Join(home, ".claude", "settings.json"), line("home"))
	check("home")
	writeJSON(t, filepath.Join(cwd, ".claude", "settings.json"), line("project"))
	check("project")
	writeJSON(t, filepath.Join(cwd, ".claude", "settings.local.json"), line("local"))
	check("local")
	// A file without one leaves the next in place.
	writeJSON(t, filepath.Join(cwd, ".claude", "settings.local.json"), map[string]any{"model": "x"})
	check("project")
}

// Data of another conversation, without rate_limits (an API key) or that
// is not JSON reports nothing; a window without figures is left out.
func TestStatusLineFiltered(t *testing.T) {
	route, got := statusRoute(t)
	for _, body := range []string{
		strings.Replace(statusData, "conv-1", "conv-2", 1),
		`{"session_id":"conv-1","model":{"id":"x"}}`,
		`{"session_id":"conv-1","rate_limits":{"five_hour":{}}}`,
	} {
		if err := route.Side(statusSide, []byte(body)); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
	if err := route.Side(statusSide, []byte("nope")); err == nil {
		t.Error("bad data accepted")
	}
	select {
	case r := <-got:
		t.Errorf("reported %+v", r)
	default:
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
