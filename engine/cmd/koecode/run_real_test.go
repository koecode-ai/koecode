// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/realtests"
)

// screen collects what a PTY shows, with the escape sequences removed for
// matching.
type screen struct {
	mu  sync.Mutex
	raw bytes.Buffer
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?<>=]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b[()][A-Za-z0-9]|\x1b[=>78DEHMNOZc]`)

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.raw.Write(p)
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return ansi.ReplaceAllString(s.raw.String(), "")
}

// TestRunRealClaude is AC2 and AC3 with the real CLI: `koecode run --cwd`
// on a test project, attached to a terminal (a PTY played by the test),
// runs a conversation with one Bash tool use whose permission is answered
// in the terminal. The run's log has the expected sequence of hook and
// session events, the project's .claude/settings.local.json does not
// change, the CLI's exit ends the run and the terminal mode is restored.
// It makes a couple of small model requests (haiku).
func TestRunRealClaude(t *testing.T) {
	budget := realtests.Start(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home")
	}
	bin := filepath.Join(t.TempDir(), "koecode")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	local := "{\n  \"permissions\": {\n    \"allow\": [\"Bash(ls:*)\"]\n  }\n}\n"
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	// The user's own settings may skip permission prompts (defaultMode
	// auto); the project's win over them and make Bash ask.
	shared := "{\"permissions\": {\"defaultMode\": \"default\"}}\n"
	if err := os.WriteFile(filepath.Join(project, ".claude", "settings.json"), []byte(shared), 0o600); err != nil {
		t.Fatal(err)
	}
	localPath := filepath.Join(project, ".claude", "settings.local.json")
	if err := os.WriteFile(localPath, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		folder := claudecode.ProjectFolder(home, project)
		if strings.HasPrefix(folder, claudecode.ProjectsRoot(home)+string(filepath.Separator)) {
			_ = os.RemoveAll(folder)
		}
	})

	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()
	defer tty.Close()
	if err := pty.Setsize(ptmx, &pty.Winsize{Cols: 120, Rows: 40}); err != nil {
		t.Fatal(err)
	}
	before, err := unix.IoctlGetTermios(int(tty.Fd()), ioctlGetTermiosTest)
	if err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "run", "--cwd", project, "--data-dir", dataDir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	// Its own process group, but not a new session: the PTY must not become
	// its controlling terminal, or macOS would revoke the test's descriptor
	// when it exits and the restored mode could not be read.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = append(os.Environ(),
		"ANTHROPIC_MODEL=haiku", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	// It leads its process group, which ends as a tree.
	group := platform.AdoptTree(cmd.Process.Pid)
	t.Cleanup(func() {
		select {
		case <-exited:
		default:
			group.Terminate()
			select {
			case <-exited:
			case <-time.After(20 * time.Second):
				group.Kill()
			}
		}
	})

	var scr screen
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				_, _ = scr.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	logText := func() string {
		matches, _ := filepath.Glob(filepath.Join(dataDir, LogsDir, "run-*.log"))
		if len(matches) == 0 {
			return ""
		}
		b, _ := os.ReadFile(matches[0])
		return string(b)
	}
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		t.Logf("log:\n%s", logText())
		text := scr.text()
		if len(text) > 6000 {
			text = text[len(text)-6000:]
		}
		t.Logf("screen (tail):\n%s", text)
	})
	typeText := func(s string) {
		if _, err := ptmx.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}

	// A folder claude has not seen asks first whether to trust it; the
	// user's Enter accepts.
	trusted := false
	testutil.Eventually(t, "SessionStart", 90*time.Second, func() bool {
		if !trusted && strings.Contains(strings.ToLower(scr.text()), "trust") {
			trusted = true
			time.Sleep(500 * time.Millisecond)
			typeText("\r")
		}
		return strings.Contains(logText(), "hook SessionStart ")
	})
	time.Sleep(2 * time.Second) // the prompt box appears after the hook

	budget.Prompt(t)
	typeText("Use the Bash tool to run exactly this command: touch koecode-run-e2e.txt")
	time.Sleep(700 * time.Millisecond)
	typeText("\r")
	testutil.Eventually(t, "the permission request", 120*time.Second, func() bool {
		return strings.Contains(logText(), `"activity":"waiting_permission"`)
	})
	time.Sleep(time.Second)
	typeText("\r") // the dialog's first option: Yes
	testutil.Eventually(t, "the end of the turn", 120*time.Second, func() bool {
		l := logText()
		return strings.Contains(l, "hook PostToolUse ") && strings.Contains(l[strings.Index(l, "hook PostToolUse "):], "hook Stop ")
	})
	if _, err := os.Stat(filepath.Join(project, "koecode-run-e2e.txt")); err != nil {
		t.Fatalf("the tool did not run: %v", err)
	}

	time.Sleep(time.Second)
	budget.Prompt(t)
	typeText("/exit")
	time.Sleep(700 * time.Millisecond)
	typeText("\r")
	select {
	case err := <-exited:
		if err != nil {
			t.Logf("koecode run exit: %v", err)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("koecode run did not end with the CLI")
	}

	log := logText()
	// The run's own lines are written apart from the events (see
	// TestRunFakeSession): they are checked on their own.
	for _, want := range []string{"run session ", " started in ", " ended, exit code "} {
		if !strings.Contains(log, want) {
			t.Fatalf("log lacks %q", want)
		}
	}
	// The events are KoeWire frames (session.patch, chat.upsert), as in
	// TestRunFakeSession.
	order := []string{
		"hook SessionStart ",
		`"code":"session_started"`,
		"hook UserPromptSubmit ",
		`"activity":"working"`,
		"hook PreToolUse ",
		`"state":"running"`,
		"hook PermissionRequest ",
		`"kind":"permission"`,
		`"activity":"waiting_permission"`,
		"hook PostToolUse ",
		`"state":"succeeded"`,
		"hook Stop ",
		`"activity":"idle"`,
		`"code":"session_ended"`,
	}
	at := 0
	for _, want := range order {
		i := strings.Index(log[at:], want)
		if i < 0 {
			t.Fatalf("log: %q missing after offset %d", want, at)
		}
		at += i + len(want)
	}

	after, err := unix.IoctlGetTermios(int(tty.Fd()), ioctlGetTermiosTest)
	if err != nil {
		t.Fatal(err)
	}
	if after.Lflag != before.Lflag || after.Iflag != before.Iflag || after.Oflag != before.Oflag || after.Cflag != before.Cflag {
		t.Errorf("terminal not restored: before %+v, after %+v", before, after)
	}
	if b, err := os.ReadFile(localPath); err != nil || string(b) != local {
		t.Errorf(".claude/settings.local.json changed: %q (%v)", b, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dataDir, RunsDir)); len(entries) != 0 {
		t.Errorf("run tracker folder left behind: %v", entries)
	}
	t.Logf("log:\n%s", log)
}
