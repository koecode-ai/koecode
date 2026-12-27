// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// powershell is Windows PowerShell, which every Windows has.
func powershell(t *testing.T) string {
	t.Helper()
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(sys, "WindowsPowerShell", "v1.0", "powershell.exe")
}

// waitGoneWithin waits until tree is gone, failing after d.
func waitGoneWithin(t *testing.T, tree Tree, d time.Duration) {
	t.Helper()
	if !PollUntil(time.Now().Add(d), 20*time.Millisecond, func() bool { return !tree.Alive() }) {
		t.Fatalf("tree %d still alive after %s", tree.Pid(), d)
	}
}

// A program the root starts detached (Start-Process, start) is in the
// root's job: the tree lives on after the root exits, RootOf finds the
// root for it, and Kill ends it.
func TestTreeJobHoldsWhatTheRootStarts(t *testing.T) {
	cmd := exec.Command(powershell(t), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
		"$p = Start-Process -PassThru -WindowStyle Hidden ping.exe -ArgumentList '-n','60','127.0.0.1'; $p.Id")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	admitted := 0
	tree, err := StartTree(cmd, TreeSpec{Admit: func(pid int) func() { admitted = pid; return nil }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Kill()
	if admitted != tree.Pid() {
		t.Fatalf("Admit got %d, the root is %d", admitted, tree.Pid())
	}
	line, _ := bufio.NewReader(out).ReadString('\n')
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("the child's pid: %q", line)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	if !tree.Alive() {
		t.Fatal("the tree ended with its root; the child it started still runs")
	}
	if ProcessExists(tree.Pid()) {
		t.Fatalf("the root %d still runs", tree.Pid())
	}
	rootStart := tree.sys.job.start
	if r, ok := RootOf(nil, child, []ProcRoot{{PID: 4, Start: 1}, {PID: tree.Pid(), Start: rootStart}}); !ok || r.PID != tree.Pid() {
		t.Fatalf("RootOf(%d) = %+v, %v; want the root %d", child, r, ok, tree.Pid())
	}
	if _, ok := RootOf(nil, child, []ProcRoot{{PID: tree.Pid(), Start: rootStart + 1}}); ok {
		t.Fatal("RootOf matched a root with another creation time")
	}
	tree.Kill()
	waitGoneWithin(t, tree, KillWait)
	// The job counts a process out when its last thread exits, a moment
	// before the process itself is signalled.
	if !PollUntil(time.Now().Add(KillWait), 10*time.Millisecond, func() bool { return !ProcessExists(child) }) {
		t.Fatalf("the child %d outlived Kill", child)
	}
	if _, ok := RootOf(nil, child, []ProcRoot{{PID: tree.Pid(), Start: rootStart}}); ok {
		t.Fatal("RootOf matched a tree that is gone")
	}
}

// RootOf finds a tree's process without opening it, by the job's list of
// processes: also one the engine is not allowed to open (an elevated
// program of the user is one; here, one whose DACL allows no one), and
// one in a job nested in the tree's (a program may make its own).
func TestRootOfFindsAProcessItCannotOpen(t *testing.T) {
	withoutDebugPrivilege(t)
	cmd := exec.Command("ping.exe", "-n", "60", "127.0.0.1")
	tree, err := StartTree(cmd, TreeSpec{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Kill()
	pid := tree.Pid()
	roots := []ProcRoot{{PID: pid, Start: tree.sys.job.start}}

	inner, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(inner)
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.WRITE_DAC, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(p)
	if err := windows.AssignProcessToJobObject(inner, p); err != nil {
		t.Fatalf("nesting a job: %v", err)
	}
	if _, ok := RootOf(nil, pid, roots); !ok {
		t.Fatal("RootOf lost a process in a nested job")
	}

	empty, err := windows.SecurityDescriptorFromString("D:P")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := empty.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetSecurityInfo(p, windows.SE_KERNEL_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if h, err := openProcess(uint32(pid), windows.PROCESS_QUERY_LIMITED_INFORMATION); err == nil {
		windows.CloseHandle(h)
		t.Fatal("the process can still be opened")
	}
	if r, ok := RootOf(nil, pid, roots); !ok || r.PID != pid {
		t.Fatalf("RootOf(%d) = %+v, %v; want its own tree", pid, r, ok)
	}
	if _, ok := RootOf(nil, os.Getpid(), roots); ok {
		t.Fatal("RootOf took a process outside the job for the tree's")
	}
}

// A job whose list of processes cannot be read counts any process in: a
// client the engine cannot place gets no cli for it.
func TestJobThatCannotBeReadCountsIn(t *testing.T) {
	j := &job{h: windows.InvalidHandle} // the process's own pseudo-handle: no job
	if !j.has(os.Getpid()) {
		t.Fatal("a job that cannot be read left the process out")
	}
}

// A job with more processes than the list's first room is read again
// with more, and lists them all.
func TestJobPIDsGrows(t *testing.T) {
	cmd := exec.Command(powershell(t), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command",
		"$p = Start-Process -PassThru -WindowStyle Hidden ping.exe -ArgumentList '-n','60','127.0.0.1'; $p.Id; Start-Sleep 60")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	tree, err := StartTree(cmd, TreeSpec{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Kill()
	line, _ := bufio.NewReader(out).ReadString('\n')
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("the child's pid: %q", line)
	}
	pids, err := jobPIDs(tree.sys.job.h, 1)
	if err != nil {
		t.Fatal(err)
	}
	found := map[uintptr]bool{}
	for _, p := range pids {
		found[p] = true
	}
	if len(pids) < 2 || !found[uintptr(tree.Pid())] || !found[uintptr(child)] {
		t.Fatalf("jobPIDs = %v; want the root %d and the child %d", pids, tree.Pid(), child)
	}
}

// withoutDebugPrivilege disables SeDebugPrivilege in this process's token
// until the test ends, when it was enabled (an administrator's SSH session
// enables it): with it, a DACL denies this process nothing.
func withoutDebugPrivilege(t *testing.T) {
	t.Helper()
	var luid windows.LUID
	if err := windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr("SeDebugPrivilege"), &luid); err != nil {
		t.Fatal(err)
	}
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		t.Fatal(err)
	}
	set := func(attr uint32) (windows.Tokenprivileges, error) {
		var prev windows.Tokenprivileges
		var n uint32
		tp := windows.Tokenprivileges{PrivilegeCount: 1}
		tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: attr}
		err := windows.AdjustTokenPrivileges(tok, false, &tp, uint32(unsafe.Sizeof(prev)), &prev, &n)
		return prev, err
	}
	prev, err := set(0)
	if err != nil {
		tok.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if prev.PrivilegeCount == 1 {
			_, _ = set(prev.Privileges[0].Attributes)
		}
		tok.Close()
	})
}

// The completion port's «no process left» is only a hint: a job that still
// has a process is not released on its word, since releasing it would end
// the tree. The system does not promise the message, and a nested job's
// come to its parents' ports too.
func TestJobReleasedOnlyWhenEmpty(t *testing.T) {
	cmd := exec.Command("ping.exe", "-n", "60", "127.0.0.1")
	tree, err := StartTree(cmd, TreeSpec{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Kill()
	j := tree.sys.job
	jobMessage(jobObjectMsgActiveProcessZero, j.key)
	j.mu.Lock()
	h := j.h
	j.mu.Unlock()
	if h == 0 {
		t.Fatal("a job with a running process was released by a stray message")
	}
	if !tree.Alive() || !ProcessExists(tree.Pid()) {
		t.Fatal("a stray message ended the tree")
	}

	tree.KillRoot()
	_ = cmd.Wait()
	// Once empty, the message releases it (as Alive would).
	if !PollUntil(time.Now().Add(KillWait), 10*time.Millisecond, func() bool {
		jobMessage(jobObjectMsgActiveProcessZero, j.key)
		j.mu.Lock()
		defer j.mu.Unlock()
		return j.h == 0
	}) {
		t.Fatal("an empty job was not released")
	}
	if tree.Alive() {
		t.Fatal("the tree is alive after its job was released")
	}
}

// Kill's exit code reads as -SIGKILL, as on Unix.
func TestTreeKillExitStatus(t *testing.T) {
	cmd := exec.Command("ping.exe", "-n", "60", "127.0.0.1")
	tree, err := StartTree(cmd, TreeSpec{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tree.KillRoot()
	if got := ExitStatus(cmd.Wait()); got != -int(syscall.SIGKILL) {
		t.Fatalf("ExitStatus = %d, want %d", got, -int(syscall.SIGKILL))
	}
	waitGoneWithin(t, tree, KillWait)
}

// A batch file is not started: cmd.exe would parse its arguments.
func TestTreeRefusesBatchFiles(t *testing.T) {
	bat := filepath.Join(t.TempDir(), "x.cmd")
	cmd := exec.Command(bat)
	cmd.Err = nil
	cmd.Path = bat
	if _, err := StartTree(cmd, TreeSpec{}, nil); !errors.Is(err, errBatchFiles) {
		t.Fatalf("err = %v, want errBatchFiles", err)
	}
}

// A program in a console reads its input from it and writes its output
// there; hanging the console up ends it (CTRL_CLOSE_EVENT) without Kill.
func TestTreeInConsole(t *testing.T) {
	c, err := NewConsole(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	output := make(chan string, 1)
	go func() {
		var all []byte
		buf := make([]byte, 4096)
		for {
			n, err := c.Read(buf)
			all = append(all, buf[:n]...)
			if err != nil {
				output <- string(all)
				return
			}
		}
	}()
	cmd := exec.Command(powershell(t), "-NoLogo", "-NoProfile")
	tree, err := StartTree(cmd, TreeSpec{Terminal: true, Console: c}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("Write-Output (6*7); exit 3\r")); err != nil {
		t.Fatal(err)
	}
	if got := ExitStatus(cmd.Wait()); got != 3 {
		t.Fatalf("exit status %d, want 3", got)
	}
	waitGoneWithin(t, tree, 5*time.Second)
	c.Hangup()
	if out := <-output; !strings.Contains(out, "42") {
		t.Fatalf("the console's output has no 42: %q", out)
	}

	c2, err := NewConsole(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	pinging := make(chan struct{})
	go func() {
		var all []byte
		seen := false
		buf := make([]byte, 4096)
		for {
			n, err := c2.Read(buf)
			if all = append(all, buf[:n]...); !seen && strings.Contains(string(all), "127.0.0.1") {
				close(pinging)
				seen = true
			}
			if err != nil {
				return
			}
		}
	}()
	cmd = exec.Command("ping.exe", "-n", "60", "127.0.0.1")
	tree, err = StartTree(cmd, TreeSpec{Terminal: true, Console: c2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Hung up once the program writes to it: one hung up before it
	// attached keeps running without a console, until Kill.
	select {
	case <-pinging:
	case <-time.After(10 * time.Second):
		t.Fatal("ping wrote nothing")
	}
	tree.Terminate()
	waitGoneWithin(t, tree, 5*time.Second)
	if got := ExitStatus(cmd.Wait()); got == -int(syscall.SIGKILL) {
		t.Fatal("the hangup did not end it; something killed it")
	}
}
