// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// accented is the status line's data with characters beyond ASCII, as a
// project's folder may have.
const accented = `{"session_id":"conv-1","rate_limits":{"five_hour":{"used_percentage":12}},"cwd":"C:\\Users\\Ana María\\proyecto 🚀"}`

// agentShells are the shells Claude Code runs its statusLine and command
// hooks with on Windows: Git Bash when Git for Windows is installed (the
// test skips it when not), else Windows PowerShell. Each runs a line with
// the engine's folder first on PATH (EnginePathDir), as the agent's
// environment has it.
func agentShells(t *testing.T) map[string]func(line string) *exec.Cmd {
	t.Helper()
	dir, err := EnginePathDir()
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	shells := map[string]func(string) *exec.Cmd{
		"powershell": func(line string) *exec.Cmd {
			c := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", line)
			c.Env = env
			return c
		},
	}
	bash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe")
	if _, err := os.Stat(bash); err == nil {
		shells["git bash"] = func(line string) *exec.Cmd {
			c := exec.Command(bash, "-c", line)
			c.Env = env
			return c
		}
	} else {
		t.Log("no Git Bash: PowerShell only")
	}
	return shells
}

// The engine's binary is named by its name on Windows, a folder that holds
// it alone first on the agent's PATH (the test binary's folder holds more),
// and a line is bare words only.
func TestCommandLinesOnWindows(t *testing.T) {
	self, _ := Path()
	dir, err := EnginePathDir()
	if err != nil || !holdsOnly(dir, filepath.Base(self)) || !sameBinary(filepath.Join(dir, filepath.Base(self)), self) {
		t.Fatalf("EnginePathDir %q, %v: not a folder with the engine's binary alone", dir, err)
	}
	line, err := HookCommand("http://127.0.0.1:1234/hook/a-b_C")
	if want := filepath.Base(self) + " hook --url http://127.0.0.1:1234/hook/a-b_C"; err != nil || line != want {
		t.Fatalf("hook %q, %v; want %q", line, err, want)
	}
	line, err = StatusLineCommand("http://127.0.0.1:1234/hook/x/status", `npx -y ccstatusline@latest`)
	if want := filepath.Base(self) + " statusline --url http://127.0.0.1:1234/hook/x/status --echo | npx -y ccstatusline@latest"; err != nil || line != want {
		t.Fatalf("statusLine %q, %v; want %q", line, err, want)
	}
	if _, err := HookCommand("http://127.0.0.1:1/hook/it's $(x)"); err == nil {
		t.Fatal("a URL that needs quoting made a line")
	}
}

// The status line's command, run by either of the agent's shells, POSTs
// the data byte for byte and feeds the user's own line the same data,
// escaped to ASCII so that PowerShell's pipe keeps it. Without the
// user's, it prints nothing.
func TestStatusLineInTheAgentsShells(t *testing.T) {
	for name, shell := range agentShells(t) {
		t.Run(name, func(t *testing.T) {
			url, got := sink(t)
			// sort prints its input in both shells (GNU sort, Sort-Object).
			line, err := StatusLineCommand(url, "sort")
			if err != nil {
				t.Fatal(err)
			}
			cmd := shell(line)
			cmd.Stdin = strings.NewReader(accented)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("%s: %v\n%s", line, err, out)
			}
			if want := string(asciiJSON([]byte(accented))); strings.TrimSpace(string(out)) != want {
				t.Fatalf("the user's line printed %q, want %q", out, want)
			}
			if b := received(t, got); b != accented {
				t.Fatalf("the engine got %q", b)
			}
			line, _ = StatusLineCommand(url, "")
			cmd = shell(line)
			cmd.Stdin = strings.NewReader(accented)
			if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
				t.Fatalf("without the user's: %v %q", err, out)
			}
			received(t, got)
		})
	}
}

// A command hook, run by either shell, POSTs the event byte for byte.
func TestHookInTheAgentsShells(t *testing.T) {
	for name, shell := range agentShells(t) {
		t.Run(name, func(t *testing.T) {
			url, got := sink(t)
			line, err := HookCommand(url)
			if err != nil {
				t.Fatal(err)
			}
			cmd := shell(line)
			cmd.Stdin = strings.NewReader(accented)
			if out, err := cmd.CombinedOutput(); err != nil || len(out) != 0 {
				t.Fatalf("%s: %v %q", line, err, out)
			}
			if b := received(t, got); b != accented {
				t.Fatalf("the engine got %q", b)
			}
		})
	}
}

// The engine's binary in a folder with spaces and accents: the agent's
// PATH finds it by its name in both shells.
func TestEngineFolderWithSpaces(t *testing.T) {
	self, _ := Path()
	dir := filepath.Join(t.TempDir(), "Ana María", "con espacios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "koecode.exe")
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, data, 0o700); err != nil {
		t.Fatal(err)
	}
	word, pathDir := term.CommandWord(copied)
	url, got := sink(t)
	line, err := term.QuotedLine([]string{word, hookName, "--url", url})
	if err != nil {
		t.Fatal(err)
	}
	env := append(os.Environ(), "PATH="+pathDir+string(os.PathListSeparator)+platform.EnvValue(os.Environ(), "PATH"))
	shells := [][]string{{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", line}}
	if bash := filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "bash.exe"); fileExists(bash) {
		shells = append(shells, []string{bash, "-c", line})
	}
	for _, argv := range shells {
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env, cmd.Stdin = env, strings.NewReader(accented)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %q", argv[0], err, out)
		}
		if b := received(t, got); b != accented {
			t.Fatalf("%s: the engine got %q", argv[0], b)
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
