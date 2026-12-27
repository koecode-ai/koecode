// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
)

// shortSocketPath is a socket path short enough for sun_path (104 bytes on
// macOS), which t.TempDir often is not.
func shortSocketPath(t *testing.T) string {
	return filepath.Join(testutil.SocketDir(t), "s")
}

func TestPeerCredentialsSelf(t *testing.T) {
	path := shortSocketPath(t)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err == nil {
			accepted <- c
		}
	}()
	client, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	server := <-accepted
	defer server.Close()

	cred, err := PeerCredentials(server)
	if err != nil {
		t.Fatal(err)
	}
	if cred.UID != os.Getuid() || cred.PID != os.Getpid() {
		t.Errorf("cred = %+v, want uid %d pid %d", cred, os.Getuid(), os.Getpid())
	}
	if hasAuditToken {
		if cred.AuditToken == nil || cred.AuditToken.PID() != os.Getpid() {
			t.Errorf("audit token %+v", cred.AuditToken)
		}
	}
	if CodeSigningRole(cred) != RoleCLI {
		t.Error("the test binary is not the Mac app")
	}

	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	go func() {
		if c, err := net.Dial("tcp", tcp.Addr().String()); err == nil {
			time.Sleep(100 * time.Millisecond)
			c.Close()
		}
	}()
	tc, err := tcp.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close()
	if _, err := PeerCredentials(tc); !errors.Is(err, ErrNotUnix) {
		t.Errorf("TCP conn: err %v", err)
	}
}

// TestRootOfRealProcesses runs a fake session root (a shell in
// its own process session) with a child, a double-forked orphan and a
// setsid escape, and checks them against the system process table.
func TestRootOfRealProcesses(t *testing.T) {
	dir := t.TempDir()
	script := `sleep 30 & echo $! > child; (sleep 30 & echo $! > orphan) ; wait`
	root := exec.Command("/bin/sh", "-c", script)
	root.Dir = dir
	root.SysProcAttr, _, _ = treeAttr(TreeSpec{})
	if err := root.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		killSessionForTest(root.Process.Pid)
		_ = root.Wait()
	})
	rootInfo, err := ProcessInfo(root.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	child := testutil.ReadPid(t, filepath.Join(dir, "child"), 5*time.Second)
	orphan := testutil.ReadPid(t, filepath.Join(dir, "orphan"), 5*time.Second)

	outsider := exec.Command("/bin/sleep", "30")
	if err := outsider.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = outsider.Process.Kill(); _ = outsider.Wait() })

	roots := []ProcRoot{{PID: root.Process.Pid, Start: rootInfo.Start}}
	for _, c := range []struct {
		name string
		pid  int
		want bool
	}{
		{"root", root.Process.Pid, true},
		{"child", child, true},
		{"orphan", orphan, true},
		{"outsider", outsider.Process.Pid, false},
		{"self", os.Getpid(), false},
	} {
		if _, got := RootOf(nil, c.pid, roots); got != c.want {
			info, _ := ProcessInfo(c.pid)
			t.Errorf("%s (pid %d, %+v) = %v, want %v", c.name, c.pid, info, got, c.want)
		}
	}
	if orphanInfo, err := ProcessInfo(orphan); err == nil && orphanInfo.PPID == root.Process.Pid {
		t.Errorf("orphan still a child of the root: %+v", orphanInfo)
	}
}

func killSessionForTest(sid int) {
	for _, pid := range SessionMembers(sid) {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	}
}
