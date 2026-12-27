// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_real

package codex

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// planProbe is a Go module whose test does what the engine's own tests
// do, each of which Codex's workspace-write sandbox forbade on macOS: it
// is built with the user's Go build cache, writes in the job's build
// folder and its TMPDIR, reads the process table, lowers a child's
// priority and starts a child in a group of its own and kills it.
var planProbe = map[string]string{
	"go.mod": "module probe\n\ngo 1.22\n",
	"probe_test.go": `package probe

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestProbe(t *testing.T) {
	build := os.Getenv("KOECODE_BUILD_DIR")
	if build == "" {
		t.Fatal("no KOECODE_BUILD_DIR")
	}
	if err := os.WriteFile(filepath.Join(build, "built.txt"), []byte("built\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), "tmp.txt"), []byte("tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	child := exec.Command("sleep", "60")
	child.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	pid := child.Process.Pid
	defer func() { _ = syscall.Kill(-pid, syscall.SIGKILL) }()
	if err := syscall.Setpriority(syscall.PRIO_PROCESS, pid, 10); err != nil {
		t.Fatalf("setpriority: %v", err)
	}
	out, err := exec.Command("ps", "-A", "-o", "pid=").Output()
	if err != nil || !strings.Contains(" "+strings.Join(strings.Fields(string(out)), " ")+" ", " "+strconv.Itoa(pid)+" ") {
		t.Fatalf("the process table: %v %q", err, out)
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err := child.Wait(); err == nil {
		t.Fatal("the child was not killed")
	}
}
`,
}

// A plan agent on the real server runs with no sandbox and gets its job's
// environment: its command builds and passes planProbe's test with the
// user's Go build cache, its build folder, its own TMPDIR, the process table,
// a child's priority and a child it kills.
func TestRealPlanAgentBuildsAndTests(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the probe is of Unix's processes")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no Go")
	}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	build, tmp := filepath.Join(outside, "build"), filepath.Join(outside, "tmp")
	for _, d := range []string{build, tmp} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	r := openReal(t, koewire.PermissionModeDefault, realOpts{config: func(c *provider.SessionConfig) {
		c.PlanAgent = &provider.PlanPolicy{Dir: c.Cwd}
		// GOROOT is the one `go test` set for this test: the command's login
		// shell may find another go.
		c.Env = []string{"KOECODE_BUILD_DIR=" + build, "TMPDIR=" + tmp + string(filepath.Separator), "GOROOT="}
	}})
	for name, body := range planProbe {
		if err := os.WriteFile(filepath.Join(r.Work, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	from := r.Turn("[run go test -count=1 ./... > result.txt 2>&1; echo exit=$? >> result.txt]")
	if !r.Ran(from, ToolCommand) {
		t.Fatalf("the command did not run: %s", r.Kinds())
	}
	out, err := os.ReadFile(filepath.Join(r.Work, "result.txt"))
	if err != nil || !strings.Contains(string(out), "exit=0") {
		t.Fatalf("the probe's test: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(build, "built.txt")); err != nil {
		t.Errorf("nothing in the build folder: %v", err)
	}
}
