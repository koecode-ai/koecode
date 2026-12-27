// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A client that connects and hangs up before the accept, as a probe of
// whether an engine answers does, keeps its uid (LOCAL_PEERCRED is kept from
// connect time) but no longer has a pid to read: PeerCredentials says it is
// gone, not that its pid is 0. A client still connected has its pid.
func TestPeerCredentialsOfAPeerThatHungUp(t *testing.T) {
	// A short folder: a Unix socket path must fit in 104 bytes.
	dir, err := os.MkdirTemp("/tmp", "koe-gone")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	probe, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	probe.Close()
	// The close reaches the listener's side of the pair at once; the wait
	// only keeps the order plain.
	time.Sleep(20 * time.Millisecond)
	gone, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer gone.Close()
	cred, err := PeerCredentials(gone)
	if !errors.Is(err, ErrPeerGone) {
		t.Fatalf("a peer that hung up: cred %+v, err %v; want ErrPeerGone", cred, err)
	}
	if cred.UID != os.Getuid() {
		t.Errorf("a peer that hung up: uid %d, want %d", cred.UID, os.Getuid())
	}

	live, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	cred, err = PeerCredentials(c)
	if err != nil || cred.PID != os.Getpid() {
		t.Fatalf("a connected peer: cred %+v, err %v; want this process's pid", cred, err)
	}
}
