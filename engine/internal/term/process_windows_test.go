// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"bytes"
	"context"
	"io"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readUntil reads p's output until it holds want, failing after d.
func readUntil(t *testing.T, r io.Reader, want string, d time.Duration) string {
	t.Helper()
	var out bytes.Buffer
	found := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			out.Write(buf[:n])
			if strings.Contains(out.String(), want) {
				close(found)
				return
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-found:
		return out.String()
	case <-time.After(d):
		t.Fatalf("no %q in the output after %s", want, d)
		return ""
	}
}

// The session's terminal is PowerShell in a pseudoconsole: it runs what is
// typed and exits with its status.
func TestLoginShellInAConsole(t *testing.T) {
	spec := LoginShell("", "")
	spec.Grace = time.Second
	p, err := Start(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := p.Write([]byte("Write-Output (6*7); exit 3\r")); err != nil {
		t.Fatal(err)
	}
	readUntil(t, p, "42", 20*time.Second)
	select {
	case <-p.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the shell did not exit")
	}
	if got := p.ExitCode(); got != 3 {
		t.Fatalf("exit code %d, want 3", got)
	}
}

// Ctrl+C typed in the console stops the program, which exits by itself,
// not killed.
func TestCtrlCStopsAProgram(t *testing.T) {
	p, err := Start(Spec{Path: "ping.exe", Args: []string{"-n", "60", "127.0.0.1"}, Grace: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	readUntil(t, p, "127.0.0.1", 10*time.Second)
	if _, err := p.Write([]byte{0x03}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Exited():
	case <-time.After(10 * time.Second):
		t.Fatal("Ctrl+C did not stop it")
	}
	if p.Closed() || p.ExitCode() == -int(syscall.SIGKILL) {
		t.Fatalf("stopped by the engine (closed %v, exit %d)", p.Closed(), p.ExitCode())
	}
}

// Closing a terminal ends what its program started detached (start), by
// its job.
func TestCloseEndsWhatTheProgramStarted(t *testing.T) {
	spec := CommandLine("$p = Start-Process -PassThru -WindowStyle Hidden ping.exe -ArgumentList '-n','300','127.0.0.1'; Write-Output \"child=$($p.Id)=\"; Start-Sleep 300")
	spec.Grace = time.Second
	p, err := Start(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := readUntil(t, p, "=\r", 20*time.Second)
	_, rest, _ := strings.Cut(out, "child=")
	pid, _, _ := strings.Cut(rest, "=")
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(pid) == "" {
		t.Fatalf("no child pid in %q", out)
	}
	cmd := CommandLine("if (Get-Process -Id " + pid + " -ErrorAction SilentlyContinue) { exit 1 }")
	pp, err := StartPiped(cmd, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, pp.Stdout())
	<-pp.Done()
	if pp.ExitCode() != 0 {
		t.Fatalf("the child %s outlived the terminal's close", pid)
	}
}

// A command line reaches PowerShell as it was written, quotes, % and ^
// included: no cmd.exe parses it.
func TestCommandLineKeepsTheLine(t *testing.T) {
	p, err := StartPiped(CommandLine(`Write-Output "q'uo""te %PATH% ^x & | <>"`), nil)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(p.Stdout())
	<-p.Done()
	if got, want := strings.TrimSpace(string(out)), `q'uo"te %PATH% ^x & | <>`; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// UserEnv takes PATH from the user's environment in the registry and keeps
// the rest of the one given; after goes on top.
func TestUserEnviron(t *testing.T) {
	env := userEnviron([]string{`Path=C:\nowhere`, "KOECODE_TEST=1"}, AfterProfile{Env: []string{"KOECODE_AFTER=2"}, PathPrepend: []string{`C:\first`}})
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[strings.ToUpper(k)] = v
	}
	if !strings.HasPrefix(got["PATH"], `C:\first;`) || strings.Contains(got["PATH"], `C:\nowhere`) {
		t.Fatalf("PATH = %q", got["PATH"])
	}
	if got["KOECODE_TEST"] != "1" || got["KOECODE_AFTER"] != "2" {
		t.Fatalf("env = %v", env)
	}
	if exe, path := LookPath(context.Background(), "", "powershell", nil); exe == "" || path == "" {
		t.Fatalf("LookPath(powershell) = %q, %q", exe, path)
	}
}
